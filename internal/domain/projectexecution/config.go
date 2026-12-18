// Package projectexecution parses the execution-time validity configuration
// from a managed project's manifest. It stays independent of workers, storage
// and provider SDKs so the pre-commit declaration and fix-attempt limit can be
// validated and unit-tested on their own.
package projectexecution

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// DefaultMaxFixAttempts bounds the in-attempt fix loop when the manifest
	// omits execution.maxFixAttempts.
	DefaultMaxFixAttempts = 3
	// MaxFixAttemptsLimit prevents an unbounded manifest-driven loop.
	MaxFixAttemptsLimit = 100
)

// Config is the execution-time policy resolved from project.yaml at the
// attempt revision.
type Config struct {
	// PreCommit is the lightweight command list run inside the sandbox before
	// publication. Each command is an explicit argv slice.
	PreCommit [][]string
	// MaxFixAttempts is the number of times a failing pre-commit result may be
	// returned to the agent for a fix before the attempt stops permanently.
	MaxFixAttempts int
}

// HasPreCommit reports whether at least one pre-commit command is declared.
func (c Config) HasPreCommit() bool { return len(c.PreCommit) > 0 }

// Parse reads validation.preCommit (with beforeScripts/before_scripts aliases)
// and execution.maxFixAttempts from a managed-project manifest.
func Parse(raw []byte) (Config, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return Config{}, fmt.Errorf("parse project manifest: %w", err)
	}
	root := documentRoot(&doc)
	if root == nil || root.Kind != yaml.MappingNode {
		return Config{}, errors.New("project manifest must be a mapping")
	}
	config := Config{MaxFixAttempts: DefaultMaxFixAttempts}
	validation := mappingValue(root, "validation")
	for _, key := range []string{"preCommit", "beforeScripts", "before_scripts"} {
		node := mappingValue(validation, key)
		if node == nil {
			continue
		}
		commands, err := parseCommands(node)
		if err != nil {
			return Config{}, fmt.Errorf("validation.%s: %w", key, err)
		}
		if len(commands) == 0 {
			return Config{}, fmt.Errorf("validation.%s must declare at least one command", key)
		}
		config.PreCommit = commands
		break
	}
	if execution := mappingValue(root, "execution"); execution != nil {
		if node := mappingValue(execution, "maxFixAttempts"); node != nil {
			if node.Kind != yaml.ScalarNode {
				return Config{}, errors.New("execution.maxFixAttempts must be an integer")
			}
			value, err := strconv.Atoi(strings.TrimSpace(node.Value))
			if err != nil || value < 0 || value > MaxFixAttemptsLimit {
				return Config{}, fmt.Errorf("execution.maxFixAttempts must be an integer between 0 and %d", MaxFixAttemptsLimit)
			}
			config.MaxFixAttempts = value
		}
	}
	return config, nil
}

func documentRoot(doc *yaml.Node) *yaml.Node {
	if doc == nil {
		return nil
	}
	if doc.Kind == yaml.DocumentNode {
		if len(doc.Content) == 0 {
			return nil
		}
		return doc.Content[0]
	}
	return doc
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

// parseCommands accepts both a single argv command and a list of argv commands.
func parseCommands(node *yaml.Node) ([][]string, error) {
	if node == nil {
		return nil, nil
	}
	if node.Kind != yaml.SequenceNode {
		return nil, errors.New("must be a command or a list of commands")
	}
	if len(node.Content) == 0 {
		return nil, nil
	}
	first := node.Content[0]
	if first.Kind == yaml.SequenceNode {
		commands := make([][]string, 0, len(node.Content))
		for index, item := range node.Content {
			command, err := parseCommand(item)
			if err != nil {
				return nil, fmt.Errorf("command %d: %w", index+1, err)
			}
			commands = append(commands, command)
		}
		return commands, nil
	}
	command, err := parseCommand(node)
	if err != nil {
		return nil, err
	}
	return [][]string{command}, nil
}

func parseCommand(node *yaml.Node) ([]string, error) {
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil, errors.New("command must be an argv list")
	}
	if len(node.Content) < 2 {
		return nil, errors.New("command requires an executable and at least one argument")
	}
	command := make([]string, 0, len(node.Content))
	for _, item := range node.Content {
		if item.Kind != yaml.ScalarNode {
			return nil, errors.New("command arguments must be strings")
		}
		value := item.Value
		if strings.TrimSpace(value) == "" || strings.ContainsRune(value, 0) {
			return nil, errors.New("command arguments must be non-empty strings")
		}
		command = append(command, value)
	}
	return command, nil
}
