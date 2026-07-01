#!/usr/bin/env bash
# Fake sensor-data generator (standalone; same effect as the UI Simulation panel).
#
#   ./simulate.sh SHP-100                      # stream in-range data every 2s
#   ./simulate.sh SHP-100 --interval 1         # every 1s
#   ./simulate.sh SHP-100 --base 38 --noise 3  # hotter + noisier (occasional breach)
#   ./simulate.sh SHP-100 --spike 45 3         # inject 3 breach readings and exit
#
# Talks to the backend ingest API exactly like the ESP32 does.
set -euo pipefail

API="${API:-http://localhost:8080}"
TOKEN="${DEVICE_TOKEN:-dev-device-token}"
DEVICE="${DEVICE_ID:-sim-script-1}"

SHIPMENT="${1:-}"
[[ -z "$SHIPMENT" ]] && { echo "usage: $0 <shipmentId> [--interval s] [--base C] [--noise C] [--spike tempC count]"; exit 1; }
shift

INTERVAL=2; BASE=32; NOISE=1.5; SPIKE=""; SPIKE_N=3
while [[ $# -gt 0 ]]; do
  case "$1" in
    --interval) INTERVAL="$2"; shift 2;;
    --base)     BASE="$2"; shift 2;;
    --noise)    NOISE="$2"; shift 2;;
    --spike)    SPIKE="$2"; SPIKE_N="${3:-3}"; shift 3;;
    *) echo "unknown arg $1"; exit 1;;
  esac
done

send() { # send <tempC>
  curl -s -o /dev/null -w "%{http_code}" -XPOST "$API/api/readings" \
    -H "X-Device-Token: $TOKEN" -H 'Content-Type: application/json' \
    -d "{\"shipmentId\":\"$SHIPMENT\",\"deviceId\":\"$DEVICE\",\"tempC\":$1}"
}

if [[ -n "$SPIKE" ]]; then
  echo "Injecting $SPIKE_N breach reading(s) @ ${SPIKE}C into $SHIPMENT"
  for _ in $(seq 1 "$SPIKE_N"); do
    code=$(send "$SPIKE"); echo "  -> HTTP $code  temp=${SPIKE}"
  done
  exit 0
fi

echo "Streaming fake data to $SHIPMENT every ${INTERVAL}s (base=${BASE}C noise=±${NOISE}C). Ctrl+C to stop."
while true; do
  T=$(awk -v b="$BASE" -v n="$NOISE" 'BEGIN{srand(); printf "%.1f", b + (rand()*2-1)*n}')
  code=$(send "$T")
  echo "$(date +%T)  temp=${T}C  -> HTTP $code"
  sleep "$INTERVAL"
done
