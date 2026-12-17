package changequeue

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	PlanApprovalAPIVersion = "platform/v1alpha1"
	PlanApprovalKind       = "PlanApproval"
	DefaultChangesPath     = "openspec/changes"
)

var (
	ChangeDirPattern = regexp.MustCompile(`^(\d{2}[a-z]?)-[a-z0-9]+(?:-[a-z0-9]+)*$`)
	ParsePattern     = regexp.MustCompile(`^(\d{2})([a-z]?)$`)
	checkboxLine     = regexp.MustCompile(`^(\s*)[-*]\s+\[([^\]]*)\](.*)$`)
	taskMetadataLine = regexp.MustCompile(`<!--\s*agent-platform-task:(.*?)-->`)
	chgMetadataLine  = regexp.MustCompile(`<!--\s*agent-platform-change:(.*?)-->`)
	taskNumber       = regexp.MustCompile(`^(\d+(?:\.\d+)*)(?:\s|$)`)
	acceptanceLine   = regexp.MustCompile(`(?i)^\s+[-*]\s+(?:acceptance(?:\s+criteria)?|ac):\s*(.+)$`)
	questionLine     = regexp.MustCompile(`(?i)^\s*(?:[-*]\s*)?(?:open\s+question|unresolved\s+question):\s*(.+)$`)
	rolePattern      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	secretPattern    = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
)

type Task struct {
	ID                 string   `json:"id"`
	Title              string   `json:"title"`
	Checked            bool     `json:"checked"`
	Order              int      `json:"order"`
	Dependencies       []string `json:"dependencies"`
	ConflictKeys       []string `json:"conflictKeys"`
	AcceptanceCriteria []string `json:"acceptanceCriteria"`
	WorkloadKind       string   `json:"workloadKind"`
	RoleID             string   `json:"roleId"`
	RequiredSecrets    []string `json:"requiredSecrets"`
	ProtectedPaths     []string `json:"protectedPaths"`
	ParseError         string   `json:"parseError"`
}

type Question struct {
	Source string `json:"source"`
	Text   string `json:"text"`
}

type ParseError struct {
	Source string `json:"source"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type Change struct {
	ID             string          `json:"changeId"`
	Prefix         string          `json:"changePrefix"`
	Title          string          `json:"title"`
	PlanApproved   bool            `json:"planApproved"`
	ApprovalReason string          `json:"approvalReason,omitempty"`
	Artifacts      map[string]bool `json:"artifacts"`
	SpecPaths      []string        `json:"specPaths"`
	Tasks          []Task          `json:"tasks"`
	Questions      []Question      `json:"questions"`
	Errors         []ParseError    `json:"errors"`
	Dependencies   []string        `json:"dependencies"`
	ConflictKeys   []string        `json:"conflictKeys"`
}

func (c Change) MissingArtifacts() []string {
	missing := []string{}
	for _, name := range []string{"proposal", "specs", "design", "tasks"} {
		if !c.Artifacts[name] {
			missing = append(missing, name)
		}
	}
	return missing
}

type Manifest struct {
	ChangesPath       string
	MaxParallelAgents int
}

type rawManifest struct {
	Knowledge struct {
		Changes string `yaml:"changes"`
	} `yaml:"knowledge"`
	Execution struct {
		MaxParallelAgents int `yaml:"maxParallelAgents"`
	} `yaml:"execution"`
}

func ParseProjectManifest(raw string) (Manifest, error) {
	var doc rawManifest
	if strings.TrimSpace(raw) == "" {
		return Manifest{}, errors.New("empty project manifest")
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return Manifest{}, fmt.Errorf("invalid project manifest: %w", err)
	}
	changes := strings.Trim(strings.TrimSpace(doc.Knowledge.Changes), "/")
	if changes == "" {
		changes = DefaultChangesPath
	}
	if strings.HasPrefix(changes, "/") || strings.Contains(changes, "..") || strings.Contains(changes, "\\") {
		return Manifest{}, errors.New("invalid knowledge.changes path")
	}
	maxParallel := doc.Execution.MaxParallelAgents
	if maxParallel == 0 {
		maxParallel = 1
	}
	if maxParallel < 1 || maxParallel > 32 {
		return Manifest{}, errors.New("invalid execution.maxParallelAgents")
	}
	return Manifest{ChangesPath: changes, MaxParallelAgents: maxParallel}, nil
}

type approvalDocument struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Change     string `yaml:"change"`
	ApprovedBy string `yaml:"approvedBy"`
	ApprovedAt string `yaml:"approvedAt"`
}

// ParseChange parses one numbered active change directory. The map keys are
// repository-relative paths inside the change directory, such as proposal.md,
// tasks.md or specs/capability/spec.md.
func ParseChange(changeID string, files map[string]string) Change {
	change := Change{
		ID: changeID, Prefix: changeID, Artifacts: map[string]bool{},
		Tasks: []Task{}, Questions: []Question{}, Errors: []ParseError{},
		Dependencies: []string{}, ConflictKeys: []string{}, SpecPaths: []string{},
	}
	if match := ParsePattern.FindStringSubmatch(prefixOf(changeID)); match != nil {
		change.Prefix = match[1] + match[2]
	}
	for key := range files {
		if strings.HasPrefix(key, "specs/") && strings.HasSuffix(key, "/spec.md") {
			change.SpecPaths = append(change.SpecPaths, key)
		}
	}
	sort.Strings(change.SpecPaths)
	proposal, hasProposal := nonEmpty(files["proposal.md"])
	_, hasDesign := nonEmpty(files["design.md"])
	tasksText, hasTasks := nonEmpty(files["tasks.md"])
	hasSpec := false
	specTexts := map[string]string{}
	for _, path := range change.SpecPaths {
		if text, ok := nonEmpty(files[path]); ok {
			hasSpec = true
			specTexts[path] = text
		}
	}
	change.Artifacts["proposal"] = hasProposal
	change.Artifacts["specs"] = hasSpec
	change.Artifacts["design"] = hasDesign
	change.Artifacts["tasks"] = hasTasks
	if hasProposal {
		change.Title = proposalTitle(proposal)
		change.Dependencies, change.ConflictKeys, change.Errors = parseChangeMetadata(proposal, change.Errors)
	}
	approvalRaw, hasApproval := files["plan-approval.yaml"]
	if !hasApproval || strings.TrimSpace(approvalRaw) == "" {
		change.ApprovalReason = "plan approval marker missing"
	} else if reason := parseApproval(changeID, approvalRaw); reason != "" {
		change.ApprovalReason = reason
	} else {
		change.PlanApproved = true
	}
	if hasTasks {
		change.Tasks = parseTasks(tasksText, &change.Errors)
	}
	if hasProposal {
		change.Questions = append(change.Questions, findQuestions("proposal.md", proposal)...)
	}
	if hasDesign {
		design := files["design.md"]
		change.Questions = append(change.Questions, findQuestions("design.md", design)...)
	}
	if hasTasks {
		change.Questions = append(change.Questions, findQuestions("tasks.md", tasksText)...)
	}
	specNames := make([]string, 0, len(specTexts))
	for name := range specTexts {
		specNames = append(specNames, name)
	}
	sort.Strings(specNames)
	for _, name := range specNames {
		change.Questions = append(change.Questions, findQuestions(name, specTexts[name])...)
	}
	return change
}

func prefixOf(changeID string) string {
	if index := strings.IndexByte(changeID, '-'); index > 0 {
		return changeID[:index]
	}
	return changeID
}

func nonEmpty(value string) (string, bool) {
	if strings.TrimSpace(value) == "" {
		return "", false
	}
	return value, true
}

func proposalTitle(proposal string) string {
	for _, line := range strings.Split(proposal, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
		}
	}
	return ""
}

func parseApproval(changeID, raw string) string {
	var doc approvalDocument
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return "invalid plan approval marker"
	}
	if doc.APIVersion != PlanApprovalAPIVersion || doc.Kind != PlanApprovalKind {
		return "plan approval marker has invalid version or kind"
	}
	if strings.TrimSpace(doc.Change) != changeID {
		return "plan approval marker names a different change"
	}
	if strings.TrimSpace(doc.ApprovedBy) == "" {
		return "plan approval marker requires approvedBy"
	}
	if _, err := time.Parse(time.RFC3339, strings.TrimSpace(doc.ApprovedAt)); err != nil {
		return "plan approval marker requires RFC3339 approvedAt"
	}
	return ""
}

func metadataSegments(content string) ([][2]string, bool) {
	pairs := [][2]string{}
	for _, segment := range strings.Split(content, ";") {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		key, value, ok := strings.Cut(segment, "=")
		if !ok {
			return pairs, false
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "" {
			return pairs, false
		}
		pairs = append(pairs, [2]string{key, strings.TrimSpace(value)})
	}
	return pairs, true
}

func splitList(value string) []string {
	items := []string{}
	for _, part := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			items = append(items, trimmed)
		}
	}
	return items
}

func parseChangeMetadata(proposal string, parseErrors []ParseError) ([]string, []string, []ParseError) {
	dependencies, conflicts := []string{}, []string{}
	for _, match := range chgMetadataLine.FindAllStringSubmatch(proposal, -1) {
		pairs, ok := metadataSegments(match[1])
		if !ok {
			parseErrors = append(parseErrors, ParseError{Source: "proposal.md", Reason: "malformed change metadata"})
			continue
		}
		for _, pair := range pairs {
			switch pair[0] {
			case "dependson":
				dependencies = append(dependencies, splitList(pair[1])...)
			case "conflictkeys":
				conflicts = append(conflicts, splitList(pair[1])...)
			}
		}
	}
	return uniqueSorted(dependencies), uniqueSorted(conflicts), parseErrors
}

func parseTasks(tasksText string, parseErrors *[]ParseError) []Task {
	tasks := []Task{}
	seenIDs := map[string]bool{}
	lastIndex := -1
	for index, line := range strings.Split(tasksText, "\n") {
		lineNumber := index + 1
		if match := acceptanceLine.FindStringSubmatch(line); match != nil {
			if lastIndex >= 0 {
				tasks[lastIndex].AcceptanceCriteria = append(tasks[lastIndex].AcceptanceCriteria, strings.TrimSpace(match[1]))
			}
			continue
		}
		match := checkboxLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		state := match[2]
		if state != " " && state != "x" && state != "X" {
			*parseErrors = append(*parseErrors, ParseError{Source: "tasks.md", Line: lineNumber, Reason: "malformed checkbox"})
			continue
		}
		body := strings.TrimSpace(match[3])
		if body == "" {
			*parseErrors = append(*parseErrors, ParseError{Source: "tasks.md", Line: lineNumber, Reason: "task text missing"})
			continue
		}
		task := Task{
			Checked: state == "x" || state == "X", Order: len(tasks) + 1,
			Dependencies: []string{}, ConflictKeys: []string{}, AcceptanceCriteria: []string{}, RequiredSecrets: []string{}, ProtectedPaths: []string{},
		}
		title := body
		if loc := taskMetadataLine.FindStringSubmatchIndex(body); loc != nil {
			metaContent := body[loc[2]:loc[3]]
			title = strings.TrimSpace(body[:loc[0]] + body[loc[1]:])
			pairs, ok := metadataSegments(metaContent)
			if !ok {
				task.ParseError = "malformed task metadata"
			}
			for _, pair := range pairs {
				switch pair[0] {
				case "id":
					task.ID = pair[1]
				case "dependson":
					task.Dependencies = append(task.Dependencies, splitList(pair[1])...)
				case "conflictkeys":
					task.ConflictKeys = append(task.ConflictKeys, splitList(pair[1])...)
				case "acceptance", "acceptancecriteria":
					task.AcceptanceCriteria = append(task.AcceptanceCriteria, splitList(pair[1])...)
				case "workloadkind":
					if pair[1] != "planning" && pair[1] != "development" && pair[1] != "bugfix" {
						task.ParseError = "unknown workload kind " + pair[1]
					} else {
						task.WorkloadKind = pair[1]
					}
				case "role":
					if !rolePattern.MatchString(pair[1]) {
						task.ParseError = "invalid role " + pair[1]
					} else {
						task.RoleID = pair[1]
					}
				case "secrets", "requiredsecrets":
					for _, name := range splitList(pair[1]) {
						if !secretPattern.MatchString(name) {
							task.ParseError = "invalid secret reference " + name
						} else {
							task.RequiredSecrets = append(task.RequiredSecrets, name)
						}
					}
				case "protectedpaths":
					task.ProtectedPaths = append(task.ProtectedPaths, splitList(pair[1])...)
				}
				// Unknown metadata keys are ignored for forward compatibility.
			}
		}
		if task.ID == "" {
			if number := taskNumber.FindStringSubmatch(title); number != nil {
				task.ID = number[1]
			} else {
				task.ID = fmt.Sprintf("task-%d", task.Order)
			}
		}
		if seenIDs[task.ID] {
			*parseErrors = append(*parseErrors, ParseError{Source: "tasks.md", Line: lineNumber, Reason: "duplicate task id " + task.ID})
			task.ParseError = "duplicate task id " + task.ID
		}
		seenIDs[task.ID] = true
		task.Dependencies = uniqueSorted(task.Dependencies)
		task.ConflictKeys = uniqueSorted(task.ConflictKeys)
		task.AcceptanceCriteria = uniqueOrdered(task.AcceptanceCriteria)
		task.RequiredSecrets = uniqueSorted(task.RequiredSecrets)
		task.ProtectedPaths = uniqueSorted(task.ProtectedPaths)
		if task.WorkloadKind == "" {
			task.WorkloadKind = "development"
		}
		task.Title = title
		tasks = append(tasks, task)
		if task.ParseError != "" {
			*parseErrors = append(*parseErrors, ParseError{Source: "tasks.md", Line: lineNumber, Reason: task.ParseError})
		}
		lastIndex = len(tasks) - 1
	}
	return tasks
}

func findQuestions(source, content string) []Question {
	questions := []Question{}
	for _, line := range strings.Split(content, "\n") {
		if match := questionLine.FindStringSubmatch(line); match != nil {
			if text := strings.TrimSpace(match[1]); text != "" {
				questions = append(questions, Question{Source: source, Text: text})
			}
		}
	}
	return questions
}

func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func uniqueOrdered(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}
