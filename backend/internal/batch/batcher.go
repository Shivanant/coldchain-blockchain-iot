// Package batch accumulates raw off-chain readings per (shipment, sensor) and
// periodically anchors a batch (SHA-256 hash + min/max/avg stats) on-chain.
// Each anchored batch is attributed to exactly one sensor (deviceId), so the
// ledger records which physical probe produced the data. Readings are recorded
// under the "shipper" role (the carrier operates the sensors).
package batch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/ajna/coldchain/backend/internal/ledger"
	"github.com/ajna/coldchain/backend/internal/ws"
)

type point struct {
	TempC    float64 `json:"tempC"`
	Ts       string  `json:"ts"`
	DeviceID string  `json:"deviceId"`
}

// shipmentMeta holds per-shipment state shared by all of its sensors:
// the monotonically increasing batch sequence and the allowed range.
type shipmentMeta struct {
	seq      int     // last anchored sequence number for this shipment
	minRange float64 // allowed min (cached from chain)
	maxRange float64 // allowed max
	ranged   bool    // whether range has been loaded
}

type Batcher struct {
	led       ledger.Ledger
	hub       *ws.Hub
	batchSize int
	interval  time.Duration
	auto      bool // auto-anchor batches on-chain; false = manual upload only

	mu   sync.Mutex
	meta map[string]*shipmentMeta      // shipmentID -> meta
	bufs map[string]map[string][]point // shipmentID -> deviceID -> buffered points
	stop chan struct{}
}

func New(led ledger.Ledger, hub *ws.Hub, batchSize, intervalSec int, auto bool) *Batcher {
	if batchSize < 1 {
		batchSize = 5
	}
	if intervalSec < 1 {
		intervalSec = 20
	}
	return &Batcher{
		led:       led,
		hub:       hub,
		batchSize: batchSize,
		interval:  time.Duration(intervalSec) * time.Second,
		auto:      auto,
		meta:      map[string]*shipmentMeta{},
		bufs:      map[string]map[string][]point{},
		stop:      make(chan struct{}),
	}
}

// Start launches the periodic flush loop (auto mode only).
func (b *Batcher) Start() {
	if !b.auto {
		return // manual mode: nothing reaches the chain until an explicit upload
	}
	go func() {
		t := time.NewTicker(b.interval)
		defer t.Stop()
		for {
			select {
			case <-b.stop:
				return
			case <-t.C:
				b.flushAll()
			}
		}
	}()
}

func (b *Batcher) Stop() { close(b.stop) }

// getMeta lazily loads per-shipment seq + allowed range from the ledger.
func (b *Batcher) getMeta(shipmentID string) *shipmentMeta {
	m, ok := b.meta[shipmentID]
	if !ok {
		m = &shipmentMeta{}
		if raw, err := b.led.QueryShipment(shipmentID); err == nil {
			var sh ledger.Shipment
			if json.Unmarshal(raw, &sh) == nil {
				m.seq = sh.LastBatchSeq
				m.minRange = sh.MinTempC
				m.maxRange = sh.MaxTempC
				m.ranged = true
			}
		}
		b.meta[shipmentID] = m
	}
	return m
}

// AddReading handles one incoming reading. It is always pushed live to
// dashboards. In AUTO mode it is also buffered and anchored on-chain per batch;
// in MANUAL mode it stays off-chain (an out-of-range value just raises an amber
// warning) until the explicit "upload filtered data" action.
func (b *Batcher) AddReading(shipmentID, deviceID string, tempC float64, ts string) {
	b.mu.Lock()
	m := b.getMeta(shipmentID)
	if !m.ranged {
		// shipment may have been created after first sight; retry range load
		delete(b.meta, shipmentID)
		m = b.getMeta(shipmentID)
	}
	outOfRange := m.ranged && (tempC > m.maxRange || tempC < m.minRange)
	if b.auto {
		if b.bufs[shipmentID] == nil {
			b.bufs[shipmentID] = map[string][]point{}
		}
		b.bufs[shipmentID][deviceID] = append(b.bufs[shipmentID][deviceID],
			point{TempC: tempC, Ts: ts, DeviceID: deviceID})
	}
	ready := b.auto && len(b.bufs[shipmentID][deviceID]) >= b.batchSize
	b.mu.Unlock()

	b.hub.Broadcast("reading", map[string]interface{}{
		"shipmentId": shipmentID, "deviceId": deviceID, "tempC": tempC, "ts": ts,
	})
	if !b.auto && outOfRange {
		// Off-chain warning only — nothing is on the ledger yet.
		b.hub.Broadcast("offrange", map[string]interface{}{
			"shipmentId": shipmentID, "deviceId": deviceID, "tempC": tempC, "ts": ts,
		})
	}

	if ready {
		b.flush(shipmentID, deviceID)
	}
}

func (b *Batcher) flushAll() {
	type pair struct{ ship, dev string }
	b.mu.Lock()
	var pending []pair
	for ship, devs := range b.bufs {
		for dev, pts := range devs {
			if len(pts) > 0 {
				pending = append(pending, pair{ship, dev})
			}
		}
	}
	b.mu.Unlock()
	for _, p := range pending {
		b.flush(p.ship, p.dev)
	}
}

// flush anchors one sensor's buffered readings as a single on-chain batch,
// marked with that sensor's deviceId.
func (b *Batcher) flush(shipmentID, deviceID string) {
	b.mu.Lock()
	devs := b.bufs[shipmentID]
	if devs == nil || len(devs[deviceID]) == 0 {
		b.mu.Unlock()
		return
	}
	pts := devs[deviceID]
	devs[deviceID] = nil
	b.mu.Unlock()

	if _, err := b.anchor(shipmentID, deviceID, pts); err != nil {
		log.Printf("batch anchor failed for %s/%s: %v", shipmentID, deviceID, err)
	}
}

// Point is an externally supplied reading for manual anchoring (demo upload).
type Point struct {
	TempC float64 `json:"tempC"`
	Ts    string  `json:"ts"`
}

// AnchorPoints anchors an explicit set of (already filtered) readings for one
// sensor as an on-chain batch, sharing the shipment-wide sequence counter with
// the live batcher. Used by the "upload filtered data to blockchain" demo API.
func (b *Batcher) AnchorPoints(shipmentID, deviceID string, points []Point) (map[string]interface{}, error) {
	pts := make([]point, len(points))
	for i, p := range points {
		pts[i] = point{TempC: p.TempC, Ts: p.Ts, DeviceID: deviceID}
	}
	return b.anchor(shipmentID, deviceID, pts)
}

// anchor computes stats + a tamper-evident hash for a set of readings, records
// the batch on-chain, and broadcasts live updates. Returns a summary.
func (b *Batcher) anchor(shipmentID, deviceID string, pts []point) (map[string]interface{}, error) {
	if len(pts) == 0 {
		return nil, nil
	}
	b.mu.Lock()
	m := b.getMeta(shipmentID)
	m.seq++ // shipment-wide sequence shared across sensors and anchor paths
	seq := m.seq
	b.mu.Unlock()

	// Compute stats + a tamper-evident hash over the raw readings.
	min, max, sum := pts[0].TempC, pts[0].TempC, 0.0
	for _, p := range pts {
		if p.TempC < min {
			min = p.TempC
		}
		if p.TempC > max {
			max = p.TempC
		}
		sum += p.TempC
	}
	avg := sum / float64(len(pts))
	raw, _ := json.Marshal(pts)
	sum256 := sha256.Sum256(raw)
	dataHash := "sha256:" + hex.EncodeToString(sum256[:])

	args := ledger.BatchArgs{
		ShipmentID: shipmentID,
		Seq:        seq,
		FromTs:     pts[0].Ts,
		ToTs:       pts[len(pts)-1].Ts,
		DataHash:   dataHash,
		Count:      len(pts),
		MinTempC:   min,
		MaxTempC:   max,
		AvgTempC:   avg,
		DeviceID:   deviceID,
	}

	breach, err := b.led.RecordReadingBatch("shipper", args)
	if err != nil {
		return nil, err
	}

	summary := map[string]interface{}{
		"shipmentId": shipmentID, "deviceId": deviceID, "seq": seq, "dataHash": dataHash,
		"count": len(pts), "minTempC": min, "maxTempC": max, "avgTempC": avg, "breach": breach,
	}
	b.hub.Broadcast("batch", summary)
	if breach {
		b.hub.Broadcast("breach", map[string]interface{}{
			"shipmentId": shipmentID, "deviceId": deviceID, "seq": seq, "minTempC": min, "maxTempC": max,
		})
	}

	// Refresh current shipment state for dashboards.
	if rawSh, qerr := b.led.QueryShipment(shipmentID); qerr == nil {
		b.hub.Broadcast("shipmentUpdate", json.RawMessage(rawSh))
	}
	return summary, nil
}
