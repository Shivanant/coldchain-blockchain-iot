// Package config loads runtime configuration from environment variables (and an
// optional .env file). The backend always runs against a real Hyperledger Fabric
// network (the FABRIC_* settings below); there is no in-memory / mock mode and no
// off-chain database.
package config

import (
	"os"

	"github.com/joho/godotenv"
)

type RoleIdentity struct {
	CertPath string // X.509 enrollment cert (PEM)
	KeyPath  string // private key (PEM)
	MSPID    string
}

type Config struct {
	Port      string
	JWTSecret string

	// Fabric network connection (always required).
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

// Load reads configuration. It silently ignores a missing .env file.
func Load() *Config {
	_ = godotenv.Load()

	mspID := env("FABRIC_MSP_ID", "Org1MSP")
	c := &Config{
		Port:         env("PORT", "8080"),
		JWTSecret:    env("JWT_SECRET", "dev-secret-change-me"),
		PeerEndpoint: env("FABRIC_PEER_ENDPOINT", "localhost:7051"),
		GatewayPeer:  env("FABRIC_GATEWAY_PEER", "peer0.org1.example.com"),
		TLSCertPath:  env("FABRIC_TLS_CERT", ""),
		Channel:      env("FABRIC_CHANNEL", "coldchain"),
		Chaincode:    env("FABRIC_CHAINCODE", "shipment"),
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
