package main

import (
	"strings"
	"testing"
)

func TestValidateClaim(t *testing.T) {
	base := claim{JobID: "job", AttemptID: "attempt", FencingToken: 1, BaselineCommit: strings.Repeat("a", 40), RepositoryURL: "/tmp/repo", ProviderID: "chatgpt", Model: "gpt-test", InferenceURL: "http://127.0.0.1:8080/v1/inference/attempt", InferenceToken: strings.Repeat("a", 64)}
	base.Definition.Scope = "Edit agent-result.txt"
	if err := validateClaim(base); err != nil {
		t.Fatalf("valid claim rejected: %v", err)
	}
	for name, mutate := range map[string]func(*claim){
		"model missing":    func(c *claim) { c.Model = "" },
		"grant missing":    func(c *claim) { c.InferenceToken = "" },
		"wrong attempt":    func(c *claim) { c.InferenceURL = "http://127.0.0.1:8080/v1/inference/other" },
		"remote inference": func(c *claim) { c.InferenceURL = "https://example.invalid/v1/inference/attempt" },
		"scope missing":    func(c *claim) { c.Definition.Scope = "" },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := base
			mutate(&candidate)
			if err := validateClaim(candidate); err == nil {
				t.Fatal("incomplete or unsafe claim accepted")
			}
		})
	}
}
