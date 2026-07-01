// Package store is the off-chain store for raw sensor readings (SQLite, pure-Go
// driver). Only batch hashes + stats go on-chain; the full readings live here.
package store

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

type Reading struct {
	ID         int64   `json:"id"`
	ShipmentID string  `json:"shipmentId"`
	DeviceID   string  `json:"deviceId"`
	TempC      float64 `json:"tempC"`
	Ts         string  `json:"ts"`        // device-reported timestamp (RFC3339)
	ReceivedAt string  `json:"receivedAt"`
	Anchored   bool    `json:"anchored"` // already uploaded to the blockchain?
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS readings (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			shipment_id TEXT NOT NULL,
			device_id   TEXT NOT NULL,
			temp_c      REAL NOT NULL,
			ts          TEXT NOT NULL,
			received_at TEXT NOT NULL,
			anchored    INTEGER NOT NULL DEFAULT 0
		);
		CREATE INDEX IF NOT EXISTS idx_readings_shipment ON readings(shipment_id);
	`); err != nil {
		return nil, fmt.Errorf("init schema: %w", err)
	}
	// Migration for databases created before the anchored column existed.
	_, _ = db.Exec(`ALTER TABLE readings ADD COLUMN anchored INTEGER NOT NULL DEFAULT 0`)
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Insert stores a raw reading and returns the populated row.
func (s *Store) Insert(shipmentID, deviceID string, tempC float64, ts string) (*Reading, error) {
	if ts == "" {
		ts = time.Now().UTC().Format(time.RFC3339)
	}
	receivedAt := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.Exec(
		`INSERT INTO readings (shipment_id, device_id, temp_c, ts, received_at) VALUES (?,?,?,?,?)`,
		shipmentID, deviceID, tempC, ts, receivedAt,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &Reading{ID: id, ShipmentID: shipmentID, DeviceID: deviceID, TempC: tempC, Ts: ts, ReceivedAt: receivedAt}, nil
}

// ListByShipment returns the most recent `limit` readings for a shipment, oldest first.
func (s *Store) ListByShipment(shipmentID string, limit int) ([]Reading, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := s.db.Query(
		`SELECT id, shipment_id, device_id, temp_c, ts, received_at, anchored
		 FROM readings WHERE shipment_id = ? ORDER BY id DESC LIMIT ?`,
		shipmentID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Reading
	for rows.Next() {
		var r Reading
		var anch int
		if err := rows.Scan(&r.ID, &r.ShipmentID, &r.DeviceID, &r.TempC, &r.Ts, &r.ReceivedAt, &anch); err != nil {
			return nil, err
		}
		r.Anchored = anch != 0
		out = append(out, r)
	}
	// reverse to oldest-first
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// ListOutOfRangeUnanchored returns readings outside [minC, maxC] that have not
// yet been uploaded to the blockchain, oldest first.
func (s *Store) ListOutOfRangeUnanchored(shipmentID string, minC, maxC float64) ([]Reading, error) {
	rows, err := s.db.Query(
		`SELECT id, shipment_id, device_id, temp_c, ts, received_at, anchored
		 FROM readings
		 WHERE shipment_id = ? AND anchored = 0 AND (temp_c > ? OR temp_c < ?)
		 ORDER BY id ASC`,
		shipmentID, maxC, minC,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Reading
	for rows.Next() {
		var r Reading
		var anch int
		if err := rows.Scan(&r.ID, &r.ShipmentID, &r.DeviceID, &r.TempC, &r.Ts, &r.ReceivedAt, &anch); err != nil {
			return nil, err
		}
		r.Anchored = anch != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkAnchored flags readings as uploaded to the blockchain.
func (s *Store) MarkAnchored(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`UPDATE readings SET anchored = 1 WHERE id = ?`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, id := range ids {
		if _, err := stmt.Exec(id); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
