package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestReadPushPrefixRestrictsBranch(t *testing.T) {
	packet := func(ref string) string {
		command := strings.Repeat("0", 40) + " " + strings.Repeat("a", 40) + " " + ref + "\x00report-status\n"
		return fmt.Sprintf("%04x%s0000PACK", len(command)+4, command)
	}
	for _, candidate := range []struct {
		ref     string
		allowed bool
	}{
		{"refs/heads/ap-job", true},
		{"refs/heads/main", false},
		{"refs/heads/ap-other", false},
	} {
		prefix, remainder, okay := readPushPrefix(strings.NewReader(packet(candidate.ref)), "refs/heads/ap-job")
		if okay != candidate.allowed {
			t.Fatalf("ref %s allowed=%t", candidate.ref, okay)
		}
		if okay && (len(prefix) == 0 || remainder == nil) {
			t.Fatal("accepted push lost pack stream")
		}
	}
}
