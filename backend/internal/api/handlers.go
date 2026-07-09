package api

import (
	"encoding/json"
	"net/http"
	"strings"
)

// ---- response helpers ------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRaw(w http.ResponseWriter, raw json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func httpError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// mapLedgerErr picks an HTTP status for a chaincode/gateway error by inspecting
// the chaincode's error message (the chaincode is the source of truth for RBAC
// and existence checks).
func mapLedgerErr(w http.ResponseWriter, err error) {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "does not exist"):
		httpError(w, http.StatusNotFound, msg)
	case strings.Contains(msg, "access denied") || strings.Contains(msg, "forbidden"):
		httpError(w, http.StatusForbidden, msg)
	default:
		httpError(w, http.StatusBadRequest, msg)
	}
}

// ---- handlers --------------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok", "ledger": s.led.Mode(),
	})
}
