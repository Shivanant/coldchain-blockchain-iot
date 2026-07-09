package api

// This file implements the "direct-to-chain" API set requested by the client:
// shipment and per-stage sensor data are written STRAIGHT to the blockchain with
// NO off-chain database copy, so the ledger is the single source of truth (data
// integrity by design). It is intentionally separate from the batch-anchoring
// flow in handlers.go, which keeps raw readings off-chain in SQLite.
//
//   GET  /api/onchain/stage-schema                                S1..S5 reference (expected attributes)
//   GET  /api/onchain/shipments                                   list every on-chain shipment
//   POST /api/onchain/shipments                                   register shipment (shipmentId + sensorId + S1 attrs)
//   GET  /api/onchain/shipments/{shipmentId}?sensorId=...         fetch shipment
//   GET  /api/onchain/shipments/{shipmentId}/history              on-chain provenance (version history)
//   POST /api/onchain/stage-data                                  post a stage (flat body: shipmentId+sensorId+stage+attributes)
//   POST /api/onchain/shipments/{shipmentId}/stages/{stage}       post a stage (RESTful; shipmentId/stage in the path)
//   GET  /api/onchain/shipments/{shipmentId}/stages/{stage}       fetch one stage's data
//   GET  /api/onchain/shipments/{shipmentId}/stages              fetch all stages
//
// All stored timestamps (createdAt/updatedAt) are set server-side in UTC/GMT
// (RFC3339 with 'Z'). The frontend converts them to local time only for display.

import (
	"encoding/json"
	"net/http"

	"github.com/ajna/coldchain/backend/internal/ledger"
	"github.com/go-chi/chi/v5"
)

type postShipmentReq struct {
	ShipmentID  string                 `json:"shipmentId"`
	SensorID    string                 `json:"sensorId"`
	Description string                 `json:"description,omitempty"`
	Attributes  map[string]interface{} `json:"attributes,omitempty"` // optional S1 params
}

// handlePostShipmentOnchain writes a new shipment (shipmentId + sensorId + optional
// S1 attributes) directly to the ledger. Nothing is stored in the off-chain DB.
func (s *Server) handlePostShipmentOnchain(w http.ResponseWriter, r *http.Request) {
	var req postShipmentReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.ShipmentID == "" {
		httpError(w, http.StatusBadRequest, "shipmentId is required")
		return
	}
	if req.SensorID == "" {
		httpError(w, http.StatusBadRequest, "sensorId is required")
		return
	}
	raw, err := s.led.PostShipment(effRole(r, "seller"), req.ShipmentID, req.SensorID, req.Description, req.Attributes)
	if err != nil {
		mapLedgerErr(w, err)
		return
	}
	s.hub.Broadcast("shipmentPosted", raw)
	writeRaw(w, raw)
}

// handleGetShipmentOnchain fetches a shipment by shipmentId; an optional sensorId
// query param is validated against the registered sensor.
func (s *Server) handleGetShipmentOnchain(w http.ResponseWriter, r *http.Request) {
	shipmentID := chi.URLParam(r, "shipmentId")
	sensorID := r.URL.Query().Get("sensorId")
	raw, err := s.led.GetSensorShipment(shipmentID, sensorID)
	if err != nil {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	writeRaw(w, raw)
}

// handleListShipmentsOnchain returns every registered shipment from the ledger.
func (s *Server) handleListShipmentsOnchain(w http.ResponseWriter, r *http.Request) {
	raw, err := s.led.GetAllSensorShipments()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeRaw(w, raw)
}

// handleShipmentHistoryOnchain returns a shipment's full on-chain version history.
func (s *Server) handleShipmentHistoryOnchain(w http.ResponseWriter, r *http.Request) {
	raw, err := s.led.GetSensorShipmentHistory(chi.URLParam(r, "shipmentId"))
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeRaw(w, raw)
}

type postStageReq struct {
	ShipmentID string                 `json:"shipmentId,omitempty"` // used by the flat endpoint; path wins on the nested one
	Stage      string                 `json:"stage,omitempty"`      // used by the flat endpoint; path wins on the nested one
	SensorID   string                 `json:"sensorId,omitempty"`
	Attributes map[string]interface{} `json:"attributes,omitempty"` // per-stage params (S1..S5)
	Readings   []ledger.StageReading  `json:"readings,omitempty"`   // optional raw sensor samples
}

// handlePostStageData posts a stage via the RESTful path (shipmentId + stage in the URL).
func (s *Server) handlePostStageData(w http.ResponseWriter, r *http.Request) {
	var req postStageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid body")
		return
	}
	s.postStage(w, r, chi.URLParam(r, "shipmentId"), chi.URLParam(r, "stage"), req)
}

// handlePostStageDataFlat posts a stage via a single flat JSON body carrying
// shipmentId, sensorId, stage and attributes — matching "send shipmentId and
// sensorId with each stage" from the data provider.
func (s *Server) handlePostStageDataFlat(w http.ResponseWriter, r *http.Request) {
	var req postStageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid body")
		return
	}
	s.postStage(w, r, req.ShipmentID, req.Stage, req)
}

// postStage is the shared core for both stage-post endpoints. shipmentId/stage may
// come from the path or the body; the timestamp is set server-side in the chaincode.
func (s *Server) postStage(w http.ResponseWriter, r *http.Request, shipmentID, stage string, req postStageReq) {
	if shipmentID == "" {
		httpError(w, http.StatusBadRequest, "shipmentId is required")
		return
	}
	if stage == "" {
		httpError(w, http.StatusBadRequest, "stage is required")
		return
	}
	if len(req.Attributes) == 0 && len(req.Readings) == 0 {
		httpError(w, http.StatusBadRequest, "provide attributes and/or readings for the stage")
		return
	}
	raw, err := s.led.PostStageData(effRole(r, "shipper"), ledger.StageDataArgs{
		ShipmentID: shipmentID,
		Stage:      stage,
		SensorID:   req.SensorID,
		Attributes: req.Attributes,
		Readings:   req.Readings,
	})
	if err != nil {
		mapLedgerErr(w, err)
		return
	}
	s.hub.Broadcast("stageUpdate", raw)
	writeRaw(w, raw)
}

// handleGetStageData returns the accumulated sensor data for one stage.
func (s *Server) handleGetStageData(w http.ResponseWriter, r *http.Request) {
	shipmentID := chi.URLParam(r, "shipmentId")
	stage := chi.URLParam(r, "stage")
	raw, err := s.led.GetStageData(shipmentID, stage)
	if err != nil {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	writeRaw(w, raw)
}

// handleGetAllStageData returns every stage's data for a shipment.
func (s *Server) handleGetAllStageData(w http.ResponseWriter, r *http.Request) {
	shipmentID := chi.URLParam(r, "shipmentId")
	raw, err := s.led.GetAllStageData(shipmentID)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeRaw(w, raw)
}

// stageSchema documents the S1..S5 supply-chain stages and the attribute keys each
// one is expected to carry (derived from the data provider's stage diagram). It is
// a REFERENCE only — the API accepts any stage name and any attribute keys, so when
// the final request JSON lands it works with no code change. Keys are camelCase.
var stageSchema = []map[string]interface{}{
	{"stage": "S1", "title": "Production order / shipment start",
		"description": "A production order initiates a shipment unit with a unique ID. START of the smart contract.",
		"attributes":  []string{"shipmentId", "prodId", "location", "producerId", "prodStartDate", "expProdEndDate", "volume"}},
	{"stage": "S2", "title": "Produced / ready for sale",
		"description": "Plants cultivated / products produced. On completion the 'ready for sale' transition is recorded.",
		"attributes":  []string{"alerts", "prodEndDate", "fairTradeProof", "organicProduction", "sustainableMaterial"}},
	{"stage": "S3", "title": "Independent quality control",
		"description": "Independent QC instance. Transition recorded if 85% of the order fulfils requirements.",
		"attributes":  []string{"date", "controlInstanceId", "percentAchieved"}},
	{"stage": "S4", "title": "QR-marked & packaged",
		"description": "Products individually marked with a QR code and packaged.",
		"attributes":  []string{"date", "sustainablePackaging"}},
	{"stage": "S5", "title": "Shipped to retail",
		"description": "Loaded and shipped to the retail outlet; recorded once received on time, budget and quality (W1).",
		"attributes":  []string{"transitStartDate", "expArrivalDate", "receiver", "origin", "destination", "alerts"}},
}

// handleStageSchema returns the S1..S5 reference so the UI can build stage forms.
func (s *Server) handleStageSchema(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"note":   "Reference only — the API accepts any stage name and any attribute keys. Timestamps are stored server-side in UTC/GMT.",
		"stages": stageSchema,
	})
}
