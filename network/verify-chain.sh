#!/usr/bin/env bash
# Proof that data lives on a real Hyperledger Fabric ledger — queries the peer
# DIRECTLY (not via the backend). Great for a demo.
#
#   ./verify-chain.sh                 # overview: containers, block height, all shipments
#   ./verify-chain.sh SHP-100         # + full on-chain history for one shipment
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TN="$HERE/fabric-samples/test-network"
export PATH="$HERE/fabric-samples/bin:$PATH"
export FABRIC_CFG_PATH="$HERE/fabric-samples/config"

# Peer CLI context: Org1 admin
export CORE_PEER_TLS_ENABLED=true
export CORE_PEER_LOCALMSPID=Org1MSP
export CORE_PEER_TLS_ROOTCERT_FILE="$TN/organizations/peerOrganizations/org1.example.com/peers/peer0.org1.example.com/tls/ca.crt"
export CORE_PEER_MSPCONFIGPATH="$TN/organizations/peerOrganizations/org1.example.com/users/Admin@org1.example.com/msp"
export CORE_PEER_ADDRESS=localhost:7051

CH=coldchain
CC=shipment

echo "================ 1. Fabric containers (the network) ================"
docker ps --format '  {{.Names}}\t{{.Status}}' | grep -E 'orderer|peer0|ca_|shipment' || true

echo
echo "================ 2. Ledger block height (grows with every tx) ======"
peer channel getinfo -c "$CH"

echo
echo "================ 3. All shipments — read straight from the ledger ==="
peer chaincode query -C "$CH" -n "$CC" -c '{"Args":["GetAllSensorShipments"]}' | python3 -m json.tool 2>/dev/null || \
peer chaincode query -C "$CH" -n "$CC" -c '{"Args":["GetAllSensorShipments"]}'

if [[ "${1:-}" != "" ]]; then
  echo
  echo "================ 4. Stage data for $1 (straight from the ledger) ===="
  peer chaincode query -C "$CH" -n "$CC" -c "{\"Args\":[\"GetAllStageData\",\"$1\"]}" | python3 -m json.tool 2>/dev/null || \
  peer chaincode query -C "$CH" -n "$CC" -c "{\"Args\":[\"GetAllStageData\",\"$1\"]}"
  echo
  echo "================ 5. On-chain history for $1 (immutable trail) ======="
  peer chaincode query -C "$CH" -n "$CC" -c "{\"Args\":[\"GetSensorShipmentHistory\",\"$1\"]}" | python3 -m json.tool 2>/dev/null || \
  peer chaincode query -C "$CH" -n "$CC" -c "{\"Args\":[\"GetSensorShipmentHistory\",\"$1\"]}"
fi
