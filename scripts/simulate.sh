#!/usr/bin/env bash
# Drive the sensor-reading engine from the CLI (same effect as the UI panel).
# Every generated reading is committed to the Fabric ledger — no off-chain buffer.
#
#   ./simulate.sh SHP-100                          # stream every 30s to the current stage
#   ./simulate.sh SHP-100 --interval 10            # every 10s (allowed: 10 | 30 | 60)
#   ./simulate.sh SHP-100 --stage S3 --base 4 --noise 1
#   ./simulate.sh SHP-100 --stop                   # stop the stream
#   ./simulate.sh --status                         # status of all streams
set -euo pipefail

API="${API:-http://localhost:8080}"
USERNAME="${CC_USER:-shipper}"
PASSWORD="${CC_PASS:-shipper123}"

login() {
  curl -s -XPOST "$API/api/auth/login" -H 'Content-Type: application/json' \
    -d "{\"username\":\"$USERNAME\",\"password\":\"$PASSWORD\"}" |
    sed -E 's/.*"token":"([^"]+)".*/\1/'
}

TOKEN=$(login)
[[ -z "$TOKEN" ]] && { echo "login failed — is the backend running?"; exit 1; }
AUTH="Authorization: Bearer $TOKEN"

if [[ "${1:-}" == "--status" ]]; then
  curl -s "$API/api/onchain/sensor-sim/status" -H "$AUTH" | python3 -m json.tool
  exit 0
fi

SHIPMENT="${1:-}"
[[ -z "$SHIPMENT" ]] && { echo "usage: $0 <shipmentId> [--interval 10|30|60] [--stage S1..S5] [--base C] [--noise C] [--stop] | --status"; exit 1; }
shift

INTERVAL=30; STAGE=""; BASE=5; NOISE=1.5; STOP=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --interval) INTERVAL="$2"; shift 2;;
    --stage)    STAGE="$2"; shift 2;;
    --base)     BASE="$2"; shift 2;;
    --noise)    NOISE="$2"; shift 2;;
    --stop)     STOP=1; shift;;
    *) echo "unknown arg $1"; exit 1;;
  esac
done

if [[ -n "$STOP" ]]; then
  curl -s -XPOST "$API/api/onchain/sensor-sim/$SHIPMENT/stop" -H "$AUTH" | python3 -m json.tool
  exit 0
fi

BODY="{\"intervalSec\":$INTERVAL,\"baseTempC\":$BASE,\"noiseC\":$NOISE"
[[ -n "$STAGE" ]] && BODY="$BODY,\"stage\":\"$STAGE\""
BODY="$BODY}"

echo "Starting sensor engine for $SHIPMENT (every ${INTERVAL}s, base=${BASE}C ±${NOISE}C${STAGE:+, stage $STAGE})"
curl -s -XPOST "$API/api/onchain/sensor-sim/$SHIPMENT/start" -H "$AUTH" \
  -H 'Content-Type: application/json' -d "$BODY" | python3 -m json.tool
echo "Every reading is committed on-chain. Stop with: $0 $SHIPMENT --stop"
