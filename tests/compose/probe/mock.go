package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
)

func runMockInference() {
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = "0.0.0.0:8080"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","service":"mock-inference"}`))
	})
	mux.HandleFunc("POST /v1/chat/completions", mockChatCompletion)
	mux.HandleFunc("POST /chat/completions", mockChatCompletion)
	mux.HandleFunc("POST /v1/responses", mockResponse)
	mux.HandleFunc("POST /responses", mockResponse)
	fmt.Fprintf(os.Stderr, "mock-inference listening on %s\n", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		fmt.Fprintf(os.Stderr, "mock-inference failed: %v\n", err)
		os.Exit(1)
	}
}

func mockModel(r *http.Request) string {
	var request map[string]any
	_ = json.NewDecoder(r.Body).Decode(&request)
	model, _ := request["model"].(string)
	if model == "" {
		model = "probe-model"
	}
	return model
}

func mockChatCompletion(w http.ResponseWriter, r *http.Request) {
	model := mockModel(r)
	if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: %s\n\n", `{"id":"chatcmpl-probe","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"probe mock response"},"finish_reason":"stop"}]}`)
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "chatcmpl-probe", "object": "chat.completion", "model": model,
		"choices": []map[string]any{{"index": 0, "message": map[string]string{"role": "assistant", "content": "probe mock response"}, "finish_reason": "stop"}},
	})
}

func mockResponse(w http.ResponseWriter, r *http.Request) {
	model := mockModel(r)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "resp_probe", "object": "response", "model": model, "status": "completed",
		"output": []map[string]any{{"type": "message", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": "probe mock response"}}}},
	})
}
