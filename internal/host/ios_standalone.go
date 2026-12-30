package host

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"

	"anyremote/internal/protocol"
)

//go:embed touch_icon.png
var touchIconPNG []byte

func (s *Server) checkMobilePIN(r *http.Request) bool {
	got := strings.TrimSpace(r.Header.Get("X-SnowRemote-PIN"))
	if got == "" {
		got = strings.TrimSpace(r.URL.Query().Get("pin"))
	}
	return s.auth.CheckPairingCode(got)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) registerMobileStandaloneRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/apple-touch-icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(touchIconPNG)
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(touchIconPNG)
	})

	mux.HandleFunc("/api/mobile/verify", func(w http.ResponseWriter, r *http.Request) {
		if !s.checkMobilePIN(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "配对口令错误"})
			return
		}
		writeJSON(w, http.StatusOK, s.HostInfo())
	})

	mux.HandleFunc("/api/mobile/unlock", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !s.checkMobilePIN(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		var body struct {
			Password   string `json:"password"`
			VerifyOnly bool   `json:"verify_only"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		res := s.UnlockWithPassword(body.Password, body.VerifyOnly)
		if !body.VerifyOnly && res.Success {
			s.broadcastEnvelope(protocol.MsgStateSnapshot, s.Snapshot())
		}
		writeJSON(w, http.StatusOK, res)
	})
}
