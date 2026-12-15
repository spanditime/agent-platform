package config

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
)

type ControlPlane struct {
	ListenAddr           string
	DatabaseURL          string
	AdminToken           string
	AdminUser            string
	AdminPassword        string
	BootstrapSecret      string
	BootstrapSecretFile  string
	IntegrationToken     string
	ForgejoURL           string
	ForgejoAuthorization string
	ForgejoCIActor       string
	ForgejoCIContext     string
	ForgejoWebhookSecret string
	ForgejoCommitName    string
	ForgejoCommitEmail   string
	ChatGPTCredentialKey string
	ChatGPTKeyFile       string
	ChatGPTAuthorizeURL  string
	ChatGPTTokenURL      string
	ChatGPTJWKSURL       string
	ChatGPTInferenceURL  string
	ChatGPTDiscoveryURL  string
}

func LoadControlPlane() (ControlPlane, error) {
	config := ControlPlane{
		ListenAddr:           os.Getenv("AP_LISTEN_ADDR"),
		DatabaseURL:          os.Getenv("AP_DATABASE_URL"),
		AdminToken:           os.Getenv("AP_ADMIN_TOKEN"),
		AdminUser:            os.Getenv("AP_ADMIN_USER"),
		AdminPassword:        os.Getenv("AP_ADMIN_PASSWORD"),
		BootstrapSecret:      os.Getenv("AP_BOOTSTRAP_SECRET"),
		BootstrapSecretFile:  os.Getenv("AP_BOOTSTRAP_SECRET_FILE"),
		IntegrationToken:     os.Getenv("AP_INTEGRATION_TOKEN"),
		ForgejoURL:           os.Getenv("AP_FORGEJO_URL"),
		ForgejoAuthorization: os.Getenv("AP_FORGEJO_AUTHORIZATION"),
		ForgejoCIActor:       os.Getenv("AP_FORGEJO_CI_ACTOR"),
		ForgejoCIContext:     os.Getenv("AP_FORGEJO_CI_CONTEXT"),
		ForgejoWebhookSecret: os.Getenv("AP_FORGEJO_WEBHOOK_SECRET"),
		ForgejoCommitName:    os.Getenv("AP_FORGEJO_COMMIT_NAME"),
		ForgejoCommitEmail:   os.Getenv("AP_FORGEJO_COMMIT_EMAIL"),
		ChatGPTCredentialKey: os.Getenv("AP_CHATGPT_CREDENTIAL_KEY"),
		ChatGPTKeyFile:       os.Getenv("AP_CHATGPT_KEY_FILE"),
		ChatGPTInferenceURL:  os.Getenv("AP_CHATGPT_INFERENCE_URL"),
	}
	if secretFile := os.Getenv("AP_FORGEJO_AUTHORIZATION_FILE"); secretFile != "" {
		info, err := os.Lstat(secretFile)
		if err != nil || !filepath.IsAbs(secretFile) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return config, errors.New("AP_FORGEJO_AUTHORIZATION_FILE: private regular file required")
		}
		data, err := os.ReadFile(secretFile)
		if err != nil {
			return config, fmt.Errorf("AP_FORGEJO_AUTHORIZATION_FILE: %w", err)
		}
		config.ForgejoAuthorization = string(bytes.TrimSpace(data))
	}
	if secretFile := config.BootstrapSecretFile; secretFile != "" {
		info, err := os.Lstat(secretFile)
		if err != nil || !filepath.IsAbs(secretFile) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return config, errors.New("AP_BOOTSTRAP_SECRET_FILE: private regular file required")
		}
		data, err := os.ReadFile(secretFile)
		if err != nil {
			return config, fmt.Errorf("AP_BOOTSTRAP_SECRET_FILE: %w", err)
		}
		config.BootstrapSecret = string(bytes.TrimSpace(data))
	}
	if config.ListenAddr == "" {
		config.ListenAddr = "127.0.0.1:8080"
	}
	if config.ChatGPTKeyFile == "" && os.Getenv("STATE_DIRECTORY") != "" {
		config.ChatGPTKeyFile = os.Getenv("STATE_DIRECTORY") + "/chatgpt-credential.key"
	}
	if config.BootstrapSecretFile == "" && os.Getenv("STATE_DIRECTORY") != "" {
		config.BootstrapSecretFile = os.Getenv("STATE_DIRECTORY") + "/admin-bootstrap.secret"
	}
	return config, config.Validate()
}

func (c ControlPlane) Validate() error {
	_, portText, err := net.SplitHostPort(c.ListenAddr)
	if err != nil {
		return fmt.Errorf("AP_LISTEN_ADDR: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return errors.New("AP_LISTEN_ADDR: port must be between 1 and 65535")
	}
	if c.DatabaseURL == "" {
		return errors.New("AP_DATABASE_URL: required")
	}
	if c.AdminUser == "" && c.AdminPassword != "" {
		return errors.New("AP_ADMIN_PASSWORD requires AP_ADMIN_USER")
	}
	if c.BootstrapSecretFile != "" && !filepath.IsAbs(c.BootstrapSecretFile) {
		return errors.New("AP_BOOTSTRAP_SECRET_FILE: expected an absolute path")
	}
	secrets := []struct{ name, value string }{
		{"AP_ADMIN_TOKEN", c.AdminToken},
		{"AP_ADMIN_PASSWORD", c.AdminPassword},
		{"AP_BOOTSTRAP_SECRET", c.BootstrapSecret},
		{"AP_INTEGRATION_TOKEN", c.IntegrationToken},
		{"AP_FORGEJO_AUTHORIZATION", c.ForgejoAuthorization},
		{"AP_FORGEJO_WEBHOOK_SECRET", c.ForgejoWebhookSecret},
		{"AP_CHATGPT_CREDENTIAL_KEY", c.ChatGPTCredentialKey},
	}
	seen := map[string]string{}
	for _, secret := range secrets {
		if secret.value == "" {
			continue
		}
		if previous, ok := seen[secret.value]; ok {
			return fmt.Errorf("%s must be distinct from %s", secret.name, previous)
		}
		seen[secret.value] = secret.name
	}
	if c.ChatGPTCredentialKey != "" {
		key, err := base64.StdEncoding.DecodeString(c.ChatGPTCredentialKey)
		if err != nil || len(key) != 32 {
			return errors.New("AP_CHATGPT_CREDENTIAL_KEY: expected base64-encoded 32-byte key")
		}
	}
	if c.ChatGPTKeyFile != "" && !filepath.IsAbs(c.ChatGPTKeyFile) {
		return errors.New("AP_CHATGPT_KEY_FILE: expected an absolute path")
	}
	if c.ChatGPTInferenceURL != "" {
		endpoint, err := url.Parse(c.ChatGPTInferenceURL)
		if err != nil || endpoint.Scheme != "http" || endpoint.Hostname() != "127.0.0.1" || endpoint.Path != "/v1/responses" {
			return errors.New("AP_CHATGPT_INFERENCE_URL: expected loopback fixture Responses URL")
		}
	}
	parsed, err := url.Parse(c.DatabaseURL)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") || parsed.Hostname() == "" {
		return errors.New("AP_DATABASE_URL: expected postgres or postgresql URL with host")
	}
	return nil
}
