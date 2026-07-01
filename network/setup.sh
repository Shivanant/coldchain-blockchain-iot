#!/usr/bin/env bash
# Bring up the Fabric test-network with a CA, create the "coldchain" channel,
# and deploy the Go "shipment" chaincode. Idempotent: tears down first.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
export PATH="$HERE/fabric-samples/bin:/usr/local/go/bin:$PATH"
export FABRIC_CFG_PATH="$HERE/fabric-samples/config"

CHANNEL="coldchain"
CC_NAME="shipment"
CC_PATH="$HERE/../chaincode/shipment"

cd "$HERE/fabric-samples/test-network"

echo "==> Tearing down any existing network"
./network.sh down || true

echo "==> Bringing up network + CA + channel '$CHANNEL'"
./network.sh up createChannel -c "$CHANNEL" -ca

echo "==> Deploying chaincode '$CC_NAME' (Go) with Org1-only endorsement"
./network.sh deployCC \
  -c "$CHANNEL" \
  -ccn "$CC_NAME" \
  -ccp "$CC_PATH" \
  -ccl go \
  -ccep "OR('Org1MSP.member')"

echo "==> Done. Next: ./enroll-roles.sh  then  ./gen-backend-env.sh"
