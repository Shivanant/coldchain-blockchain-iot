package api

import (
	"net/http"
	"time"

	"github.com/ajna/coldchain/backend/internal/config"
	"github.com/ajna/coldchain/backend/internal/ledger"
	"github.com/ajna/coldchain/backend/internal/sensor"
	"github.com/ajna/coldchain/backend/internal/ws"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

// Server holds the dependencies shared by all HTTP handlers.
type Server struct {
	cfg    *config.Config
	led    ledger.Ledger
	hub    *ws.Hub
	engine *sensor.Engine
}

func NewServer(cfg *config.Config, led ledger.Ledger, hub *ws.Hub, engine *sensor.Engine) *Server {
	return &Server{cfg: cfg, led: led, hub: hub, engine: engine}
}

// Router builds the HTTP route tree. Everything data-related lives under
// /api/onchain/ — every write is a Fabric transaction and every read comes
// straight from the ledger (no database anywhere).
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(60 * time.Second))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: false,
	}))

	// Public endpoints.
	r.Get("/api/health", s.handleHealth)
	r.Post("/api/auth/login", s.handleLogin)
	r.Get("/ws", s.hub.HandleWS) // live updates (prototype: open)

	// Authenticated endpoints. Reads: any role; writes: seller/shipper
	// ("developer" passes all gates). RBAC is re-enforced by the chaincode.
	r.Group(func(r chi.Router) {
		r.Use(s.authMiddleware)

		// Shipments + stages (S1..S5), straight on-chain.
		r.Get("/api/onchain/stage-schema", s.handleStageSchema)
		r.Get("/api/onchain/shipments", s.handleListShipmentsOnchain)
		r.With(requireRole("seller", "shipper")).Post("/api/onchain/shipments", s.handlePostShipmentOnchain)
		r.Get("/api/onchain/shipments/{shipmentId}", s.handleGetShipmentOnchain)
		r.Get("/api/onchain/shipments/{shipmentId}/history", s.handleShipmentHistoryOnchain)
		r.With(requireRole("seller", "shipper")).Post("/api/onchain/stage-data", s.handlePostStageDataFlat)
		r.With(requireRole("seller", "shipper")).Post("/api/onchain/shipments/{shipmentId}/stages/{stage}", s.handlePostStageData)
		r.Get("/api/onchain/shipments/{shipmentId}/stages/{stage}", s.handleGetStageData)
		r.Get("/api/onchain/shipments/{shipmentId}/stages", s.handleGetAllStageData)

		// Sensor-reading engine (simulated probes → Fabric, 10s/30s/60s).
		r.Get("/api/onchain/sensor-sim/status", s.handleSensorSimStatus)
		r.With(requireRole("seller", "shipper")).Post("/api/onchain/sensor-sim/{shipmentId}/start", s.handleSensorSimStart)
		r.With(requireRole("seller", "shipper")).Post("/api/onchain/sensor-sim/{shipmentId}/stop", s.handleSensorSimStop)
	})

	return r
}
