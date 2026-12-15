package agentpolicy

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// CapabilityVocabulary is the fixed platform vocabulary for model capabilities.
var CapabilityVocabulary = map[string]bool{
	"coding":            true,
	"planning":          true,
	"review":            true,
	"tool-use":          true,
	"structured-output": true,
	"vision":            true,
	"long-context":      true,
}

var (
	runtimeVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	identifier     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	toolName       = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	secretName     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
)

// SupportedIsolationProfiles are the profiles the platform can currently launch.
var SupportedIsolationProfiles = map[string]bool{"disposable-fixture": true}

type ValidationError struct {
	Code   string
	Detail string
}

func (e *ValidationError) Error() string { return e.Code + ": " + e.Detail }

func invalid(code, format string, args ...any) error {
	return &ValidationError{Code: code, Detail: fmt.Sprintf(format, args...)}
}

func ErrorCode(err error) string {
	var validation *ValidationError
	if errors.As(err, &validation) {
		return validation.Code
	}
	return ""
}

func ErrorDetail(err error) string {
	var validation *ValidationError
	if errors.As(err, &validation) {
		return validation.Detail
	}
	return ""
}

type rawRole struct {
	APIVersion   string `yaml:"apiVersion" json:"apiVersion"`
	Kind         string `yaml:"kind" json:"kind"`
	ID           string `yaml:"id" json:"id"`
	ReadOnly     bool   `yaml:"readOnly" json:"readOnly"`
	Capabilities struct {
		RequiredModel []string `yaml:"requiredModel" json:"requiredModel"`
	} `yaml:"capabilities" json:"capabilities"`
	WriteScopes *struct {
		Allowed   *[]string `yaml:"allowed" json:"allowed"`
		Protected *[]string `yaml:"protected" json:"protected"`
	} `yaml:"writeScopes" json:"writeScopes"`
}

type Role struct {
	ID                   string   `json:"id"`
	ReadOnly             bool     `json:"readOnly"`
	RequiredCapabilities []string `json:"requiredModel"`
	AllowedPaths         []string `json:"allowedPaths"`
	ProtectedPaths       []string `json:"protectedPaths"`
}

type rawPolicy struct {
	Version        int                 `yaml:"version" json:"version"`
	Runtime        Runtime             `yaml:"runtime" json:"runtime"`
	WorkloadRoles  map[string]string   `yaml:"workloadRoles" json:"workloadRoles"`
	ProtectedPaths *[]string           `yaml:"protectedPaths" json:"protectedPaths"`
	Agents         map[string]rawAgent `yaml:"agents" json:"agents"`
}

type Runtime struct {
	Kind             string `yaml:"kind" json:"kind"`
	Version          string `yaml:"version" json:"version"`
	IsolationProfile string `yaml:"isolationProfile" json:"isolationProfile"`
}

type rawAgent struct {
	RequiredModel  []string       `yaml:"requiredModel" json:"requiredModel"`
	AllowedPaths   *[]string      `yaml:"allowedPaths" json:"allowedPaths"`
	ProtectedPaths *[]string      `yaml:"protectedPaths" json:"protectedPaths"`
	ReadOnly       bool           `yaml:"readOnly" json:"readOnly"`
	Tools          *[]string      `yaml:"tools" json:"tools"`
	SecretRefs     *[]string      `yaml:"secretRefs" json:"secretRefs"`
	Policies       *AgentPolicies `yaml:"policies" json:"policies"`
}

type AgentPolicies struct {
	Work    string `yaml:"work" json:"work"`
	Sandbox string `yaml:"sandbox" json:"sandbox"`
}

type PolicyAgent struct {
	RequiredModel  []string      `json:"requiredModel"`
	AllowedPaths   []string      `json:"allowedPaths"`
	ProtectedPaths []string      `json:"protectedPaths"`
	ReadOnly       bool          `json:"readOnly"`
	Tools          []string      `json:"tools"`
	SecretRefs     []string      `json:"secretRefs"`
	Policies       AgentPolicies `json:"policies"`
}

type Policy struct {
	Version        int                    `json:"version"`
	Runtime        Runtime                `json:"runtime"`
	WorkloadRoles  map[string]string      `json:"workloadRoles"`
	ProtectedPaths []string               `json:"protectedPaths"`
	Agents         map[string]PolicyAgent `json:"agents"`
}

// NormalizeCapabilities validates a model capability list and returns a sorted,
// duplicate-free slice. Nil/empty is capability-unknown, not universal.
func NormalizeCapabilities(values []string) ([]string, error) {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if !CapabilityVocabulary[value] {
			return nil, invalid("unknown_capability", "unknown model capability %q", value)
		}
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	sort.Strings(result)
	return result, nil
}

func ValidateCapabilityList(values []string, field string) error {
	if len(values) == 0 {
		return invalid("missing_capability", "%s requires at least one model capability", field)
	}
	for _, value := range values {
		if !CapabilityVocabulary[value] {
			return invalid("unknown_capability", "%s declares unknown capability %q", field, value)
		}
	}
	return nil
}

// NormalizeRepoPath validates a repository-relative path or scope pattern.
// It rejects absolute paths, traversal, backslashes, empty segments and
// placeholders. allowGlob permits '*'/'**' path segments.
func NormalizeRepoPath(raw string, allowGlob bool) (string, error) {
	if raw == "" || strings.ContainsRune(raw, 0) || strings.Contains(raw, "\\") || strings.HasPrefix(raw, "/") {
		return "", invalid("invalid_path_scope", "path %q must be repository-relative", raw)
	}
	if strings.ContainsAny(raw, "<>") {
		return "", invalid("invalid_path_scope", "path %q uses unsupported placeholder", raw)
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", invalid("invalid_path_scope", "path %q escapes the repository", raw)
	}
	for _, segment := range strings.Split(cleaned, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", invalid("invalid_path_scope", "path %q has an invalid segment", raw)
		}
		if !allowGlob && strings.ContainsAny(segment, "*?[") {
			return "", invalid("invalid_path_scope", "path %q must name an exact path", raw)
		}
		if segment == "**" && !allowGlob {
			return "", invalid("invalid_path_scope", "path %q must name an exact path", raw)
		}
	}
	return cleaned, nil
}

func normalizeScopeList(values []string, allowGlob bool, field string, requireNonEmpty bool) ([]string, error) {
	if requireNonEmpty && len(values) == 0 {
		return nil, invalid("missing_write_scope", "%s must declare at least one path", field)
	}
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		normalized, err := NormalizeRepoPath(value, allowGlob)
		if err != nil {
			return nil, invalid("invalid_path_scope", "%s: %s", field, ErrorDetail(err))
		}
		if !seen[normalized] {
			seen[normalized] = true
			result = append(result, normalized)
		}
	}
	sort.Strings(result)
	return result, nil
}

// ParseRole parses and validates a role YAML/JSON document.
func ParseRole(expectedID string, raw []byte) (Role, error) {
	var doc rawRole
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return Role{}, invalid("invalid_role", "role %q is malformed: %v", expectedID, err)
	}
	if doc.APIVersion != "agent-platform.dev/v1alpha1" || doc.Kind != "AgentRole" || doc.ID == "" {
		return Role{}, invalid("invalid_role", "role %q requires apiVersion agent-platform.dev/v1alpha1, kind AgentRole and id", expectedID)
	}
	if expectedID != "" && doc.ID != expectedID {
		return Role{}, invalid("invalid_role", "role id %q does not match file %q", doc.ID, expectedID)
	}
	if err := ValidateCapabilityList(doc.Capabilities.RequiredModel, "role "+doc.ID); err != nil {
		return Role{}, err
	}
	if doc.WriteScopes == nil || doc.WriteScopes.Allowed == nil {
		return Role{}, invalid("missing_write_scope", "role %q must declare writeScopes.allowed", doc.ID)
	}
	if doc.WriteScopes.Protected == nil || len(*doc.WriteScopes.Protected) == 0 {
		return Role{}, invalid("missing_protected_paths", "role %q must declare writeScopes.protected", doc.ID)
	}
	allowed, err := normalizeScopeList(*doc.WriteScopes.Allowed, true, "role "+doc.ID+" allowed", false)
	if err != nil {
		return Role{}, err
	}
	if !doc.ReadOnly && len(allowed) == 0 {
		return Role{}, invalid("missing_write_scope", "non-read-only role %q must declare allowed write scopes", doc.ID)
	}
	if doc.ReadOnly && len(allowed) != 0 {
		return Role{}, invalid("invalid_role", "read-only role %q must not declare allowed write scopes", doc.ID)
	}
	protected, err := normalizeScopeList(*doc.WriteScopes.Protected, true, "role "+doc.ID+" protected", true)
	if err != nil {
		return Role{}, err
	}
	required := append([]string(nil), doc.Capabilities.RequiredModel...)
	if err := ValidateCapabilityList(required, "role "+doc.ID); err != nil {
		return Role{}, err
	}
	sort.Strings(required)
	return Role{ID: doc.ID, ReadOnly: doc.ReadOnly, RequiredCapabilities: required, AllowedPaths: allowed, ProtectedPaths: protected}, nil
}

// ParsePolicy parses and validates .agent-platform/agents.yml.
func ParsePolicy(raw []byte, roles map[string]Role) (Policy, error) {
	var doc rawPolicy
	decoder := yaml.NewDecoder(strings.NewReader(string(raw)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&doc); err != nil {
		return Policy{}, invalid("invalid_agent_policy", "agent policy is malformed: %v", err)
	}
	if doc.Version != 1 {
		return Policy{}, invalid("invalid_agent_policy", "agent policy version must be 1")
	}
	if doc.Runtime.Kind != "opencode" {
		return Policy{}, invalid("invalid_agent_policy", "runtime.kind must be opencode")
	}
	if !runtimeVersion.MatchString(doc.Runtime.Version) {
		return Policy{}, invalid("invalid_agent_policy", "runtime.version must be a pinned semantic version")
	}
	if !SupportedIsolationProfiles[doc.Runtime.IsolationProfile] {
		return Policy{}, invalid("unsupported_runtime_profile", "isolation profile %q is not approved", doc.Runtime.IsolationProfile)
	}
	if doc.ProtectedPaths == nil || len(*doc.ProtectedPaths) == 0 {
		return Policy{}, invalid("missing_protected_paths", "agent policy must declare protectedPaths")
	}
	protected, err := normalizeScopeList(*doc.ProtectedPaths, true, "policy protectedPaths", true)
	if err != nil {
		return Policy{}, err
	}
	if len(doc.Agents) == 0 {
		return Policy{}, invalid("invalid_agent_policy", "agent policy must declare at least one role under agents")
	}
	agents := map[string]PolicyAgent{}
	for roleID, agent := range doc.Agents {
		if !identifier.MatchString(roleID) {
			return Policy{}, invalid("invalid_agent_policy", "invalid role identifier %q", roleID)
		}
		if _, ok := roles[roleID]; !ok {
			return Policy{}, invalid("unknown_role", "agent policy references unknown role %q", roleID)
		}
		if err := ValidateCapabilityList(agent.RequiredModel, "policy agent "+roleID); err != nil {
			return Policy{}, err
		}
		if agent.AllowedPaths == nil {
			return Policy{}, invalid("missing_write_scope", "policy agent %q must declare allowedPaths", roleID)
		}
		if agent.ProtectedPaths == nil || len(*agent.ProtectedPaths) == 0 {
			return Policy{}, invalid("missing_protected_paths", "policy agent %q must declare protectedPaths", roleID)
		}
		allowed, err := normalizeScopeList(*agent.AllowedPaths, true, "policy agent "+roleID+" allowedPaths", false)
		if err != nil {
			return Policy{}, err
		}
		if !agent.ReadOnly && len(allowed) == 0 {
			return Policy{}, invalid("missing_write_scope", "non-read-only policy agent %q must declare allowedPaths", roleID)
		}
		if agent.ReadOnly && len(allowed) != 0 {
			return Policy{}, invalid("invalid_agent_policy", "read-only policy agent %q must not declare allowedPaths", roleID)
		}
		agentProtected, err := normalizeScopeList(*agent.ProtectedPaths, true, "policy agent "+roleID+" protectedPaths", true)
		if err != nil {
			return Policy{}, err
		}
		if agent.Tools == nil || len(*agent.Tools) == 0 {
			return Policy{}, invalid("invalid_agent_policy", "policy agent %q must declare tools", roleID)
		}
		tools := append([]string(nil), *agent.Tools...)
		seenTools := map[string]bool{}
		for _, tool := range tools {
			if !toolName.MatchString(tool) {
				return Policy{}, invalid("invalid_agent_policy", "policy agent %q declares invalid tool %q", roleID, tool)
			}
			if seenTools[tool] {
				return Policy{}, invalid("invalid_agent_policy", "policy agent %q declares duplicate tool %q", roleID, tool)
			}
			seenTools[tool] = true
		}
		if agent.SecretRefs == nil {
			return Policy{}, invalid("invalid_agent_policy", "policy agent %q must declare secretRefs", roleID)
		}
		secrets := append([]string(nil), *agent.SecretRefs...)
		seenSecrets := map[string]bool{}
		for _, name := range secrets {
			if !secretName.MatchString(name) {
				return Policy{}, invalid("invalid_secret_ref", "policy agent %q declares invalid secret reference %q", roleID, name)
			}
			if seenSecrets[name] {
				return Policy{}, invalid("invalid_secret_ref", "policy agent %q declares duplicate secret reference %q", roleID, name)
			}
			seenSecrets[name] = true
		}
		if agent.Policies == nil || !identifier.MatchString(agent.Policies.Work) || !identifier.MatchString(agent.Policies.Sandbox) {
			return Policy{}, invalid("invalid_agent_policy", "policy agent %q must declare work and sandbox policies", roleID)
		}
		required := append([]string(nil), agent.RequiredModel...)
		sort.Strings(required)
		agents[roleID] = PolicyAgent{RequiredModel: required, AllowedPaths: allowed, ProtectedPaths: agentProtected, ReadOnly: agent.ReadOnly, Tools: tools, SecretRefs: secrets, Policies: AgentPolicies{Work: agent.Policies.Work, Sandbox: agent.Policies.Sandbox}}
	}
	workloadRoles := map[string]string{}
	for kind, roleID := range doc.WorkloadRoles {
		if kind != "planning" && kind != "development" && kind != "bugfix" {
			return Policy{}, invalid("invalid_agent_policy", "unknown workload kind %q in workloadRoles", kind)
		}
		if _, ok := agents[roleID]; !ok {
			return Policy{}, invalid("unknown_role", "workload %q maps to unconfigured role %q", kind, roleID)
		}
		workloadRoles[kind] = roleID
	}
	return Policy{Version: doc.Version, Runtime: doc.Runtime, WorkloadRoles: workloadRoles, ProtectedPaths: protected, Agents: agents}, nil
}

// NormalizeRoleIDs adds any roles supplied without a policy agent mapping only
// for storage validation; callers use ParseRole separately.
func ValidatePolicyMatchesRole(agent PolicyAgent, role Role) bool {
	return strings.Join(agent.RequiredModel, ",") == strings.Join(sorted(role.RequiredCapabilities), ",")
}

func sorted(values []string) []string {
	result := append([]string(nil), values...)
	sort.Strings(result)
	return result
}

func sortStrings(values []string) []string {
	result := append([]string(nil), values...)
	sort.Strings(result)
	return result
}
