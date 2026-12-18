package projectexecution

import (
	"reflect"
	"strings"
	"testing"
)

func TestParsePreCommitAndFixLimit(t *testing.T) {
	raw := []byte(`validation:
  fast: [task, validate:fast]
  preCommit:
    - [git, diff, --check]
    - ["task", "validate:fast"]
execution:
  maxFixAttempts: 5
`)
	config, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if config.MaxFixAttempts != 5 || !config.HasPreCommit() || len(config.PreCommit) != 2 {
		t.Fatalf("unexpected config: %+v", config)
	}
	if !reflect.DeepEqual(config.PreCommit[0], []string{"git", "diff", "--check"}) {
		t.Fatalf("command = %v", config.PreCommit[0])
	}
}

func TestParseSingleCommandAndAliases(t *testing.T) {
	for _, field := range []string{"preCommit", "beforeScripts", "before_scripts"} {
		config, err := Parse([]byte("validation:\n  " + field + ": [git, diff, --check]\n"))
		if err != nil {
			t.Fatalf("%s: %v", field, err)
		}
		if config.MaxFixAttempts != DefaultMaxFixAttempts || len(config.PreCommit) != 1 {
			t.Fatalf("%s unexpected config: %+v", field, config)
		}
	}
	config, err := Parse([]byte("validation:\n  preCommit: [[git, diff, --check]]\n"))
	if err != nil || !config.HasPreCommit() {
		t.Fatalf("list command rejected: %+v %v", config, err)
	}
}

func TestParseRejectsInvalidConfiguration(t *testing.T) {
	cases := map[string]string{
		"empty preCommit":     "validation:\n  preCommit: []\n",
		"scalar preCommit":    "validation:\n  preCommit: nope\n",
		"one arg command":     "validation:\n  preCommit: [[git]]\n",
		"blank arg":           "validation:\n  preCommit: [[\"\", x]]\n",
		"nested arg":          "validation:\n  preCommit: [[git, [x]]]\n",
		"negative fix limit":  "execution:\n  maxFixAttempts: -1\n",
		"excess fix limit":    "execution:\n  maxFixAttempts: 101\n",
		"noninteger fix limit": "execution:\n  maxFixAttempts: many\n",
		"mixed commands":      "validation:\n  preCommit:\n    - [git, diff]\n    - not-a-command\n",
	}
	for name, raw := range cases {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	if _, err := Parse([]byte("not: [valid")); err == nil || !strings.Contains(err.Error(), "parse project manifest") {
		t.Fatalf("malformed YAML error = %v", err)
	}
	if config, err := Parse([]byte("metadata: {id: x}\n")); err != nil || config.HasPreCommit() || config.MaxFixAttempts != DefaultMaxFixAttempts {
		t.Fatalf("manifest defaults = %+v %v", config, err)
	}
}
