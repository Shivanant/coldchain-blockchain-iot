// Package sensor implements the sensor-reading engine: it mimics physical
// temperature/humidity probes by generating random readings for a shipment at a
// fixed interval (10s, 30s or 60s) and posting each one DIRECTLY to the Fabric
// ledger via PostStageData — the exact same path a real sensor integration would
// use. Nothing is buffered off-chain; every tick is a Fabric transaction.
package sensor

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ajna/coldchain/backend/internal/ledger"
	"github.com/ajna/coldchain/backend/internal/ws"
)

// AllowedIntervals are the selectable generation intervals, in seconds.
var AllowedIntervals = []int{10, 30, 60}

// Config controls one shipment's simulated sensor stream.
type Config struct {
	IntervalSec  int     `json:"intervalSec"`            // 10 | 30 | 60 (default 30)
	SensorID     string  `json:"sensorId,omitempty"`     // default: the shipment's registered sensor
	Stage        string  `json:"stage,omitempty"`        // default: the shipment's current stage (or S1)
	BaseTempC    float64 `json:"baseTempC,omitempty"`    // default 5.0 (refrigerated)
	NoiseC       float64 `json:"noiseC,omitempty"`       // default 1.5 (± range)
	BaseHumidity float64 `json:"baseHumidity,omitempty"` // default 55 (%)
}

// Status is the externally visible state of one shipment's stream.
type Status struct {
	ShipmentID string  `json:"shipmentId"`
	Running    bool    `json:"running"`
	Config     Config  `json:"config"`
	Sent       int     `json:"sent"` // readings committed on-chain
	LastTempC  float64 `json:"lastTempC,omitempty"`
	LastTs     string  `json:"lastTs,omitempty"`
	LastError  string  `json:"lastError,omitempty"`
	StartedAt  string  `json:"startedAt,omitempty"`
}

type run struct {
	status Status
	stop   chan struct{}
}

// Engine manages one simulated sensor stream per shipment.
type Engine struct {
	led ledger.Ledger
	hub *ws.Hub

	mu   sync.Mutex
	runs map[string]*run
}

func New(led ledger.Ledger, hub *ws.Hub) *Engine {
	return &Engine{led: led, hub: hub, runs: map[string]*run{}}
}

// shipmentInfo is the minimal slice of on-chain shipment state the engine needs.
type shipmentInfo struct {
	SensorID     string `json:"sensorId"`
	CurrentStage string `json:"currentStage"`
	Status       string `json:"status"`
}

// Start begins (or reconfigures) the simulated stream for a shipment. It
// validates the shipment on-chain first and derives defaults from it.
func (e *Engine) Start(shipmentID string, cfg Config) (Status, error) {
	if cfg.IntervalSec == 0 {
		cfg.IntervalSec = 30
	}
	ok := false
	for _, iv := range AllowedIntervals {
		if cfg.IntervalSec == iv {
			ok = true
			break
		}
	}
	if !ok {
		return Status{}, fmt.Errorf("intervalSec must be one of %v (got %d)", AllowedIntervals, cfg.IntervalSec)
	}

	// The shipment must exist on-chain and not be complete.
	raw, err := e.led.GetSensorShipment(shipmentID, "")
	if err != nil {
		return Status{}, err
	}
	var info shipmentInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return Status{}, fmt.Errorf("bad shipment state: %w", err)
	}
	if info.Status == "COMPLETE" {
		return Status{}, fmt.Errorf("shipment %s is complete; nothing to sense", shipmentID)
	}
	if cfg.SensorID == "" {
		cfg.SensorID = info.SensorID
	}
	if cfg.Stage == "" {
		cfg.Stage = info.CurrentStage
	}
	if cfg.Stage == "" {
		cfg.Stage = "S1"
	}
	if cfg.BaseTempC == 0 {
		cfg.BaseTempC = 5.0
	}
	if cfg.NoiseC == 0 {
		cfg.NoiseC = 1.5
	}
	if cfg.BaseHumidity == 0 {
		cfg.BaseHumidity = 55
	}

	e.mu.Lock()
	if old, exists := e.runs[shipmentID]; exists && old.status.Running {
		close(old.stop) // reconfigure: stop the previous stream
		old.status.Running = false
	}
	r := &run{
		status: Status{
			ShipmentID: shipmentID,
			Running:    true,
			Config:     cfg,
			StartedAt:  time.Now().UTC().Format(time.RFC3339),
		},
		stop: make(chan struct{}),
	}
	e.runs[shipmentID] = r
	e.mu.Unlock()

	go e.loop(shipmentID, r)
	return r.status, nil
}

// Stop halts a shipment's stream (no-op if not running).
func (e *Engine) Stop(shipmentID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r, ok := e.runs[shipmentID]; ok && r.status.Running {
		close(r.stop)
		r.status.Running = false
	}
}

// StopAll halts every stream (used on shutdown).
func (e *Engine) StopAll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range e.runs {
		if r.status.Running {
			close(r.stop)
			r.status.Running = false
		}
	}
}

// StatusAll returns the status of every known stream, sorted by shipment ID.
func (e *Engine) StatusAll() []Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Status, 0, len(e.runs))
	for _, r := range e.runs {
		out = append(out, r.status)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ShipmentID < out[j].ShipmentID })
	return out
}

// loop generates one reading immediately, then one per interval until stopped.
func (e *Engine) loop(shipmentID string, r *run) {
	interval := time.Duration(r.status.Config.IntervalSec) * time.Second
	t := time.NewTicker(interval)
	defer t.Stop()

	e.tick(shipmentID, r) // immediate first reading for instant feedback
	for {
		select {
		case <-r.stop:
			return
		case <-t.C:
			e.tick(shipmentID, r)
		}
	}
}

// round1 rounds to one decimal, mimicking typical probe resolution.
func round1(v float64) float64 { return math.Round(v*10) / 10 }

// tick generates one random reading and commits it on-chain.
func (e *Engine) tick(shipmentID string, r *run) {
	e.mu.Lock()
	cfg := r.status.Config
	e.mu.Unlock()

	tempC := round1(cfg.BaseTempC + (rand.Float64()*2-1)*cfg.NoiseC)
	humidity := round1(cfg.BaseHumidity + (rand.Float64()*2-1)*5)
	ts := time.Now().UTC().Format(time.RFC3339) // stored in GMT; UI converts for display

	raw, err := e.led.PostStageData("shipper", ledger.StageDataArgs{
		ShipmentID: shipmentID,
		Stage:      cfg.Stage,
		SensorID:   cfg.SensorID,
		Readings: []ledger.StageReading{
			{SensorID: cfg.SensorID, TempC: tempC, Humidity: humidity, Ts: ts},
		},
	})

	e.mu.Lock()
	if err != nil {
		r.status.LastError = err.Error()
		// A completed shipment can no longer accept data — stop streaming to it.
		stopSelf := strings.Contains(err.Error(), "complete")
		if stopSelf && r.status.Running {
			close(r.stop)
			r.status.Running = false
		}
		e.mu.Unlock()
		return
	}
	r.status.Sent++
	r.status.LastTempC = tempC
	r.status.LastTs = ts
	r.status.LastError = ""
	e.mu.Unlock()

	// Live pushes for dashboards: the individual reading + the updated stage.
	e.hub.Broadcast("sensorReading", map[string]interface{}{
		"shipmentId": shipmentID, "sensorId": cfg.SensorID, "stage": cfg.Stage,
		"tempC": tempC, "humidity": humidity, "ts": ts,
	})
	e.hub.Broadcast("stageUpdate", json.RawMessage(raw))
}
