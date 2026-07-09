package ledger

import (
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/ajna/coldchain/backend/internal/config"
	"github.com/hyperledger/fabric-gateway/pkg/client"
	"github.com/hyperledger/fabric-gateway/pkg/identity"
	gwproto "github.com/hyperledger/fabric-protos-go-apiv2/gateway"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

// FabricLedger talks to a real Hyperledger Fabric network via the Gateway SDK.
// It holds one gateway connection per role identity so the chaincode sees the
// correct "role" attribute on every submitted transaction.
type FabricLedger struct {
	conn      *grpc.ClientConn
	gateways  map[string]*client.Gateway
	contracts map[string]*client.Contract
}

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
		return nil, fmt.Errorf("FABRIC_TLS_CERT is required")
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
		return nil, fmt.Errorf("no role identities configured")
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

// chaincodeRespPrefix strips the transport framing ("chaincode response 500, ")
// from peer error details, leaving the actual chaincode error message.
var chaincodeRespPrefix = regexp.MustCompile(`^chaincode response \d+, `)

// unwrapGatewayErr surfaces the real cause hidden inside a Fabric Gateway error.
// The gateway returns "failed to endorse transaction, see attached details for
// more info" with the chaincode/peer messages tucked into gRPC error details —
// this pulls them out so API clients see the actual reason.
func unwrapGatewayErr(err error) error {
	if err == nil {
		return nil
	}
	var msgs []string
	for _, d := range status.Convert(err).Details() {
		if ed, ok := d.(*gwproto.ErrorDetail); ok {
			m := chaincodeRespPrefix.ReplaceAllString(ed.GetMessage(), "")
			msgs = append(msgs, m)
		}
	}
	if len(msgs) > 0 {
		return fmt.Errorf("%s", strings.Join(msgs, "; "))
	}
	return err
}

// submitResult submits a transaction and returns its result payload (the stored
// object as JSON).
func (f *FabricLedger) submitResult(role, fn string, args ...string) (json.RawMessage, error) {
	c, err := f.contractFor(role)
	if err != nil {
		return nil, err
	}
	res, err := c.SubmitTransaction(fn, args...)
	if err != nil {
		return nil, unwrapGatewayErr(err)
	}
	if len(res) == 0 {
		return json.RawMessage("null"), nil
	}
	return json.RawMessage(res), nil
}

func (f *FabricLedger) evaluate(role, fn string, args ...string) (json.RawMessage, error) {
	c, err := f.contractFor(role)
	if err != nil {
		return nil, err
	}
	res, err := c.EvaluateTransaction(fn, args...)
	if err != nil {
		return nil, unwrapGatewayErr(err)
	}
	if len(res) == 0 {
		return json.RawMessage("null"), nil
	}
	return json.RawMessage(res), nil
}

func (f *FabricLedger) PostShipment(role, shipmentID, sensorID, description string, attributes map[string]interface{}) (json.RawMessage, error) {
	attrs, err := json.Marshal(attributes)
	if err != nil {
		return nil, err
	}
	return f.submitResult(role, "PostShipment", shipmentID, sensorID, description, string(attrs))
}

func (f *FabricLedger) GetSensorShipment(shipmentID, sensorID string) (json.RawMessage, error) {
	return f.evaluate("user", "GetSensorShipment", shipmentID, sensorID)
}

func (f *FabricLedger) GetAllSensorShipments() (json.RawMessage, error) {
	return f.evaluate("user", "GetAllSensorShipments")
}

func (f *FabricLedger) GetSensorShipmentHistory(shipmentID string) (json.RawMessage, error) {
	return f.evaluate("user", "GetSensorShipmentHistory", shipmentID)
}

func (f *FabricLedger) PostStageData(role string, d StageDataArgs) (json.RawMessage, error) {
	attrs, err := json.Marshal(d.Attributes)
	if err != nil {
		return nil, err
	}
	readings, err := json.Marshal(d.Readings)
	if err != nil {
		return nil, err
	}
	return f.submitResult(role, "PostStageData", d.ShipmentID, d.Stage, d.SensorID, string(attrs), string(readings))
}

func (f *FabricLedger) GetStageData(shipmentID, stage string) (json.RawMessage, error) {
	return f.evaluate("user", "GetStageData", shipmentID, stage)
}

func (f *FabricLedger) GetAllStageData(shipmentID string) (json.RawMessage, error) {
	return f.evaluate("user", "GetAllStageData", shipmentID)
}
