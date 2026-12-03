package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
)

type ControlPlane struct {
	ListenAddr           string
	DatabaseURL          string
	AdminToken           string
	WorkerToken          string
	IntegrationToken     string
	ForgejoURL           string
	ForgejoAuthorization string
	ForgejoCIActor       string
	ForgejoCIContext     string
	ForgejoWebhookSecret string
}

func LoadControlPlane() (ControlPlane, error) {
	config := ControlPlane{
		ListenAddr:           os.Getenv("AP_LISTEN_ADDR"),
		DatabaseURL:          os.Getenv("AP_DATABASE_URL"),
		AdminToken:           os.Getenv("AP_ADMIN_TOKEN"),
		WorkerToken:          os.Getenv("AP_WORKER_TOKEN"),
		IntegrationToken:     os.Getenv("AP_INTEGRATION_TOKEN"),
		ForgejoURL:           os.Getenv("AP_FORGEJO_URL"),
		ForgejoAuthorization: os.Getenv("AP_FORGEJO_AUTHORIZATION"),
		ForgejoCIActor:       os.Getenv("AP_FORGEJO_CI_ACTOR"),
		ForgejoCIContext:     os.Getenv("AP_FORGEJO_CI_CONTEXT"),
		ForgejoWebhookSecret: os.Getenv("AP_FORGEJO_WEBHOOK_SECRET"),
	}
	if config.ListenAddr == "" {
		config.ListenAddr = "127.0.0.1:8080"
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
	if c.AdminToken == "" || c.WorkerToken == "" {
		return errors.New("AP_ADMIN_TOKEN and AP_WORKER_TOKEN: required")
	}
	if c.AdminToken == c.WorkerToken || (c.IntegrationToken != "" && (c.AdminToken == c.IntegrationToken || c.WorkerToken == c.IntegrationToken)) {
		return errors.New("API tokens must be distinct")
	}
	parsed, err := url.Parse(c.DatabaseURL)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") || parsed.Hostname() == "" {
		return errors.New("AP_DATABASE_URL: expected postgres or postgresql URL with host")
	}
	return nil
}
