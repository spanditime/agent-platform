package runtime

import (
	"context"
	"errors"
	"testing"
)

type fakeEnvironment struct {
	version string
	help    string
	err     error
}

func (f fakeEnvironment) Run(_ context.Context, args ...string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	if len(args) == 2 && args[1] == "--version" {
		return f.version, nil
	}
	return f.help, nil
}

func TestProbeOpenCode(t *testing.T) {
	capability, err := ProbeOpenCode(context.Background(), fakeEnvironment{
		version: "opencode v2.4.1", help: "--format --standalone --model --agent",
	})
	if err != nil || capability.Version != "2.4.1" || !capability.JSONEvents {
		t.Fatalf("capability = %+v, error = %v", capability, err)
	}
	for _, tc := range []struct {
		name string
		env  Environment
		want error
	}{
		{"no isolation", nil, ErrUnavailable},
		{"missing executable", fakeEnvironment{err: errors.New("not found")}, ErrUnavailable},
		{"unknown version", fakeEnvironment{version: "unknown"}, ErrIncompatible},
		{"missing JSON interface", fakeEnvironment{version: "opencode v2.4.1", help: "--model --agent"}, ErrIncompatible},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ProbeOpenCode(context.Background(), tc.env)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}
