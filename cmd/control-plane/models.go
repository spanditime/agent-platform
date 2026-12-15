package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/spanditime/agent-platform/internal/domain/agentpolicy"
)

var modelSlug = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

type modelInput struct {
	ID           string   `json:"id"`
	ProviderID   string   `json:"providerId"`
	ModelSlug    string   `json:"modelSlug"`
	Enabled      bool     `json:"enabled"`
	Capabilities []string `json:"capabilities,omitempty"`
}

func modelCapabilitiesJSON(ctx context.Context, db dbExecutor, modelID string) ([]string, error) {
	var raw []byte
	err := db.QueryRow(ctx, `SELECT coalesce(json_agg(capability ORDER BY capability),'[]'::json) FROM model_capabilities WHERE model_id=$1`, modelID).Scan(&raw)
	if err != nil {
		return nil, err
	}
	capabilities := []string{}
	if err := json.Unmarshal(raw, &capabilities); err != nil {
		return nil, err
	}
	return capabilities, nil
}

func (a *api) createModel(w http.ResponseWriter, r *http.Request) {
	var in modelInput
	if readJSON(w, r, &in) != nil || !identifier.MatchString(in.ID) || !modelSlug.MatchString(in.ModelSlug) {
		writeError(w, 400, "invalid_model")
		return
	}
	capabilities, err := agentpolicy.NormalizeCapabilities(in.Capabilities)
	if err != nil {
		writeValidationError(w, err)
		return
	}
	if in.ProviderID == "" {
		in.ProviderID = "chatgpt"
	}
	if !a.providerExists(r, in.ProviderID) {
		writeError(w, 400, "provider_not_found")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `INSERT INTO model_catalog(id,provider_id,model_slug,enabled,capability_revision) VALUES($1,$2,$3,$4,1)`, in.ID, in.ProviderID, in.ModelSlug, in.Enabled)
	if conflict(err) {
		writeError(w, 409, "model_exists")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	for _, capability := range capabilities {
		if _, err = tx.Exec(r.Context(), `INSERT INTO model_capabilities(model_id,capability) VALUES($1,$2)`, in.ID, capability); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 201, map[string]any{"id": in.ID, "providerId": in.ProviderID, "modelSlug": in.ModelSlug, "enabled": in.Enabled, "capabilities": capabilities, "revision": 1, "capabilityRevision": 1})
}

func (a *api) updateModel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProviderID   string    `json:"providerId"`
		ModelSlug    string    `json:"modelSlug"`
		Enabled      bool      `json:"enabled"`
		Capabilities *[]string `json:"capabilities"`
	}
	if readJSON(w, r, &in) != nil || !modelSlug.MatchString(in.ModelSlug) {
		writeError(w, 400, "invalid_model")
		return
	}
	if in.ProviderID != "" && !a.providerExists(r, in.ProviderID) {
		writeError(w, 400, "provider_not_found")
		return
	}
	var normalized []string
	if in.Capabilities != nil {
		var err error
		normalized, err = agentpolicy.NormalizeCapabilities(*in.Capabilities)
		if err != nil {
			writeValidationError(w, err)
			return
		}
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	var revision, capabilityRevision int64
	if in.Capabilities != nil {
		err = tx.QueryRow(r.Context(), `UPDATE model_catalog SET model_slug=$2,provider_id=coalesce(nullif($4,''),provider_id),enabled=$3,revision=revision+1,capability_revision=capability_revision+1,updated_at=now() WHERE id=$1 RETURNING revision,capability_revision`, r.PathValue("id"), in.ModelSlug, in.Enabled, in.ProviderID).Scan(&revision, &capabilityRevision)
	} else {
		err = tx.QueryRow(r.Context(), `UPDATE model_catalog SET model_slug=$2,provider_id=coalesce(nullif($4,''),provider_id),enabled=$3,revision=revision+1,updated_at=now() WHERE id=$1 RETURNING revision,capability_revision`, r.PathValue("id"), in.ModelSlug, in.Enabled, in.ProviderID).Scan(&revision, &capabilityRevision)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "model_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if in.Capabilities != nil {
		if _, err = tx.Exec(r.Context(), `DELETE FROM model_capabilities WHERE model_id=$1`, r.PathValue("id")); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		for _, capability := range normalized {
			if _, err = tx.Exec(r.Context(), `INSERT INTO model_capabilities(model_id,capability) VALUES($1,$2)`, r.PathValue("id"), capability); err != nil {
				writeError(w, 500, "storage_error")
				return
			}
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	capabilities, err := modelCapabilitiesJSON(r.Context(), a.db, r.PathValue("id"))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, map[string]any{"id": r.PathValue("id"), "modelSlug": in.ModelSlug, "enabled": in.Enabled, "capabilities": capabilities, "revision": revision, "capabilityRevision": capabilityRevision})
}

func (a *api) listModels(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT c.id,c.provider_id,c.model_slug,c.enabled,c.revision,c.capability_revision,coalesce((SELECT json_agg(mc.capability ORDER BY mc.capability) FROM model_capabilities mc WHERE mc.model_id=c.id),'[]'::json) FROM model_catalog c ORDER BY c.id`)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, providerID, slug string
		var enabled bool
		var revision, capabilityRevision int64
		var capabilityRaw []byte
		if rows.Scan(&id, &providerID, &slug, &enabled, &revision, &capabilityRevision, &capabilityRaw) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		capabilities := []string{}
		if json.Unmarshal(capabilityRaw, &capabilities) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"id": id, "providerId": providerID, "modelSlug": slug, "enabled": enabled, "capabilities": capabilities, "revision": revision, "capabilityRevision": capabilityRevision})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, items)
}

func validWorkloadKind(kind string) bool {
	return kind == "planning" || kind == "development" || kind == "bugfix"
}

func (a *api) setProjectModel(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	var in struct {
		ModelID string `json:"modelId"`
	}
	if !validWorkloadKind(kind) || readJSON(w, r, &in) != nil || !identifier.MatchString(in.ModelID) {
		writeError(w, 400, "invalid_mapping")
		return
	}
	var projectExists bool
	if err := a.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)`, r.PathValue("id")).Scan(&projectExists); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !projectExists {
		writeError(w, 400, "project_not_found")
		return
	}
	var enabled bool
	err := a.db.QueryRow(r.Context(), `SELECT enabled FROM model_catalog WHERE id=$1`, in.ModelID).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 400, "model_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !enabled {
		writeError(w, 400, "model_unavailable")
		return
	}
	var revision int64
	err = a.db.QueryRow(r.Context(), `INSERT INTO project_model_mappings(project_id,workload_kind,model_id) VALUES($1,$2,$3) ON CONFLICT(project_id,workload_kind) DO UPDATE SET model_id=EXCLUDED.model_id,revision=project_model_mappings.revision+1,updated_at=now() RETURNING revision`, r.PathValue("id"), kind, in.ModelID).Scan(&revision)
	if err != nil {
		if conflict(err) {
			writeError(w, 400, "invalid_mapping_reference")
			return
		}
		writeError(w, 400, "invalid_mapping_reference")
		return
	}
	a.auditRequest(r, "mapping.set", r.PathValue("id")+":"+kind)
	writeJSON(w, 200, map[string]any{"projectId": r.PathValue("id"), "workloadKind": kind, "modelId": in.ModelID, "revision": revision})
}

func (a *api) listProjectModels(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT workload_kind,model_id,revision FROM project_model_mappings WHERE project_id=$1 ORDER BY workload_kind`, r.PathValue("id"))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var kind, modelID string
		var revision int64
		if rows.Scan(&kind, &modelID, &revision) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"workloadKind": kind, "modelId": modelID, "revision": revision})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, items)
}

func taskWorkload(definition json.RawMessage) (string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(definition, &fields) != nil {
		return "", false
	}
	if taskHasInfrastructureSettings(fields) {
		return "", false
	}
	var kind string
	if json.Unmarshal(fields["workloadKind"], &kind) != nil || !validWorkloadKind(kind) {
		return "", false
	}
	return kind, true
}

func taskHasInfrastructureSettings(value any) bool {
	switch current := value.(type) {
	case map[string]json.RawMessage:
		for key, raw := range current {
			switch key {
			case "model", "modelId", "modelSlug", "provider", "providerId", "credential", "credentialRef", "endpoint", "baseUrl", "apiKey", "inferenceURL", "inferenceToken":
				return true
			}
			var child any
			if json.Unmarshal(raw, &child) == nil && taskHasInfrastructureSettings(child) {
				return true
			}
		}
	case map[string]any:
		for key, child := range current {
			switch key {
			case "model", "modelId", "modelSlug", "provider", "providerId", "credential", "credentialRef", "endpoint", "baseUrl", "apiKey", "inferenceURL", "inferenceToken":
				return true
			}
			if taskHasInfrastructureSettings(child) {
				return true
			}
		}
	case []any:
		for _, child := range current {
			if taskHasInfrastructureSettings(child) {
				return true
			}
		}
	}
	return false
}
