package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type seedState struct {
	Revision          string `json:"revision"`
	GateRevision      string `json:"gateRevision"`
	RepositoryURL     string `json:"repositoryUrl"`
	GateRepositoryURL string `json:"gateRepositoryUrl"`
	ForgejoURL        string `json:"forgejoUrl"`
	AdminUser         string `json:"adminUser"`
	AdminPassword     string `json:"adminPassword"`
	ReviewerUser      string `json:"reviewerUser"`
	ReviewerPassword  string `json:"reviewerPassword"`
	ServiceUser       string `json:"serviceUser"`
	BotUser           string `json:"botUser"`
	BotForgejoToken   string `json:"botForgejoToken"`
	ProjectID         string `json:"projectId"`
	WebhookSecret     string `json:"webhookSecret"`
}

func stateDir() string {
	if value := os.Getenv("STATE_DIR"); value != "" {
		return value
	}
	return "/state"
}

func controlPlaneURL() string {
	if value := os.Getenv("CONTROL_PLANE_URL"); value != "" {
		return strings.TrimRight(value, "/")
	}
	return "http://127.0.0.1:8080"
}

func mockProviderURL() string {
	if value := os.Getenv("MOCK_PROVIDER_URL"); value != "" {
		return strings.TrimRight(value, "/")
	}
	return "http://127.0.0.1:9090"
}

func forgejoURL() string {
	if value := os.Getenv("FORGEJO_URL"); value != "" {
		return strings.TrimRight(value, "/")
	}
	return "http://forgejo:3000"
}

func readSeed() (seedState, error) {
	var seed seedState
	data, err := os.ReadFile(filepath.Join(stateDir(), "seed.json"))
	if err != nil {
		return seed, err
	}
	if err := json.Unmarshal(data, &seed); err != nil {
		return seed, err
	}
	if seed.Revision == "" || seed.RepositoryURL == "" || seed.GateRevision == "" || seed.GateRepositoryURL == "" {
		return seed, fmt.Errorf("seed state incomplete")
	}
	if seed.ForgejoURL == "" {
		seed.ForgejoURL = forgejoURL()
	}
	return seed, nil
}

func fixtureFile(relative string) (string, error) {
	dir := os.Getenv("FIXTURE_REPOSITORY_DIR")
	if dir == "" {
		dir = "/fixture-repository"
	}
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(relative)))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

type apiClient struct {
	base   string
	client *http.Client
	csrf   string
	token  string
}

func newSessionClient(base string) *apiClient {
	jar, _ := cookiejar.New(nil)
	return &apiClient{base: strings.TrimRight(base, "/"), client: &http.Client{Jar: jar, Timeout: 45 * time.Second}}
}

func newTokenClient(base, token string) *apiClient {
	return &apiClient{base: strings.TrimRight(base, "/"), client: &http.Client{Timeout: 45 * time.Second}, token: token}
}

func (c *apiClient) do(method, path string, body any, headers map[string]string) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" && request.Header.Get("Authorization") == "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.csrf != "" && method != http.MethodGet {
		request.Header.Set("X-CSRF-Token", c.csrf)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := c.client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return response.StatusCode, nil, err
	}
	return response.StatusCode, data, nil
}

func decodeMap(data []byte) (map[string]any, error) {
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fmt.Errorf("decode object: %w: %.200s", err, data)
	}
	return value, nil
}

func decodeList(data []byte) ([]map[string]any, error) {
	var value []map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fmt.Errorf("decode list: %w: %.200s", err, data)
	}
	return value, nil
}

func require(condition bool, format string, args ...any) error {
	if !condition {
		return fmt.Errorf(format, args...)
	}
	return nil
}

func requireStatus(got, want int, body []byte, context string) error {
	if got != want {
		return fmt.Errorf("%s: status %d (want %d): %.400s", context, got, want, body)
	}
	return nil
}

func adminSession(base string) (*apiClient, error) {
	client := newSessionClient(base)
	status, body, err := client.do(http.MethodPost, "/v1/bootstrap", map[string]string{
		"username": "admin", "password": "compose-admin-password-123",
	}, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusCreated {
		value, err := decodeMap(body)
		if err != nil {
			return nil, err
		}
		csrf, _ := value["csrfToken"].(string)
		if csrf == "" {
			return nil, fmt.Errorf("bootstrap did not return csrf token")
		}
		client.csrf = csrf
		return client, nil
	}
	if status == http.StatusConflict || status == http.StatusForbidden {
		status, body, err = client.do(http.MethodPost, "/v1/admin/sign-in", map[string]string{
			"username": "admin", "password": "compose-admin-password-123",
		}, nil)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("admin sign-in failed: %d %.300s", status, body)
		}
		value, err := decodeMap(body)
		if err != nil {
			return nil, err
		}
		csrf, _ := value["csrfToken"].(string)
		if csrf == "" {
			return nil, fmt.Errorf("sign-in did not return csrf token")
		}
		client.csrf = csrf
		return client, nil
	}
	return nil, fmt.Errorf("admin bootstrap failed: %d %.300s", status, body)
}

type forgejoClient struct {
	base  string
	user  string
	pass  string
	token string
	http  *http.Client
}

func newForgejoBasic(base, user, pass string) *forgejoClient {
	return &forgejoClient{base: strings.TrimRight(base, "/"), user: user, pass: pass, http: &http.Client{Timeout: 45 * time.Second}}
}
func newForgejoToken(base, token string) *forgejoClient {
	return &forgejoClient{base: strings.TrimRight(base, "/"), token: token, http: &http.Client{Timeout: 45 * time.Second}}
}

func (f *forgejoClient) do(method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, f.base+"/api/v1"+path, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Accept", "application/json")
	if f.token != "" {
		request.Header.Set("Authorization", "token "+f.token)
	} else if f.user != "" {
		request.SetBasicAuth(f.user, f.pass)
	}
	response, err := f.http.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return response.StatusCode, nil, err
	}
	return response.StatusCode, data, nil
}

func waitUntil(timeout time.Duration, interval time.Duration, check func() (bool, error)) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := check()
		if ok {
			return nil
		}
		if err != nil {
			lastErr = err
		}
		time.Sleep(interval)
	}
	if lastErr != nil {
		return fmt.Errorf("timeout: %w", lastErr)
	}
	return fmt.Errorf("timeout waiting for condition")
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func writeStateJSON(name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	path := filepath.Join(stateDir(), name)
	if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
