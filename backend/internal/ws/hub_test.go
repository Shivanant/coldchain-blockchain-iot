package ws

// Regression test for the "concurrent write to websocket connection" panic:
// Broadcast used to write to each connection from the calling goroutine, so an
// HTTP handler and the sensor engine broadcasting at the same instant crashed
// the server. Broadcast must be safe from any number of goroutines.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// httpHandler routes /ws to the hub, mirroring the real server's route.
func httpHandler(h *Hub) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", h.HandleWS)
	return mux
}

func TestConcurrentBroadcastsDoNotPanic(t *testing.T) {
	hub := NewHub()
	srv := httptest.NewServer(httpHandler(hub))
	defer srv.Close()

	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	// Connect several dashboard clients that read everything they receive.
	var received sync.WaitGroup
	const clients = 3
	conns := make([]*websocket.Conn, 0, clients)
	for i := 0; i < clients; i++ {
		conn, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		conns = append(conns, conn)
		received.Add(1)
		go func(conn *websocket.Conn) {
			defer received.Done()
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
			}
		}(conn)
	}

	// Hammer Broadcast from many goroutines at once — this used to panic with
	// "concurrent write to websocket connection".
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				hub.Broadcast("sensorReading", map[string]interface{}{
					"goroutine": g, "seq": i, "tempC": 5.0,
				})
			}
		}(g)
	}
	wg.Wait()

	// Give writers a moment to flush, then drop the clients. (Websocket conns are
	// hijacked, so httptest's CloseClientConnections would NOT close them.)
	time.Sleep(100 * time.Millisecond)
	for _, c := range conns {
		c.Close()
	}
	received.Wait()
}

func TestBroadcastAfterClientGoneDoesNotBlock(t *testing.T) {
	hub := NewHub()
	srv := httptest.NewServer(httpHandler(hub))
	defer srv.Close()

	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	conn.Close() // client disappears immediately

	done := make(chan struct{})
	go func() {
		for i := 0; i < 500; i++ {
			hub.Broadcast("stageUpdate", map[string]int{"i": i})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Broadcast blocked on a dead client")
	}
}
