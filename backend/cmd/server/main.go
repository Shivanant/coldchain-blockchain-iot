// Command server is the cold-chain backend: a thin API over Hyperledger Fabric.
// Shipments and per-stage (S1..S5) sensor data are written DIRECTLY to the ledger
// and read straight back from it — no database anywhere. A built-in sensor engine
// can mimic probes by committing random readings on-chain at a fixed interval.
package main

import (
	"log"
	"net/http"

	"github.com/ajna/coldchain/backend/internal/api"
	"github.com/ajna/coldchain/backend/internal/config"
	"github.com/ajna/coldchain/backend/internal/ledger"
	"github.com/ajna/coldchain/backend/internal/sensor"
	"github.com/ajna/coldchain/backend/internal/ws"
)

func main() {
	cfg := config.Load()

	// Ledger: always the real Hyperledger Fabric network. There is no in-memory
	// fallback — a running Fabric network is required, so misconfiguration fails
	// fast instead of silently serving fake data.
	led, err := ledger.NewFabricLedger(cfg)
	if err != nil {
		log.Fatalf("connect fabric: %v\n(a running Hyperledger Fabric network is required — run network/setup.sh, enroll-roles.sh, gen-backend-env.sh)", err)
	}
	log.Printf("ledger: Hyperledger Fabric (channel=%s chaincode=%s)", cfg.Channel, cfg.Chaincode)
	defer led.Close()

	hub := ws.NewHub()

	// Sensor-reading engine: simulated probes that commit readings on-chain.
	engine := sensor.New(led, hub)
	defer engine.StopAll()

	srv := api.NewServer(cfg, led, hub, engine)

	addr := ":" + cfg.Port
	log.Printf("cold-chain backend listening on %s", addr)
	if err := http.ListenAndServe(addr, srv.Router()); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
