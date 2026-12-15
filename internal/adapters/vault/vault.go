package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client is a minimal Vault KV v2 adapter. It never logs the token or secret
// values and fails closed on authentication, availability or version mismatch.
type Client struct {
	Addr   string
	Token  string
	Mount  string
	Prefix string
	HTTP   *http.Client
}

var ErrVersionMismatch = errors.New("vault secret version mismatch")
var ErrUnavailable = errors.New("vault backend unavailable")
var ErrUnauthorized = errors.New("vault authentication failed")

func (c Client) validate() error {
	if c.Addr == "" || c.Token == "" {
		return ErrUnavailable
	}
	u, err := url.Parse(c.Addr)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ErrUnavailable
	}
	return nil
}

func (c Client) mount() string {
	if c.Mount == "" {
		return "secret"
	}
	return c.Mount
}

func (c Client) prefix() string {
	if c.Prefix == "" {
		return "agent-platform"
	}
	return c.Prefix
}

// Path returns the KV v2 data path for a project/environment/secret name.
func (c Client) Path(projectID, environment, name string) string {
	parts := []string{c.mount(), "data", strings.Trim(c.prefix(), "/"), projectID, environment, name}
	escaped := make([]string, 0, len(parts))
	for _, part := range parts {
		escaped = append(escaped, url.PathEscape(part))
	}
	return "/v1/" + strings.Join(escaped, "/")
}

func (c Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 5 * time.Second}
}

func (c Client) do(ctx context.Context, method, path string, body any) (map[string]any, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, ErrUnavailable
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Addr, "/")+path, reader)
	if err != nil {
		return nil, ErrUnavailable
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Vault-Token", c.Token)
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("%w: HTTP %d", ErrUnavailable, resp.StatusCode)
	}
	var decoded map[string]any
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 1<<20))
	if err := decoder.Decode(&decoded); err != nil {
		return nil, ErrUnavailable
	}
	return decoded, nil
}

// Write stores a new version of a secret and returns the backend-assigned
// version number.
func (c Client) Write(ctx context.Context, projectID, environment, name, value string) (int, error) {
	decoded, err := c.do(ctx, http.MethodPost, c.Path(projectID, environment, name), map[string]any{"data": map[string]string{"value": value}})
	if err != nil {
		return 0, err
	}
	data, _ := decoded["data"].(map[string]any)
	version, ok := number(data["version"])
	if !ok || version < 1 {
		return 0, ErrUnavailable
	}
	return version, nil
}

// Read returns the value only when the backend reports the exact approved
// version and the version is not destroyed.
func (c Client) Read(ctx context.Context, projectID, environment, name string, expectedVersion int) (string, error) {
	return c.ReadPath(ctx, c.Path(projectID, environment, name), expectedVersion)
}

func (c Client) ReadPath(ctx context.Context, dataPath string, expectedVersion int) (string, error) {
	if expectedVersion < 1 || !strings.HasPrefix(dataPath, "/v1/") {
		return "", ErrVersionMismatch
	}
	path := dataPath + "?version=" + fmt.Sprintf("%d", expectedVersion)
	decoded, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	data, _ := decoded["data"].(map[string]any)
	metadata, _ := data["metadata"].(map[string]any)
	version, ok := number(metadata["version"])
	if !ok || version != expectedVersion {
		return "", ErrVersionMismatch
	}
	if destroyed, _ := metadata["destroyed"].(bool); destroyed {
		return "", ErrVersionMismatch
	}
	values, _ := data["data"].(map[string]any)
	value, ok := values["value"].(string)
	if !ok {
		return "", ErrVersionMismatch
	}
	return value, nil
}

func number(v any) (int, bool) {
	switch value := v.(type) {
	case float64:
		if value != float64(int(value)) {
			return 0, false
		}
		return int(value), true
	case int:
		return value, true
	case json.Number:
		n, err := value.Int64()
		return int(n), err == nil
	default:
		return 0, false
	}
}
