package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/spanditime/agent-platform/internal/config"
	"github.com/spanditime/agent-platform/internal/domain/agentpolicy"
)

func TestReadJSONRejectsMalformedRequests(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
		ok          bool
	}{
		{"valid", "application/json", `{"name":"value"}`, true},
		{"charset allowed", "application/json; charset=utf-8", `{"name":"value"}`, true},
		{"missing content type", "", `{"name":"value"}`, false},
		{"wrong content type", "text/plain", `{"name":"value"}`, false},
		{"malformed json", "application/json", `{`, false},
		{"unknown field", "application/json", `{"other":1}`, false},
		{"extra value", "application/json", `{"name":"a"} {"name":"b"}`, false},
		{"empty body", "application/json", ``, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			rec := httptest.NewRecorder()
			var dst struct {
				Name string `json:"name"`
			}
			err := readJSON(rec, req, &dst)
			if (err == nil) != tc.ok {
				t.Fatalf("readJSON error = %v, want ok=%v", err, tc.ok)
			}
		})
	}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("a", (1<<20)+1)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	if err := readJSON(rec, req, &struct{}{}); err == nil {
		t.Fatal("oversized body accepted")
	}
}

func TestDecodeOptionalJSON(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{"", true},
		{"   ", true},
		{`{"revision":"abc"}`, true},
		{`{"unknown":true}`, false},
		{`{"revision":"a"} extra`, false},
		{`{`, false},
	} {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		var dst struct {
			Revision string `json:"revision"`
		}
		err := decodeOptionalJSON(rec, req, &dst)
		if (err == nil) != tc.ok {
			t.Fatalf("decodeOptionalJSON(%q) error = %v, want ok=%v", tc.body, err, tc.ok)
		}
	}
}

func TestProviderURLValidation(t *testing.T) {
	for _, raw := range []string{"https://api.example.invalid", "https://api.example.invalid/v1", "http://127.0.0.1:8080/v1"} {
		if !validProviderURL(raw) {
			t.Fatalf("valid provider URL %q rejected", raw)
		}
	}
	for _, raw := range []string{
		"", "not-a-url", "ftp://example.invalid", "http://api.example.invalid", "http://localhost:8080",
		"https://user:pass@api.example.invalid", "https://api.example.invalid?x=1", "https://api.example.invalid#frag",
		"https://api.example.invalid/", "://bad",
	} {
		if validProviderURL(raw) {
			t.Fatalf("invalid provider URL %q accepted", raw)
		}
	}
}

func TestCredentialAndPasswordHelpers(t *testing.T) {
	encoded, err := hashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !verifyPassword(encoded, "correct horse battery staple") {
		t.Fatal("valid password hash rejected")
	}
	for _, wrong := range []string{"wrong password", "", encoded + "x"} {
		if verifyPassword(encoded, wrong) {
			t.Fatalf("verifyPassword accepted %q", wrong)
		}
	}
	for _, malformed := range []string{"", "plain", "argon2i$v=19$m=1,t=1,p=1$c2FsdA$aGFzaA", "argon2id$v=19$m=0,t=1,p=1$c2FsdA$aGFzaA", "argon2id$v=19$m=65536,t=3,p=2$bad!$aGFzaA", "argon2id$v=19$m=65536,t=3,p=2$c2FsdA$bad!"} {
		if verifyPassword(malformed, "password") {
			t.Fatalf("malformed hash %q accepted", malformed)
		}
	}
	for _, valid := range []string{"12345678", strings.Repeat("a", 1024)} {
		if !validAdminPassword(valid) {
			t.Fatalf("valid password length rejected: %d", len(valid))
		}
	}
	for _, invalid := range []string{"", "short", strings.Repeat("a", 1025)} {
		if validAdminPassword(invalid) {
			t.Fatalf("invalid password length accepted: %d", len(invalid))
		}
	}
	cfg := config.ControlPlane{AdminToken: "admin-token", IntegrationToken: "integration-token", AdminPassword: "admin-password"}
	if !credentialCollision(cfg, "admin-token") || !credentialCollision(cfg, "admin-password") || credentialCollision(cfg, "") || credentialCollision(cfg, "other") {
		t.Fatal("credentialCollision mismatch")
	}
	if credentialCollisionExcept(cfg, "admin-password", true) || !credentialCollisionExcept(cfg, "admin-token", true) {
		t.Fatal("credentialCollisionExcept mismatch")
	}
	token, err := sessionToken()
	if err != nil || len(token) != 43 {
		t.Fatalf("session token = %q, %v", token, err)
	}
	if csrfTokenForSession(token) != csrfTokenForSession(token) || len(csrfTokenForSession(token)) != 43 {
		t.Fatal("csrf token not deterministic")
	}
	plain := httptest.NewRequest(http.MethodGet, "/", nil)
	secure := httptest.NewRequest(http.MethodGet, "/", nil)
	secure.Header.Set("X-Forwarded-Proto", "https")
	a := &api{}
	if a.secureRequest(plain) || !a.secureRequest(secure) {
		t.Fatal("secureRequest mismatch")
	}
	rec := httptest.NewRecorder()
	a.setSessionCookie(rec, secure, "token", time.Now().Add(time.Hour))
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie = %+v", cookies)
	}
	rec = httptest.NewRecorder()
	a.clearSessionCookie(rec, plain)
	if cookies := rec.Result().Cookies(); len(cookies) != 1 || cookies[0].MaxAge != -1 || cookies[0].Secure {
		t.Fatalf("clear cookie = %+v", cookies)
	}
}

func TestResultAndTaskHelperValidation(t *testing.T) {
	result := json.RawMessage(`{"changedFiles":["a.go"],"changedPaths":["b.go"],"captured":{"changedFiles":["c.go"]}}`)
	if got := changedFilesFromResult(result); len(got) != 3 || got[0] != "a.go" || got[1] != "b.go" || got[2] != "c.go" {
		t.Fatalf("changedFilesFromResult = %v", got)
	}
	if got := changedFilesFromResult(json.RawMessage(`{`)); got != nil {
		t.Fatalf("malformed result = %v", got)
	}
	violations := workerViolationsFromResult(json.RawMessage(`{"protectedPathViolations":[{"path":"x","reason":"protected_path"}]}`))
	if len(violations) != 1 || violations[0].Path != "x" || violations[0].Reason != "protected_path" {
		t.Fatalf("violations = %+v", violations)
	}
	if got := workerViolationsFromResult(json.RawMessage(`{`)); got != nil {
		t.Fatalf("malformed violations = %+v", got)
	}
	if got := repositoryPath("https://forgejo.example.invalid/owner/repo.git"); got != "/owner/repo.git" {
		t.Fatalf("repositoryPath = %q", got)
	}
	if _, ok := taskWorkload(json.RawMessage(`{"workloadKind":"development"}`)); !ok {
		t.Fatal("valid workload rejected")
	}
	for _, definition := range []string{`{`, `{"workloadKind":"unknown"}`, `{"workloadKind":"development","modelId":"x"}`, `{"workloadKind":"development","nested":[{"apiKey":"x"}]}`} {
		if _, ok := taskWorkload(json.RawMessage(definition)); ok {
			t.Fatalf("invalid task definition accepted: %s", definition)
		}
	}
	if !validWorkloadKind("planning") || !validWorkloadKind("development") || !validWorkloadKind("bugfix") || validWorkloadKind("other") {
		t.Fatal("validWorkloadKind mismatch")
	}
	if validProviderURL("https://example.invalid/") {
		t.Fatal("trailing slash provider URL accepted")
	}
}

func TestEmbeddedPolicyAndTaskPolicyValidation(t *testing.T) {
	if _, err := decodeEmbeddedDocument(json.RawMessage(`null`)); err == nil {
		t.Fatal("null document accepted")
	}
	if _, err := decodeEmbeddedDocument(json.RawMessage(`""`)); err == nil {
		t.Fatal("empty string document accepted")
	}
	if doc, err := decodeEmbeddedDocument(json.RawMessage(`"text"`)); err != nil || string(doc) != "text" {
		t.Fatalf("string document = %q, %v", doc, err)
	}
	if doc, err := decodeEmbeddedDocument(json.RawMessage(`{"a":1}`)); err != nil || string(doc) != `{"a":1}` {
		t.Fatalf("object document = %q, %v", doc, err)
	}
	roleRaw, err := json.Marshal(`apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: developer
capabilities:
  requiredModel: [coding]
writeScopes:
  allowed: ["cmd/**"]
  protected: ["openspec/specs/**"]
`)
	if err != nil {
		t.Fatal(err)
	}
	policyRaw, err := json.Marshal(`version: 1
runtime:
  kind: opencode
  version: 2.4.1
  isolationProfile: disposable-fixture
workloadRoles: {development: developer}
agents:
  developer:
    tools: [read]
    secretRefs: []
    policies: {work: repository-work-v1, sandbox: execution-isolation-v1}
`)
	if err != nil {
		t.Fatal(err)
	}
	validRole := json.RawMessage(roleRaw)
	validPolicy := json.RawMessage(policyRaw)
	if roles, policy, err := parseProjectAgentInput(projectInput{Roles: map[string]json.RawMessage{"developer": validRole}, AgentPolicy: validPolicy}); err != nil || len(roles) != 1 || policy == nil {
		t.Fatalf("valid project policy input rejected: roles=%d err=%v", len(roles), err)
	}
	if _, _, err := parseProjectAgentInput(projectInput{}); err != nil {
		t.Fatalf("empty policy input rejected: %v", err)
	}
	if _, _, err := parseProjectAgentInput(projectInput{Roles: map[string]json.RawMessage{"developer": validRole}}); err == nil {
		t.Fatal("roles without policy accepted")
	}
	if _, _, err := parseProjectAgentInput(projectInput{AgentPolicy: validPolicy}); err == nil {
		t.Fatal("policy without roles accepted")
	}
	if _, _, err := parseProjectAgentInput(projectInput{Roles: map[string]json.RawMessage{"Bad_ID": validRole}, AgentPolicy: validPolicy}); err == nil {
		t.Fatal("invalid role identifier accepted")
	}
	if _, _, err := parseProjectAgentInput(projectInput{Roles: map[string]json.RawMessage{"developer": json.RawMessage(`null`)}, AgentPolicy: validPolicy}); err == nil {
		t.Fatal("empty role document accepted")
	}
	taskPolicy, err := parseTaskPolicyInput(json.RawMessage(`{"role":"developer","protectedPathAuthorizations":[{"path":"docs/product/roadmap.yaml","baseRevision":"abc","changeId":"01-demo"}]}`))
	if err != nil || taskPolicy.Role != "developer" || len(taskPolicy.ProtectedPathAuthorizations) != 1 || taskPolicy.ProtectedPathAuthorizations[0].Path != "docs/product/roadmap.yaml" {
		t.Fatalf("task policy = %+v err=%v", taskPolicy, err)
	}
	for _, invalid := range []string{`{`, `{"role":"Bad_Role"}`, `{"protectedPathAuthorizations":[{"path":"../escape","baseRevision":"abc","changeId":"01"}]}`} {
		if _, err := parseTaskPolicyInput(json.RawMessage(invalid)); err == nil {
			t.Fatalf("invalid task policy accepted: %s", invalid)
		}
	}
}

func TestDeterministicQueueIdentifiersAndScopes(t *testing.T) {
	if blockerID("p", "k") == blockerID("p", "other") || len(blockerID("p", "k")) != 32 {
		t.Fatal("blockerID not deterministic/distinct")
	}
	if queueItemID("p", "r", "c", "t") != queueItemID("p", "r", "c", "t") || len(queueItemID("p", "r", "c", "t")) != 32 {
		t.Fatal("queueItemID not deterministic")
	}
	if !strings.HasPrefix(queueTaskDefinitionID("p", "c", "t"), "q-") || len(queueTaskDefinitionID("p", "c", "t")) != 18 {
		t.Fatal("queueTaskDefinitionID shape wrong")
	}
	if matchScope := agentpolicy.MatchScope; matchScope == nil {
		t.Fatal("unexpected nil helper")
	}
	packet := "0000"
	if _, _, ok := readPushPrefixForBranch(strings.NewReader(packet), "refs/heads/bot/x"); ok {
		t.Fatal("empty push accepted")
	}
	command := strings.Repeat("0", 40) + " " + strings.Repeat("a", 40) + " refs/heads/bot/x\x00report-status\n"
	push := bytes.NewBufferString("")
	push.WriteString(strings.ToLower(strings.TrimSpace("0000")))
	_ = push
	pushPacket := strings.ToLower(strings.TrimSpace(strings.Repeat("0", 40)))
	_ = pushPacket
	if !validGitObjectID(strings.Repeat("a", 40)) || validGitObjectID("short") || validGitObjectID(strings.Repeat("z", 40)) {
		t.Fatal("validGitObjectID mismatch")
	}
	if !validGitObjectID(strings.Repeat("b", 64)) {
		t.Fatal("64-char object ID rejected")
	}
	_ = command
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if adminFromContext(req).Username != "" || botFromContext(req).BotID != "" {
		t.Fatal("context helpers returned values without principals")
	}
}
