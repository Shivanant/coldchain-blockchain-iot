// Package sim generates fake sensor data for demos. A simulator run streams
// synthetic temperature readings for one shipment through the SAME ingest path
// as a real ESP32 (off-chain store -> batcher -> blockchain), so swapping in
// real hardware later changes nothing downstream.
package sim

import (
	"math/rand"
	"sync"
	"time"
)

// Config controls one shipment's simulated stream.
type Config struct {
	IntervalMs   int     `json:"intervalMs"`   // time between readings
	DeviceID     string  `json:"deviceId"`     // simulated sensor id
	BaseTempC    float64 `json:"baseTempC"`    // centre of the signal
	NoiseC       float64 `json:"noiseC"`       // +/- random jitter
	DriftCPerMin float64 `json:"driftCPerMin"` // gradual warming/cooling per minute
}

func (c *Config) defaults() {
	if c.IntervalMs <= 0 {
		c.IntervalMs = 2000
	}
	if c.DeviceID == "" {
		c.DeviceID = "sim-probe-1"
	}
	if c.BaseTempC == 0 {
		c.BaseTempC = 32
	}
	if c.NoiseC < 0 {
		c.NoiseC = 0
	}
	if c.NoiseC == 0 {
		c.NoiseC = 1.2
	}
}

// Emit delivers one synthetic reading into the normal ingest pipeline.
type Emit func(shipmentID, deviceID string, tempC float64)

type run struct {
	cfg       Config
	cancel    chan struct{}
	sent      int
	drift     float64
	startedAt time.Time
}

// Status is the externally visible state of one running simulation.
type Status struct {
	ShipmentID string  `json:"shipmentId"`
	Running    bool    `json:"running"`
	Config     Config  `json:"config"`
	Sent       int     `json:"sent"`
	StartedAt  string  `json:"startedAt"`
	DriftC     float64 `json:"driftC"`
}

type Simulator struct {
	mu   sync.Mutex
	emit Emit
	runs map[string]*run
	rng  *rand.Rand
}

func New(emit Emit) *Simulator {
	return &Simulator{
		emit: emit,
		runs: map[string]*run{},
		rng:  rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// Start begins (or restarts with new config) a stream for a shipment.
func (s *Simulator) Start(shipmentID string, cfg Config) Status {
	cfg.defaults()
	s.mu.Lock()
	if old, ok := s.runs[shipmentID]; ok {
		close(old.cancel)
	}
	r := &run{cfg: cfg, cancel: make(chan struct{}), startedAt: time.Now()}
	s.runs[shipmentID] = r
	s.mu.Unlock()

	go func() {
		t := time.NewTicker(time.Duration(cfg.IntervalMs) * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-r.cancel:
				return
			case <-t.C:
				s.mu.Lock()
				r.drift += cfg.DriftCPerMin * float64(cfg.IntervalMs) / 60000.0
				temp := cfg.BaseTempC + r.drift + (s.rng.Float64()*2-1)*cfg.NoiseC
				r.sent++
				s.mu.Unlock()
				s.emit(shipmentID, cfg.DeviceID, round1(temp))
			}
		}
	}()
	return s.statusLocked(shipmentID)
}

// Stop halts a shipment's stream (no-op if not running).
func (s *Simulator) Stop(shipmentID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.runs[shipmentID]; ok {
		close(r.cancel)
		delete(s.runs, shipmentID)
	}
}

// Spike immediately injects `count` readings at the given temperature —
// the "force a breach" button. Works whether or not a stream is running.
func (s *Simulator) Spike(shipmentID, deviceID string, tempC float64, count int) int {
	if count <= 0 {
		count = 1
	}
	if count > 50 {
		count = 50
	}
	if deviceID == "" {
		s.mu.Lock()
		if r, ok := s.runs[shipmentID]; ok {
			deviceID = r.cfg.DeviceID
		} else {
			deviceID = "sim-probe-1"
		}
		s.mu.Unlock()
	}
	for i := 0; i < count; i++ {
		jitter := (s.rng.Float64()*2 - 1) * 0.3
		s.emit(shipmentID, deviceID, round1(tempC+jitter))
	}
	s.mu.Lock()
	if r, ok := s.runs[shipmentID]; ok {
		r.sent += count
	}
	s.mu.Unlock()
	return count
}

// StatusAll reports every running simulation.
func (s *Simulator) StatusAll() []Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Status{}
	for id := range s.runs {
		out = append(out, s.statusNoLock(id))
	}
	return out
}

func (s *Simulator) statusLocked(id string) Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusNoLock(id)
}

func (s *Simulator) statusNoLock(id string) Status {
	r, ok := s.runs[id]
	if !ok {
		return Status{ShipmentID: id, Running: false}
	}
	return Status{
		ShipmentID: id,
		Running:    true,
		Config:     r.cfg,
		Sent:       r.sent,
		StartedAt:  r.startedAt.UTC().Format(time.RFC3339),
		DriftC:     round1(r.drift),
	}
}

func round1(f float64) float64 {
	return float64(int(f*10+0.5)) / 10 // one decimal, matches DS18B20-ish precision
}
