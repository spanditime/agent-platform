package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func runRunnerProbe() error {
	seed, err := readSeed()
	if err != nil {
		return err
	}
	client := newForgejoBasic(seed.ForgejoURL, seed.AdminUser, seed.AdminPassword)
	if err := waitUntil(120*time.Second, time.Second, func() (bool, error) {
		status, body, err := client.do(http.MethodGet, "/repos/fixture/managed", nil)
		if err != nil || status != http.StatusOK {
			return false, fmt.Errorf("forgejo repo: %d %v %.200s", status, err, body)
		}
		return true, nil
	}); err != nil {
		return err
	}
	root, err := os.MkdirTemp("", "compose-runner-probe.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	repoDir := filepath.Join(root, "repo")
	adminAuth := base64Encode(seed.AdminUser + ":" + seed.AdminPassword)
	env := append([]string{}, os.Environ()...)
	env = append(env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+adminAuth, "GIT_TERMINAL_PROMPT=0")
	clone := exec.Command("git", "clone", "-q", seed.RepositoryURL, repoDir)
	clone.Env = env
	if output, err := clone.CombinedOutput(); err != nil {
		return fmt.Errorf("runner probe clone: %w: %s", err, output)
	}
	checkout := exec.Command("git", "-C", repoDir, "checkout", "-qb", "compose-ci-probe")
	checkout.Env = env
	if output, err := checkout.CombinedOutput(); err != nil {
		return fmt.Errorf("runner probe checkout: %w: %s", err, output)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "compose-ci-probe.txt"), []byte("runner probe\n"), 0644); err != nil {
		return err
	}
	steps := [][]string{
		{"-C", repoDir, "add", "compose-ci-probe.txt"},
		{"-C", repoDir, "-c", "user.name=Compose Probe", "-c", "user.email=probe@example.invalid", "commit", "-qm", "Compose runner workflow probe"},
	}
	for _, args := range steps {
		command := exec.Command("git", args...)
		command.Env = env
		if output, err := command.CombinedOutput(); err != nil {
			return fmt.Errorf("runner probe git %v: %w: %s", args, err, output)
		}
	}
	push := exec.Command("git", "-C", repoDir, "push", "-q", "origin", "HEAD:refs/heads/compose-ci-probe")
	push.Env = env
	if output, err := push.CombinedOutput(); err != nil {
		return fmt.Errorf("runner probe push: %w: %s", err, output)
	}
	headOutput, err := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD").Output()
	if err != nil {
		return err
	}
	head := strings.TrimSpace(string(headOutput))
	if err := waitUntil(180*time.Second, 2*time.Second, func() (bool, error) {
		status, body, err := client.do(http.MethodGet, "/repos/fixture/managed/statuses/"+head, nil)
		if err != nil || status != http.StatusOK {
			return false, fmt.Errorf("statuses: %d %v %.200s", status, err, body)
		}
		var statuses []map[string]any
		if json.Unmarshal(body, &statuses) != nil {
			return false, nil
		}
		for _, item := range statuses {
			context := stringValue(item, "context")
			if strings.Contains(context, "ci") && stringValue(item, "status") == "success" {
				return true, nil
			}
		}
		return false, nil
	}); err != nil {
		_, logBody, _ := client.do(http.MethodGet, "/repos/fixture/managed/statuses/"+head, nil)
		return fmt.Errorf("forgejo runner workflow did not succeed: %w: %.500s", err, logBody)
	}
	fmt.Println("probe-runner: Forgejo Runner workflow probe passed")
	return nil
}

func base64Encode(value string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	data := []byte(value)
	result := make([]byte, 0, ((len(data)+2)/3)*4)
	for i := 0; i < len(data); i += 3 {
		var chunk [3]byte
		n := copy(chunk[:], data[i:])
		result = append(result, alphabet[chunk[0]>>2])
		result = append(result, alphabet[((chunk[0]&0x03)<<4)|(chunk[1]>>4)])
		if n > 1 {
			result = append(result, alphabet[((chunk[1]&0x0f)<<2)|(chunk[2]>>6)])
		} else {
			result = append(result, '=')
		}
		if n > 2 {
			result = append(result, alphabet[chunk[2]&0x3f])
		} else {
			result = append(result, '=')
		}
	}
	return string(result)
}
