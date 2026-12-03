package main

import (
	"embed"
	"net/http"
)

//go:embed web/chatgpt-settings.html web/chatgpt-settings.js
var chatGPTSettingsAssets embed.FS

func (a *api) chatGPTSettingsPage(w http.ResponseWriter, r *http.Request) {
	a.serveChatGPTSettingsAsset(w, r, "web/chatgpt-settings.html", "text/html; charset=utf-8")
}

func (a *api) chatGPTSettingsScript(w http.ResponseWriter, r *http.Request) {
	a.serveChatGPTSettingsAsset(w, r, "web/chatgpt-settings.js", "text/javascript; charset=utf-8")
}

func (a *api) serveChatGPTSettingsAsset(w http.ResponseWriter, _ *http.Request, name, contentType string) {
	if !a.loopbackSettingsAvailable() {
		writeError(w, 404, "not_found")
		return
	}
	data, err := chatGPTSettingsAssets.ReadFile(name)
	if err != nil {
		writeError(w, 500, "settings_unavailable")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	_, _ = w.Write(data)
}
