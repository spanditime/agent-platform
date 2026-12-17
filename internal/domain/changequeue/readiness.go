package changequeue

import (
	"sort"
	"strings"
)

const (
	BlockerMissingArtifact        = "missing-artifact"
	BlockerPlanUnapproved         = "plan-unapproved"
	BlockerUnresolvedQuestion     = "unresolved-question"
	BlockerDependencyNotDelivered = "dependency-not-delivered"
	BlockerConflictKey            = "conflict-key"
	BlockerCapabilityUnavailable  = "capability-unavailable"
	BlockerSecretUnavailable      = "secret-unavailable"
	BlockerValidationFailed       = "validation-failed"
	BlockerReviewChanges          = "review-changes"
	BlockerPolicyDenied           = "policy-denied"
	BlockerParseError             = "parse-error"
)

type Blocker struct {
	ID             string `json:"id,omitempty"`
	ChangeID       string `json:"changeId,omitempty"`
	TaskID         string `json:"taskId,omitempty"`
	Kind           string `json:"kind"`
	Reason         string `json:"reason"`
	Status         string `json:"status,omitempty"`
	SourceRevision string `json:"sourceRevision,omitempty"`
}

func (b Blocker) Key() string {
	return b.Kind + "|" + b.ChangeID + "|" + b.TaskID + "|" + b.Reason
}

type ReadinessInput struct {
	ChangeID                string
	TaskID                  string
	PlanApproved            bool
	ApprovalReason          string
	MissingArtifacts        []string
	RemainingTasks          int
	UndeliveredDependencies []string
	Blockers                []Blocker
	ActiveConflict          string
	RoleID                  string
	RoleAvailable           bool
	ModelAvailable          bool
	MissingCapabilities     []string
	MissingSecrets          []string
}

type Readiness struct {
	Eligible bool   `json:"eligible"`
	Kind     string `json:"blockerKind,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// Evaluate applies the readiness contract in the documented order and records
// the first failed condition as the blocking reason.
func Evaluate(in ReadinessInput) Readiness {
	if len(in.MissingArtifacts) > 0 {
		return Readiness{Kind: BlockerMissingArtifact, Reason: "missing artifact: " + strings.Join(in.MissingArtifacts, ", ")}
	}
	if !in.PlanApproved {
		reason := in.ApprovalReason
		if reason == "" {
			reason = "plan not approved"
		}
		return Readiness{Kind: BlockerPlanUnapproved, Reason: reason}
	}
	if in.RemainingTasks == 0 {
		return Readiness{Reason: "no remaining tasks"}
	}
	if len(in.UndeliveredDependencies) > 0 {
		deps := append([]string(nil), in.UndeliveredDependencies...)
		sort.Strings(deps)
		return Readiness{Kind: BlockerDependencyNotDelivered, Reason: "dependency not delivered: " + strings.Join(deps, ", ")}
	}
	blockers := append([]Blocker(nil), in.Blockers...)
	sort.SliceStable(blockers, func(i, j int) bool {
		if blockers[i].Kind != blockers[j].Kind {
			return blockers[i].Kind < blockers[j].Kind
		}
		return blockers[i].Reason < blockers[j].Reason
	})
	if len(blockers) > 0 {
		return Readiness{Kind: blockers[0].Kind, Reason: blockers[0].Reason}
	}
	if in.ActiveConflict != "" {
		return Readiness{Kind: BlockerConflictKey, Reason: "conflict key active: " + in.ActiveConflict}
	}
	if !in.RoleAvailable {
		role := in.RoleID
		if role == "" {
			role = "developer"
		}
		return Readiness{Kind: BlockerCapabilityUnavailable, Reason: "role unavailable: " + role}
	}
	if !in.ModelAvailable {
		return Readiness{Kind: BlockerCapabilityUnavailable, Reason: "no enabled compatible model for workload"}
	}
	if len(in.MissingCapabilities) > 0 {
		caps := append([]string(nil), in.MissingCapabilities...)
		sort.Strings(caps)
		return Readiness{Kind: BlockerCapabilityUnavailable, Reason: "model lacks capabilities: " + strings.Join(caps, ", ")}
	}
	if len(in.MissingSecrets) > 0 {
		secrets := append([]string(nil), in.MissingSecrets...)
		sort.Strings(secrets)
		return Readiness{Kind: BlockerSecretUnavailable, Reason: "secret unavailable: " + strings.Join(secrets, ", ")}
	}
	return Readiness{Eligible: true}
}
