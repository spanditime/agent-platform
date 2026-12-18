package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spanditime/agent-platform/internal/worker/isolation"
)

// resolveSandboxProfile reads project.yaml from the checked-out attempt workspace
// and parses its execution.sandbox profile. The profile is resolved at the attempt
// revision (not registration time), keeping project.yaml the single authority and
// pinning the sandbox policy to the commit being worked on. It fails closed when
// the manifest is absent, malformed, or names an unsupported backend.
func resolveSandboxProfile(work string) (isolation.Profile, error) {
	raw, err := os.ReadFile(filepath.Join(work, "project.yaml"))
	if err != nil {
		return isolation.Profile{}, fmt.Errorf("sandbox profile unavailable: %w", err)
	}
	return isolation.ParseProfile(raw)
}
