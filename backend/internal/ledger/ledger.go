// Package ledger abstracts the blockchain behind a single interface with two
// implementations: FabricLedger (real Hyperledger Fabric via the Gateway SDK) and
// MockLedger (in-memory, for development without a running network). Both enforce
// the same role rules and return the same JSON shapes as the on-chain chaincode.
package ledger

import (
	"encoding/json"
	"errors"
)

// ErrForbidden is returned when a role is not permitted to perform an action.
var ErrForbidden = errors.New("forbidden: role not permitted for this action")

// BatchArgs carries the anchored summary of a batch of off-chain readings.
type BatchArgs struct {
	ShipmentID string
	Seq        int
	FromTs     string
	ToTs       string
	DataHash   string
	Count      int
	MinTempC   float64
	MaxTempC   float64
	AvgTempC   float64
	DeviceID   string
}

// Ledger is the blockchain port. Mutating calls take the caller's role so the
// implementation (or the chaincode) can enforce RBAC. Queries return raw JSON.
type Ledger interface {
	CreateShipment(role, id, description string, minTempC, maxTempC float64, custodian string) error
	RecordReadingBatch(role string, b BatchArgs) (breach bool, err error)
	TransferCustody(role, id, toParty string) error
	DeliverShipment(role, id string) error

	QueryShipment(id string) (json.RawMessage, error)
	QueryAllShipments() (json.RawMessage, error)
	GetShipmentBatches(id string) (json.RawMessage, error)
	GetShipmentEvents(id string) (json.RawMessage, error)
	GetShipmentHistory(id string) (json.RawMessage, error)

	Close() error
	Mode() string
}

// Shipment mirrors the chaincode's on-chain state shape (used by the mock).
type Shipment struct {
	DocType          string  `json:"docType"`
	ShipmentID       string  `json:"shipmentId"`
	Description      string  `json:"description"`
	MinTempC         float64 `json:"minTempC"`
	MaxTempC         float64 `json:"maxTempC"`
	Owner            string  `json:"owner"`
	CurrentCustodian string  `json:"currentCustodian"`
	Status           string  `json:"status"`
	BreachCount      int     `json:"breachCount"`
	LastBatchSeq     int     `json:"lastBatchSeq"`
	CreatedAt        string  `json:"createdAt"`
	UpdatedAt        string  `json:"updatedAt"`
}

type Event struct {
	DocType    string `json:"docType"`
	ShipmentID string `json:"shipmentId"`
	Kind       string `json:"kind"`
	Detail     string `json:"detail"`
	Actor      string `json:"actor"`
	TxID       string `json:"txId"`
	Timestamp  string `json:"timestamp"`
}

type ReadingBatch struct {
	DocType    string  `json:"docType"`
	ShipmentID string  `json:"shipmentId"`
	Seq        int     `json:"seq"`
	FromTs     string  `json:"fromTs"`
	ToTs       string  `json:"toTs"`
	DataHash   string  `json:"dataHash"`
	Count      int     `json:"count"`
	MinTempC   float64 `json:"minTempC"`
	MaxTempC   float64 `json:"maxTempC"`
	AvgTempC   float64 `json:"avgTempC"`
	DeviceID   string  `json:"deviceId"`
	Breach     bool    `json:"breach"`
	RecordedAt string  `json:"recordedAt"`
}

type HistoryEntry struct {
	TxID      string    `json:"txId"`
	Timestamp string    `json:"timestamp"`
	IsDelete  bool      `json:"isDelete"`
	Value     *Shipment `json:"value"`
}
