// Package config loads runtime configuration from environment variables (and an
// optional .env file). It supports two ledger modes: "mock" (in-memory, for
// development without a running Fabric network) and "fabric" (the real network).
package config

import (
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

type RoleIdentity struct {
	CertPath string // X.509 enrollment cert (PEM)
	KeyPath  string // private key (PEM)
	MSPID    string
}

type Config struct {
	Port        string
	JWTSecret   string
	DeviceToken string // shared token the ESP32 presents on /api/readings

	LedgerMode string // "mock" | "fabric"

	// AnchorMode controls when sensor data reaches the blockchain:
	//   "manual" (default) — readings stay off-chain; only the explicit
	//                        "upload filtered data" action anchors breach data.
	//   "auto"             — every batch is anchored automatically (old behaviour).
	AnchorMode string

	// Batching of off-chain readings before anchoring a hash on-chain.
	BatchSize        int
	BatchIntervalSec int

	// Fabric network (used only when LedgerMode == "fabric").
	PeerEndpoint string // host:port of the gateway peer
	GatewayPeer  string // TLS server name override for the peer
	TLSCertPath  string // peer TLS CA cert (PEM)
	Channel      string
	Chaincode    string

	// Per-role signing identities (enrolled with a "role" cert attribute).
	Identities map[string]RoleIdentity
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// Load reads configuration. It silently ignores a missing .env file.
func Load() *Config {
	_ = godotenv.Load()

	mspID := env("FABRIC_MSP_ID", "Org1MSP")
	c := &Config{
		Port:             env("PORT", "8080"),
		JWTSecret:        env("JWT_SECRET", "dev-secret-change-me"),
		DeviceToken:      env("DEVICE_TOKEN", "dev-device-token"),
		LedgerMode:       env("FABRIC_MODE", "mock"),
		AnchorMode:       env("ANCHOR_MODE", "manual"),
		BatchSize:        envInt("BATCH_SIZE", 5),
		BatchIntervalSec: envInt("BATCH_INTERVAL_SEC", 20),
		PeerEndpoint:     env("FABRIC_PEER_ENDPOINT", "localhost:7051"),
		GatewayPeer:      env("FABRIC_GATEWAY_PEER", "peer0.org1.example.com"),
		TLSCertPath:      env("FABRIC_TLS_CERT", ""),
		Channel:          env("FABRIC_CHANNEL", "coldchain"),
		Chaincode:        env("FABRIC_CHAINCODE", "shipment"),
		Identities: map[string]RoleIdentity{
			"seller": {
				CertPath: env("FABRIC_SELLER_CERT", ""),
				KeyPath:  env("FABRIC_SELLER_KEY", ""),
				MSPID:    mspID,
			},
			"shipper": {
				CertPath: env("FABRIC_SHIPPER_CERT", ""),
				KeyPath:  env("FABRIC_SHIPPER_KEY", ""),
				MSPID:    mspID,
			},
			"user": {
				CertPath: env("FABRIC_USER_CERT", ""),
				KeyPath:  env("FABRIC_USER_KEY", ""),
				MSPID:    mspID,
			},
		},
	}
	return c
}
