package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/spanditime/agent-platform/internal/adapters/forgejo"
	"github.com/spanditime/agent-platform/internal/domain/changequeue"
)

type sourceEntry struct {
	Name  string
	Path  string
	IsDir bool
}

type queueSource interface {
	StableRevision(ctx context.Context, repositoryURL, stableBranch string) (string, error)
	ListDir(ctx context.Context, repositoryURL, path, ref string) ([]sourceEntry, bool, error)
	ReadFile(ctx context.Context, repositoryURL, path, ref string) (string, bool, error)
}

type forgejoQueueSource struct{ api *api }

func (s forgejoQueueSource) StableRevision(ctx context.Context, repositoryURL, stableBranch string) (string, error) {
	adapter, repo, err := s.api.queueAdapter(repositoryURL)
	if err != nil {
		return "", err
	}
	branch, err := adapter.Branch(ctx, repo, stableBranch)
	if err != nil {
		return "", err
	}
	return branch.Commit.ID, nil
}

func (s forgejoQueueSource) ListDir(ctx context.Context, repositoryURL, path, ref string) ([]sourceEntry, bool, error) {
	adapter, repo, err := s.api.queueAdapter(repositoryURL)
	if err != nil {
		return nil, false, err
	}
	entries, err := adapter.Contents(ctx, repo, path, ref)
	if err != nil {
		var httpErr *forgejo.HTTPError
		if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusNotFound {
			return nil, false, nil
		}
		return nil, false, err
	}
	result := make([]sourceEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, sourceEntry{Name: entry.Name, Path: entry.Path, IsDir: entry.Type == "dir"})
	}
	return result, true, nil
}

func (s forgejoQueueSource) ReadFile(ctx context.Context, repositoryURL, path, ref string) (string, bool, error) {
	adapter, repo, err := s.api.queueAdapter(repositoryURL)
	if err != nil {
		return "", false, err
	}
	return adapter.FileContent(ctx, repo, path, ref)
}

func (a *api) queueAdapter(repositoryURL string) (*forgejo.Adapter, string, error) {
	adapter, err := a.forgejo()
	if err != nil {
		return nil, "", err
	}
	repo, err := forgejo.RepositoryFromURL(repositoryURL)
	if err != nil {
		return nil, "", err
	}
	return adapter, repo, nil
}

func (a *api) queueSrc() queueSource {
	if a.queueSource != nil {
		return a.queueSource
	}
	return forgejoQueueSource{api: a}
}

func blockerID(projectID, key string) string {
	sum := sha256.Sum256([]byte(projectID + "|" + key))
	return hex.EncodeToString(sum[:16])
}

func queueItemID(projectID, revision, changeID, taskID string) string {
	sum := sha256.Sum256([]byte(projectID + "|" + revision + "|" + changeID + "|" + taskID))
	return hex.EncodeToString(sum[:16])
}

func queueTaskDefinitionID(projectID, changeID, taskID string) string {
	sum := sha256.Sum256([]byte(projectID + "|" + changeID + "|" + taskID))
	return "q-" + hex.EncodeToString(sum[:8])
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(data)) == "" {
		return nil
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("extra JSON value")
	}
	return nil
}

func (a *api) scanChanges(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	var in struct {
		Revision string `json:"revision"`
	}
	if decodeOptionalJSON(w, r, &in) != nil {
		writeError(w, 400, "invalid_scan_request")
		return
	}
	if in.Revision != "" && !commitID.MatchString(in.Revision) {
		writeError(w, 400, "invalid_revision")
		return
	}
	var repositoryURL, stableBranch string
	err := a.db.QueryRow(r.Context(), `SELECT repository_url,stable_branch FROM projects WHERE id=$1`, projectID).Scan(&repositoryURL, &stableBranch)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "project_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	src := a.queueSrc()
	revision := in.Revision
	if revision == "" {
		revision, err = src.StableRevision(r.Context(), repositoryURL, stableBranch)
		if err != nil || !commitID.MatchString(revision) {
			writeError(w, 502, "stable_branch_unavailable")
			return
		}
	}
	summary, err := a.scanRevision(r.Context(), src, projectID, repositoryURL, revision)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	board, err := a.buildQueueBoard(r.Context(), projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditRequest(r, "queue.scan", projectID+":"+revision)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"scan": summary, "queue": board})
}

type scanSummary struct {
	ProjectID         string `json:"projectId"`
	SourceRevision    string `json:"sourceRevision"`
	Status            string `json:"status"`
	Error             string `json:"error,omitempty"`
	MaxParallelAgents int    `json:"maxParallelAgents"`
	Changes           int    `json:"changes"`
	Tasks             int    `json:"tasks"`
	Blockers          int    `json:"blockers"`
}

type scannedChange struct {
	change   changequeue.Change
	blockers []changequeue.Blocker
}

type queueTaskReadiness struct {
	changeID  string
	taskID    string
	readiness changequeue.Readiness
}

func (a *api) scanRevision(ctx context.Context, src queueSource, projectID, repositoryURL, revision string) (scanSummary, error) {
	summary := scanSummary{ProjectID: projectID, SourceRevision: revision, Status: "complete", MaxParallelAgents: 1}
	manifestRaw, found, err := src.ReadFile(ctx, repositoryURL, "project.yaml", revision)
	if err != nil {
		return summary, err
	}
	if !found {
		summary.Status = "failed"
		summary.Error = "missing project.yaml"
		if err := a.recordScanFailure(ctx, projectID, revision, 1, []changequeue.Blocker{{Kind: changequeue.BlockerParseError, Reason: "project.yaml missing"}}); err != nil {
			return summary, err
		}
		summary.Blockers = 1
		return summary, nil
	}
	manifest, err := changequeue.ParseProjectManifest(manifestRaw)
	if err != nil {
		summary.Status = "failed"
		summary.Error = err.Error()
		if err := a.recordScanFailure(ctx, projectID, revision, 1, []changequeue.Blocker{{Kind: changequeue.BlockerParseError, Reason: err.Error()}}); err != nil {
			return summary, err
		}
		summary.Blockers = 1
		return summary, nil
	}
	summary.MaxParallelAgents = manifest.MaxParallelAgents
	parsedChanges := []scannedChange{}
	scanErrors := []changequeue.Blocker{}
	entries, changesFound, err := src.ListDir(ctx, repositoryURL, manifest.ChangesPath, revision)
	if err != nil {
		return summary, err
	}
	if !changesFound {
		scanErrors = append(scanErrors, changequeue.Blocker{Kind: changequeue.BlockerParseError, Reason: "changes path missing: " + manifest.ChangesPath})
	}
	archived := map[string]bool{}
	archivePath := manifest.ChangesPath + "/archive"
	if archiveEntries, found, err := src.ListDir(ctx, repositoryURL, archivePath, revision); err != nil {
		return summary, err
	} else if found {
		stripDate := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-(.+)$`)
		for _, entry := range archiveEntries {
			archived[entry.Name] = true
			if match := stripDate.FindStringSubmatch(entry.Name); match != nil {
				archived[match[1]] = true
			}
		}
	}
	for _, entry := range entries {
		if !entry.IsDir || entry.Name == "archive" {
			continue
		}
		if !changequeue.ChangeDirPattern.MatchString(entry.Name) {
			scanErrors = append(scanErrors, changequeue.Blocker{Kind: changequeue.BlockerParseError, ChangeID: entry.Name, Reason: "invalid change directory name"})
			continue
		}
		files := map[string]string{}
		for _, name := range []string{"proposal.md", "design.md", "tasks.md", "plan-approval.yaml"} {
			content, ok, err := src.ReadFile(ctx, repositoryURL, manifest.ChangesPath+"/"+entry.Name+"/"+name, revision)
			if err != nil {
				return summary, err
			}
			if ok {
				files[name] = content
			}
		}
		specDir := manifest.ChangesPath + "/" + entry.Name + "/specs"
		if err := collectSpecFiles(ctx, src, repositoryURL, specDir, "specs", revision, files, 0); err != nil {
			return summary, err
		}
		change := changequeue.ParseChange(entry.Name, files)
		scanned := scannedChange{change: change, blockers: []changequeue.Blocker{}}
		for _, missing := range change.MissingArtifacts() {
			scanned.blockers = append(scanned.blockers, changequeue.Blocker{Kind: changequeue.BlockerMissingArtifact, ChangeID: change.ID, Reason: "missing artifact: " + missing})
		}
		if !change.PlanApproved {
			scanned.blockers = append(scanned.blockers, changequeue.Blocker{Kind: changequeue.BlockerPlanUnapproved, ChangeID: change.ID, Reason: change.ApprovalReason})
		}
		for _, question := range change.Questions {
			scanned.blockers = append(scanned.blockers, changequeue.Blocker{Kind: changequeue.BlockerUnresolvedQuestion, ChangeID: change.ID, Reason: question.Source + ": " + question.Text})
		}
		for _, parseErr := range change.Errors {
			location := parseErr.Source
			if parseErr.Line > 0 {
				location = fmt.Sprintf("%s:%d", location, parseErr.Line)
			}
			scanned.blockers = append(scanned.blockers, changequeue.Blocker{Kind: changequeue.BlockerParseError, ChangeID: change.ID, Reason: location + ": " + parseErr.Reason})
		}
		for _, task := range change.Tasks {
			if len(task.ProtectedPaths) > 0 {
				scanned.blockers = append(scanned.blockers, changequeue.Blocker{Kind: changequeue.BlockerPolicyDenied, ChangeID: change.ID, TaskID: task.ID, Reason: "queue cannot modify protected path: " + strings.Join(task.ProtectedPaths, ", ")})
			}
		}
		parsedChanges = append(parsedChanges, scanned)
	}
	summary.Changes = len(parsedChanges)
	for _, item := range parsedChanges {
		summary.Tasks += len(item.change.Tasks)
	}
	sort.Slice(parsedChanges, func(i, j int) bool {
		if parsedChanges[i].change.Prefix != parsedChanges[j].change.Prefix {
			return parsedChanges[i].change.Prefix < parsedChanges[j].change.Prefix
		}
		return parsedChanges[i].change.ID < parsedChanges[j].change.ID
	})
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return summary, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE project_changes SET stale=true,updated_at=now() WHERE project_id=$1 AND source_revision<>$2`, projectID, revision); err != nil {
		return summary, err
	}
	existingDelivered := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT change_id,delivered FROM project_changes WHERE project_id=$1 AND source_revision=$2`, projectID, revision)
	if err != nil {
		return summary, err
	}
	for rows.Next() {
		var changeID string
		var delivered bool
		if err := rows.Scan(&changeID, &delivered); err != nil {
			rows.Close()
			return summary, err
		}
		existingDelivered[changeID] = delivered
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return summary, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM project_tasks WHERE project_id=$1 AND source_revision=$2`, projectID, revision); err != nil {
		return summary, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM project_changes WHERE project_id=$1 AND source_revision=$2`, projectID, revision); err != nil {
		return summary, err
	}
	deliveredChanges := map[string]bool{}
	deliveredTasks := map[string]bool{}
	deliveredRows, err := tx.Query(ctx, `SELECT change_id FROM project_changes WHERE project_id=$1 AND delivered=true UNION SELECT change_id FROM delivery_queue WHERE project_id=$1 AND state='delivered'`, projectID)
	if err != nil {
		return summary, err
	}
	for deliveredRows.Next() {
		var id string
		if err := deliveredRows.Scan(&id); err != nil {
			deliveredRows.Close()
			return summary, err
		}
		deliveredChanges[id] = true
	}
	deliveredRows.Close()
	if err := deliveredRows.Err(); err != nil {
		return summary, err
	}
	for id := range archived {
		deliveredChanges[id] = true
	}
	deliveredTaskRows, err := tx.Query(ctx, `SELECT change_id,task_id FROM delivery_queue WHERE project_id=$1 AND state='delivered'`, projectID)
	if err != nil {
		return summary, err
	}
	for deliveredTaskRows.Next() {
		var changeID, taskID string
		if err := deliveredTaskRows.Scan(&changeID, &taskID); err != nil {
			deliveredTaskRows.Close()
			return summary, err
		}
		deliveredTasks[changeID+":"+taskID] = true
	}
	deliveredTaskRows.Close()
	if err := deliveredTaskRows.Err(); err != nil {
		return summary, err
	}
	manifestDependencies, manifestConflicts, policyRoles, roleData, err := loadProjectQueuePolicy(ctx, tx, projectID)
	if err != nil {
		return summary, err
	}
	observed := map[string]changequeue.Blocker{}
	for _, errBlocker := range scanErrors {
		observed[errBlocker.Key()] = errBlocker
	}
	type taskRow struct {
		changeID  string
		task      changequeue.Task
		readiness changequeue.Readiness
	}
	suppressedKeys := map[string]bool{}
	suppressedRows, err := tx.Query(ctx, `SELECT blocker_key FROM project_blockers WHERE project_id=$1 AND status='resolved' AND resolved_source_revision=$2`, projectID, revision)
	if err != nil {
		return summary, err
	}
	for suppressedRows.Next() {
		var key string
		if err := suppressedRows.Scan(&key); err != nil {
			suppressedRows.Close()
			return summary, err
		}
		suppressedKeys[key] = true
	}
	suppressedRows.Close()
	if err := suppressedRows.Err(); err != nil {
		return summary, err
	}
	allTasks := map[string]map[string]changequeue.Task{}
	for _, item := range parsedChanges {
		allTasks[item.change.ID] = map[string]changequeue.Task{}
		allChecked := len(item.change.Tasks) > 0
		for _, task := range item.change.Tasks {
			allTasks[item.change.ID][task.ID] = task
			if task.Checked {
				deliveredTasks[item.change.ID+":"+task.ID] = true
			} else {
				allChecked = false
			}
		}
		if allChecked || existingDelivered[item.change.ID] {
			deliveredChanges[item.change.ID] = true
		}
	}
	changesForGraph := make([]changequeue.Change, len(parsedChanges))
	for i := range parsedChanges {
		changesForGraph[i] = parsedChanges[i].change
	}
	knownChanges := map[string]bool{}
	for id := range deliveredChanges {
		knownChanges[id] = true
	}
	for _, blocker := range changequeue.ValidateDependencyGraph(changesForGraph, knownChanges) {
		for i := range parsedChanges {
			if parsedChanges[i].change.ID == blocker.ChangeID {
				parsedChanges[i].blockers = append(parsedChanges[i].blockers, blocker)
				break
			}
		}
		observed[blocker.Key()] = blocker
	}
	deliveredFor := func(changeID string, taskID string) bool {
		return deliveredChanges[changeID] || deliveredTasks[changeID+":"+taskID]
	}
	readinessByKey := map[string]changequeue.Readiness{}
	changeOrder := 0
	for _, item := range parsedChanges {
		changeOrder++
		change := item.change
		allChecked := len(change.Tasks) > 0
		for _, task := range change.Tasks {
			if !task.Checked {
				allChecked = false
			}
		}
		delivered := existingDelivered[change.ID] || allChecked
		artifactsJSON, _ := json.Marshal(change.Artifacts)
		depsJSON, _ := json.Marshal(change.Dependencies)
		conflictsJSON, _ := json.Marshal(change.ConflictKeys)
		planStatus := "unapproved"
		if change.PlanApproved {
			planStatus = "approved"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO project_changes(project_id,source_revision,change_id,change_prefix,title,plan_status,artifacts,dependencies,conflict_keys,delivered,stale,blocker_count) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,false,0)`, projectID, revision, change.ID, change.Prefix, change.Title, planStatus, artifactsJSON, depsJSON, conflictsJSON, delivered); err != nil {
			return summary, err
		}
		for _, blocker := range item.blockers {
			observed[blocker.Key()] = blocker
		}
		for _, task := range change.Tasks {
			taskDeps, _ := json.Marshal(task.Dependencies)
			taskConflicts, _ := json.Marshal(task.ConflictKeys)
			taskAcceptance, _ := json.Marshal(task.AcceptanceCriteria)
			taskSecrets, _ := json.Marshal(task.RequiredSecrets)
			if _, err := tx.Exec(ctx, `INSERT INTO project_tasks(project_id,source_revision,change_id,task_id,title,checked,ordering,dependencies,conflict_keys,acceptance_criteria,workload_kind,role_id,required_secrets,parse_error) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, projectID, revision, change.ID, task.ID, task.Title, task.Checked, task.Order, taskDeps, taskConflicts, taskAcceptance, task.WorkloadKind, task.RoleID, taskSecrets, task.ParseError); err != nil {
				return summary, err
			}
		}
		if allChecked || delivered {
			continue
		}
		changeBlockers := []changequeue.Blocker{}
		for _, blocker := range item.blockers {
			changeBlockers = append(changeBlockers, blocker)
		}
		for _, task := range change.Tasks {
			if task.Checked {
				continue
			}
			taskBlockers := []changequeue.Blocker{}
			for _, blocker := range changeBlockers {
				if blocker.TaskID == "" || blocker.TaskID == task.ID {
					taskBlockers = append(taskBlockers, blocker)
				}
			}
			undelivered := []string{}
			for _, dep := range append(append([]string{}, change.Dependencies...), task.Dependencies...) {
				if strings.Contains(dep, ":") {
					parts := strings.SplitN(dep, ":", 2)
					if !deliveredFor(parts[0], parts[1]) {
						undelivered = append(undelivered, dep)
					}
				} else if same, exists := allTasks[change.ID][dep]; exists {
					if !same.Checked {
						undelivered = append(undelivered, dep)
					}
				} else if !deliveredChanges[dep] {
					undelivered = append(undelivered, dep)
				}
			}
			if len(undelivered) > 0 {
				sort.Strings(undelivered)
				blocker := changequeue.Blocker{Kind: changequeue.BlockerDependencyNotDelivered, ChangeID: change.ID, TaskID: task.ID, Reason: "dependency not delivered: " + strings.Join(undelivered, ", ")}
				taskBlockers = append(taskBlockers, blocker)
				observed[blocker.Key()] = blocker
			}
			roleID := task.RoleID
			if roleID == "" {
				roleID = policyRoles[task.WorkloadKind]
			}
			if roleID == "" {
				if task.WorkloadKind == "planning" {
					roleID = "requirements-analyst"
				} else {
					roleID = "developer"
				}
			}
			role, roleAvailable := roleData[roleID]
			modelAvailable, missingCapabilities := false, []string{}
			err := tx.QueryRow(ctx, `SELECT c.id IS NOT NULL AND c.enabled FROM project_model_mappings m LEFT JOIN model_catalog c ON c.id=m.model_id WHERE m.project_id=$1 AND m.workload_kind=$2`, projectID, task.WorkloadKind).Scan(&modelAvailable)
			if errors.Is(err, pgx.ErrNoRows) {
				modelAvailable = false
			} else if err != nil {
				return summary, err
			}
			if modelAvailable {
				var modelID string
				if err := tx.QueryRow(ctx, `SELECT m.model_id FROM project_model_mappings m JOIN model_catalog c ON c.id=m.model_id WHERE m.project_id=$1 AND m.workload_kind=$2`, projectID, task.WorkloadKind).Scan(&modelID); err != nil {
					return summary, err
				}
				declared := map[string]bool{}
				capRows, err := tx.Query(ctx, `SELECT capability FROM model_capabilities WHERE model_id=$1`, modelID)
				if err != nil {
					return summary, err
				}
				for capRows.Next() {
					var capability string
					if err := capRows.Scan(&capability); err != nil {
						capRows.Close()
						return summary, err
					}
					declared[capability] = true
				}
				capRows.Close()
				if err := capRows.Err(); err != nil {
					return summary, err
				}
				if roleAvailable {
					for _, capability := range role.RequiredCapabilities {
						if !declared[capability] {
							missingCapabilities = append(missingCapabilities, capability)
						}
					}
				}
			}
			var capabilityBlocker *changequeue.Blocker
			if !roleAvailable {
				b := changequeue.Blocker{Kind: changequeue.BlockerCapabilityUnavailable, ChangeID: change.ID, TaskID: task.ID, Reason: "role unavailable: " + roleID}
				capabilityBlocker = &b
				taskBlockers = append(taskBlockers, b)
			} else if !modelAvailable {
				b := changequeue.Blocker{Kind: changequeue.BlockerCapabilityUnavailable, ChangeID: change.ID, TaskID: task.ID, Reason: "no enabled compatible model for workload " + task.WorkloadKind}
				capabilityBlocker = &b
				taskBlockers = append(taskBlockers, b)
			} else if len(missingCapabilities) > 0 {
				sortedCaps := append([]string(nil), missingCapabilities...)
				sort.Strings(sortedCaps)
				b := changequeue.Blocker{Kind: changequeue.BlockerCapabilityUnavailable, ChangeID: change.ID, TaskID: task.ID, Reason: "model lacks capabilities: " + strings.Join(sortedCaps, ", ")}
				capabilityBlocker = &b
				taskBlockers = append(taskBlockers, b)
			}
			if capabilityBlocker != nil {
				observed[capabilityBlocker.Key()] = *capabilityBlocker
			}
			secretNames := map[string]bool{}
			if roleAvailable {
				for _, name := range role.SecretRefs {
					secretNames[name] = true
				}
			}
			for _, name := range task.RequiredSecrets {
				secretNames[name] = true
			}
			missingSecrets := []string{}
			for name := range secretNames {
				var available bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM secrets s JOIN secret_versions v ON v.secret_id=s.id AND v.version=s.latest_version WHERE s.project_id=$1 AND s.environment='default' AND s.name=$2 AND s.state='active' AND v.revoked_at IS NULL)`, projectID, name).Scan(&available); err != nil {
					return summary, err
				}
				if !available {
					missingSecrets = append(missingSecrets, name)
				}
			}
			if len(missingSecrets) > 0 {
				sort.Strings(missingSecrets)
				b := changequeue.Blocker{Kind: changequeue.BlockerSecretUnavailable, ChangeID: change.ID, TaskID: task.ID, Reason: "secret unavailable: " + strings.Join(missingSecrets, ", ")}
				taskBlockers = append(taskBlockers, b)
				observed[b.Key()] = b
			}
			conflict := activeConflictFor(ctx, tx, projectID, change.ID, task.ID, task.ConflictKeys)
			if conflict != "" {
				b := changequeue.Blocker{Kind: changequeue.BlockerConflictKey, ChangeID: change.ID, TaskID: task.ID, Reason: conflict}
				taskBlockers = append(taskBlockers, b)
				observed[b.Key()] = b
			}
			effectiveBlockers := make([]changequeue.Blocker, 0, len(taskBlockers))
			for _, blocker := range taskBlockers {
				if suppressedKeys[blocker.Key()] {
					continue
				}
				effectiveBlockers = append(effectiveBlockers, blocker)
			}
			readiness := changequeue.Evaluate(changequeue.ReadinessInput{
				ChangeID: change.ID, TaskID: task.ID,
				PlanApproved: change.PlanApproved, ApprovalReason: change.ApprovalReason,
				MissingArtifacts: change.MissingArtifacts(), RemainingTasks: 1,
				UndeliveredDependencies: undelivered, Blockers: effectiveBlockers,
				ActiveConflict: conflict, RoleID: roleID, RoleAvailable: roleAvailable,
				ModelAvailable: modelAvailable, MissingCapabilities: missingCapabilities,
				MissingSecrets: missingSecrets,
			})
			if !readiness.Eligible && readiness.Kind == "" && readiness.Reason == "" {
				readiness = changequeue.Readiness{Reason: "not eligible"}
			}
			readinessByKey[change.ID+":"+task.ID] = readiness
		}
		_ = manifestDependencies
		_ = manifestConflicts
	}
	observedKeys := make([]string, 0, len(observed))
	seenObserved := map[string]bool{}
	for key := range observed {
		observedKeys = append(observedKeys, key)
		seenObserved[key] = true
	}
	sort.Strings(observedKeys)
	for _, key := range observedKeys {
		blocker := observed[key]
		id := blockerID(projectID, key)
		_, err := tx.Exec(ctx, `INSERT INTO project_blockers(id,project_id,blocker_key,source_revision,change_id,task_id,kind,reason,status,first_seen_at,last_seen_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'open',now(),now()) ON CONFLICT(project_id,blocker_key) DO UPDATE SET source_revision=EXCLUDED.source_revision,change_id=EXCLUDED.change_id,task_id=EXCLUDED.task_id,kind=EXCLUDED.kind,reason=EXCLUDED.reason,last_seen_at=now(),status=CASE WHEN project_blockers.status='open' THEN 'open' WHEN project_blockers.resolved_source_revision=EXCLUDED.source_revision THEN 'resolved' ELSE 'open' END,resolved_at=CASE WHEN project_blockers.status='resolved' AND project_blockers.resolved_source_revision IS DISTINCT FROM EXCLUDED.source_revision THEN NULL ELSE project_blockers.resolved_at END,resolved_by=CASE WHEN project_blockers.status='resolved' AND project_blockers.resolved_source_revision IS DISTINCT FROM EXCLUDED.source_revision THEN NULL ELSE project_blockers.resolved_by END,resolution=CASE WHEN project_blockers.status='resolved' AND project_blockers.resolved_source_revision IS DISTINCT FROM EXCLUDED.source_revision THEN NULL ELSE project_blockers.resolution END,resolved_source_revision=CASE WHEN project_blockers.status='resolved' AND project_blockers.resolved_source_revision IS DISTINCT FROM EXCLUDED.source_revision THEN NULL ELSE project_blockers.resolved_source_revision END`, id, projectID, key, revision, blocker.ChangeID, blocker.TaskID, blocker.Kind, blocker.Reason)
		if err != nil {
			return summary, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE project_blockers SET status='resolved',resolution=COALESCE(resolution,'resolved by rescan'),resolved_by=COALESCE(resolved_by,'system'),resolved_at=now(),resolved_source_revision=$2,last_seen_at=last_seen_at WHERE project_id=$1 AND status='open' AND NOT (blocker_key = ANY($3))`, projectID, revision, observedKeys); err != nil {
		return summary, err
	}
	priority := 0
	keptQueueKeys := []string{}
	for _, item := range parsedChanges {
		change := item.change
		priority++
		for _, task := range change.Tasks {
			if task.Checked {
				continue
			}
			readiness := readinessByKey[change.ID+":"+task.ID]
			state := "blocked"
			reason := readiness.Reason
			if readiness.Eligible {
				state = "waiting"
				reason = ""
			}
			if reason == "" && !readiness.Eligible {
				reason = "not eligible"
			}
			conflictsJSON, _ := json.Marshal(task.ConflictKeys)
			itemID := queueItemID(projectID, revision, change.ID, task.ID)
			itemPriority := priority*1000 + task.Order
			if _, err := tx.Exec(ctx, `INSERT INTO delivery_queue(id,project_id,source_revision,change_id,task_id,priority,state,reason,conflict_keys) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(project_id,source_revision,change_id,task_id) DO UPDATE SET priority=EXCLUDED.priority,conflict_keys=EXCLUDED.conflict_keys,state=CASE WHEN delivery_queue.job_id IS NOT NULL THEN delivery_queue.state ELSE EXCLUDED.state END,reason=CASE WHEN delivery_queue.job_id IS NOT NULL THEN delivery_queue.reason ELSE EXCLUDED.reason END,updated_at=now()`, itemID, projectID, revision, change.ID, task.ID, itemPriority, state, reason, conflictsJSON); err != nil {
				return summary, err
			}
			keptQueueKeys = append(keptQueueKeys, change.ID+":"+task.ID)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM delivery_queue WHERE project_id=$1 AND source_revision=$2 AND job_id IS NULL AND NOT ((change_id||':'||task_id) = ANY($3))`, projectID, revision, keptQueueKeys); err != nil {
		return summary, err
	}
	for _, item := range parsedChanges {
		if _, err := tx.Exec(ctx, `UPDATE project_changes c SET blocker_count=(SELECT count(*) FROM project_blockers b WHERE b.project_id=c.project_id AND b.change_id=c.change_id AND b.status='open') WHERE c.project_id=$1 AND c.source_revision=$2 AND c.change_id=$3`, projectID, revision, item.change.ID); err != nil {
			return summary, err
		}
	}
	var blockerCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM project_blockers WHERE project_id=$1 AND status='open'`, projectID).Scan(&blockerCount); err != nil {
		return summary, err
	}
	summary.Blockers = blockerCount
	if _, err := tx.Exec(ctx, `INSERT INTO project_scans(project_id,source_revision,status,error,max_parallel_agents,changes_count,tasks_count,blockers_count,scanned_at) VALUES($1,$2,'complete','',$3,$4,$5,$6,now()) ON CONFLICT(project_id,source_revision) DO UPDATE SET status='complete',error='',max_parallel_agents=EXCLUDED.max_parallel_agents,changes_count=EXCLUDED.changes_count,tasks_count=EXCLUDED.tasks_count,blockers_count=EXCLUDED.blockers_count,scanned_at=now()`, projectID, revision, manifest.MaxParallelAgents, summary.Changes, summary.Tasks, blockerCount); err != nil {
		return summary, err
	}
	if err := tx.Commit(ctx); err != nil {
		return summary, err
	}
	eachBlockers, queryErr := a.db.Query(ctx, `SELECT change_id,task_id,kind,reason FROM project_blockers WHERE project_id=$1 AND status='open' AND source_revision=$2 ORDER BY kind,change_id,task_id,reason`, projectID, revision)
	if queryErr == nil {
		type feedbackBlocker struct{ changeID, taskID, kind, reason string }
		items := []feedbackBlocker{}
		for eachBlockers.Next() {
			var item feedbackBlocker
			if eachBlockers.Scan(&item.changeID, &item.taskID, &item.kind, &item.reason) == nil {
				items = append(items, item)
			}
		}
		eachBlockers.Close()
		for _, item := range items {
			a.emitFeedback(ctx, "blocker.created", map[string]any{"projectId": projectID, "sourceRevision": revision, "changeId": item.changeID, "taskId": item.taskID, "kind": item.kind, "reason": item.reason})
		}
	}
	return summary, nil
}

func collectSpecFiles(ctx context.Context, src queueSource, repositoryURL, dirPath, relative string, revision string, files map[string]string, depth int) error {
	if depth > 8 {
		return errors.New("spec directory nesting too deep")
	}
	entries, found, err := src.ListDir(ctx, repositoryURL, dirPath, revision)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	for _, entry := range entries {
		childRelative := entry.Name
		if relative != "" {
			childRelative = relative + "/" + entry.Name
		}
		childPath := dirPath + "/" + entry.Name
		if entry.IsDir {
			if err := collectSpecFiles(ctx, src, repositoryURL, childPath, childRelative, revision, files, depth+1); err != nil {
				return err
			}
			continue
		}
		if strings.HasSuffix(entry.Name, ".md") {
			content, ok, err := src.ReadFile(ctx, repositoryURL, childPath, revision)
			if err != nil {
				return err
			}
			if ok {
				files[childRelative] = content
			}
		}
	}
	return nil
}

func (a *api) recordScanFailure(ctx context.Context, projectID, revision string, maxParallel int, blockers []changequeue.Blocker) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, blocker := range blockers {
		key := blocker.Key()
		if _, err := tx.Exec(ctx, `INSERT INTO project_blockers(id,project_id,blocker_key,source_revision,change_id,task_id,kind,reason,status,first_seen_at,last_seen_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'open',now(),now()) ON CONFLICT(project_id,blocker_key) DO UPDATE SET source_revision=EXCLUDED.source_revision,last_seen_at=now()`, blockerID(projectID, key), projectID, key, revision, blocker.ChangeID, blocker.TaskID, blocker.Kind, blocker.Reason); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO project_scans(project_id,source_revision,status,error,max_parallel_agents,changes_count,tasks_count,blockers_count,scanned_at) VALUES($1,$2,'failed',$3,$4,0,0,$5,now()) ON CONFLICT(project_id,source_revision) DO UPDATE SET status='failed',error=EXCLUDED.error,max_parallel_agents=EXCLUDED.max_parallel_agents,blockers_count=EXCLUDED.blockers_count,scanned_at=now()`, projectID, revision, blockers[0].Reason, maxParallel, len(blockers)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type roleQueueData struct {
	SecretRefs           []string
	RequiredCapabilities []string
}

func loadProjectQueuePolicy(ctx context.Context, tx pgx.Tx, projectID string) ([]string, []string, map[string]string, map[string]roleQueueData, error) {
	policyRoles := map[string]string{}
	roleData := map[string]roleQueueData{}
	var workloadRaw []byte
	err := tx.QueryRow(ctx, `SELECT workload_roles FROM project_agent_policies WHERE project_id=$1`, projectID).Scan(&workloadRaw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil, nil, err
	}
	if err == nil {
		if err := json.Unmarshal(workloadRaw, &policyRoles); err != nil {
			return nil, nil, nil, nil, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT role_id,required_capabilities,secret_refs FROM project_roles WHERE project_id=$1`, projectID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for rows.Next() {
		var roleID string
		var capsRaw, secretsRaw []byte
		if err := rows.Scan(&roleID, &capsRaw, &secretsRaw); err != nil {
			rows.Close()
			return nil, nil, nil, nil, err
		}
		var caps, secrets []string
		if json.Unmarshal(capsRaw, &caps) != nil || json.Unmarshal(secretsRaw, &secrets) != nil {
			rows.Close()
			return nil, nil, nil, nil, errors.New("invalid project role projection")
		}
		roleData[roleID] = roleQueueData{SecretRefs: secrets, RequiredCapabilities: caps}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, nil, nil, err
	}
	return nil, nil, policyRoles, roleData, nil
}

func activeConflictFor(ctx context.Context, tx pgx.Tx, projectID, changeID, taskID string, conflictKeys []string) string {
	if len(conflictKeys) == 0 {
		return ""
	}
	rows, err := tx.Query(ctx, `SELECT change_id,task_id,conflict_keys FROM delivery_queue WHERE project_id=$1 AND state IN ('queued','running','awaiting_review','awaiting_approval','approved') AND NOT (change_id=$2 AND task_id=$3) ORDER BY priority`, projectID, changeID, taskID)
	if err != nil {
		return ""
	}
	defer rows.Close()
	for rows.Next() {
		var otherChange, otherTask string
		var raw []byte
		if rows.Scan(&otherChange, &otherTask, &raw) != nil {
			return ""
		}
		var existing []string
		if json.Unmarshal(raw, &existing) != nil {
			continue
		}
		for _, key := range conflictKeys {
			for _, active := range existing {
				if key != "" && key == active {
					return fmt.Sprintf("%s (held by %s:%s)", key, otherChange, otherTask)
				}
			}
		}
	}
	return ""
}

type queueBoardChange struct {
	ChangeID     string           `json:"changeId"`
	ChangePrefix string           `json:"changePrefix"`
	Title        string           `json:"title"`
	PlanStatus   string           `json:"planStatus"`
	Delivered    bool             `json:"delivered"`
	Stale        bool             `json:"stale"`
	BlockerCount int              `json:"blockerCount"`
	Artifacts    json.RawMessage  `json:"artifacts"`
	Dependencies json.RawMessage  `json:"dependencies"`
	ConflictKeys json.RawMessage  `json:"conflictKeys"`
	Tasks        []map[string]any `json:"tasks"`
	Blockers     []map[string]any `json:"blockers"`
	Readiness    map[string]any   `json:"readiness"`
	QueueItems   []map[string]any `json:"queueItems"`
}

func (a *api) buildQueueBoard(ctx context.Context, projectID string) (map[string]any, error) {
	var revision, scanStatus, scanError string
	var scannedAt time.Time
	var maxParallel int
	err := a.db.QueryRow(ctx, `SELECT source_revision,status,error,max_parallel_agents,scanned_at FROM project_scans WHERE project_id=$1 ORDER BY scanned_at DESC,source_revision DESC LIMIT 1`, projectID).Scan(&revision, &scanStatus, &scanError, &maxParallel, &scannedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		board := map[string]any{"projectId": projectID, "scanned": false, "sourceRevision": "", "changes": []any{}, "blockers": []any{}, "activeJobs": []any{}, "nextEligibleChange": nil, "nextEligibleTask": nil, "reason": "not_scanned"}
		return board, nil
	}
	if err != nil {
		return nil, err
	}
	blockers := []map[string]any{}
	blockerRows, err := a.db.Query(ctx, `SELECT id,blocker_key,source_revision,change_id,task_id,kind,reason,status,first_seen_at,last_seen_at,resolved_at,resolved_by,resolution FROM project_blockers WHERE project_id=$1 AND status='open' ORDER BY kind,change_id,task_id,reason`, projectID)
	if err != nil {
		return nil, err
	}
	blockersByChange := map[string][]map[string]any{}
	blockersByTask := map[string][]map[string]any{}
	for blockerRows.Next() {
		var id, key, sourceRevision, changeID, taskID, kind, reason, status string
		var firstSeen, lastSeen time.Time
		var resolvedAt *time.Time
		var resolvedBy, resolution *string
		if err := blockerRows.Scan(&id, &key, &sourceRevision, &changeID, &taskID, &kind, &reason, &status, &firstSeen, &lastSeen, &resolvedAt, &resolvedBy, &resolution); err != nil {
			blockerRows.Close()
			return nil, err
		}
		item := map[string]any{"id": id, "blockerKey": key, "sourceRevision": sourceRevision, "changeId": changeID, "taskId": taskID, "kind": kind, "reason": reason, "status": status, "firstSeenAt": firstSeen, "lastSeenAt": lastSeen, "resolvedAt": resolvedAt, "resolvedBy": resolvedBy, "resolution": resolution}
		blockers = append(blockers, item)
		blockersByChange[changeID] = append(blockersByChange[changeID], item)
		if taskID != "" {
			blockersByTask[changeID+":"+taskID] = append(blockersByTask[changeID+":"+taskID], item)
		}
	}
	blockerRows.Close()
	if err := blockerRows.Err(); err != nil {
		return nil, err
	}
	queueRows, err := a.db.Query(ctx, `SELECT id,change_id,task_id,priority,state,reason,job_id,pull_request_number,conflict_keys,delivered_at FROM delivery_queue WHERE project_id=$1 AND source_revision=$2 ORDER BY priority,change_id,task_id`, projectID, revision)
	if err != nil {
		return nil, err
	}
	type queueRow struct {
		id, changeID, taskID, state, reason string
		priority                            int
		jobID                               *string
		pr                                  *int64
		conflicts                           []byte
		deliveredAt                         *time.Time
	}
	queueByChange := map[string][]map[string]any{}
	queueByTask := map[string]map[string]any{}
	nextTaskID := ""
	nextChangeID := ""
	blockedReason := ""
	for queueRows.Next() {
		var row queueRow
		if err := queueRows.Scan(&row.id, &row.changeID, &row.taskID, &row.priority, &row.state, &row.reason, &row.jobID, &row.pr, &row.conflicts, &row.deliveredAt); err != nil {
			queueRows.Close()
			return nil, err
		}
		item := map[string]any{"id": row.id, "changeId": row.changeID, "taskId": row.taskID, "priority": row.priority, "state": row.state, "reason": row.reason, "jobId": row.jobID, "pullRequestNumber": row.pr, "conflictKeys": json.RawMessage(row.conflicts), "deliveredAt": row.deliveredAt}
		if row.jobID != nil {
			var execState, integration string
			var latestAttemptID *string
			_ = a.db.QueryRow(ctx, `SELECT execution_state,integration_state,(SELECT id FROM attempts WHERE job_id=$1 ORDER BY started_at DESC LIMIT 1) FROM jobs WHERE id=$1`, *row.jobID).Scan(&execState, &integration, &latestAttemptID)
			if execState != "" {
				item["executionState"] = execState
				item["integrationState"] = integration
			}
			if latestAttemptID != nil {
				item["attemptId"] = *latestAttemptID
			}
		}
		queueByChange[row.changeID] = append(queueByChange[row.changeID], item)
		queueByTask[row.changeID+":"+row.taskID] = item
		if row.state == "waiting" && row.jobID == nil && nextTaskID == "" {
			nextTaskID, nextChangeID = row.taskID, row.changeID
		}
		if blockedReason == "" && row.reason != "" && row.state != "delivered" {
			blockedReason = row.reason
		}
	}
	queueRows.Close()
	if err := queueRows.Err(); err != nil {
		return nil, err
	}
	activeRows, err := a.db.Query(ctx, `SELECT q.change_id,q.task_id,q.state,q.reason,q.job_id,j.execution_state,j.integration_state,q.source_revision FROM delivery_queue q JOIN jobs j ON j.id=q.job_id WHERE q.project_id=$1 AND q.state IN ('queued','running','awaiting_review','awaiting_approval','approved') ORDER BY q.priority,q.updated_at`, projectID)
	if err != nil {
		return nil, err
	}
	activeJobs := []map[string]any{}
	for activeRows.Next() {
		var changeID, taskID, state, reason, jobID, execState, integration, sourceRevision string
		if err := activeRows.Scan(&changeID, &taskID, &state, &reason, &jobID, &execState, &integration, &sourceRevision); err != nil {
			activeRows.Close()
			return nil, err
		}
		activeJobs = append(activeJobs, map[string]any{"changeId": changeID, "taskId": taskID, "state": state, "reason": reason, "jobId": jobID, "executionState": execState, "integrationState": integration, "sourceRevision": sourceRevision})
	}
	activeRows.Close()
	if err := activeRows.Err(); err != nil {
		return nil, err
	}
	changeRows, err := a.db.Query(ctx, `SELECT change_id,change_prefix,title,plan_status,delivered,stale,blocker_count,artifacts,dependencies,conflict_keys FROM project_changes WHERE project_id=$1 AND source_revision=$2 ORDER BY change_prefix,change_id`, projectID, revision)
	if err != nil {
		return nil, err
	}
	changes := []queueBoardChange{}
	for changeRows.Next() {
		var change queueBoardChange
		var artifacts, deps, conflicts []byte
		if err := changeRows.Scan(&change.ChangeID, &change.ChangePrefix, &change.Title, &change.PlanStatus, &change.Delivered, &change.Stale, &change.BlockerCount, &artifacts, &deps, &conflicts); err != nil {
			changeRows.Close()
			return nil, err
		}
		change.Artifacts = json.RawMessage(artifacts)
		change.Dependencies = json.RawMessage(deps)
		change.ConflictKeys = json.RawMessage(conflicts)
		change.Tasks = []map[string]any{}
		change.Blockers = blockersByChange[change.ChangeID]
		if change.Blockers == nil {
			change.Blockers = []map[string]any{}
		}
		change.QueueItems = queueByChange[change.ChangeID]
		if change.QueueItems == nil {
			change.QueueItems = []map[string]any{}
		}
		changes = append(changes, change)
	}
	changeRows.Close()
	if err := changeRows.Err(); err != nil {
		return nil, err
	}
	taskRows, err := a.db.Query(ctx, `SELECT change_id,task_id,title,checked,ordering,dependencies,conflict_keys,acceptance_criteria,workload_kind,role_id,required_secrets,parse_error FROM project_tasks WHERE project_id=$1 AND source_revision=$2 ORDER BY change_id,ordering`, projectID, revision)
	if err != nil {
		return nil, err
	}
	changeIndex := map[string]int{}
	for i := range changes {
		changeIndex[changes[i].ChangeID] = i
	}
	for taskRows.Next() {
		var changeID, taskID, title, workloadKind, roleID, parseError string
		var checked bool
		var ordering int
		var deps, conflicts, acceptance, secrets []byte
		if err := taskRows.Scan(&changeID, &taskID, &title, &checked, &ordering, &deps, &conflicts, &acceptance, &workloadKind, &roleID, &secrets, &parseError); err != nil {
			taskRows.Close()
			return nil, err
		}
		task := map[string]any{"taskId": taskID, "title": title, "checked": checked, "order": ordering, "dependencies": json.RawMessage(deps), "conflictKeys": json.RawMessage(conflicts), "acceptanceCriteria": json.RawMessage(acceptance), "workloadKind": workloadKind, "roleId": roleID, "requiredSecrets": json.RawMessage(secrets), "parseError": parseError, "blockers": blockersByTask[changeID+":"+taskID]}
		if item, ok := queueByTask[changeID+":"+taskID]; ok {
			task["queueState"] = item["state"]
			task["reason"] = item["reason"]
			task["jobId"] = item["jobId"]
		}
		if index, ok := changeIndex[changeID]; ok {
			changes[index].Tasks = append(changes[index].Tasks, task)
		}
	}
	taskRows.Close()
	if err := taskRows.Err(); err != nil {
		return nil, err
	}
	for i := range changes {
		change := &changes[i]
		readiness := map[string]any{"eligible": false, "reason": ""}
		if change.Delivered {
			readiness["reason"] = "delivered"
		} else if len(change.QueueItems) == 0 {
			readiness["reason"] = "no remaining tasks"
		} else {
			firstItem := change.QueueItems[0]
			state, _ := firstItem["state"].(string)
			reason, _ := firstItem["reason"].(string)
			readiness["reason"] = reason
			readiness["eligible"] = state == "waiting" || state == "queued" || state == "running" || state == "awaiting_review" || state == "awaiting_approval" || state == "approved"
			readiness["state"] = state
			if state == "blocked" && len(change.Blockers) > 0 {
				readiness["blockerKind"] = change.Blockers[0]["kind"]
			}
		}
		change.Readiness = readiness
	}
	reason := ""
	if len(activeJobs) > 0 {
		reason = "active work in progress"
	} else if nextChangeID != "" {
		reason = "eligible work available"
	} else if blockedReason != "" {
		reason = blockedReason
	} else if len(changes) == 0 {
		reason = "no active changes"
	} else {
		allDelivered := true
		for _, change := range changes {
			if !change.Delivered {
				allDelivered = false
			}
		}
		if allDelivered {
			reason = "all changes delivered"
		} else {
			reason = "no eligible task"
		}
	}
	if len(activeJobs) >= maxParallel {
		reason = fmt.Sprintf("project concurrency limit %d reached", maxParallel)
	}
	var nextChange any
	var nextTask any
	if nextChangeID != "" {
		nextChange = nextChangeID
		nextTask = nextTaskID
	}
	return map[string]any{
		"projectId": projectID, "scanned": true, "sourceRevision": revision, "scanStatus": scanStatus, "scanError": scanError,
		"scannedAt": scannedAt, "maxParallelAgents": maxParallel, "changes": changes, "blockers": blockers,
		"activeJobs": activeJobs, "nextEligibleChange": nextChange, "nextEligibleTask": nextTask, "reason": reason,
	}, nil
}

func (a *api) getQueue(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	var exists bool
	if err := a.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)`, projectID).Scan(&exists); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !exists {
		writeError(w, 404, "project_not_found")
		return
	}
	board, err := a.buildQueueBoard(r.Context(), projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, board)
}

func (a *api) listBlockers(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "open"
	}
	if status != "open" && status != "resolved" && status != "all" {
		writeError(w, 400, "invalid_status")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id,blocker_key,source_revision,change_id,task_id,kind,reason,status,first_seen_at,last_seen_at,resolved_at,resolved_by,resolution FROM project_blockers WHERE project_id=$1 AND ($2='all' OR status=$2) ORDER BY status,kind,change_id,task_id,reason`, projectID, status)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, key, sourceRevision, changeID, taskID, kind, reason, blockerStatus string
		var firstSeen, lastSeen time.Time
		var resolvedAt *time.Time
		var resolvedBy, resolution *string
		if err := rows.Scan(&id, &key, &sourceRevision, &changeID, &taskID, &kind, &reason, &blockerStatus, &firstSeen, &lastSeen, &resolvedAt, &resolvedBy, &resolution); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"id": id, "blockerKey": key, "sourceRevision": sourceRevision, "changeId": changeID, "taskId": taskID, "kind": kind, "reason": reason, "status": blockerStatus, "firstSeenAt": firstSeen, "lastSeenAt": lastSeen, "resolvedAt": resolvedAt, "resolvedBy": resolvedBy, "resolution": resolution})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

func (a *api) resolveBlocker(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	blockerIDValue := r.PathValue("blockerId")
	var in struct {
		Resolution string `json:"resolution"`
	}
	if readJSON(w, r, &in) != nil || strings.TrimSpace(in.Resolution) == "" || len(in.Resolution) > 2000 {
		writeError(w, 400, "invalid_resolution")
		return
	}
	resolver := adminFromContext(r).Username
	if resolver == "" {
		resolver = "legacy-admin"
	}
	var sourceRevision string
	err := a.db.QueryRow(r.Context(), `SELECT source_revision FROM project_blockers WHERE id=$1 AND project_id=$2`, blockerIDValue, projectID).Scan(&sourceRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "blocker_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	command, err := a.db.Exec(r.Context(), `UPDATE project_blockers SET status='resolved',resolved_by=$3,resolved_at=now(),resolution=$4,resolved_source_revision=$5 WHERE id=$1 AND project_id=$2`, blockerIDValue, projectID, resolver, strings.TrimSpace(in.Resolution), sourceRevision)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if command.RowsAffected() != 1 {
		writeError(w, 409, "blocker_not_open")
		return
	}
	a.auditRequest(r, "blocker.resolve", blockerIDValue)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": blockerIDValue, "projectId": projectID, "status": "resolved", "resolvedBy": resolver, "resolution": strings.TrimSpace(in.Resolution)})
}

type dispatchCreated struct {
	ChangeID       string `json:"changeId"`
	TaskID         string `json:"taskId"`
	JobID          string `json:"jobId"`
	TaskDefinition string `json:"taskDefinitionId"`
	Revision       int64  `json:"taskRevision"`
}

type dispatchResult struct {
	ProjectID      string            `json:"projectId"`
	SourceRevision string            `json:"sourceRevision"`
	Created        []dispatchCreated `json:"created"`
	Stopped        bool              `json:"stopped"`
	Reason         string            `json:"reason,omitempty"`
}

func (a *api) dispatchQueue(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	var exists bool
	if err := a.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)`, projectID).Scan(&exists); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !exists {
		writeError(w, 404, "project_not_found")
		return
	}
	result, err := a.dispatchProject(r.Context(), projectID)
	if errors.Is(err, errNoScan) {
		writeError(w, 409, "scan_required")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditRequest(r, "queue.dispatch", projectID)
	board, err := a.buildQueueBoard(r.Context(), projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"dispatch": result, "queue": board})
}

var errNoScan = errors.New("no scan")

func (a *api) dispatchProject(ctx context.Context, projectID string) (dispatchResult, error) {
	result := dispatchResult{ProjectID: projectID, Created: []dispatchCreated{}}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, projectID); err != nil {
		return result, err
	}
	var revision, scanStatus string
	var maxParallel int
	err = tx.QueryRow(ctx, `SELECT source_revision,status,max_parallel_agents FROM project_scans WHERE project_id=$1 ORDER BY scanned_at DESC,source_revision DESC LIMIT 1`, projectID).Scan(&revision, &scanStatus, &maxParallel)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, errNoScan
	}
	if err != nil {
		return result, err
	}
	result.SourceRevision = revision
	if scanStatus != "complete" {
		result.Stopped = true
		result.Reason = "latest scan failed"
		return result, nil
	}
	quotaRemaining, quotaLimitReason, quotaErr := a.quotaCapacity(ctx, tx, projectID)
	if quotaErr != nil {
		return result, quotaErr
	}
	if quotaRemaining <= 0 {
		result.Stopped = true
		result.Reason = "quota exhausted: " + quotaLimitReason
		return result, nil
	}
	var hardStop string
	err = tx.QueryRow(ctx, `SELECT state||': '||CASE WHEN reason<>'' THEN reason ELSE state END FROM delivery_queue WHERE project_id=$1 AND source_revision=$2 AND state IN ('stopped','failed','awaiting_review','awaiting_approval','approved') ORDER BY priority LIMIT 1`, projectID, revision).Scan(&hardStop)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	if hardStop != "" {
		result.Stopped = true
		result.Reason = hardStop
		return result, nil
	}
	type activeItem struct {
		changeID, taskID string
		conflictKeys     []string
	}
	activeByChange := map[string]bool{}
	activeConflicts := []activeItem{}
	activeRows, err := tx.Query(ctx, `SELECT change_id,task_id,conflict_keys FROM delivery_queue WHERE project_id=$1 AND state IN ('queued','running','awaiting_review','awaiting_approval','approved') AND source_revision<>$2`, projectID, revision)
	if err != nil {
		return result, err
	}
	for activeRows.Next() {
		var item activeItem
		var raw []byte
		if err := activeRows.Scan(&item.changeID, &item.taskID, &raw); err != nil {
			activeRows.Close()
			return result, err
		}
		_ = json.Unmarshal(raw, &item.conflictKeys)
		activeConflicts = append(activeConflicts, item)
	}
	activeRows.Close()
	if err := activeRows.Err(); err != nil {
		return result, err
	}
	currentActiveRows, err := tx.Query(ctx, `SELECT change_id,task_id,conflict_keys FROM delivery_queue WHERE project_id=$1 AND source_revision=$2 AND state IN ('queued','running','awaiting_review','awaiting_approval','approved')`, projectID, revision)
	if err != nil {
		return result, err
	}
	activeCount := 0
	for currentActiveRows.Next() {
		var item activeItem
		var raw []byte
		if err := currentActiveRows.Scan(&item.changeID, &item.taskID, &raw); err != nil {
			currentActiveRows.Close()
			return result, err
		}
		_ = json.Unmarshal(raw, &item.conflictKeys)
		activeByChange[item.changeID] = true
		activeConflicts = append(activeConflicts, item)
		activeCount++
	}
	currentActiveRows.Close()
	if err := currentActiveRows.Err(); err != nil {
		return result, err
	}
	if activeCount >= maxParallel {
		result.Stopped = true
		result.Reason = fmt.Sprintf("project concurrency limit %d reached", maxParallel)
		return result, nil
	}
	type pendingItem struct {
		id, changeID, taskID, state, reason string
		priority                            int
		conflictKeys                        []string
	}
	pendingRows, err := tx.Query(ctx, `SELECT id,change_id,task_id,priority,state,reason,conflict_keys FROM delivery_queue WHERE project_id=$1 AND source_revision=$2 AND job_id IS NULL AND state IN ('waiting','blocked') ORDER BY priority,change_id,task_id`, projectID, revision)
	if err != nil {
		return result, err
	}
	pending := []pendingItem{}
	for pendingRows.Next() {
		var item pendingItem
		var raw []byte
		if err := pendingRows.Scan(&item.id, &item.changeID, &item.taskID, &item.priority, &item.state, &item.reason, &raw); err != nil {
			pendingRows.Close()
			return result, err
		}
		_ = json.Unmarshal(raw, &item.conflictKeys)
		pending = append(pending, item)
	}
	pendingRows.Close()
	if err := pendingRows.Err(); err != nil {
		return result, err
	}
	firstReason := ""
	createLimit := maxParallel - activeCount
	quotaBound := false
	if quotaRemaining < createLimit {
		createLimit = quotaRemaining
		quotaBound = true
	}
	stoppedByQuota := false
	for _, item := range pending {
		if len(result.Created) >= createLimit {
			if quotaBound {
				stoppedByQuota = true
			}
			break
		}
		if item.state != "waiting" {
			if firstReason == "" && item.reason != "" {
				firstReason = item.reason
			}
			continue
		}
		if activeByChange[item.changeID] {
			if firstReason == "" {
				firstReason = "change already has an active task"
			}
			continue
		}
		conflict := ""
		for _, active := range activeConflicts {
			for _, key := range item.conflictKeys {
				for _, activeKey := range active.conflictKeys {
					if key != "" && key == activeKey {
						conflict = fmt.Sprintf("%s (held by %s:%s)", key, active.changeID, active.taskID)
						break
					}
				}
				if conflict != "" {
					break
				}
			}
			if conflict != "" {
				break
			}
		}
		if conflict != "" {
			if _, err := tx.Exec(ctx, `UPDATE delivery_queue SET state='blocked',reason=$2,updated_at=now() WHERE id=$1`, item.id, "conflict key active: "+conflict); err != nil {
				return result, err
			}
			blocker := changequeue.Blocker{Kind: changequeue.BlockerConflictKey, ChangeID: item.changeID, TaskID: item.taskID, Reason: "conflict key active: " + conflict}
			key := blocker.Key()
			if _, err := tx.Exec(ctx, `INSERT INTO project_blockers(id,project_id,blocker_key,source_revision,change_id,task_id,kind,reason,status,first_seen_at,last_seen_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'open',now(),now()) ON CONFLICT(project_id,blocker_key) DO UPDATE SET last_seen_at=now(),source_revision=EXCLUDED.source_revision`, blockerID(projectID, key), projectID, key, revision, item.changeID, item.taskID, blocker.Kind, blocker.Reason); err != nil {
				return result, err
			}
			continue
		}
		var title, workloadKind, roleID string
		var acceptanceRaw, depsRaw []byte
		err := tx.QueryRow(ctx, `SELECT title,workload_kind,role_id,acceptance_criteria,dependencies FROM project_tasks WHERE project_id=$1 AND source_revision=$2 AND change_id=$3 AND task_id=$4`, projectID, revision, item.changeID, item.taskID).Scan(&title, &workloadKind, &roleID, &acceptanceRaw, &depsRaw)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return result, err
		}
		var acceptance, deps []string
		_ = json.Unmarshal(acceptanceRaw, &acceptance)
		_ = json.Unmarshal(depsRaw, &deps)
		taskDefID := queueTaskDefinitionID(projectID, item.changeID, item.taskID)
		var taskRevision int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(revision),0)+1 FROM task_definitions WHERE id=$1`, taskDefID).Scan(&taskRevision); err != nil {
			return result, err
		}
		definition := map[string]any{
			"id": taskDefID, "revision": taskRevision, "projectId": projectID,
			"scope": title, "workloadKind": workloadKind, "changeId": item.changeID,
			"queueTaskId": item.taskID, "queueSourceRevision": revision,
			"acceptanceCriteria": acceptance, "dependencies": deps,
		}
		if roleID != "" {
			definition["role"] = roleID
		}
		definitionJSON, err := json.Marshal(definition)
		if err != nil {
			return result, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO task_definitions(id,revision,project_id,source_commit,definition,approved_at) VALUES($1,$2,$3,$4,$5,now())`, taskDefID, taskRevision, projectID, revision, definitionJSON); err != nil {
			return result, err
		}
		jobID, err := randomID()
		if err != nil {
			return result, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO jobs(id,task_id,task_revision,execution_state,integration_state) VALUES($1,$2,$3,'ready','blocked')`, jobID, taskDefID, taskRevision); err != nil {
			return result, err
		}
		if _, err := tx.Exec(ctx, `UPDATE delivery_queue SET state='queued',reason='',job_id=$2,updated_at=now() WHERE id=$1`, item.id, jobID); err != nil {
			return result, err
		}
		result.Created = append(result.Created, dispatchCreated{ChangeID: item.changeID, TaskID: item.taskID, JobID: jobID, TaskDefinition: taskDefID, Revision: taskRevision})
		activeByChange[item.changeID] = true
		activeConflicts = append(activeConflicts, activeItem{changeID: item.changeID, taskID: item.taskID, conflictKeys: item.conflictKeys})
	}
	if stoppedByQuota {
		result.Stopped = true
		result.Reason = "quota limit reached: " + quotaLimitReason
	}
	if len(result.Created) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO project_dispatch_state(project_id,last_dispatched_at) VALUES($1,now()) ON CONFLICT(project_id) DO UPDATE SET last_dispatched_at=now()`, projectID); err != nil {
			return result, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return result, err
	}
	for _, created := range result.Created {
		a.emitFeedback(ctx, "task.dispatched", map[string]any{"projectId": projectID, "sourceRevision": result.SourceRevision, "changeId": created.ChangeID, "taskId": created.TaskID, "jobId": created.JobID})
	}
	if len(result.Created) == 0 && !result.Stopped {
		result.Reason = firstReason
		if result.Reason == "" {
			result.Reason = "no eligible task"
		}
	}
	return result, nil
}

func blockerFromDBError(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg)
}
