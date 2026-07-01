package ledger

import (
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/ajna/coldchain/backend/internal/config"
	"github.com/hyperledger/fabric-gateway/pkg/client"
	"github.com/hyperledger/fabric-gateway/pkg/identity"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// FabricLedger talks to a real Hyperledger Fabric network via the Gateway SDK.
// It holds one gateway connection per role identity so the chaincode sees the
// correct "role" attribute on every submitted transaction.
type FabricLedger struct {
	conn      *grpc.ClientConn
	gateways  map[string]*client.Gateway
	contracts map[string]*client.Contract
}

func ffloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func newGrpcConnection(tlsCertPath, peerEndpoint, gatewayPeer string) (*grpc.ClientConn, error) {
	pem, err := os.ReadFile(tlsCertPath)
	if err != nil {
		return nil, fmt.Errorf("read TLS cert %s: %w", tlsCertPath, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("failed to add TLS cert from %s", tlsCertPath)
	}
	creds := credentials.NewClientTLSFromCert(pool, gatewayPeer)
	return grpc.NewClient(peerEndpoint, grpc.WithTransportCredentials(creds))
}

func newIdentity(certPath, mspID string) (*identity.X509Identity, error) {
	pem, err := os.ReadFile(certPath)
	if err != nil {
		return nil, fmt.Errorf("read cert %s: %w", certPath, err)
	}
	cert, err := identity.CertificateFromPEM(pem)
	if err != nil {
		return nil, err
	}
	return identity.NewX509Identity(mspID, cert)
}

func newSign(keyPath string) (identity.Sign, error) {
	pem, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read key %s: %w", keyPath, err)
	}
	pk, err := identity.PrivateKeyFromPEM(pem)
	if err != nil {
		return nil, err
	}
	return identity.NewPrivateKeySign(pk)
}

// NewFabricLedger connects one gateway per configured role identity.
func NewFabricLedger(cfg *config.Config) (*FabricLedger, error) {
	if cfg.TLSCertPath == "" {
		return nil, fmt.Errorf("FABRIC_TLS_CERT is required in fabric mode")
	}
	conn, err := newGrpcConnection(cfg.TLSCertPath, cfg.PeerEndpoint, cfg.GatewayPeer)
	if err != nil {
		return nil, err
	}

	fl := &FabricLedger{
		conn:      conn,
		gateways:  map[string]*client.Gateway{},
		contracts: map[string]*client.Contract{},
	}

	for role, ri := range cfg.Identities {
		if ri.CertPath == "" || ri.KeyPath == "" {
			continue // role not configured; skip
		}
		id, err := newIdentity(ri.CertPath, ri.MSPID)
		if err != nil {
			fl.Close()
			return nil, fmt.Errorf("identity for role %s: %w", role, err)
		}
		sign, err := newSign(ri.KeyPath)
		if err != nil {
			fl.Close()
			return nil, fmt.Errorf("sign for role %s: %w", role, err)
		}
		gw, err := client.Connect(id,
			client.WithSign(sign),
			client.WithClientConnection(conn),
			client.WithEvaluateTimeout(10*time.Second),
			client.WithEndorseTimeout(15*time.Second),
			client.WithSubmitTimeout(15*time.Second),
			client.WithCommitStatusTimeout(60*time.Second),
		)
		if err != nil {
			fl.Close()
			return nil, fmt.Errorf("connect gateway for role %s: %w", role, err)
		}
		fl.gateways[role] = gw
		fl.contracts[role] = gw.GetNetwork(cfg.Channel).GetContract(cfg.Chaincode)
	}

	if len(fl.contracts) == 0 {
		fl.Close()
		return nil, fmt.Errorf("no role identities configured for fabric mode")
	}
	return fl, nil
}

func (f *FabricLedger) Mode() string { return "fabric" }

func (f *FabricLedger) Close() error {
	for _, gw := range f.gateways {
		gw.Close()
	}
	if f.conn != nil {
		return f.conn.Close()
	}
	return nil
}

// contractFor returns the contract bound to the given role identity, falling
// back to any available identity for read-only queries.
func (f *FabricLedger) contractFor(role string) (*client.Contract, error) {
	if c, ok := f.contracts[role]; ok {
		return c, nil
	}
	for _, c := range f.contracts {
		return c, nil // any identity can perform queries
	}
	return nil, fmt.Errorf("no fabric identity available for role %q", role)
}

func (f *FabricLedger) submit(role, fn string, args ...string) error {
	c, err := f.contractFor(role)
	if err != nil {
		return err
	}
	_, err = c.SubmitTransaction(fn, args...)
	return err
}

func (f *FabricLedger) evaluate(role, fn string, args ...string) (json.RawMessage, error) {
	c, err := f.contractFor(role)
	if err != nil {
		return nil, err
	}
	res, err := c.EvaluateTransaction(fn, args...)
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return json.RawMessage("null"), nil
	}
	return json.RawMessage(res), nil
}

func (f *FabricLedger) CreateShipment(role, id, description string, minTempC, maxTempC float64, custodian string) error {
	return f.submit(role, "CreateShipment", id, description, ffloat(minTempC), ffloat(maxTempC), custodian)
}

func (f *FabricLedger) RecordReadingBatch(role string, b BatchArgs) (bool, error) {
	err := f.submit(role, "RecordReadingBatch",
		b.ShipmentID, strconv.Itoa(b.Seq), b.FromTs, b.ToTs, b.DataHash,
		strconv.Itoa(b.Count), ffloat(b.MinTempC), ffloat(b.MaxTempC), ffloat(b.AvgTempC), b.DeviceID)
	if err != nil {
		return false, err
	}
	// Determine breach by reading back the shipment's allowed range.
	breach := false
	if raw, qerr := f.QueryShipment(b.ShipmentID); qerr == nil {
		var sh Shipment
		if json.Unmarshal(raw, &sh) == nil {
			breach = b.MaxTempC > sh.MaxTempC || b.MinTempC < sh.MinTempC
		}
	}
	return breach, nil
}

func (f *FabricLedger) TransferCustody(role, id, toParty string) error {
	return f.submit(role, "TransferCustody", id, toParty)
}

func (f *FabricLedger) DeliverShipment(role, id string) error {
	return f.submit(role, "DeliverShipment", id)
}

func (f *FabricLedger) QueryShipment(id string) (json.RawMessage, error) {
	return f.evaluate("user", "QueryShipment", id)
}
func (f *FabricLedger) QueryAllShipments() (json.RawMessage, error) {
	return f.evaluate("user", "QueryAllShipments")
}
func (f *FabricLedger) GetShipmentBatches(id string) (json.RawMessage, error) {
	return f.evaluate("user", "GetShipmentBatches", id)
}
func (f *FabricLedger) GetShipmentEvents(id string) (json.RawMessage, error) {
	return f.evaluate("user", "GetShipmentEvents", id)
}
func (f *FabricLedger) GetShipmentHistory(id string) (json.RawMessage, error) {
	return f.evaluate("user", "GetShipmentHistory", id)
}
