package api

// Sensor-reading engine endpoints. The engine mimics physical probes: it
// generates random temperature/humidity readings for a shipment at a selectable
// interval (10s / 30s / 60s) and commits EVERY reading to the Fabric ledger via
// PostStageData — the same path a real sensor integration would use.
//
//   GET  /api/onchain/sensor-sim/status              status of all streams
//   POST /api/onchain/sensor-sim/{shipmentId}/start  start/reconfigure a stream
//   POST /api/onchain/sensor-sim/{shipmentId}/stop   stop a stream

import (
	"encoding/json"
	"net/http"

	"github.com/ajna/coldchain/backend/internal/sensor"
	"github.com/go-chi/chi/v5"
)

// handleSensorSimStart begins (or reconfigures) the simulated sensor stream for a
// shipment. Body (all optional): {intervalSec: 10|30|60, sensorId, stage,
// baseTempC, noiseC, baseHumidity}.
func (s *Server) handleSensorSimStart(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "shipmentId")
	var cfg sensor.Config
	_ = json.NewDecoder(r.Body).Decode(&cfg) // empty body = defaults
	st, err := s.engine.Start(id, cfg)
	if err != nil {
		mapLedgerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleSensorSimStop(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "shipmentId")
	s.engine.Stop(id)
	writeJSON(w, http.StatusOK, map[string]interface{}{"shipmentId": id, "running": false})
}

func (s *Server) handleSensorSimStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.engine.StatusAll())
}
