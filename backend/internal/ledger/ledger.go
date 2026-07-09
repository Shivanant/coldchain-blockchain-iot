// Package ledger is the blockchain port. Its sole implementation, FabricLedger,
// talks to a real Hyperledger Fabric network via the Gateway SDK. All shipment and
// stage state lives on-chain and is enforced by the chaincode — there is no
// in-memory / mock mode and no off-chain database: the backend always operates
// against the real ledger.
package ledger

import "encoding/json"

// StageReading is one raw sensor sample posted to the chain.
type StageReading struct {
	SensorID string  `json:"sensorId,omitempty"`
	TempC    float64 `json:"tempC"`
	Humidity float64 `json:"humidity,omitempty"`
	Ts       string  `json:"ts"`
}

// StageDataArgs carries one stage's data to post on-chain: the flexible per-stage
// attributes (S1..S5 params) plus any raw sensor readings.
type StageDataArgs struct {
	ShipmentID string
	Stage      string
	SensorID   string
	Attributes map[string]interface{}
	Readings   []StageReading
}

// Ledger is the blockchain port. Mutating calls take the caller's role so the
// chaincode can enforce RBAC (via the role identity used to sign the transaction).
// All methods return the chaincode's JSON verbatim.
type Ledger interface {
	PostShipment(role, shipmentID, sensorID, description string, attributes map[string]interface{}) (json.RawMessage, error)
	GetSensorShipment(shipmentID, sensorID string) (json.RawMessage, error)
	GetAllSensorShipments() (json.RawMessage, error)
	GetSensorShipmentHistory(shipmentID string) (json.RawMessage, error)
	PostStageData(role string, d StageDataArgs) (json.RawMessage, error)
	GetStageData(shipmentID, stage string) (json.RawMessage, error)
	GetAllStageData(shipmentID string) (json.RawMessage, error)

	Close() error
	Mode() string
}
