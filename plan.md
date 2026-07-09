# Implementation Plan — Cold-Chain Provenance on Hyperledger Fabric

> ⚠️ **HISTORICAL DOCUMENT — the architecture has since changed.** The SQLite off-chain
> store, batcher, ESP32 ingest endpoint and hash-anchoring flow described below were
> **removed**. The system is now fully on-chain: shipments + per-stage (S1–S5) data are
> written directly to Fabric (no database, no mock mode), and a built-in sensor engine
> streams simulated readings on-chain at 10s/30s/60s intervals. See `README.md` for the
> current architecture and `DEPLOYMENT.md` for the AWS plan.

**Stack:** Go backend · Go chaincode · Next.js frontend · **real Fabric network** · roles: `seller`, `shipper`, `user` · ESP32 + DS18B20.

**Location:** `/home2/shiva/coldchain-blockchain/`

**Toolchain status:** Node 20 ✓, npm ✓, Docker ✓, git ✓, Go 1.23.3 ✓ (`/usr/local/go`).

---

## ✅ Current status — Phases 0–6 COMPLETE (prototype works end-to-end)

The prototype is built and **verified against a real Hyperledger Fabric network**.

| Phase | Status | Evidence |
|-------|--------|----------|
| 0 Prereqs | ✅ | Go on PATH; Fabric 2.5.10 binaries + images + samples installed; Docker socket access |
| 1 Chaincode (Go) | ✅ | builds/vets/vendored; deployed to channel `coldchain` (Org1+Org2 approved) |
| 2 Network | ✅ | orderer + 2 peers + 3 CAs up; chaincode committed; 3 role identities enrolled w/ `role` attr |
| 3 Backend (Go) | ✅ | gateway client, REST, JWT+RBAC, SQLite, batcher, websocket — always on real Fabric (no mock) |
| 4 Frontend (Next.js) | ✅ | `next build` passes; login, live chart, provenance, ledger explorer, role-aware UI |
| 5 Firmware (ESP32) | ✅ | DS18B20 sketch ready to flash |
| 6 End-to-end | ✅ | create→ingest→batch hash→breach→BREACHED on real ledger; RBAC 403; on-chain history via `GetHistoryForKey` |

**Verified on-chain:** block height grows per tx; `verify-chain.sh` reads the same data directly
from the peer (bypassing the backend); breach recorded immutably with the carrier's X.509 identity.

**Known prototype limitations (drive the roadmap below):** readings not signed at the edge
(oracle gap); all 3 roles are Org1 ABAC identities held by the backend (not true multi-org /
per-user wallets); off-chain store is local SQLite; only temperature sensed; security defaults
not hardened; no private data collections; no automated tests/CI.

---

## Architecture & data flow
```
ESP32+DS18B20 ──HTTP──> Go Backend ──┬─> SQLite (off-chain raw readings)
   (WiFi)                            │
                                     ├─> Fabric Gateway SDK ──gRPC──> Fabric peer
                                     │        (batch hash + events on-chain)
                                     └─> WebSocket ──> Next.js dashboard (live)

Fabric network (Docker): orderer + Org1/Org2 peers + CAs + channel "coldchain"
                         + Go chaincode "shipment"
```
Raw readings stay **off-chain** (SQLite); the backend batches them and writes the **hash +
min/max/avg + breach/custody events on-chain**. Dashboard reads current state and full
provenance history from the chain via the backend.

---

## Roles (enforced in chaincode via ABAC certificate attributes)

| Role | Can do | Maps to |
|------|--------|---------|
| **seller** | Create shipment, set temp range, mark Delivered/close | Goods owner |
| **shipper** | Record reading batches, custody transfers, in-transit updates | Carrier |
| **user** | Read-only: query shipment, provenance history, verify | Buyer/auditor |

Implemented with Fabric CA: each role is enrolled with a `role=<x>` cert attribute; chaincode
reads it via the client-identity (`cid`) library and rejects unauthorized calls. Backend holds
the three identities and acts on behalf of the logged-in app user (JWT).
*(Production note: per-user wallets / client-side signing — out of scope for the prototype.)*

---

## File structure
```
coldchain-blockchain/
├── README.md                       # full setup + run + demo guide
├── plan.md                         # this file
├── firmware/esp32_ds18b20/
│   └── esp32_ds18b20.ino           # DS18B20 (OneWire) → WiFi → HTTP POST
├── chaincode/shipment/             # GO chaincode
│   ├── go.mod
│   └── shipment.go                 # CRUD + RBAC + history
├── backend/                        # GO API + Fabric gateway client
│   ├── go.mod
│   ├── cmd/server/main.go
│   ├── internal/
│   │   ├── api/        # chi router, handlers, JWT auth + role middleware
│   │   ├── fabric/     # gateway connect, submit/evaluate transactions
│   │   ├── store/      # SQLite (pure-Go driver) off-chain readings
│   │   ├── batch/      # batcher: hash + breach detection
│   │   └── ws/         # websocket hub for live push
│   └── .env.example
├── frontend/                       # NEXT.JS (App Router, TypeScript)
│   ├── app/{login, dashboard, shipment/[id], ledger}/page.tsx
│   ├── lib/api.ts                  # backend client + auth
│   └── components/                 # TempChart, BreachFeed, ProvenanceTimeline, LedgerExplorer
└── network/
    ├── setup.sh                    # install Fabric, bring up test-network, create channel
    ├── enroll-roles.sh             # register/enroll seller/shipper/user w/ role attrs
    └── deployCC.sh                 # package + deploy Go chaincode
```

---

## Backend REST API (Go, chi router, JWT)
- `POST /api/auth/login` → JWT (3 seeded demo accounts: seller, shipper, user)
- `POST /api/shipments` *(seller)* — create shipment + temp range
- `POST /api/readings` *(device token)* — ESP32 ingest `{shipmentId, deviceId, tempC}`
- `POST /api/shipments/:id/transfer` *(shipper/seller)* — custody handoff
- `POST /api/shipments/:id/deliver` *(seller)*
- `GET /api/shipments` / `GET /api/shipments/:id` *(any role)* — current on-chain state
- `GET /api/shipments/:id/history` *(any role)* — full provenance (`GetHistoryForKey`)
- `GET /api/shipments/:id/readings` *(any role)* — off-chain raw readings (SQLite)
- `GET /ws` — live readings, breaches, new-block events

---

## Go chaincode functions
`InitLedger`, `CreateShipment`, `RecordReadingBatch` (auto-flags `TEMP_BREACH`, emits chaincode
event), `TransferCustody`, `DeliverShipment`, `QueryShipment`, `QueryAllShipments`,
`GetShipmentHistory`. RBAC checks at the top of each mutating function via
`cid.GetAttributeValue("role")`. Deterministic timestamps via `GetTxTimestamp()`.

---

## Next.js frontend
- **Login** → choose/seeded role, stores JWT.
- **Dashboard** — live temperature chart (recharts) with 25–40 °C band shaded, shipment cards,
  breach alert feed (WebSocket).
- **Shipment detail** — provenance timeline from on-chain history; raw readings from off-chain.
- **Ledger explorer** — on-chain block/tx history with hashes.
- **Role-aware UI** — seller sees Create/Deliver; shipper sees Record/Transfer; user is read-only.

---

## ESP32 firmware
DS18B20 on **GPIO 4** (OneWire + DallasTemperature, 4.7 kΩ pull-up to 3.3 V), WiFi connect, read
every N seconds, `POST` JSON to backend. Config block at top: WiFi SSID/pass, backend URL,
shipmentId, deviceId, interval. Commented HMAC edge-signing stub (the "oracle gap").

---

## Execution phases (✅ all complete — see status table above)
- **Phase 0 — Prereqs:** install Go (1.22+); run Fabric's `install-fabric.sh` to pull binaries +
  Docker images + `fabric-samples`. Verify Docker can pull images.
- **Phase 1 — Chaincode:** write & `go build` the Go chaincode locally.
- **Phase 2 — Network:** `network.sh up createChannel -c coldchain -ca`; enroll
  seller/shipper/user with role attrs; `deployCC`; smoke-test via peer CLI (create + breach +
  history).
- **Phase 3 — Backend:** Go gateway client + REST + JWT/roles + SQLite + batcher + WS; verify
  each endpoint with curl against the live chain.
- **Phase 4 — Frontend:** Next.js app wired to backend; verify login + live chart + breach +
  history.
- **Phase 5 — Firmware:** ESP32 sketch + wiring/flashing instructions.
- **Phase 6 — End-to-end verify:** simulate ESP32 with curl (incl. an over-range reading) →
  confirm breach on-chain → visible in dashboard + history; document the real-ESP32 steps.

---

## Risks / notes
1. **Network reachability:** the ESP32 must reach the backend over your LAN. Code is scaffolded
   here; run the backend on your own machine/LAN (or expose via a tunnel).
2. **Image pulls:** bringing up Fabric needs to pull Docker images + binaries (internet/disk).
   Confirmed in Phase 0; if the sandbox can't pull, build/verify chaincode + backend logic and
   run the network locally with the provided scripts.
3. **Heavy install:** Go + Fabric images is a sizable one-time download.

---

## Locked defaults
- **Off-chain store:** SQLite (pure-Go `modernc.org/sqlite`, no extra container).
- **Live updates:** WebSocket (`gorilla/websocket`).
- **Fabric:** v2.5 LTS, test-network with CA enabled, channel `coldchain`.
- **Auth:** JWT with 3 seeded demo accounts mapped to the 3 Fabric role identities.

---

# 🔭 Roadmap — Next phases (7+)

Sequenced from "make the demo undeniable" → "pilot-ready" → "production". Each phase is
independently shippable. Recommended order is 7 → 8 → 9, with 10–13 chosen by client priority.

## Phase 7 — Trust visualization & integrity proof  *(highest value / lowest effort — do next)*
Make the blockchain visible in the UI and prove tamper-evidence concretely.
- `GET /api/chain/info` (block height + latest block hash) → **block-explorer panel** in the dashboard, live-updating.
- **"Verify integrity" button**: backend recomputes the SHA-256 of the stored off-chain readings for a batch and compares to the on-chain `dataHash` → ✅/❌ badge.
- **Tamper demo script**: edit one reading in SQLite → verification now fails → shows the chain caught it.
- Polish custody-transfer + delivery flow in the provenance timeline.
- *Deliverable:* a non-technical audience can see "it's on a blockchain" and "the data can't be silently altered" without a terminal.

## Phase 8 — Edge trust: close the oracle gap
Prove the reading came from a real device, unaltered.

> ✅ *Already done (sensor attribution):* readings are batched **per (shipment, sensor)** and
> every on-chain batch + breach event is marked with the `deviceId` it came from; the dashboard
> shows a Sensor column + sensors list. Phase 8 upgrades that ID from a claim to a *proof*.

- **On-chain device registry**: `RegisterSensor(deviceId, shipmentId, pubKey)` — bind each probe
  to a shipment; chaincode rejects batches from unregistered sensors.
- Provision a per-device keypair; ESP32 **signs each reading** (ECDSA, or HMAC for a first cut).
- Backend **verifies the signature** against the registered key before accepting; rejects
  spoofed/unsigned readings.
- Record `deviceId` + `verified=true` on-chain; chaincode can require it.
- *Demo:* a forged reading with a bad signature (or unregistered sensor ID) is rejected at ingest.

## Phase 9 — True multi-organization consortium
Move from single-org ABAC to real multi-party trust (the actual blockchain value proposition).
- Separate orgs: **SellerOrg, ShipperOrg, Customs/BuyerOrg**, each running its own peer + CA + identities.
- Multi-org **endorsement policy** (e.g., seller + shipper must both endorse custody transfer).
- **Private Data Collections** for confidential commercial fields (pricing, client) — visible only to entitled orgs.
- *Deliverable:* "no single party — not even us — can rewrite history."

## Phase 10 — Richer sensing & domain rules
- Add humidity, GPS location, shock, door-open sensors (schema, charts, **map of where breaches occurred**).
- Configurable excursion rules: sustained vs momentary breach, cumulative time-out-of-range, mean kinetic temperature (pharma-grade).

## Phase 11 — Notifications & automation
- Chaincode-event listener → email / SMS / Slack / webhook on breach.
- Parametric hooks: breach → record penalty / trigger insurance settlement event on-chain.

## Phase 12 — Production hardening
- **Security:** TLS on the backend, real secret management, per-user wallets / client-side signing, rotating device credentials, locked-down CORS, rate limiting.
- **Durable off-chain:** Postgres + object storage; **CouchDB** state DB for rich queries.
- **Resilience:** Raft multi-orderer, multiple peers/org; or a managed network (AWS Managed Blockchain / Kaleido).
- **Quality:** Go unit tests, chaincode unit tests (MockStub), e2e integration, frontend tests; CI/CD; containerize backend + frontend; IaC for the network.

## Phase 13 — Optional public anchoring
- Periodically write the Fabric state-root hash to a public chain (Polygon/Ethereum) for external, third-party-verifiable tamper-evidence — without exposing private data.

---

### Recommended immediate next step
**Phase 7** — it turns the current working prototype into a *self-evidently trustworthy* demo
(block explorer + live integrity verification + a tamper demo) in the least time, and directly
answers the "how do I prove it's on a blockchain" question.

---

# 📞 Client call inputs (2026-06-04) — requirements mapping

Raw notes: *sensor id + shipment id · stage 1 shipment · stage 2 production data variables ·
stage 3 QC · stage 4 shipment out (GPS sensor along with temp sensor) · fetch and filter API
will be provided · filtered data on blockchain (example: breached data).*

| Requirement | Design impact | Status |
|-------------|---------------|--------|
| Sensor ID + shipment ID on every record | per-sensor batching; deviceId on-chain in batches + breach events; UI Sensor column | ✅ done |
| 4-stage lifecycle | chaincode stage machine: `SHIPMENT → PRODUCTION → QC → SHIPMENT_OUT → DELIVERED`, with per-stage structured data + role rules | ⏳ Phase 7B |
| Stage 2: production data variables | `RecordStageData(id, stage, varsJSON)` — production variables anchored (hash + key values) | ⏳ Phase 7B |
| Stage 3: QC | QC checkpoint event with pass/fail + results payload; possibly a dedicated `qc` role | ⏳ Phase 7B (role: confirm w/ client) |
| Stage 4: GPS + temp in transit | readings gain optional `lat`/`lng`; anchored batches + breach events carry location; map view later (Phase 10) | ⏳ Phase 7B |
| Client provides fetch/filter API | new backend **connector/poller**: periodically pulls filtered data from their API (URL/auth/interval configurable), maps to stage data + readings | ⏳ Phase 7B — blocked on API spec |
| Only filtered data on-chain (e.g. breaches) | already the architecture (hashes + events on-chain, bulk off-chain); add a **configurable on-chain filter policy** (what qualifies: breaches, stage transitions, QC, batch hashes) | ✅ aligned / policy knob in 7B |

## Phase 7B — Client lifecycle model *(new — likely takes priority over Phase 7)*
1. **Chaincode v2**: stage state machine + `AdvanceStage` + `RecordStageData` (production vars, QC
   results) with per-stage role rules; redeploy as chaincode version 2 on the same channel.
2. **Backend**: stage endpoints; readings accept optional `lat`/`lng`; connector/poller for the
   client's fetch+filter API (stub until their spec arrives); on-chain filter policy in config.
3. **Frontend**: stage progress bar (1→4) on shipment detail; per-stage data panels (production
   vars, QC results); GPS shown on batches (map deferred to Phase 10).
4. **Firmware**: optional GPS module support documented (NEO-6M etc.) or GPS via the client API.

**Open questions for the client (blockers marked ⛔):**
- ⛔ Fetch/filter API spec: endpoint shapes, auth, polling vs webhook, data schema per stage.
- Which roles may advance each stage? Is QC a separate actor (4th role) or done by the seller?
- Exact "production data variables" list (names/units/ranges)?
- Filter policy: is *only* breach data anchored, or also all stage transitions + QC results?
- GPS source: on the container (our ESP32 + GPS module) or from their telematics API?

