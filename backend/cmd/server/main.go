// Command server is the cold-chain backend: it ingests ESP32 sensor readings,
// stores them off-chain (SQLite), anchors batch hashes + breach/custody events on
// Hyperledger Fabric, and pushes live updates to the dashboard over websockets.
package main

import (
	"log"
	"net/http"
	"os"

	"github.com/ajna/coldchain/backend/internal/api"
	"github.com/ajna/coldchain/backend/internal/batch"
	"github.com/ajna/coldchain/backend/internal/config"
	"github.com/ajna/coldchain/backend/internal/ledger"
	"github.com/ajna/coldchain/backend/internal/sim"
	"github.com/ajna/coldchain/backend/internal/store"
	"github.com/ajna/coldchain/backend/internal/ws"
)

func main() {
	cfg := config.Load()

	// Off-chain store for raw readings.
	dbPath := os.Getenv("SQLITE_PATH")
	if dbPath == "" {
		dbPath = "coldchain.db"
	}
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Ledger: mock (in-memory) or fabric (real network).
	var led ledger.Ledger
	switch cfg.LedgerMode {
	case "fabric":
		led, err = ledger.NewFabricLedger(cfg)
		if err != nil {
			log.Fatalf("connect fabric: %v", err)
		}
		log.Printf("ledger: Hyperledger Fabric (channel=%s chaincode=%s)", cfg.Channel, cfg.Chaincode)
	default:
		led = ledger.NewMockLedger()
		log.Printf("ledger: MOCK (in-memory) — set FABRIC_MODE=fabric for the real network")
	}
	defer led.Close()

	hub := ws.NewHub()
	autoAnchor := cfg.AnchorMode == "auto"
	batcher := batch.New(led, hub, cfg.BatchSize, cfg.BatchIntervalSec, autoAnchor)
	batcher.Start()
	defer batcher.Stop()
	if autoAnchor {
		log.Printf("anchor mode: AUTO — every batch goes on-chain automatically")
	} else {
		log.Printf("anchor mode: MANUAL — data stays off-chain until 'upload filtered data'")
	}

	// Fake-data simulator: feeds the SAME pipeline as a real ESP32 reading.
	simulator := sim.New(func(shipmentID, deviceID string, tempC float64) {
		rd, err := st.Insert(shipmentID, deviceID, tempC, "")
		if err != nil {
			log.Printf("sim insert failed: %v", err)
			return
		}
		batcher.AddReading(shipmentID, deviceID, tempC, rd.Ts)
	})

	srv := api.NewServer(cfg, led, st, batcher, hub, simulator)

	addr := ":" + cfg.Port
	log.Printf("cold-chain backend listening on %s", addr)
	if err := http.ListenAndServe(addr, srv.Router()); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
