package runtime

import (
	"context"
	"errors"
	"testing"
)

type helpOnlyEnvironment struct{ help string }

func (h helpOnlyEnvironment) Run(_ context.Context, args ...string) (string, error) {
	if len(args) == 2 && args[1] == "--version" {
		return "opencode v2.4.1", nil
	}
	return h.help, nil
}

func TestProbeOpenCodeHelpFailureAndMissingFlags(t *testing.T) {
	for _, help := range []string{"--format --model --agent", "--format --standalone --model"} {
		if _, err := ProbeOpenCode(context.Background(), helpOnlyEnvironment{help: help}); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("missing help flag %q error = %v", help, err)
		}
	}
	capability, err := ProbeOpenCode(context.Background(), helpOnlyEnvironment{help: "--format --standalone --model --agent"})
	if err != nil || capability.Runtime != "opencode" || capability.Environment != "nix-flake" || capability.Executable != "opencode" || !capability.JSONEvents || capability.CancellationVerified {
		t.Fatalf("capability = %+v err=%v", capability, err)
	}
}
