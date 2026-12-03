package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
)

// forgejoEvent records authenticated deliveries. Payload claims never update gate state.
func (a *api) forgejoEvent(w http.ResponseWriter, r *http.Request) {
	if a.cfg.ForgejoWebhookSecret == "" {
		writeError(w, 503, "webhook_unavailable")
		return
	}
	id := r.Header.Get("X-Forgejo-Delivery")
	if id == "" || len(id) > 200 {
		writeError(w, 400, "invalid_event_id")
		return
	}
	provided, err := hex.DecodeString(r.Header.Get("X-Forgejo-Signature"))
	if err != nil || len(provided) != sha256.Size {
		writeError(w, 401, "invalid_signature")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil || !json.Valid(body) {
		writeError(w, 400, "invalid_payload")
		return
	}
	mac := hmac.New(sha256.New, []byte(a.cfg.ForgejoWebhookSecret))
	_, _ = mac.Write(body)
	if !hmac.Equal(provided, mac.Sum(nil)) {
		writeError(w, 401, "invalid_signature")
		return
	}
	_, err = a.db.Exec(r.Context(), `INSERT INTO event_inbox(source,event_id,payload) VALUES('forgejo',$1,$2)`, id, body)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			writeJSON(w, 200, map[string]string{"status": "duplicate"})
			return
		}
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 201, map[string]string{"status": "recorded"})
}
