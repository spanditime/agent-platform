package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
)

const maxInferenceRequests = 100

func (a *api) proxyInference(w http.ResponseWriter, r *http.Request) {
	listen := a.cfg.ListenAddr
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil || host != "127.0.0.1" {
		writeError(w, 503, "fixture_loopback_required")
		return
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || len(auth) != len("Bearer ")+64 {
		writeError(w, 401, "unauthorized")
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeError(w, 400, "invalid_inference_request")
		return
	}
	hash := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
	var model, providerID string
	var connectionRevision int64
	err = a.db.QueryRow(r.Context(), `UPDATE attempts a SET inference_count=inference_count+1 FROM leases l,workers w WHERE a.id=$1 AND a.inference_token_hash=$2 AND a.state='running' AND a.inference_count<$3 AND l.attempt_id=a.id AND l.expires_at>now() AND w.id=a.worker_id AND w.state<>'revoked' RETURNING a.model_slug,a.provider_id,a.connection_revision`, r.PathValue("id"), hash[:], maxInferenceRequests).Scan(&model, &providerID, &connectionRevision)
	if err != nil {
		writeError(w, 403, "inference_grant_unavailable")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 2<<20+1))
	if err != nil || len(data) > 2<<20 {
		writeError(w, 413, "inference_request_too_large")
		return
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(data, &body) != nil || body == nil {
		writeError(w, 400, "invalid_inference_request")
		return
	}
	modelJSON, _ := json.Marshal(model)
	body["model"] = modelJSON
	body["stream"] = json.RawMessage("true")
	responseAPI := strings.HasSuffix(r.URL.Path, "/responses")
	if providerID == "chatgpt" && !responseAPI {
		writeError(w, 400, "unsupported_inference_protocol")
		return
	}
	if responseAPI {
		body["store"] = json.RawMessage("false")
	}
	if !responseAPI {
		delete(body, "store")
	}
	data, err = json.Marshal(body)
	if err != nil {
		writeError(w, 400, "invalid_inference_request")
		return
	}
	var upstreamURL, accessToken string
	if providerID == "chatgpt" {
		accessToken, _, err = a.freshChatGPTToken(r.Context())
		upstreamURL = a.cfg.ChatGPTInferenceURL
		if upstreamURL == "" {
			upstreamURL = "https://api.openai.com/v1/responses"
		}
	} else {
		upstreamURL, accessToken, err = a.apiProviderCredential(r.Context(), providerID, connectionRevision)
		if !responseAPI {
			upstreamURL = strings.TrimSuffix(upstreamURL, "/responses") + "/chat/completions"
		}
	}
	if err != nil {
		writeError(w, 503, "provider_connection_unavailable")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, upstreamURL, bytes.NewReader(data))
	if err != nil {
		writeError(w, 500, "inference_proxy_error")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := a.oauthHTTP.Do(req)
	if err != nil {
		writeError(w, 502, "inference_upstream_unavailable")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			writeError(w, 503, "chatgpt_permission_unavailable")
			return
		}
		if resp.StatusCode == 429 {
			writeError(w, 429, "chatgpt_usage_limit")
			return
		}
		writeError(w, 502, "inference_upstream_error")
		return
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		writeError(w, 502, "invalid_upstream_stream")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	flusher, ok := w.(http.Flusher)
	if !ok {
		_, _ = io.Copy(w, resp.Body)
		return
	}
	buffer := make([]byte, 16*1024)
	for {
		n, readErr := resp.Body.Read(buffer)
		if n > 0 {
			if _, err = w.Write(buffer[:n]); err != nil {
				return
			}
			flusher.Flush()
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return
			}
			return
		}
	}
}
