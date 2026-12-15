package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/spanditime/agent-platform/internal/config"
)

func (a *api) loopbackSettingsAvailable() bool {
	listen := a.cfg.ListenAddr
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	host, _, err := net.SplitHostPort(listen)
	return err == nil && host == "127.0.0.1"
}

func (a *api) getChatGPTKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !a.loopbackSettingsAvailable() {
		writeError(w, 503, "loopback_settings_required")
		return
	}
	source := "none"
	if a.cfg.ChatGPTCredentialKey != "" {
		source = "environment"
	} else if a.cfg.ChatGPTKeyFile != "" {
		source = "control-plane"
	}
	_, err := a.credentialKey()
	writeJSON(w, 200, map[string]any{"configured": err == nil, "source": source})
}

func (a *api) setChatGPTKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !a.loopbackSettingsAvailable() || a.cfg.ChatGPTKeyFile == "" {
		writeError(w, 503, "key_file_unavailable")
		return
	}
	if a.cfg.ChatGPTCredentialKey != "" {
		writeError(w, 409, "key_managed_by_environment")
		return
	}
	if _, err := os.Lstat(a.cfg.ChatGPTKeyFile); err == nil {
		writeError(w, 409, "key_already_configured")
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		writeError(w, 500, "key_file_unavailable")
		return
	}
	var in struct {
		Action string `json:"action"`
		Key    string `json:"key"`
	}
	if readJSON(w, r, &in) != nil {
		writeError(w, 400, "invalid_key_request")
		return
	}
	var key []byte
	switch in.Action {
	case "generate":
		if in.Key != "" {
			writeError(w, 400, "invalid_key_request")
			return
		}
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			writeError(w, 500, "key_generation_failed")
			return
		}
	case "import":
		if a.credentialCollision(strings.TrimSpace(in.Key)) {
			writeError(w, 400, "credential_purpose_collision")
			return
		}
		var err error
		key, err = base64.StdEncoding.DecodeString(strings.TrimSpace(in.Key))
		if err != nil || len(key) != 32 {
			writeError(w, 400, "invalid_credential_key")
			return
		}
	default:
		writeError(w, 400, "invalid_key_request")
		return
	}
	var ciphertext []byte
	err := a.db.QueryRow(r.Context(), `SELECT token_ciphertext FROM chatgpt_connections WHERE id='default' AND connected=true`).Scan(&ciphertext)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 500, "storage_error")
		return
	}
	if err == nil {
		if in.Action != "import" {
			writeError(w, 409, "existing_connection_requires_key_import")
			return
		}
		candidate := &api{cfg: config.ControlPlane{ChatGPTCredentialKey: base64.StdEncoding.EncodeToString(key)}}
		if _, err = candidate.openTokens(ciphertext); err != nil {
			writeError(w, 400, "key_does_not_unlock_connection")
			return
		}
	}
	rows, providerErr := a.db.Query(r.Context(), `SELECT id,key_ciphertext FROM api_providers`)
	if providerErr != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var providerCiphertext []byte
		if rows.Scan(&id, &providerCiphertext) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		if in.Action != "import" {
			writeError(w, 409, "existing_connection_requires_key_import")
			return
		}
		candidate := &api{cfg: config.ControlPlane{ChatGPTCredentialKey: base64.StdEncoding.EncodeToString(key)}}
		if _, checkErr := candidate.openAPIKey(id, providerCiphertext); checkErr != nil {
			writeError(w, 400, "key_does_not_unlock_connection")
			return
		}
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err := writeCredentialKeyFile(a.cfg.ChatGPTKeyFile, base64.StdEncoding.EncodeToString(key)); err != nil {
		if errors.Is(err, os.ErrExist) {
			writeError(w, 409, "key_already_configured")
		} else {
			writeError(w, 500, "key_file_unavailable")
		}
		return
	}
	a.auditRequest(r, "credential_key.configure", in.Action)
	writeJSON(w, 201, map[string]any{"configured": true, "source": "control-plane"})
}

func writeCredentialKeyFile(path, encoded string) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("private key directory required")
	}
	temp, err := os.CreateTemp(directory, ".chatgpt-key-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err = temp.Chmod(0600); err != nil {
		temp.Close()
		return err
	}
	if _, err = temp.WriteString(encoded + "\n"); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	return os.Link(temp.Name(), path)
}
