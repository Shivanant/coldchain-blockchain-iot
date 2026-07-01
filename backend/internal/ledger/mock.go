package ledger

import (
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"
)

// MockLedger is an in-memory stand-in for Fabric. It mirrors the chaincode's
// behaviour (RBAC, breach detection, provenance history) so the frontend and
// device pipeline can be exercised without a running network.
type MockLedger struct {
	mu        sync.RWMutex
	shipments map[string]*Shipment
	batches   map[string][]*ReadingBatch
	events    map[string][]*Event
	history   map[string][]*HistoryEntry
	txCounter int
}

func NewMockLedger() *MockLedger {
	return &MockLedger{
		shipments: map[string]*Shipment{},
		batches:   map[string][]*ReadingBatch{},
		events:    map[string][]*Event{},
		history:   map[string][]*HistoryEntry{},
	}
}

func (m *MockLedger) Mode() string  { return "mock" }
func (m *MockLedger) Close() error  { return nil }
func (m *MockLedger) now() string   { return time.Now().UTC().Format(time.RFC3339) }
func (m *MockLedger) nextTx() string {
	m.txCounter++
	return fmt.Sprintf("mocktx-%06d", m.txCounter)
}

func (m *MockLedger) snapshot(sh *Shipment) {
	cp := *sh
	m.history[sh.ShipmentID] = append(m.history[sh.ShipmentID], &HistoryEntry{
		TxID:      m.nextTx(),
		Timestamp: m.now(),
		Value:     &cp,
	})
}

func (m *MockLedger) addEvent(id, kind, detail, actor string) {
	m.events[id] = append(m.events[id], &Event{
		DocType: "event", ShipmentID: id, Kind: kind, Detail: detail,
		Actor: actor, TxID: m.nextTx(), Timestamp: m.now(),
	})
}

func (m *MockLedger) CreateShipment(role, id, description string, minTempC, maxTempC float64, custodian string) error {
	if role != "seller" {
		return ErrForbidden
	}
	if minTempC >= maxTempC {
		return fmt.Errorf("invalid range: minTempC (%.2f) must be < maxTempC (%.2f)", minTempC, maxTempC)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.shipments[id]; ok {
		return fmt.Errorf("shipment %s already exists", id)
	}
	now := m.now()
	sh := &Shipment{
		DocType: "shipment", ShipmentID: id, Description: description,
		MinTempC: minTempC, MaxTempC: maxTempC, Owner: "mock:" + role,
		CurrentCustodian: custodian, Status: "CREATED", CreatedAt: now, UpdatedAt: now,
	}
	m.shipments[id] = sh
	m.snapshot(sh)
	m.addEvent(id, "CREATED", "shipment created by "+role, role)
	return nil
}

func (m *MockLedger) RecordReadingBatch(role string, b BatchArgs) (bool, error) {
	if role != "shipper" {
		return false, ErrForbidden
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sh, ok := m.shipments[b.ShipmentID]
	if !ok {
		return false, fmt.Errorf("shipment %s does not exist", b.ShipmentID)
	}
	if sh.Status == "DELIVERED" {
		return false, fmt.Errorf("shipment %s already delivered", b.ShipmentID)
	}
	breach := b.MaxTempC > sh.MaxTempC || b.MinTempC < sh.MinTempC
	m.batches[b.ShipmentID] = append(m.batches[b.ShipmentID], &ReadingBatch{
		DocType: "readingBatch", ShipmentID: b.ShipmentID, Seq: b.Seq,
		FromTs: b.FromTs, ToTs: b.ToTs, DataHash: b.DataHash, Count: b.Count,
		MinTempC: b.MinTempC, MaxTempC: b.MaxTempC, AvgTempC: b.AvgTempC,
		DeviceID: b.DeviceID, Breach: breach, RecordedAt: m.now(),
	})
	if sh.Status == "CREATED" {
		sh.Status = "IN_TRANSIT"
	}
	sh.LastBatchSeq = b.Seq
	if breach {
		sh.BreachCount++
		sh.Status = "BREACHED"
		detail := fmt.Sprintf("allowed [%.1f,%.1f]C violated: batch min=%.1f max=%.1f (device %s)",
			sh.MinTempC, sh.MaxTempC, b.MinTempC, b.MaxTempC, b.DeviceID)
		m.addEvent(b.ShipmentID, "TEMP_BREACH", detail, role)
	}
	sh.UpdatedAt = m.now()
	m.snapshot(sh)
	return breach, nil
}

func (m *MockLedger) TransferCustody(role, id, toParty string) error {
	if role != "seller" && role != "shipper" {
		return ErrForbidden
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sh, ok := m.shipments[id]
	if !ok {
		return fmt.Errorf("shipment %s does not exist", id)
	}
	if sh.Status == "DELIVERED" {
		return fmt.Errorf("shipment %s already delivered", id)
	}
	from := sh.CurrentCustodian
	sh.CurrentCustodian = toParty
	if sh.Status == "CREATED" {
		sh.Status = "IN_TRANSIT"
	}
	sh.UpdatedAt = m.now()
	m.snapshot(sh)
	m.addEvent(id, "CUSTODY_TRANSFER", from+" -> "+toParty, role)
	return nil
}

func (m *MockLedger) DeliverShipment(role, id string) error {
	if role != "seller" {
		return ErrForbidden
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sh, ok := m.shipments[id]
	if !ok {
		return fmt.Errorf("shipment %s does not exist", id)
	}
	if sh.Status == "DELIVERED" {
		return fmt.Errorf("shipment %s already delivered", id)
	}
	sh.Status = "DELIVERED"
	sh.UpdatedAt = m.now()
	m.snapshot(sh)
	detail := "delivered"
	if sh.BreachCount > 0 {
		detail = fmt.Sprintf("delivered with %d temperature breach(es) on record", sh.BreachCount)
	}
	m.addEvent(id, "DELIVERED", detail, role)
	return nil
}

func (m *MockLedger) QueryShipment(id string) (json.RawMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	sh, ok := m.shipments[id]
	if !ok {
		return nil, fmt.Errorf("shipment %s does not exist", id)
	}
	return json.Marshal(sh)
}

func (m *MockLedger) QueryAllShipments() (json.RawMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*Shipment, 0, len(m.shipments))
	for _, sh := range m.shipments {
		out = append(out, sh)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ShipmentID < out[j].ShipmentID })
	return json.Marshal(out)
}

func (m *MockLedger) GetShipmentBatches(id string) (json.RawMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := m.batches[id]
	if out == nil {
		out = []*ReadingBatch{}
	}
	return json.Marshal(out)
}

func (m *MockLedger) GetShipmentEvents(id string) (json.RawMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := m.events[id]
	if out == nil {
		out = []*Event{}
	}
	return json.Marshal(out)
}

func (m *MockLedger) GetShipmentHistory(id string) (json.RawMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := m.history[id]
	if out == nil {
		out = []*HistoryEntry{}
	}
	return json.Marshal(out)
}
