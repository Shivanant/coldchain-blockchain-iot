# ColdChain — Supply-Chain Provenance on Hyperledger Fabric

A shipment-provenance system where shipment and per-stage sensor data is written **directly
onto Hyperledger Fabric** (Go chaincode), served by a **Go** backend and a **Next.js**
dashboard with role-based access (`seller`, `shipper`, `user`).

**No database.** Every write is a Fabric transaction and every read comes straight from the
ledger — there is no off-chain store anywhere, so the blockchain is the single source of
truth end to end (integrity by design). There is also **no mock/in-memory mode**: the backend
always runs against a real Fabric network and fails fast at startup if it can't reach one.

```
Sensor engine (10s/30s/1min) ─┐
UI / API clients ─────────────┴─> Go backend ──Fabric Gateway──> peer (chaincode: shipments + S1–S5 stage data)
                                      │
                                      └──WebSocket──> Next.js dashboard (live updates)
```

See `plan.md` for the design rationale and `DEPLOYMENT.md` for the AWS deployment plan.

## Layout
| Path | What |
|------|------|
| `chaincode/shipment/` | Go chaincode: shipments, stages (S1–S5), RBAC, on-chain history |
| `backend/` | Go API: Fabric Gateway client, REST, JWT roles, websocket, sensor engine |
| `frontend/` | Next.js dashboard (register shipments, stage timeline, live on-chain chart, sensor engine controls) |
| `network/` | Scripts to run Fabric, enroll role identities, deploy chaincode |
| `scripts/simulate.sh` | CLI for the sensor engine (start/stop/status) |
| `firmware/esp32_ds18b20/` | Leftover ESP32 sketch from an earlier ingest flow — **not wired** to the current API |

## Roles
| Login (demo) | Password | Role | Can do |
|--------------|----------|------|--------|
| `seller` | `seller123` | seller | register shipments, post stage data, run the sensor engine |
| `shipper` | `shipper123` | shipper | post stage / sensor data, run the sensor engine |
| `auditor` | `auditor123` | user | read-only: view state, stages, provenance history |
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

The backend runs **only** against a real Hyperledger Fabric network. The setup below is
required; the backend **fails fast** at startup if the network isn't reachable (it never
serves fake data).

---

## Run it (Hyperledger Fabric)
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
The backend log should show `ledger: Hyperledger Fabric`.

> Each of steps 5 and 6 runs in its own terminal and stays in the foreground.
> Stop them with `Ctrl+C`. Make sure `go` is on your PATH (see Prerequisites).
> If you had the network running with the previous chaincode, re-run `./setup.sh`
> (it redeploys the chaincode; note it also resets the ledger).

---

## Verify it's really on the blockchain
Query the Fabric peer **directly** (bypasses the backend) — great for a demo:
```bash
cd network
./verify-chain.sh            # containers + block height + all shipments (from the ledger)
./verify-chain.sh SHP-100    # + stage data + full immutable on-chain history for one shipment
```
The **block height grows with every sensor reading**, and the data matches the dashboard —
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

## Core flow: shipment + stage (S1–S5) data — straight on-chain
Shipment and per-stage data is written **directly to the ledger**. Each write is a Fabric
transaction; each read comes straight from the chain.

**Stages (S1–S5)** come from the data provider's supply-chain flow. Each stage carries its own
attribute set (`GET /api/onchain/stage-schema` returns the reference). The **exact request JSON
is still being finalised**, so the stage payload is a **flexible `attributes` object** — any keys
are accepted, and when the final JSON lands it works with no code change. **Timestamps are set
server-side in UTC/GMT**; the UI converts them to local time only for display (`fmtLocal()` in
`frontend/lib/api.ts`).

| Stage | Meaning | Typical attributes |
|-------|---------|--------------------|
| S1 | Production order starts a shipment (smart-contract START) | shipmentId, prodId, location, producerId, prodStartDate, expProdEndDate, volume |
| S2 | Produced → "ready for sale" | alerts, prodEndDate, fairTradeProof, organicProduction, sustainableMaterial |
| S3 | Independent QC (record if ≥85%) | date, controlInstanceId, percentAchieved |
| S4 | QR-marked & packaged | date, sustainablePackaging |
| S5 | Shipped to retail (on time/budget/quality) | transitStartDate, expArrivalDate, receiver, origin, destination, alerts |

**Chaincode:** `PostShipment`, `GetSensorShipment`, `GetAllSensorShipments`, `PostStageData`,
`GetStageData`, `GetAllStageData`, `GetSensorShipmentHistory`.
Re-posting the same stage **merges attributes** (new keys win) and **appends readings**. Posting a
stage named `complete` marks the shipment `COMPLETE` (no further stage data accepted).

```bash
B=localhost:8080
TOKEN=$(curl -s -XPOST $B/api/auth/login -H 'Content-Type: application/json' \
  -d '{"username":"seller","password":"seller123"}' | sed -E 's/.*"token":"([^"]+)".*/\1/')
AUTH="Authorization: Bearer $TOKEN"; JSON="Content-Type: application/json"

# 1. register shipment (S1 attributes) — straight on-chain
curl -s -XPOST $B/api/onchain/shipments -H "$AUTH" -H "$JSON" -d '{
  "shipmentId":"SHP-900","sensorId":"SENS-1","description":"Organic coffee lot",
  "attributes":{"prodId":"PRD-9","location":"Farm-A","producerId":"PROD-1",
                "prodStartDate":"2026-07-01","expProdEndDate":"2026-07-20","volume":1000}}'

# 2. post a stage — flat body (shipmentId + sensorId + stage in one JSON)
curl -s -XPOST $B/api/onchain/stage-data -H "$AUTH" -H "$JSON" -d '{
  "shipmentId":"SHP-900","sensorId":"SENS-1","stage":"S3",
  "attributes":{"date":"2026-07-20","controlInstanceId":"QC-3","percentAchieved":92}}'

# 3. read one stage / all stages / the shipment / its immutable history
curl -s "$B/api/onchain/shipments/SHP-900/stages/S3" -H "$AUTH"
curl -s "$B/api/onchain/shipments/SHP-900/stages"    -H "$AUTH"
curl -s "$B/api/onchain/shipments/SHP-900?sensorId=SENS-1" -H "$AUTH"
curl -s "$B/api/onchain/shipments/SHP-900/history"   -H "$AUTH"
```

> Each POST is a Fabric transaction. Concurrent posts to the **same** `(shipment, stage)` can hit
> a Fabric MVCC read-write conflict — the loser fails and should be retried. Posts to different
> stages/shipments don't contend.

## Sensor engine (mimic real probes — data goes to Fabric)
The backend has a built-in **sensor-reading engine** that mimics physical temperature/humidity
probes: pick an interval (**10 sec / 30 sec / 1 min**) and it generates a random reading each
tick and **commits it to the ledger** via `PostStageData` — the exact path a real sensor
integration would use. Readings accumulate in the shipment's current stage (or a stage you pick),
and the dashboard chart updates live over the websocket.

Use it from the UI (right-hand **Sensor engine** panel) or the CLI:
```bash
./scripts/simulate.sh SHP-900 --interval 10          # every 10s to the current stage
./scripts/simulate.sh SHP-900 --stage S5 --base 4    # target a stage, colder base temp
./scripts/simulate.sh --status                       # all streams
./scripts/simulate.sh SHP-900 --stop
```
Config: `intervalSec` (10|30|60), `sensorId` (default: the shipment's registered sensor),
`stage` (default: current stage), `baseTempC` (default 5), `noiseC` (default 1.5),
`baseHumidity` (default 55). The engine refuses shipments that don't exist on-chain, stops
itself when a shipment completes, and reports `sent` / `lastError` via the status endpoint.

## API summary
| Method | Path | Role | Purpose |
|--------|------|------|---------|
| POST | `/api/auth/login` | — | get JWT |
| GET | `/api/onchain/stage-schema` | any | S1–S5 reference (expected attributes per stage) |
| GET | `/api/onchain/shipments` | any | list every on-chain shipment |
| POST | `/api/onchain/shipments` | seller/shipper | register shipment (`shipmentId` + `sensorId` + optional S1 `attributes`) |
| GET | `/api/onchain/shipments/{shipmentId}?sensorId=` | any | fetch shipment (optional `sensorId` is validated) |
| GET | `/api/onchain/shipments/{shipmentId}/history` | any | immutable on-chain version history |
| POST | `/api/onchain/stage-data` | seller/shipper | post a stage — flat body `{shipmentId, sensorId, stage, attributes, readings?}` |
| POST | `/api/onchain/shipments/{shipmentId}/stages/{stage}` | seller/shipper | post a stage — RESTful (`shipmentId`/`stage` in path) |
| GET | `/api/onchain/shipments/{shipmentId}/stages/{stage}` | any | fetch one stage's data |
| GET | `/api/onchain/shipments/{shipmentId}/stages` | any | fetch all stages |
| GET | `/api/onchain/sensor-sim/status` | any | sensor engine: status of all streams |
| POST | `/api/onchain/sensor-sim/{shipmentId}/start` | seller/shipper | sensor engine: start/reconfigure (10s/30s/60s) |
| POST | `/api/onchain/sensor-sim/{shipmentId}/stop` | seller/shipper | sensor engine: stop |
| WS | `/ws` | — | live pushes: `sensorReading`, `stageUpdate`, `shipmentPosted` |

## Notes & limitations (prototype)
- **Oracle gap:** the chain proves data wasn't altered *after* recording, not that the source
  was honest. Production should sign data at the edge (secure element / signed device payloads).
- The backend is the custodian of the three Fabric identities; a production system would use
  per-user wallets / client-side signing.
- **Everything is on-chain** — there is no mock ledger and no database; the backend requires a
  running Fabric network to start.
- Readings accumulate in one `(shipment, stage)` state value that is rewritten per post — fine at
  10–60s demo rates, but a long-running stream grows the value unboundedly; production would
  shard readings across keys (e.g. per batch) or archive completed stages.
- Replace the demo logins and `JWT_SECRET` before any real use.
