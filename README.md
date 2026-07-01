# ColdChain — Temperature Provenance on Hyperledger Fabric

A prototype that proves a temperature-controlled shipment stayed within its allowed
range, using an **ESP32 + DS18B20** probe, a **Go** backend, **Hyperledger Fabric**
(Go chaincode), and a **Next.js** dashboard with role-based access (`seller`,
`shipper`, `user`).

Raw sensor readings are kept **off-chain** (SQLite); the backend batches them and
anchors a **SHA-256 hash + min/max/avg stats + breach/custody/delivery events**
on-chain. The hash makes the off-chain data tamper-evident, and breaches are recorded
immutably and automatically by the chaincode.

```
ESP32+DS18B20 ──HTTP──> Go backend ──┬─> SQLite (off-chain raw readings)
   (WiFi)                            ├─> Fabric Gateway ──> peer (hash + events on-chain)
                                     └─> WebSocket ──> Next.js dashboard (live)
```

See `plan.md` for the full design rationale.

## Layout
| Path | What |
|------|------|
| `chaincode/shipment/` | Go chaincode: shipments, batches, events, RBAC, history |
| `backend/` | Go API: Fabric gateway, REST, JWT roles, SQLite, batcher, websocket |
| `frontend/` | Next.js dashboard (login, live chart, provenance, ledger explorer) |
| `firmware/esp32_ds18b20/` | ESP32 + DS18B20 Arduino sketch |
| `network/` | Scripts to run Fabric, enroll role identities, deploy chaincode |

## Roles
| Login (demo) | Password | Role | Can do |
|--------------|----------|------|--------|
| `seller` | `seller123` | seller | create shipment, transfer custody, mark delivered |
| `shipper` | `shipper123` | shipper | record reading batches (via device), transfer custody |
| `auditor` | `auditor123` | user | read-only: view state, provenance, verify |
| `dev` | `dev123` | developer | demo super-role: passes every gate (mapped to the right Fabric identity per action) |

Roles are enforced **in the chaincode** via an ABAC `role` certificate attribute.

---

## Prerequisites (one-time setup on this machine)
- **Node.js 18+** and **npm** (frontend).
- **Go 1.22+** — installed at `/usr/local/go`. Put it on your PATH:
  ```bash
  echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.bashrc && source ~/.bashrc
  go version    # should print go1.23.x
  ```
- **Docker** running, and your user able to reach it:
  ```bash
  sudo usermod -aG docker $USER        # permanent (needs logout/login)
  # for the current session without re-login:
  sudo chmod 666 /var/run/docker.sock
  docker ps                            # should NOT say "permission denied"
  ```

Two ways to run: **mock ledger** (no Fabric, instant) or the **full stack** (real Fabric).

---

## Quick start (mock ledger — no Fabric needed)
Great for frontend/firmware development.

```bash
# 1. Backend (in-memory ledger)
cd backend
cp .env.example .env          # FABRIC_MODE=mock by default
go run ./cmd/server           # http://localhost:8080

# 2. Frontend
cd ../frontend
cp .env.local.example .env.local
npm install
npm run dev                   # http://localhost:3000
```

Log in as `seller`, create a shipment, then send readings (see "Simulating the ESP32").

---

## Full stack (real Hyperledger Fabric)
Requires Docker. Go 1.22+ and the Fabric images/binaries are installed by step 1.

```bash
cd network

# 1. Install Fabric (binaries + images + samples) — one time
./install-fabric.sh --fabric-version 2.5.10 binary docker samples

# 2. Bring up the network + CA, create channel "coldchain", deploy chaincode
./setup.sh

# 3. Enroll the three role identities (seller/shipper/user) with role attrs
./enroll-roles.sh

# 4. Generate backend/.env pointing at those identities + peer TLS
./gen-backend-env.sh

# 5. Run the backend against the real chain
cd ../backend && go run ./cmd/server      # logs: "ledger: Hyperledger Fabric"

# 6. Run the frontend (separate terminal)
cd ../frontend && npm install && npm run dev
```

Then open **http://localhost:3000** and log in (e.g. `seller` / `seller123`).
The backend log should show `ledger: Hyperledger Fabric` (not `MOCK`).

> Each of steps 5 and 6 runs in its own terminal and stays in the foreground.
> Stop them with `Ctrl+C`. Make sure `go` is on your PATH (see Prerequisites).

---

## Verify it's really on the blockchain
Query the Fabric peer **directly** (bypasses the backend) — great for a demo:
```bash
cd network
./verify-chain.sh            # containers + block height + all shipments (from the ledger)
./verify-chain.sh SHP-100    # + full immutable on-chain history for one shipment
```
The **block height grows with every transaction**, and the data matches the dashboard —
proving the backend isn't faking it.

---

## Starting / stopping / resuming
| Goal | Command |
|------|---------|
| Stop backend / frontend | `Ctrl+C` in their terminals (they are *not* Docker) |
| **Pause** the network, keep all ledger data | `docker stop $(docker ps -q)` |
| **Resume** a paused network | `docker start $(docker ps -aq)` |
| **Tear down** (removes containers **and wipes the ledger + identities**) | `network/teardown.sh` |
| Re-create after a teardown | `setup.sh` → `enroll-roles.sh` → `gen-backend-env.sh` |

> Pause/resume preserves shipments and history. Teardown erases them — only use it when done.

---

## Simulating the ESP32 (no hardware needed)
```bash
# create a shipment first (as seller via the UI or:)
TOKEN=$(curl -s -XPOST localhost:8080/api/auth/login -H 'Content-Type: application/json' \
  -d '{"username":"seller","password":"seller123"}' | sed -E 's/.*"token":"([^"]+)".*/\1/')
curl -s -XPOST localhost:8080/api/shipments -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"id":"SHP-001","description":"Orchid plants","minTempC":25,"maxTempC":40,"custodian":"seller"}'

# push readings (the last one breaches the 25-40 range)
for t in 30.1 31.5 29.8 33.0 44.2; do
  curl -s -XPOST localhost:8080/api/readings -H 'X-Device-Token: dev-device-token' \
    -H 'Content-Type: application/json' \
    -d "{\"shipmentId\":\"SHP-001\",\"deviceId\":\"sim\",\"tempC\":$t}"; echo
done
```
Watch the dashboard: the chart updates live, the band shows 25–40 °C, and a breach
alert appears with an immutable `TEMP_BREACH` event on-chain.

---

## Real ESP32
1. Wire the DS18B20: VDD→3V3, GND→GND, DATA→GPIO 4, **4.7 kΩ pull-up** between DATA and 3V3.
2. Arduino IDE: install the `esp32` board package + `OneWire` and `DallasTemperature` libraries.
3. Edit the CONFIG block in `firmware/esp32_ds18b20/esp32_ds18b20.ino`:
   WiFi creds, `BACKEND_URL` (your computer's **LAN IP**, not localhost), `DEVICE_TOKEN`, `SHIPMENT_ID`.
4. Flash. The backend and ESP32 must be on the same network (or expose the backend via a tunnel).

---

## API summary
| Method | Path | Role | Purpose |
|--------|------|------|---------|
| POST | `/api/auth/login` | — | get JWT |
| POST | `/api/shipments` | seller | create shipment |
| POST | `/api/readings` | device token | ingest a reading |
| POST | `/api/shipments/{id}/transfer` | seller/shipper | custody handoff |
| POST | `/api/shipments/{id}/deliver` | seller | mark delivered |
| GET | `/api/shipments` `/{id}` | any | current on-chain state |
| GET | `/api/shipments/{id}/history` | any | on-chain provenance |
| GET | `/api/shipments/{id}/batches` `/events` `/readings` | any | anchored batches / events / raw readings |
| POST | `/api/shipments/{id}/anchor-filtered` | seller/shipper/dev | **demo button**: filter off-chain readings (out-of-range) → anchor on-chain per sensor |
| GET | `/api/shipments/{id}/chain` | any | **demo button**: everything the ledger knows, read directly from the chain |
| WS | `/ws` | — | live readings, breaches, updates |

## When does data reach the blockchain? (`ANCHOR_MODE`)
- **`manual` (default):** sensor/sim readings go to the **server only** (off-chain SQLite).
  Out-of-range values raise an amber *off-chain* warning in the UI. Nothing touches the
  ledger until you press **⬆ Upload filtered data to blockchain**, which anchors only the
  out-of-range (breach) readings — per sensor, hash + stats — and marks them as uploaded
  so pressing it again never duplicates data.
- **`auto`:** the old behaviour — every batch is anchored automatically as data streams.

Set it in `backend/.env`. The topbar shows the active mode (`anchor: manual`).

## Multiple sensors per shipment
Each reading carries a `deviceId` (set in the firmware CONFIG block). Readings are batched
**per sensor**, so every on-chain batch — and any breach event — is attributed to the exact
probe that produced it. The dashboard shows a *Sensors* list and a *Sensor* column in the
anchored-batches table. To simulate two probes, just POST readings with different `deviceId`s.

## Notes & limitations (prototype)
- **Oracle gap:** the chain proves data wasn't altered *after* recording, not that the
  sensor was honest. Production should sign readings at the edge (secure element).
- The backend is the custodian of the three Fabric identities; a production system would
  use per-user wallets / client-side signing.
- `FABRIC_MODE=mock` is a development convenience, not a blockchain.
