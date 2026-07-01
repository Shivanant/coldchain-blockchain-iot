package api

import (
	"net/http"
	"time"

	"github.com/ajna/coldchain/backend/internal/batch"
	"github.com/ajna/coldchain/backend/internal/config"
	"github.com/ajna/coldchain/backend/internal/ledger"
	"github.com/ajna/coldchain/backend/internal/sim"
	"github.com/ajna/coldchain/backend/internal/store"
	"github.com/ajna/coldchain/backend/internal/ws"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

// Server holds the dependencies shared by all HTTP handlers.
type Server struct {
	cfg     *config.Config
	led     ledger.Ledger
	store   *store.Store
	batcher *batch.Batcher
	hub     *ws.Hub
	sim     *sim.Simulator
}

func NewServer(cfg *config.Config, led ledger.Ledger, st *store.Store, bt *batch.Batcher, hub *ws.Hub, sm *sim.Simulator) *Server {
	return &Server{cfg: cfg, led: led, store: st, batcher: bt, hub: hub, sim: sm}
}

// Router builds the HTTP route tree.
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(60 * time.Second))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Device-Token"},
		AllowCredentials: false,
	}))

	// Public endpoints.
	r.Get("/api/health", s.handleHealth)
	r.Post("/api/auth/login", s.handleLogin)
	r.Post("/api/readings", s.handleIngestReading) // device-token auth inside handler
	r.Get("/ws", s.hub.HandleWS)                   // live updates (prototype: open)

	// Authenticated endpoints.
	r.Group(func(r chi.Router) {
		r.Use(s.authMiddleware)

		// Reads: any authenticated role.
		r.Get("/api/shipments", s.handleListShipments)
		r.Get("/api/shipments/{id}", s.handleGetShipment)
		r.Get("/api/shipments/{id}/history", s.handleHistory)
		r.Get("/api/shipments/{id}/batches", s.handleBatches)
		r.Get("/api/shipments/{id}/events", s.handleEvents)
		r.Get("/api/shipments/{id}/readings", s.handleReadings)

		// Data simulation (fake sensor stream / breach injection).
		r.Get("/api/sim/status", s.handleSimStatus)
		r.With(requireRole("seller", "shipper")).Post("/api/sim/{id}/start", s.handleSimStart)
		r.With(requireRole("seller", "shipper")).Post("/api/sim/{id}/stop", s.handleSimStop)
		r.With(requireRole("seller", "shipper")).Post("/api/sim/{id}/spike", s.handleSimSpike)

		// Demo buttons: upload filtered (breach) data to chain / fetch from chain.
		r.With(requireRole("seller", "shipper")).Post("/api/shipments/{id}/anchor-filtered", s.handleAnchorFiltered)
		r.Get("/api/shipments/{id}/chain", s.handleChainData)

		// Writes: role-guarded ("developer" passes all gates).
		r.With(requireRole("seller")).Post("/api/shipments", s.handleCreateShipment)
		r.With(requireRole("seller", "shipper")).Post("/api/shipments/{id}/transfer", s.handleTransfer)
		r.With(requireRole("seller")).Post("/api/shipments/{id}/deliver", s.handleDeliver)
	})

	return r
}
