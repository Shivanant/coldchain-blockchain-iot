// Package ws is a minimal websocket broadcast hub for pushing live events
// (sensor readings, stage updates, shipment registrations) to connected
// dashboards.
//
// gorilla/websocket forbids concurrent writers on one connection, and Broadcast
// is called from many goroutines (HTTP handlers, the sensor engine). Each client
// therefore gets a buffered send queue drained by a single writer goroutine —
// Broadcast only ever enqueues.
package ws

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"

	"github.com/gorilla/websocket"
)

type Message struct {
	Type    string      `json:"type"` // sensorReading | stageUpdate | shipmentPosted
	Payload interface{} `json:"payload"`
}

// client is one connected dashboard: a connection plus its send queue.
type client struct {
	conn *websocket.Conn
	send chan []byte
}

type Hub struct {
	mu       sync.Mutex
	clients  map[*client]bool
	upgrader websocket.Upgrader
}

func NewHub() *Hub {
	return &Hub{
		clients: make(map[*client]bool),
		upgrader: websocket.Upgrader{
			// Prototype: allow any origin. Lock this down in production.
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
}

// HandleWS upgrades an HTTP request to a websocket and registers the client.
func (h *Hub) HandleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("ws upgrade error: %v", err)
		return
	}
	c := &client{conn: conn, send: make(chan []byte, 64)}
	h.mu.Lock()
	h.clients[c] = true
	h.mu.Unlock()

	go h.writeLoop(c)
	go h.readLoop(c)
}

// remove unregisters a client exactly once and closes its send queue, which in
// turn ends its writeLoop.
func (h *Hub) remove(c *client) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
	}
	h.mu.Unlock()
}

// writeLoop is the ONLY goroutine that writes to this client's connection.
func (h *Hub) writeLoop(c *client) {
	defer c.conn.Close()
	for msg := range c.send {
		if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			h.remove(c)
			for range c.send { // drain until closed so Broadcast never blocks
			}
			return
		}
	}
}

// readLoop drains client messages (none expected) to detect disconnects.
func (h *Hub) readLoop(c *client) {
	defer h.remove(c)
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}

// Broadcast enqueues a message for every connected client. It never writes to a
// connection itself and never blocks: a client whose queue is full simply drops
// this message (dashboards refetch state anyway).
func (h *Hub) Broadcast(msgType string, payload interface{}) {
	data, err := json.Marshal(Message{Type: msgType, Payload: payload})
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.send <- data:
		default: // slow client: drop this message rather than block everyone
		}
	}
}
