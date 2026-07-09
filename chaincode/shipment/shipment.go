// Package main implements the "shipment" chaincode: supply-chain provenance for
// shipments and their per-stage (S1..S5) sensor data, written DIRECTLY on-chain —
// there is no off-chain database anywhere in the flow, so the ledger is the single
// source of truth end to end.
//
// Roles (carried as an ABAC certificate attribute "role"):
//
//	seller  - registers shipments, posts stage data
//	shipper - posts stage / sensor data
//	user    - read-only: query state, stages, provenance history
package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/hyperledger/fabric-contract-api-go/contractapi"
)

// ---- Roles -----------------------------------------------------------------

const (
	RoleSeller  = "seller"
	RoleShipper = "shipper"
	RoleUser    = "user"
)

// ---- Object types (composite-key namespaces) -------------------------------

const (
	objSensorShipment = "sensorShipment"
	objStageData      = "stageData"
)

// ---- Domain types ----------------------------------------------------------

// SensorShipment is a shipment registered on-chain and bound to a sensor.
// Attributes carries the free-form S1 params (prodId, location, producerId,
// prodStartDate, expProdEndDate, volume, ...) — kept flexible because the exact
// request JSON is still being finalised by the data provider.
type SensorShipment struct {
	DocType      string                 `json:"docType"`
	ShipmentID   string                 `json:"shipmentId"`
	SensorID     string                 `json:"sensorId"`
	Description  string                 `json:"description,omitempty" metadata:",optional"`
	Attributes   map[string]interface{} `json:"attributes"` // S1 params (flexible)
	Status       string                 `json:"status"`     // REGISTERED | IN_TRANSIT | COMPLETE
	CurrentStage string                 `json:"currentStage,omitempty" metadata:",optional"`
	StageCount   int                    `json:"stageCount"` // number of distinct stages with data
	CreatedAt    string                 `json:"createdAt"`  // UTC / GMT (RFC3339), server-set
	UpdatedAt    string                 `json:"updatedAt"`  // UTC / GMT (RFC3339), server-set
}

// StageReading is one raw sensor sample recorded within a stage (e.g. from a
// temperature/humidity probe).
type StageReading struct {
	SensorID string  `json:"sensorId,omitempty" metadata:",optional"`
	TempC    float64 `json:"tempC"`
	Humidity float64 `json:"humidity,omitempty" metadata:",optional"`
	Ts       string  `json:"ts"`
}

// StageData is the on-chain record for one (shipment, stage). Attributes holds the
// stage-specific params (S1..S5 from the supply-chain flow); Readings holds raw
// sensor samples. Re-posting the same stage MERGES attributes (new keys win) and
// APPENDS readings. Timestamps are server-set in UTC/GMT.
type StageData struct {
	DocType    string                 `json:"docType"`
	ShipmentID string                 `json:"shipmentId"`
	Stage      string                 `json:"stage"`
	SensorID   string                 `json:"sensorId"`
	Attributes map[string]interface{} `json:"attributes"`                              // per-stage params (S1..S5)
	Readings   []StageReading         `json:"readings,omitempty" metadata:",optional"` // raw sensor samples
	Count      int                    `json:"count,omitempty" metadata:",optional"`
	MinTempC   float64                `json:"minTempC,omitempty" metadata:",optional"`
	MaxTempC   float64                `json:"maxTempC,omitempty" metadata:",optional"`
	AvgTempC   float64                `json:"avgTempC,omitempty" metadata:",optional"`
	FirstTs    string                 `json:"firstTs,omitempty" metadata:",optional"`
	LastTs     string                 `json:"lastTs,omitempty" metadata:",optional"`
	CreatedAt  string                 `json:"createdAt"` // UTC / GMT (RFC3339), server-set
	UpdatedAt  string                 `json:"updatedAt"` // UTC / GMT (RFC3339), server-set
}

// HistoryEntry is one version of a shipment's state from the ledger history —
// the immutable provenance trail Fabric keeps for every key.
type HistoryEntry struct {
	TxID      string          `json:"txId"`
	Timestamp string          `json:"timestamp"`
	IsDelete  bool            `json:"isDelete"`
	Value     *SensorShipment `json:"value" metadata:",optional"`
}

// SmartContract provides functions for managing shipments and stage data.
type SmartContract struct {
	contractapi.Contract
}

// ---- Helpers ---------------------------------------------------------------

// txTime returns the deterministic transaction timestamp in UTC/GMT. NEVER use
// time.Now() in chaincode: every endorsing peer must compute identical state.
func txTime(ctx contractapi.TransactionContextInterface) string {
	ts, err := ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return ""
	}
	return time.Unix(ts.Seconds, int64(ts.Nanos)).UTC().Format(time.RFC3339)
}

// callerRole reads the "role" attribute from the invoker's certificate.
func callerRole(ctx contractapi.TransactionContextInterface) (string, error) {
	role, ok, err := ctx.GetClientIdentity().GetAttributeValue("role")
	if err != nil {
		return "", fmt.Errorf("failed to read client identity: %w", err)
	}
	if !ok || role == "" {
		return "", fmt.Errorf("caller certificate has no 'role' attribute")
	}
	return role, nil
}

// requireRole enforces that the caller holds one of the allowed roles.
func requireRole(ctx contractapi.TransactionContextInterface, allowed ...string) (string, error) {
	role, err := callerRole(ctx)
	if err != nil {
		return "", err
	}
	for _, a := range allowed {
		if role == a {
			return role, nil
		}
	}
	return "", fmt.Errorf("access denied: role %q is not permitted (need one of %v)", role, allowed)
}

func (s *SmartContract) sensorShipmentKey(ctx contractapi.TransactionContextInterface, id string) (string, error) {
	return ctx.GetStub().CreateCompositeKey(objSensorShipment, []string{id})
}

func (s *SmartContract) getSensorShipment(ctx contractapi.TransactionContextInterface, id string) (*SensorShipment, string, error) {
	key, err := s.sensorShipmentKey(ctx, id)
	if err != nil {
		return nil, "", err
	}
	data, err := ctx.GetStub().GetState(key)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read shipment %s: %w", id, err)
	}
	if data == nil {
		return nil, "", fmt.Errorf("shipment %s does not exist", id)
	}
	var ss SensorShipment
	if err := json.Unmarshal(data, &ss); err != nil {
		return nil, "", err
	}
	return &ss, key, nil
}

// parseAttrs decodes an optional JSON object of stage/shipment attributes. An
// empty/null string yields an empty (non-nil) map so state never marshals to null.
func parseAttrs(js string) (map[string]interface{}, error) {
	attrs := map[string]interface{}{}
	if js != "" && js != "null" {
		if err := json.Unmarshal([]byte(js), &attrs); err != nil {
			return nil, fmt.Errorf("invalid attributes payload: %w", err)
		}
	}
	return attrs, nil
}

// mergeAttrs copies src over dst (new keys win) and returns a non-nil map.
func mergeAttrs(dst, src map[string]interface{}) map[string]interface{} {
	if dst == nil {
		dst = map[string]interface{}{}
	}
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// recomputeStageStats refreshes count/min/max/avg/first/last over all readings.
func recomputeStageStats(sd *StageData) {
	sd.Count = len(sd.Readings)
	if sd.Count == 0 {
		sd.MinTempC, sd.MaxTempC, sd.AvgTempC = 0, 0, 0
		sd.FirstTs, sd.LastTs = "", ""
		return
	}
	min, max, sum := sd.Readings[0].TempC, sd.Readings[0].TempC, 0.0
	for _, rd := range sd.Readings {
		if rd.TempC < min {
			min = rd.TempC
		}
		if rd.TempC > max {
			max = rd.TempC
		}
		sum += rd.TempC
	}
	sd.MinTempC = min
	sd.MaxTempC = max
	sd.AvgTempC = sum / float64(sd.Count)
	sd.FirstTs = sd.Readings[0].Ts
	sd.LastTs = sd.Readings[sd.Count-1].Ts
}

// ---- Transactions ------------------------------------------------------------

// PostShipment registers a shipment bound to a sensor DIRECTLY on-chain.
// attributesJSON is an optional JSON object of S1 params (prodId, location,
// volume, ...). (seller or shipper)
func (s *SmartContract) PostShipment(ctx contractapi.TransactionContextInterface,
	shipmentID, sensorID, description, attributesJSON string) (*SensorShipment, error) {

	if _, err := requireRole(ctx, RoleSeller, RoleShipper); err != nil {
		return nil, err
	}
	if shipmentID == "" {
		return nil, fmt.Errorf("shipmentId is required")
	}
	if sensorID == "" {
		return nil, fmt.Errorf("sensorId is required")
	}
	attrs, err := parseAttrs(attributesJSON)
	if err != nil {
		return nil, err
	}

	key, err := s.sensorShipmentKey(ctx, shipmentID)
	if err != nil {
		return nil, err
	}
	existing, err := ctx.GetStub().GetState(key)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, fmt.Errorf("shipment %s already exists", shipmentID)
	}

	now := txTime(ctx)
	ss := &SensorShipment{
		DocType:     objSensorShipment,
		ShipmentID:  shipmentID,
		SensorID:    sensorID,
		Description: description,
		Attributes:  attrs,
		Status:      "REGISTERED",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	b, err := json.Marshal(ss)
	if err != nil {
		return nil, err
	}
	if err := ctx.GetStub().PutState(key, b); err != nil {
		return nil, err
	}
	return ss, nil
}

// PostStageData records a supply-chain stage for a shipment DIRECTLY on-chain.
// Stages are the S1..S5 states of the flow (but any stage name is accepted, since
// the request JSON is still being finalised). attributesJSON holds the stage's
// params; readingsJSON holds raw sensor samples. Re-posting a stage MERGES
// attributes and APPENDS readings. The timestamp is set here, server-side, in
// UTC/GMT. (seller or shipper)
func (s *SmartContract) PostStageData(ctx contractapi.TransactionContextInterface,
	shipmentID, stage, sensorID, attributesJSON, readingsJSON string) (*StageData, error) {

	if _, err := requireRole(ctx, RoleSeller, RoleShipper); err != nil {
		return nil, err
	}
	if stage == "" {
		return nil, fmt.Errorf("stage is required")
	}

	ss, ssKey, err := s.getSensorShipment(ctx, shipmentID)
	if err != nil {
		return nil, err
	}
	if ss.Status == "COMPLETE" {
		return nil, fmt.Errorf("shipment %s is already complete; cannot post more stage data", shipmentID)
	}
	if sensorID == "" {
		sensorID = ss.SensorID
	}

	attrs, err := parseAttrs(attributesJSON)
	if err != nil {
		return nil, err
	}
	var readings []StageReading
	if readingsJSON != "" && readingsJSON != "null" {
		if err := json.Unmarshal([]byte(readingsJSON), &readings); err != nil {
			return nil, fmt.Errorf("invalid readings payload: %w", err)
		}
	}
	now := txTime(ctx)
	for i := range readings {
		if readings[i].SensorID == "" {
			readings[i].SensorID = sensorID
		}
		if readings[i].Ts == "" {
			readings[i].Ts = now // deterministic tx timestamp; never time.Now() in chaincode
		}
	}

	key, err := ctx.GetStub().CreateCompositeKey(objStageData, []string{shipmentID, stage})
	if err != nil {
		return nil, err
	}
	existing, err := ctx.GetStub().GetState(key)
	if err != nil {
		return nil, err
	}
	newStage := existing == nil

	var sd StageData
	if newStage {
		sd = StageData{DocType: objStageData, ShipmentID: shipmentID, Stage: stage, SensorID: sensorID, CreatedAt: now}
	} else if err := json.Unmarshal(existing, &sd); err != nil {
		return nil, err
	}
	sd.Attributes = mergeAttrs(sd.Attributes, attrs)
	sd.Readings = append(sd.Readings, readings...)
	recomputeStageStats(&sd)
	sd.UpdatedAt = now

	b, err := json.Marshal(&sd)
	if err != nil {
		return nil, err
	}
	if err := ctx.GetStub().PutState(key, b); err != nil {
		return nil, err
	}

	// Advance the shipment summary. Only write it back when something actually
	// changes, to avoid needless writes (and MVCC contention) on repeated posts
	// to the same stage.
	changed := false
	if newStage {
		ss.StageCount++
		changed = true
	}
	if ss.CurrentStage != stage {
		ss.CurrentStage = stage
		changed = true
		if stage == "complete" {
			ss.Status = "COMPLETE"
		} else if ss.Status == "REGISTERED" {
			ss.Status = "IN_TRANSIT"
		}
	}
	if changed {
		ss.UpdatedAt = now
		nb, err := json.Marshal(ss)
		if err != nil {
			return nil, err
		}
		if err := ctx.GetStub().PutState(ssKey, nb); err != nil {
			return nil, err
		}
	}
	return &sd, nil
}

// ---- Queries (any role) ------------------------------------------------------

// GetSensorShipment returns an on-chain shipment. If sensorID is non-empty it
// must match the sensor the shipment was registered with.
func (s *SmartContract) GetSensorShipment(ctx contractapi.TransactionContextInterface,
	shipmentID, sensorID string) (*SensorShipment, error) {

	ss, _, err := s.getSensorShipment(ctx, shipmentID)
	if err != nil {
		return nil, err
	}
	if sensorID != "" && ss.SensorID != sensorID {
		return nil, fmt.Errorf("sensor %s is not registered for shipment %s (registered sensor: %s)",
			sensorID, shipmentID, ss.SensorID)
	}
	return ss, nil
}

// GetAllSensorShipments returns every registered shipment's current state.
func (s *SmartContract) GetAllSensorShipments(ctx contractapi.TransactionContextInterface) ([]*SensorShipment, error) {
	iter, err := ctx.GetStub().GetStateByPartialCompositeKey(objSensorShipment, []string{})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*SensorShipment{}
	for iter.HasNext() {
		kv, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var ss SensorShipment
		if err := json.Unmarshal(kv.Value, &ss); err != nil {
			return nil, err
		}
		out = append(out, &ss)
	}
	return out, nil
}

// GetStageData returns the accumulated sensor data for one stage of a shipment.
func (s *SmartContract) GetStageData(ctx contractapi.TransactionContextInterface,
	shipmentID, stage string) (*StageData, error) {

	key, err := ctx.GetStub().CreateCompositeKey(objStageData, []string{shipmentID, stage})
	if err != nil {
		return nil, err
	}
	data, err := ctx.GetStub().GetState(key)
	if err != nil {
		return nil, err
	}
	if data == nil {
		return nil, fmt.Errorf("no stage data for shipment %s stage %s", shipmentID, stage)
	}
	var sd StageData
	if err := json.Unmarshal(data, &sd); err != nil {
		return nil, err
	}
	return &sd, nil
}

// GetAllStageData returns every stage's data for a shipment, ordered by stage key.
func (s *SmartContract) GetAllStageData(ctx contractapi.TransactionContextInterface,
	shipmentID string) ([]*StageData, error) {

	iter, err := ctx.GetStub().GetStateByPartialCompositeKey(objStageData, []string{shipmentID})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*StageData{}
	for iter.HasNext() {
		kv, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var sd StageData
		if err := json.Unmarshal(kv.Value, &sd); err != nil {
			return nil, err
		}
		out = append(out, &sd)
	}
	return out, nil
}

// GetSensorShipmentHistory returns the full version history of a shipment's state
// straight from the ledger — the immutable provenance trail.
func (s *SmartContract) GetSensorShipmentHistory(ctx contractapi.TransactionContextInterface,
	shipmentID string) ([]*HistoryEntry, error) {

	key, err := s.sensorShipmentKey(ctx, shipmentID)
	if err != nil {
		return nil, err
	}
	iter, err := ctx.GetStub().GetHistoryForKey(key)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*HistoryEntry{}
	for iter.HasNext() {
		mod, err := iter.Next()
		if err != nil {
			return nil, err
		}
		entry := &HistoryEntry{
			TxID:     mod.TxId,
			IsDelete: mod.IsDelete,
		}
		if mod.Timestamp != nil {
			entry.Timestamp = time.Unix(mod.Timestamp.Seconds, int64(mod.Timestamp.Nanos)).UTC().Format(time.RFC3339)
		}
		if !mod.IsDelete {
			var ss SensorShipment
			if err := json.Unmarshal(mod.Value, &ss); err == nil {
				entry.Value = &ss
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

func main() {
	cc, err := contractapi.NewChaincode(&SmartContract{})
	if err != nil {
		panic(fmt.Sprintf("error creating shipment chaincode: %v", err))
	}
	if err := cc.Start(); err != nil {
		panic(fmt.Sprintf("error starting shipment chaincode: %v", err))
	}
}
