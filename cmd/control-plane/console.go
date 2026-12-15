package main

import (
	"embed"
	"net/http"
)

//go:embed web/console.html web/console.js
var consoleAssets embed.FS

func (a *api) consolePage(w http.ResponseWriter, r *http.Request) {
	a.serveConsoleAsset(w, "web/console.html", "text/html; charset=utf-8")
}

func (a *api) consoleScript(w http.ResponseWriter, r *http.Request) {
	a.serveConsoleAsset(w, "web/console.js", "text/javascript; charset=utf-8")
}

func (a *api) serveConsoleAsset(w http.ResponseWriter, name, contentType string) {
	data, err := consoleAssets.ReadFile(name)
	if err != nil {
		writeError(w, 500, "console_unavailable")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	_, _ = w.Write(data)
}
