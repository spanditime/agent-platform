package main

import (
	"encoding/json"
	"testing"
)

func TestTaskWorkloadRejectsInfrastructureSettings(t *testing.T) {
	for _, kind := range []string{"planning", "development", "bugfix"} {
		if got, ok := taskWorkload(json.RawMessage(`{"workloadKind":"` + kind + `","scope":"Edit one file"}`)); !ok || got != kind {
			t.Fatalf("valid workload %s rejected", kind)
		}
	}
	for _, definition := range []string{
		`{"workloadKind":"unknown"}`,
		`{"workloadKind":"development","model":"gpt"}`,
		`{"workloadKind":"development","runtime":{"providerId":"chatgpt"}}`,
		`{"workloadKind":"bugfix","settings":[{"apiKey":"secret"}]}`,
	} {
		if _, ok := taskWorkload(json.RawMessage(definition)); ok {
			t.Fatalf("invalid task accepted: %s", definition)
		}
	}
}
