package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

func runN8NProbe() error {
	base := os.Getenv("N8N_URL")
	if base == "" {
		base = "http://n8n:5678"
	}
	client := &http.Client{Timeout: 15 * time.Second}
	if err := waitUntil(150*time.Second, 2*time.Second, func() (bool, error) {
		response, err := client.Get(strings.TrimRight(base, "/") + "/healthz")
		if err != nil {
			return false, err
		}
		defer response.Body.Close()
		return response.StatusCode == http.StatusOK, nil
	}); err != nil {
		return fmt.Errorf("n8n health: %w", err)
	}
	for _, path := range []string{"/healthz", "/rest/settings"} {
		response, err := client.Get(strings.TrimRight(base, "/") + path)
		if err != nil {
			return err
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("n8n %s status %d", path, response.StatusCode)
		}
	}
	fmt.Println("probe-n8n: n8n availability and settings probe passed")
	return nil
}
