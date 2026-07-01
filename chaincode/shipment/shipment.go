// Package main implements the "shipment" chaincode for cold-chain provenance.
//
// Roles (carried as an ABAC certificate attribute "role"):
//   seller  - creates shipments, sets the allowed temperature range, marks delivered
//   shipper - records sensor reading batches, transfers custody
//   user    - read-only: query state, provenance history
//
// Raw sensor readings are NOT stored on-chain. The backend keeps them off-chain and
// commits only a cryptographic hash of each batch plus min/max/avg stats and any
// breach/custody/delivery events. The hash makes the off-chain data tamper-evident.
package main

import (
	"encoding/json"
	"fmt"
	"strconv"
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
	objShipment = "shipment"
	objBatch    = "batch"
	objEvent    = "event"
)

// ---- Domain types ----------------------------------------------------------

// Shipment is the current on-chain state of a shipment. Its history (via
// GetHistoryForKey) is the provenance trail of custody and status changes.
type Shipment struct {
	DocType          string  `json:"docType"`
	ShipmentID       string  `json:"shipmentId"`
	Description      string  `json:"description"`
	MinTempC         float64 `json:"minTempC"`
	MaxTempC         float64 `json:"maxTempC"`
	Owner            string  `json:"owner"`            // seller identity that created it
	CurrentCustodian string  `json:"currentCustodian"` // org/role currently holding the goods
	Status           string  `json:"status"`           // CREATED | IN_TRANSIT | BREACHED | DELIVERED
	BreachCount      int      `json:"breachCount"`
	LastBatchSeq     int      `json:"lastBatchSeq"`
	CreatedAt        string  `json:"createdAt"`
	UpdatedAt        string  `json:"updatedAt"`
}

// ReadingBatch anchors a batch of off-chain sensor readings.
type ReadingBatch struct {
	DocType    string  `json:"docType"`
	ShipmentID string  `json:"shipmentId"`
	Seq        int     `json:"seq"`
	FromTs     string  `json:"fromTs"`
	ToTs       string  `json:"toTs"`
	DataHash   string  `json:"dataHash"` // SHA-256 of the off-chain raw readings
	Count      int     `json:"count"`
	MinTempC   float64 `json:"minTempC"`
	MaxTempC   float64 `json:"maxTempC"`
	AvgTempC   float64 `json:"avgTempC"`
	DeviceID   string  `json:"deviceId"`
	Breach     bool    `json:"breach"`
	RecordedAt string  `json:"recordedAt"`
}

// Event is an immutable provenance event (breach / custody transfer / delivery).
type Event struct {
	DocType    string `json:"docType"`
	ShipmentID string `json:"shipmentId"`
	Kind       string `json:"kind"` // TEMP_BREACH | CUSTODY_TRANSFER | DELIVERED | CREATED
	Detail     string `json:"detail"`
	Actor      string `json:"actor"`
	TxID       string `json:"txId"`
	Timestamp  string `json:"timestamp"`
}

// SmartContract provides functions for managing shipments.
type SmartContract struct {
	contractapi.Contract
}

// ---- Helpers ---------------------------------------------------------------

// txTime returns the deterministic transaction timestamp. NEVER use time.Now()
// in chaincode: every endorsing peer must compute identical state.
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

func (s *SmartContract) shipmentKey(ctx contractapi.TransactionContextInterface, id string) (string, error) {
	return ctx.GetStub().CreateCompositeKey(objShipment, []string{id})
}

func (s *SmartContract) getShipment(ctx contractapi.TransactionContextInterface, id string) (*Shipment, string, error) {
	key, err := s.shipmentKey(ctx, id)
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
	var sh Shipment
	if err := json.Unmarshal(data, &sh); err != nil {
		return nil, "", err
	}
	return &sh, key, nil
}

func (s *SmartContract) putShipment(ctx contractapi.TransactionContextInterface, key string, sh *Shipment) error {
	sh.UpdatedAt = txTime(ctx)
	b, err := json.Marshal(sh)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(key, b)
}

// recordEvent writes an immutable provenance event keyed by (shipmentId, txID).
func (s *SmartContract) recordEvent(ctx contractapi.TransactionContextInterface, id, kind, detail, actor string) error {
	txID := ctx.GetStub().GetTxID()
	key, err := ctx.GetStub().CreateCompositeKey(objEvent, []string{id, txID})
	if err != nil {
		return err
	}
	ev := Event{
		DocType:    objEvent,
		ShipmentID: id,
		Kind:       kind,
		Detail:     detail,
		Actor:      actor,
		TxID:       txID,
		Timestamp:  txTime(ctx),
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(key, b)
}

// ---- Transactions ----------------------------------------------------------

// CreateShipment registers a new shipment with its allowed temperature range. (seller only)
func (s *SmartContract) CreateShipment(ctx contractapi.TransactionContextInterface,
	id, description string, minTempC, maxTempC float64, custodian string) error {

	role, err := requireRole(ctx, RoleSeller)
	if err != nil {
		return err
	}
	if minTempC >= maxTempC {
		return fmt.Errorf("invalid range: minTempC (%.2f) must be < maxTempC (%.2f)", minTempC, maxTempC)
	}

	key, err := s.shipmentKey(ctx, id)
	if err != nil {
		return err
	}
	existing, err := ctx.GetStub().GetState(key)
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("shipment %s already exists", id)
	}

	now := txTime(ctx)
	owner, _ := ctx.GetClientIdentity().GetID()
	sh := &Shipment{
		DocType:          objShipment,
		ShipmentID:       id,
		Description:      description,
		MinTempC:         minTempC,
		MaxTempC:         maxTempC,
		Owner:            owner,
		CurrentCustodian: custodian,
		Status:           "CREATED",
		BreachCount:      0,
		LastBatchSeq:     0,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.putShipment(ctx, key, sh); err != nil {
		return err
	}
	return s.recordEvent(ctx, id, "CREATED", "shipment created by "+role, role)
}

// RecordReadingBatch anchors a batch hash + stats and auto-flags a temperature breach. (shipper only)
func (s *SmartContract) RecordReadingBatch(ctx contractapi.TransactionContextInterface,
	id string, seq int, fromTs, toTs, dataHash string,
	count int, minTempC, maxTempC, avgTempC float64, deviceID string) error {

	role, err := requireRole(ctx, RoleShipper)
	if err != nil {
		return err
	}

	sh, shKey, err := s.getShipment(ctx, id)
	if err != nil {
		return err
	}
	if sh.Status == "DELIVERED" {
		return fmt.Errorf("shipment %s already delivered; cannot record readings", id)
	}

	breach := maxTempC > sh.MaxTempC || minTempC < sh.MinTempC

	batch := ReadingBatch{
		DocType:    objBatch,
		ShipmentID: id,
		Seq:        seq,
		FromTs:     fromTs,
		ToTs:       toTs,
		DataHash:   dataHash,
		Count:      count,
		MinTempC:   minTempC,
		MaxTempC:   maxTempC,
		AvgTempC:   avgTempC,
		DeviceID:   deviceID,
		Breach:     breach,
		RecordedAt: txTime(ctx),
	}
	batchKey, err := ctx.GetStub().CreateCompositeKey(objBatch, []string{id, strconv.Itoa(seq)})
	if err != nil {
		return err
	}
	bb, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(batchKey, bb); err != nil {
		return err
	}

	if sh.Status == "CREATED" {
		sh.Status = "IN_TRANSIT"
	}
	sh.LastBatchSeq = seq

	if breach {
		sh.BreachCount++
		sh.Status = "BREACHED"
		detail := fmt.Sprintf("allowed [%.1f,%.1f]C violated: batch min=%.1f max=%.1f (device %s)",
			sh.MinTempC, sh.MaxTempC, minTempC, maxTempC, deviceID)
		if err := s.recordEvent(ctx, id, "TEMP_BREACH", detail, role); err != nil {
			return err
		}
		// Emit a chaincode event so off-chain listeners can alert / trigger insurance.
		payload, _ := json.Marshal(map[string]interface{}{
			"shipmentId": id, "seq": seq, "minTempC": minTempC, "maxTempC": maxTempC, "detail": detail,
		})
		_ = ctx.GetStub().SetEvent("TempBreach", payload)
	}

	return s.putShipment(ctx, shKey, sh)
}

// TransferCustody records a custody handoff between parties. (seller or shipper)
func (s *SmartContract) TransferCustody(ctx contractapi.TransactionContextInterface, id, toParty string) error {
	role, err := requireRole(ctx, RoleSeller, RoleShipper)
	if err != nil {
		return err
	}
	sh, shKey, err := s.getShipment(ctx, id)
	if err != nil {
		return err
	}
	if sh.Status == "DELIVERED" {
		return fmt.Errorf("shipment %s already delivered", id)
	}
	from := sh.CurrentCustodian
	sh.CurrentCustodian = toParty
	if sh.Status == "CREATED" {
		sh.Status = "IN_TRANSIT"
	}
	if err := s.putShipment(ctx, shKey, sh); err != nil {
		return err
	}
	return s.recordEvent(ctx, id, "CUSTODY_TRANSFER", from+" -> "+toParty, role)
}

// DeliverShipment marks a shipment as delivered. (seller only)
func (s *SmartContract) DeliverShipment(ctx contractapi.TransactionContextInterface, id string) error {
	role, err := requireRole(ctx, RoleSeller)
	if err != nil {
		return err
	}
	sh, shKey, err := s.getShipment(ctx, id)
	if err != nil {
		return err
	}
	if sh.Status == "DELIVERED" {
		return fmt.Errorf("shipment %s already delivered", id)
	}
	deliveredWithBreach := sh.BreachCount > 0
	if deliveredWithBreach {
		sh.Status = "DELIVERED" // delivered, but breach history is permanent on-chain
	} else {
		sh.Status = "DELIVERED"
	}
	if err := s.putShipment(ctx, shKey, sh); err != nil {
		return err
	}
	detail := "delivered"
	if deliveredWithBreach {
		detail = fmt.Sprintf("delivered with %d temperature breach(es) on record", sh.BreachCount)
	}
	return s.recordEvent(ctx, id, "DELIVERED", detail, role)
}

// ---- Queries (any role) ----------------------------------------------------

// QueryShipment returns the current state of a shipment.
func (s *SmartContract) QueryShipment(ctx contractapi.TransactionContextInterface, id string) (*Shipment, error) {
	sh, _, err := s.getShipment(ctx, id)
	return sh, err
}

// QueryAllShipments returns every shipment's current state.
func (s *SmartContract) QueryAllShipments(ctx contractapi.TransactionContextInterface) ([]*Shipment, error) {
	iter, err := ctx.GetStub().GetStateByPartialCompositeKey(objShipment, []string{})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var out []*Shipment
	for iter.HasNext() {
		kv, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var sh Shipment
		if err := json.Unmarshal(kv.Value, &sh); err != nil {
			return nil, err
		}
		out = append(out, &sh)
	}
	return out, nil
}

// GetShipmentBatches returns all reading batches anchored for a shipment.
func (s *SmartContract) GetShipmentBatches(ctx contractapi.TransactionContextInterface, id string) ([]*ReadingBatch, error) {
	iter, err := ctx.GetStub().GetStateByPartialCompositeKey(objBatch, []string{id})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var out []*ReadingBatch
	for iter.HasNext() {
		kv, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var b ReadingBatch
		if err := json.Unmarshal(kv.Value, &b); err != nil {
			return nil, err
		}
		out = append(out, &b)
	}
	return out, nil
}

// GetShipmentEvents returns all provenance events for a shipment.
func (s *SmartContract) GetShipmentEvents(ctx contractapi.TransactionContextInterface, id string) ([]*Event, error) {
	iter, err := ctx.GetStub().GetStateByPartialCompositeKey(objEvent, []string{id})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var out []*Event
	for iter.HasNext() {
		kv, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var e Event
		if err := json.Unmarshal(kv.Value, &e); err != nil {
			return nil, err
		}
		out = append(out, &e)
	}
	return out, nil
}

// HistoryEntry is one version of a shipment's state from the ledger history.
type HistoryEntry struct {
	TxID      string    `json:"txId"`
	Timestamp string    `json:"timestamp"`
	IsDelete  bool      `json:"isDelete"`
	Value     *Shipment `json:"value"`
}

// GetShipmentHistory returns the full version history of a shipment's state.
func (s *SmartContract) GetShipmentHistory(ctx contractapi.TransactionContextInterface, id string) ([]*HistoryEntry, error) {
	key, err := s.shipmentKey(ctx, id)
	if err != nil {
		return nil, err
	}
	iter, err := ctx.GetStub().GetHistoryForKey(key)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var out []*HistoryEntry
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
			var sh Shipment
			if err := json.Unmarshal(mod.Value, &sh); err == nil {
				entry.Value = &sh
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
