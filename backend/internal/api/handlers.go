package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/ajna/coldchain/backend/internal/batch"
	"github.com/ajna/coldchain/backend/internal/ledger"
	"github.com/ajna/coldchain/backend/internal/sim"
	"github.com/ajna/coldchain/backend/internal/store"
	"github.com/go-chi/chi/v5"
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

// mapLedgerErr picks an HTTP status for a ledger/chaincode error.
func mapLedgerErr(w http.ResponseWriter, err error) {
	if errors.Is(err, ledger.ErrForbidden) {
		httpError(w, http.StatusForbidden, err.Error())
		return
	}
	httpError(w, http.StatusBadRequest, err.Error())
}

// ---- handlers --------------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok", "ledger": s.led.Mode(), "anchorMode": s.cfg.AnchorMode,
	})
}

type createShipmentReq struct {
	ID          string  `json:"id"`
	Description string  `json:"description"`
	MinTempC    float64 `json:"minTempC"`
	MaxTempC    float64 `json:"maxTempC"`
	Custodian   string  `json:"custodian"`
}

func (s *Server) handleCreateShipment(w http.ResponseWriter, r *http.Request) {
	var req createShipmentReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.ID == "" {
		httpError(w, http.StatusBadRequest, "id is required")
		return
	}
	if req.Custodian == "" {
		req.Custodian = "seller"
	}
	if err := s.led.CreateShipment(effRole(r, "seller"), req.ID, req.Description, req.MinTempC, req.MaxTempC, req.Custodian); err != nil {
		mapLedgerErr(w, err)
		return
	}
	raw, err := s.led.QueryShipment(req.ID)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.Broadcast("shipmentUpdate", raw)
	writeRaw(w, raw)
}

type ingestReq struct {
	ShipmentID string  `json:"shipmentId"`
	DeviceID   string  `json:"deviceId"`
	TempC      float64 `json:"tempC"`
	Ts         string  `json:"ts"`
}

// handleIngestReading is the ESP32 endpoint (device-token authenticated).
func (s *Server) handleIngestReading(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Device-Token") != s.cfg.DeviceToken {
		httpError(w, http.StatusUnauthorized, "invalid device token")
		return
	}
	var req ingestReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.ShipmentID == "" {
		httpError(w, http.StatusBadRequest, "shipmentId is required")
		return
	}
	if req.DeviceID == "" {
		req.DeviceID = "unknown-device"
	}
	rd, err := s.store.Insert(req.ShipmentID, req.DeviceID, req.TempC, req.Ts)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Buffer for on-chain anchoring + live push.
	s.batcher.AddReading(req.ShipmentID, req.DeviceID, req.TempC, rd.Ts)
	writeJSON(w, http.StatusAccepted, map[string]interface{}{"accepted": true, "id": rd.ID})
}

type transferReq struct {
	ToParty string `json:"toParty"`
}

func (s *Server) handleTransfer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req transferReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ToParty == "" {
		httpError(w, http.StatusBadRequest, "toParty is required")
		return
	}
	if err := s.led.TransferCustody(effRole(r, "shipper"), id, req.ToParty); err != nil {
		mapLedgerErr(w, err)
		return
	}
	raw, _ := s.led.QueryShipment(id)
	s.hub.Broadcast("shipmentUpdate", raw)
	writeRaw(w, raw)
}

func (s *Server) handleDeliver(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.led.DeliverShipment(effRole(r, "seller"), id); err != nil {
		mapLedgerErr(w, err)
		return
	}
	raw, _ := s.led.QueryShipment(id)
	s.hub.Broadcast("shipmentUpdate", raw)
	writeRaw(w, raw)
}

func (s *Server) handleGetShipment(w http.ResponseWriter, r *http.Request) {
	raw, err := s.led.QueryShipment(chi.URLParam(r, "id"))
	if err != nil {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	writeRaw(w, raw)
}

func (s *Server) handleListShipments(w http.ResponseWriter, r *http.Request) {
	raw, err := s.led.QueryAllShipments()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeRaw(w, raw)
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	raw, err := s.led.GetShipmentHistory(chi.URLParam(r, "id"))
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeRaw(w, raw)
}

func (s *Server) handleBatches(w http.ResponseWriter, r *http.Request) {
	raw, err := s.led.GetShipmentBatches(chi.URLParam(r, "id"))
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeRaw(w, raw)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	raw, err := s.led.GetShipmentEvents(chi.URLParam(r, "id"))
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeRaw(w, raw)
}

// ---- data simulation -------------------------------------------------------

// handleSimStart begins (or reconfigures) a fake sensor stream for a shipment.
func (s *Server) handleSimStart(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.led.QueryShipment(id); err != nil {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	var cfg sim.Config
	_ = json.NewDecoder(r.Body).Decode(&cfg) // empty body = defaults
	st := s.sim.Start(id, cfg)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleSimStop(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	s.sim.Stop(id)
	writeJSON(w, http.StatusOK, map[string]interface{}{"shipmentId": id, "running": false})
}

type spikeReq struct {
	TempC    float64 `json:"tempC"`
	Count    int     `json:"count"`
	DeviceID string  `json:"deviceId"`
}

// handleSimSpike injects out-of-range (or any) readings immediately.
func (s *Server) handleSimSpike(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.led.QueryShipment(id); err != nil {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	var req spikeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.TempC == 0 {
		req.TempC = 45 // default: obvious breach above a 25-40 range
	}
	n := s.sim.Spike(id, req.DeviceID, req.TempC, req.Count)
	writeJSON(w, http.StatusOK, map[string]interface{}{"injected": n, "tempC": req.TempC})
}

func (s *Server) handleSimStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.sim.StatusAll())
}

// handleAnchorFiltered — demo "upload filtered data to blockchain" button.
// Pulls the shipment's off-chain readings, applies the filter (readings OUTSIDE
// the allowed range, i.e. breach data), groups them per sensor, and anchors each
// group on-chain as a batch (hash + stats + deviceId).
func (s *Server) handleAnchorFiltered(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	// Allowed range comes from the chain itself.
	rawSh, err := s.led.QueryShipment(id)
	if err != nil {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	var sh ledger.Shipment
	if err := json.Unmarshal(rawSh, &sh); err != nil {
		httpError(w, http.StatusInternalServerError, "bad shipment state: "+err.Error())
		return
	}

	// FILTER: out-of-range readings that have NOT been uploaded yet.
	readings, err := s.store.ListOutOfRangeUnanchored(id, sh.MinTempC, sh.MaxTempC)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(readings) == 0 {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"filteredCount": 0,
			"anchored":      []interface{}{},
			"message":       "no NEW out-of-range (breach) readings — everything is already on-chain",
		})
		return
	}

	// Group per sensor, remembering the row ids so we can mark them anchored.
	type group struct {
		pts []batch.Point
		ids []int64
	}
	filtered := map[string]*group{}
	for _, rd := range readings {
		g := filtered[rd.DeviceID]
		if g == nil {
			g = &group{}
			filtered[rd.DeviceID] = g
		}
		g.pts = append(g.pts, batch.Point{TempC: rd.TempC, Ts: rd.Ts})
		g.ids = append(g.ids, rd.ID)
	}

	var anchored []map[string]interface{}
	for dev, g := range filtered {
		sum, aerr := s.batcher.AnchorPoints(id, dev, g.pts)
		if aerr != nil {
			httpError(w, http.StatusBadGateway, "anchor failed for sensor "+dev+": "+aerr.Error())
			return
		}
		if err := s.store.MarkAnchored(g.ids); err != nil {
			httpError(w, http.StatusInternalServerError, "anchored on-chain but failed to mark locally: "+err.Error())
			return
		}
		if sum != nil {
			anchored = append(anchored, sum)
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"filteredCount": len(readings),
		"anchored":      anchored,
		"message":       "filtered (breach) data anchored on the blockchain",
	})
}

// handleChainData — demo "fetch data from blockchain" button. Returns everything
// the ledger knows about a shipment, read directly from the chain.
func (s *Server) handleChainData(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sh, err := s.led.QueryShipment(id)
	if err != nil {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	batches, _ := s.led.GetShipmentBatches(id)
	events, _ := s.led.GetShipmentEvents(id)
	history, _ := s.led.GetShipmentHistory(id)
	writeJSON(w, http.StatusOK, map[string]json.RawMessage{
		"shipment": sh,
		"batches":  batches,
		"events":   events,
		"history":  history,
	})
}

func (s *Server) handleReadings(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	readings, err := s.store.ListByShipment(id, 1000)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if readings == nil {
		readings = []store.Reading{}
	}
	writeJSON(w, http.StatusOK, readings)
}
