package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

func runVaultProbe() error {
	seed, err := readSeed()
	if err != nil {
		return err
	}
	base := controlPlaneURL()
	fmt.Println("probe-vault: bootstrapping admin and vault project")
	admin, err := adminSession(base)
	if err != nil {
		return err
	}
	if status, body, err := admin.do(http.MethodGet, "/readyz", nil, nil); err != nil || status != http.StatusOK {
		return fmt.Errorf("vault control plane readyz: %d %v %.200s", status, err, body)
	}
	roleYAML, err := fixtureFile(".agents/roles/developer.yaml")
	if err != nil {
		return err
	}
	policyYAML, err := fixtureFile(".agent-platform/agents.yml")
	if err != nil {
		return err
	}
	if status, body, err := admin.do(http.MethodPost, "/v1/providers", map[string]any{
		"id": "vault-provider", "baseUrl": mockProviderURL(), "apiKey": "vault-provider-key", "enabled": true,
	}, nil); err != nil || status != http.StatusCreated {
		return fmt.Errorf("vault provider: %d %v %.300s", status, err, body)
	}
	if status, body, err := admin.do(http.MethodPost, "/v1/models", map[string]any{
		"id": "vault-model", "providerId": "vault-provider", "modelSlug": "probe-model", "enabled": true,
		"capabilities": []string{"coding", "tool-use", "structured-output"},
	}, nil); err != nil || status != http.StatusCreated {
		return fmt.Errorf("vault model: %d %v %.300s", status, err, body)
	}
	if status, body, err := admin.do(http.MethodPost, "/v1/projects", map[string]any{
		"id": "compose-vault", "repositoryUrl": seed.RepositoryURL, "credentialRef": "none",
		"stableBranch": "main", "sourceRevision": seed.Revision,
		"roles": map[string]any{"developer": roleYAML}, "agentPolicy": policyYAML,
	}, nil); err != nil || status != http.StatusCreated {
		return fmt.Errorf("vault project: %d %v %.300s", status, err, body)
	}
	if status, body, err := admin.do(http.MethodPut, "/v1/projects/compose-vault/models/development", map[string]string{"modelId": "vault-model"}, nil); err != nil || status != http.StatusOK {
		return fmt.Errorf("vault mapping: %d %v %.300s", status, err, body)
	}

	secretValues := []string{"compose-vault-secret-value-1", "compose-vault-secret-value-2", "compose-vault-secret-value-3"}
	status, body, err := admin.do(http.MethodPost, "/v1/projects/compose-vault/secrets", map[string]any{"name": "vault-secret", "value": secretValues[0]}, nil)
	if err != nil || status != http.StatusCreated || strings.Contains(string(body), secretValues[0]) || !strings.Contains(string(body), `"backend":"vault"`) {
		return fmt.Errorf("vault secret create: %d %v %.300s", status, err, body)
	}
	status, body, err = admin.do(http.MethodPost, "/v1/projects/compose-vault/secrets/vault-secret/rotate", map[string]any{"value": secretValues[1]}, nil)
	if err != nil || status != http.StatusOK || strings.Contains(string(body), secretValues[1]) || !strings.Contains(string(body), `"backend":"vault"`) {
		return fmt.Errorf("vault secret rotate: %d %v %.300s", status, err, body)
	}
	status, body, err = admin.do(http.MethodGet, "/v1/projects/compose-vault/secrets", nil, nil)
	if err != nil || status != http.StatusOK || !strings.Contains(string(body), `"backend":"vault"`) || strings.Contains(string(body), secretValues[1]) {
		return fmt.Errorf("vault secret list: %d %v %.300s", status, err, body)
	}

	// Create a worker and a task with an approved test step requiring the secret.
	status, body, err = admin.do(http.MethodPost, "/v1/workers", map[string]string{}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("vault worker create: %d %v %.300s", status, err, body)
	}
	workerValue, _ := decodeMap(body)
	workerID := stringValue(workerValue, "id")
	workerToken := stringValue(workerValue, "workerToken")
	worker := newTokenClient(base, workerToken)
	if status, body, err := worker.do(http.MethodPost, "/v1/workers/"+workerID+"/register", map[string]any{
		"capabilities": map[string]string{"runtime": "opencode", "profile": "disposable-fixture", "environment": "nix-flake"},
	}, nil); err != nil || status != http.StatusOK {
		return fmt.Errorf("vault worker register: %d %v %.300s", status, err, body)
	}
	if status, body, err := admin.do(http.MethodPost, "/v1/workers/"+workerID+"/active", map[string]string{}, nil); err != nil || status != http.StatusOK {
		return fmt.Errorf("vault worker activate: %d %v %.300s", status, err, body)
	}
	taskDefinition := map[string]any{
		"id": "vault-probe-task", "revision": 1, "projectId": "compose-vault", "scope": "Vault probe secret step", "workloadKind": "development",
		"testSteps": []map[string]any{{"name": "vault-step", "command": []string{"/bin/sh", "-c", "true"}, "secretRefs": []string{"vault-secret"}}},
	}
	status, body, err = admin.do(http.MethodPost, "/v1/projects/compose-vault/tasks", map[string]any{
		"id": "vault-probe-task", "revision": 1, "sourceCommit": seed.Revision, "bootstrap": true, "definition": taskDefinition,
	}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("vault task create: %d %v %.300s", status, err, body)
	}
	claimer := newTokenClient(base, workerToken)
	status, body, err = claimer.do(http.MethodPost, "/v1/workers/"+workerID+"/claim", map[string]any{}, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("vault claim: %d %v %.300s", status, err, body)
	}
	claimValue, _ := decodeMap(body)
	attemptID := stringValue(claimValue, "attemptId")
	fencing, _ := claimValue["fencingToken"].(float64)
	issueGrant := func() (string, string, int, []byte, error) {
		status, body, err := worker.do(http.MethodPost, "/v1/attempts/"+attemptID+"/secret-grants", map[string]any{
			"fencingToken": int64(fencing), "name": "vault-secret", "purpose": "test-step", "step": "vault-step",
		}, nil)
		if err != nil || status != http.StatusCreated {
			return "", "", status, body, err
		}
		value, _ := decodeMap(body)
		return stringValue(value, "grantId"), stringValue(value, "grantToken"), status, body, nil
	}
	grantID, grantToken, status, body, err := issueGrant()
	if err != nil {
		return fmt.Errorf("vault grant issue: %d %v %.300s", status, err, body)
	}
	redeemClient := newTokenClient(base, grantToken)
	status, body, err = redeemClient.do(http.MethodPost, "/v1/secret-grants/"+grantID+"/redeem", nil, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("vault grant redeem: %d %v %.300s", status, err, body)
	}
	redeemed, _ := decodeMap(body)
	if stringValue(redeemed, "value") != secretValues[1] {
		return fmt.Errorf("vault redeem value mismatch")
	}
	if status, _, _ := redeemClient.do(http.MethodPost, "/v1/secret-grants/"+grantID+"/redeem", nil, nil); status != http.StatusConflict {
		return fmt.Errorf("vault grant replay status %d", status)
	}

	// Revoke current version: new grants fail closed. Rotate: new grants use the new version.
	if status, body, err := admin.do(http.MethodPost, "/v1/projects/compose-vault/secrets/vault-secret/revoke", map[string]any{"version": 2}, nil); err != nil || status != http.StatusOK {
		return fmt.Errorf("vault revoke version: %d %v %.300s", status, err, body)
	}
	if _, _, status, body, _ := issueGrant(); status != http.StatusForbidden || !strings.Contains(string(body), "secret_unavailable") {
		return fmt.Errorf("vault grant after revoke: %d %.300s", status, body)
	}
	if status, body, err := admin.do(http.MethodPost, "/v1/projects/compose-vault/secrets/vault-secret/rotate", map[string]any{"value": secretValues[2]}, nil); err != nil || status != http.StatusOK || strings.Contains(string(body), secretValues[2]) {
		return fmt.Errorf("vault rotate after revoke: %d %v %.300s", status, err, body)
	}
	grantID, grantToken, status, body, err = issueGrant()
	if err != nil {
		return fmt.Errorf("vault grant after rotate: %d %v %.300s", status, err, body)
	}
	redeemClient = newTokenClient(base, grantToken)
	status, body, err = redeemClient.do(http.MethodPost, "/v1/secret-grants/"+grantID+"/redeem", nil, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("vault redeem after rotate: %d %v %.300s", status, err, body)
	}
	redeemed, _ = decodeMap(body)
	if stringValue(redeemed, "value") != secretValues[2] {
		return fmt.Errorf("vault rotated redeem value mismatch")
	}
	resultJSON, _ := json.Marshal(map[string]any{"changedFiles": []string{}})
	if status, body, err := worker.do(http.MethodPost, "/v1/attempts/"+attemptID+"/complete", map[string]any{
		"fencingToken": int64(fencing), "exitStatus": 0, "result": json.RawMessage(resultJSON),
	}, nil); err != nil || status != http.StatusOK {
		return fmt.Errorf("vault complete: %d %v %.300s", status, err, body)
	}
	fmt.Println("probe-vault: Vault secret broker probe passed")
	return nil
}
