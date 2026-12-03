package runtime

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Environment executes only inside an isolation profile approved by the control plane.
// The M1 worker will provide the implementation that enters the project's pinned flake.
type Environment interface {
	Run(context.Context, ...string) (string, error)
}

type Capability struct {
	Runtime              string
	Environment          string
	Executable           string
	Version              string
	JSONEvents           bool
	CancellationVerified bool
}

var (
	ErrUnavailable  = errors.New("agent runtime unavailable in project environment")
	ErrIncompatible = errors.New("agent runtime interface incompatible")
	versionPattern  = regexp.MustCompile(`^opencode v([0-9]+\.[0-9]+\.[0-9]+)(?:\s|$)`)
)

// ProbeOpenCode checks the executable provided by the prepared project environment.
// It must never fall back to a host executable. It does not configure or launch an agent job.
func ProbeOpenCode(ctx context.Context, env Environment) (Capability, error) {
	if env == nil {
		return Capability{}, fmt.Errorf("%w: no approved environment", ErrUnavailable)
	}
	versionOutput, err := env.Run(ctx, "opencode", "--version")
	if err != nil {
		return Capability{}, fmt.Errorf("%w: version probe: %v", ErrUnavailable, err)
	}
	match := versionPattern.FindStringSubmatch(strings.TrimSpace(versionOutput))
	if match == nil {
		return Capability{}, fmt.Errorf("%w: unrecognized version output", ErrIncompatible)
	}
	help, err := env.Run(ctx, "opencode", "run", "--help")
	if err != nil {
		return Capability{}, fmt.Errorf("%w: help probe: %v", ErrIncompatible, err)
	}
	for _, flag := range []string{"--format", "--standalone", "--model", "--agent"} {
		if !strings.Contains(help, flag) {
			return Capability{}, fmt.Errorf("%w: missing %s", ErrIncompatible, flag)
		}
	}
	return Capability{
		Runtime:              "opencode",
		Environment:          "nix-flake",
		Executable:           "opencode",
		Version:              match[1],
		JSONEvents:           true,
		CancellationVerified: false,
	}, nil
}
