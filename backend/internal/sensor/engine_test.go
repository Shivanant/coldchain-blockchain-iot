package sensor

// Unit tests for the sensor engine. stubLedger is a TEST-ONLY double of the
// Ledger port (never compiled into the server binary) so the engine's ticking,
// validation and stop behaviour can be verified without a running Fabric network.

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ajna/coldchain/backend/internal/ledger"
	"github.com/ajna/coldchain/backend/internal/ws"
)

type stubLedger struct {
	mu       sync.Mutex
	shipment map[string]interface{} // returned by GetSensorShipment
	posts    []ledger.StageDataArgs
	postErr  error
	shipErr  error
}

func (s *stubLedger) GetSensorShipment(id, sensorID string) (json.RawMessage, error) {
	if s.shipErr != nil {
		return nil, s.shipErr
	}
	return json.Marshal(s.shipment)
}
func (s *stubLedger) PostStageData(role string, d ledger.StageDataArgs) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.postErr != nil {
		return nil, s.postErr
	}
	s.posts = append(s.posts, d)
	return json.RawMessage(`{"docType":"stageData"}`), nil
}
func (s *stubLedger) postCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.posts)
}
func (s *stubLedger) PostShipment(role, id, sensor, desc string, attrs map[string]interface{}) (json.RawMessage, error) {
	return nil, nil
}
func (s *stubLedger) GetAllSensorShipments() (json.RawMessage, error)             { return nil, nil }
func (s *stubLedger) GetSensorShipmentHistory(id string) (json.RawMessage, error) { return nil, nil }
func (s *stubLedger) GetStageData(id, st string) (json.RawMessage, error)         { return nil, nil }
func (s *stubLedger) GetAllStageData(id string) (json.RawMessage, error)          { return nil, nil }
func (s *stubLedger) Close() error                                                { return nil }
func (s *stubLedger) Mode() string                                                { return "stub" }

func newTestEngine(led ledger.Ledger) *Engine { return New(led, ws.NewHub()) }

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timeout waiting for: " + msg)
}

func TestStartValidatesInterval(t *testing.T) {
	e := newTestEngine(&stubLedger{shipment: map[string]interface{}{"sensorId": "S-1"}})
	if _, err := e.Start("SHP-1", Config{IntervalSec: 7}); err == nil ||
		!strings.Contains(err.Error(), "intervalSec must be one of") {
		t.Fatalf("expected interval validation error, got %v", err)
	}
	for _, iv := range AllowedIntervals {
		st, err := e.Start("SHP-1", Config{IntervalSec: iv})
		if err != nil {
			t.Fatalf("interval %d should be allowed: %v", iv, err)
		}
		if st.Config.IntervalSec != iv {
			t.Fatalf("interval %d not applied", iv)
		}
		e.Stop("SHP-1")
	}
}

func TestStartRequiresOnchainShipment(t *testing.T) {
	e := newTestEngine(&stubLedger{shipErr: fmt.Errorf("shipment GHOST does not exist")})
	if _, err := e.Start("GHOST", Config{IntervalSec: 10}); err == nil ||
		!strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("expected does-not-exist error, got %v", err)
	}
}

func TestStartRefusesCompleteShipment(t *testing.T) {
	e := newTestEngine(&stubLedger{shipment: map[string]interface{}{"sensorId": "S-1", "status": "COMPLETE"}})
	if _, err := e.Start("SHP-1", Config{IntervalSec: 10}); err == nil ||
		!strings.Contains(err.Error(), "complete") {
		t.Fatalf("expected complete-shipment error, got %v", err)
	}
}

func TestDefaultsComeFromChain(t *testing.T) {
	led := &stubLedger{shipment: map[string]interface{}{
		"sensorId": "SENS-42", "currentStage": "S3", "status": "IN_TRANSIT",
	}}
	e := newTestEngine(led)
	st, err := e.Start("SHP-1", Config{IntervalSec: 10})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop("SHP-1")
	if st.Config.SensorID != "SENS-42" || st.Config.Stage != "S3" {
		t.Fatalf("defaults not derived from chain: %+v", st.Config)
	}
	if st.Config.BaseTempC != 5.0 || st.Config.NoiseC != 1.5 || st.Config.BaseHumidity != 55 {
		t.Fatalf("numeric defaults wrong: %+v", st.Config)
	}
}

func TestTickPostsReadingOnchainAndStopHalts(t *testing.T) {
	led := &stubLedger{shipment: map[string]interface{}{"sensorId": "S-1", "currentStage": "S2"}}
	e := newTestEngine(led)
	if _, err := e.Start("SHP-9", Config{IntervalSec: 10, BaseTempC: 5, NoiseC: 1}); err != nil {
		t.Fatal(err)
	}
	// The first reading is posted immediately (before the first 10s tick).
	waitFor(t, func() bool { return led.postCount() >= 1 }, "first on-chain post")

	led.mu.Lock()
	post := led.posts[0]
	led.mu.Unlock()
	if post.ShipmentID != "SHP-9" || post.Stage != "S2" || post.SensorID != "S-1" {
		t.Fatalf("bad post args: %+v", post)
	}
	if len(post.Readings) != 1 {
		t.Fatalf("expected exactly 1 reading per tick, got %d", len(post.Readings))
	}
	rd := post.Readings[0]
	if rd.TempC < 4 || rd.TempC > 6 {
		t.Fatalf("tempC %.1f outside base±noise", rd.TempC)
	}
	if !strings.HasSuffix(rd.Ts, "Z") {
		t.Fatalf("timestamp not UTC/GMT: %s", rd.Ts)
	}

	waitFor(t, func() bool {
		for _, s := range e.StatusAll() {
			if s.ShipmentID == "SHP-9" && s.Sent >= 1 {
				return true
			}
		}
		return false
	}, "status Sent counter")

	e.Stop("SHP-9")
	n := led.postCount()
	time.Sleep(150 * time.Millisecond)
	if led.postCount() != n {
		t.Fatal("engine kept posting after Stop")
	}
	for _, s := range e.StatusAll() {
		if s.ShipmentID == "SHP-9" && s.Running {
			t.Fatal("status still running after Stop")
		}
	}
}

func TestAutoStopWhenShipmentCompletes(t *testing.T) {
	led := &stubLedger{
		shipment: map[string]interface{}{"sensorId": "S-1"},
		postErr:  fmt.Errorf("shipment SHP-2 is already complete; cannot post more stage data"),
	}
	e := newTestEngine(led)
	if _, err := e.Start("SHP-2", Config{IntervalSec: 10}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		for _, s := range e.StatusAll() {
			if s.ShipmentID == "SHP-2" && !s.Running && s.LastError != "" {
				return true
			}
		}
		return false
	}, "auto-stop on complete shipment")
}

func TestRestartReconfiguresWithoutPanic(t *testing.T) {
	led := &stubLedger{shipment: map[string]interface{}{"sensorId": "S-1"}}
	e := newTestEngine(led)
	if _, err := e.Start("SHP-3", Config{IntervalSec: 10}); err != nil {
		t.Fatal(err)
	}
	e.Stop("SHP-3") // stopped run stays in the map
	// Restarting after a stop must not double-close the old channel.
	if _, err := e.Start("SHP-3", Config{IntervalSec: 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Start("SHP-3", Config{IntervalSec: 60}); err != nil { // live reconfigure
		t.Fatal(err)
	}
	e.Stop("SHP-3")
}
