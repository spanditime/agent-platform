package runtime

import "context"

// FakeRunner produces a deterministic worker result for control-plane protocol tests.
type FakeRunner struct{}

type FakeResult struct {
	Runtime    string `json:"runtime"`
	ExitStatus int    `json:"exitStatus"`
}

func (FakeRunner) Run(ctx context.Context) (FakeResult, error) {
	if err := ctx.Err(); err != nil {
		return FakeResult{}, err
	}
	return FakeResult{Runtime: "fake", ExitStatus: 0}, nil
}
