#!/usr/bin/env bash
# Register + enroll the three role identities (seller, shipper, user) under the
# Org1 CA, each carrying a "role" certificate attribute that the chaincode reads
# for RBAC. Outputs MSPs to network/identities/<role>/msp.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TN="$HERE/fabric-samples/test-network"
export PATH="$HERE/fabric-samples/bin:$PATH"
export FABRIC_CA_CLIENT_HOME="$TN/organizations/peerOrganizations/org1.example.com"

CA_TLS="$TN/organizations/fabric-ca/org1/tls-cert.pem"
OUT="$HERE/identities"
MSP_CONFIG="$TN/organizations/peerOrganizations/org1.example.com/msp/config.yaml"

if [[ ! -f "$CA_TLS" ]]; then
  echo "ERROR: CA TLS cert not found at $CA_TLS — run ./setup.sh first." >&2
  exit 1
fi

mkdir -p "$OUT"

register_enroll() {
  local name="$1" secret="$2" role="$3"
  echo "==> $name (role=$role)"
  fabric-ca-client register --caname ca-org1 \
    --id.name "$name" --id.secret "$secret" --id.type client \
    --id.attrs "role=$role:ecert" \
    --tls.certfiles "$CA_TLS" 2>/dev/null || echo "   (already registered)"
  fabric-ca-client enroll -u "https://$name:$secret@localhost:7054" --caname ca-org1 \
    -M "$OUT/$name/msp" --enrollment.attrs "role,hf.Type,hf.EnrollmentID" \
    --tls.certfiles "$CA_TLS"
  # NodeOU config (harmless for the gateway client identity).
  [[ -f "$MSP_CONFIG" ]] && cp "$MSP_CONFIG" "$OUT/$name/msp/config.yaml" || true
}

register_enroll seller  sellerpw  seller
register_enroll shipper shipperpw shipper
register_enroll user    userpw    user

echo "==> Enrolled identities written to $OUT"
echo "==> Next: ./gen-backend-env.sh"
