# Deployment Plan — ColdChain on AWS (blockchain-focused)

This document is the plan to take the ColdChain prototype from a local `fabric-samples`
test‑network to a production deployment on **AWS**, with the emphasis on the **Hyperledger
Fabric (blockchain) part**. Backend / frontend / data are covered more briefly at the end.

> Scope note: everything here targets the code as it is today — **Fabric 2.5.x**, Go chaincode
> (`chaincode/shipment`), a Go backend that talks to the peer through the **Fabric Gateway
> client SDK** (`github.com/hyperledger/fabric-gateway v1.5.1`), and role‑based access enforced
> in‑chaincode via an **ABAC `role` certificate attribute**. Those three facts drive most of
> the decisions below.

---

## 0. TL;DR / recommendation

| If you want… | Use | Why |
|---|---|---|
| **Production, HA, multi‑org, least ops long‑term** | **Self‑managed Fabric 2.5 on Amazon EKS** via `bevel-operator-fabric` | Matches our Fabric 2.5 + Gateway SDK, Raft ordering, Fabric‑CA ABAC roles, K8s HA |
| **Fastest demo / single‑org PoC on AWS** | **Self‑managed Fabric 2.5 on one EC2** (Docker, lift‑and‑shift of `network/`) | Reuses the existing scripts almost verbatim; up in ~1 hour |
| **Fully managed, willing to change code** | Amazon Managed Blockchain (AMB) | ⚠️ **Not recommended for this repo** — see the compatibility warning below |

**Primary recommendation: EKS + `bevel-operator-fabric`.** Start on **EC2** for the first
client demo, then migrate the same chaincode to EKS for production.

---

## 1. Why NOT Amazon Managed Blockchain (read this first)

AMB is AWS's managed Hyperledger Fabric. It is attractive (no orderer/CA to run), **but it does
not fit this codebase without a rewrite:**

1. **Version cap.** AMB's newest Fabric is **2.2 LTS**. Our chaincode/network target **2.5.x**.
2. **Gateway SDK incompatibility (the blocker).** The backend uses the **Fabric Gateway** client
   (`fabric-gateway`), which requires the peer‑side **Gateway service introduced in Fabric 2.4**.
   AMB 2.2 has no Gateway service, so the backend would have to be rewritten to the legacy
   `fabric-sdk-go` / `fabric-network` SDK (connection profiles, discovery, manual endorsement).
3. **ABAC roles.** Our RBAC depends on a custom `role` attribute baked into each identity's cert.
   Reproducing that cleanly is easier with our own Fabric‑CA than through AMB's CA workflow.

**Conclusion:** AMB is only worth it if the client explicitly wants "fully managed" *and* accepts a
backend SDK rewrite + version downgrade. Otherwise self‑manage 2.5 (Options B/C). Re‑evaluate if/when
AMB ships Fabric 2.4+.

_Verify current AMB versions before deciding_ — the AWS docs page (`docs.aws.amazon.com/managed-blockchain`)
lists supported versions; as of this writing it is still 2.2.

---

## 2. Target AWS architecture (recommended: EKS)

```
                          ┌──────────────────────── AWS account / VPC ───────────────────────┐
                          │                                                                   │
  Sensors / API clients   │   ┌── public subnets ──┐        ┌──────── private subnets ──────┐ │
        │  HTTPS          │   │  ALB (ACM TLS)      │        │  EKS cluster (Fabric)         │ │
        ▼                 │   │   │                 │        │   ┌───────────────────────┐   │ │
   ┌─────────┐            │   │   ▼                 │        │   │ fabric-ca (org1)      │   │ │
   │ Route53 │────────────┼──▶│  backend (ECS/EKS)  │──gRPC──┼──▶│ peer0.org1 (+CouchDB) │   │ │
   └─────────┘            │   │  Go API, JWT,       │  TLS   │   │ peer1.org1 (+CouchDB) │   │ │
        │                 │   │  sensor engine      │        │   │ orderer0/1/2 (Raft)   │   │ │
        ▼                 │   │  (no database)      │        │   └───────────────────────┘   │ │
   ┌─────────┐            │   └─────────────────────┘        │   EBS gp3 PVs, EFS (MSP/TLS)  │ │
   │ Amplify │  frontend  │                                  └───────────────────────────────┘ │
   │ /S3+CF  │            │   Secrets Manager (identities, keys, JWT)   CloudWatch / Prometheus  │
   └─────────┘            └───────────────────────────────────────────────────────────────────┘
```

Key points:
- **Fabric runs in private subnets**; only the ALB (→ backend) is public. Peers/orderers/CA are
  never exposed to the internet.
- The **backend is the only Fabric client**; it holds the org identities and reaches the peer
  Gateway over gRPC+TLS inside the VPC.
- **The backend needs no database at all** — every write is a Fabric transaction and every read
  comes from the ledger, so there is no RDS/EFS in the data path.

---

## 3. Option B (recommended): Fabric 2.5 on Amazon EKS

Tooling: **`bevel-operator-fabric`** (a.k.a. `hlf-operator`) — a Kubernetes operator that supports
Fabric **2.3–3.1** with **Raft (etcdraft)** ordering and Fabric‑CA. It manages CAs, peers, orderers,
channels and chaincode as Kubernetes CRDs. (The old `aws-samples/hyperledger-on-kubernetes` repo uses
the **Kafka** orderer, which was **removed in Fabric 2.x** — do not use it for 2.5. Use Raft.)

### 3.1 Prerequisites
- AWS CLI, `eksctl`, `kubectl`, `helm`, `krew` + the `hlf` kubectl plugin, and the `fabric` binaries
  (peer, `fabric-ca-client`) 2.5.x on your workstation.
- An AWS account with a VPC (or let `eksctl` create one), and quotas for the instance types below.

### 3.2 Provision the cluster
```bash
eksctl create cluster \
  --name coldchain --region ap-south-1 \
  --version 1.30 \
  --nodegroup-name fabric --node-type m5.xlarge --nodes 3 --nodes-min 3 --nodes-max 6 \
  --node-private-networking --managed
# StorageClass: gp3 for peer/orderer ledger PVCs
kubectl apply -f - <<'EOF'
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata: { name: gp3 }
provisioner: ebs.csi.aws.com
parameters: { type: gp3 }
volumeBindingMode: WaitForFirstConsumer
allowVolumeExpansion: true
EOF
```
- Install the **AWS EBS CSI driver** (add‑on) for the ledger PVCs, and **EFS CSI** only if you want
  shared RWX volumes for MSP material.
- Use an **NLB / ALB ingress** with **ACM** certs. Fabric services need gRPC — for external peer/orderer
  exposure use an **NLB (L4)** or the operator's istio/ingress option; keep them internal if the backend
  runs in‑cluster.

### 3.3 Install the operator + build the network
```bash
kubectl krew install hlf
helm repo add kfs https://kfsoftware.github.io/hlf-helm-charts && helm repo update
helm install hlf-operator kfs/hlf-operator

# Certificate authority (org1)
kubectl hlf ca create --image=hyperledger/fabric-ca --version=1.5.7 \
  --storage-class=gp3 --capacity=1Gi --name=org1-ca --enroll-id=enroll --enroll-pw=enrollpw \
  --hosts=org1-ca.coldchain.internal

# Peers (2 for HA) with CouchDB state DB
kubectl hlf peer create --statedb=couchdb --image=hyperledger/fabric-peer --version=2.5.9 \
  --storage-class=gp3 --capacity=50Gi --name=peer0-org1 --ca-name=org1-ca --enroll-id=peer --enroll-pw=peerpw --mspid=Org1MSP
kubectl hlf peer create --statedb=couchdb ... --name=peer1-org1 ...

# Ordering service — 3+ Raft nodes for fault tolerance
kubectl hlf ordnode create --image=hyperledger/fabric-orderer --version=2.5.9 ... (x3)

# Channel + join
kubectl hlf channel generate --output coldchain.block --name=coldchain --organizations Org1MSP --ordererOrganizations OrdererMSP
kubectl hlf channel join --name=coldchain --config coldchain.block ...   # each peer
```

### 3.4 Enroll the ROLE identities (critical — our RBAC needs them)
The chaincode reads a `role` ABAC attribute (`seller` / `shipper` / `user`). Register + enroll one
identity per role with that attribute, mirroring `network/enroll-roles.sh`:
```bash
fabric-ca-client register --id.name seller --id.secret sellerpw --id.type client \
  --id.attrs 'role=seller:ecert' -u https://org1-ca...
fabric-ca-client enroll -u https://seller:sellerpw@org1-ca... \
  --enrollment.attrs "role" -M ./msp/seller
# repeat for shipper (role=shipper:ecert) and user (role=user:ecert)
```
> `:ecert` puts the attribute in the enrollment cert so `GetAttributeValue("role")` sees it. Without
> it the chaincode's `requireRole()` denies every write.

### 3.5 Deploy the `shipment` chaincode (as a Service)
Fabric's default chaincode launcher builds a Docker image per install (Docker‑in‑Docker), which is
awkward on EKS. Use **Chaincode‑as‑a‑Service (CCaaS)**: package the Go chaincode as its own container
+ K8s Deployment; the peer connects to it over gRPC.
```bash
# build & push the chaincode image (Go build of chaincode/shipment as a CCaaS server)
docker build -t <ecr>/coldchain-cc:1.0 chaincode/shipment && docker push <ecr>/coldchain-cc:1.0
kubectl hlf chaincode install ... --name=shipment
kubectl hlf externalchaincode sync --image=<ecr>/coldchain-cc:1.0 --name=shipment ...
kubectl hlf chaincode approveformyorg --name=shipment --version=1.0 --sequence=1 \
  --policy="OR('Org1MSP.member')" --channel=coldchain ...
kubectl hlf chaincode commit --name=shipment --version=1.0 --sequence=1 --channel=coldchain ...
```
Endorsement policy `OR('Org1MSP.member')` matches today's single‑org setup; widen it when a second org
joins (S3 "independent QC", S5 "receiver" are natural second/third orgs — see §7).

### 3.6 Wire the backend to this network
Produce a `backend/.env` (the AWS analogue of `network/gen-backend-env.sh`):
```
FABRIC_PEER_ENDPOINT=peer0-org1.coldchain.svc.cluster.local:7051
FABRIC_GATEWAY_PEER=peer0-org1.coldchain           # TLS SNI / server name
FABRIC_TLS_CERT=/secrets/peer-tls-ca.pem
FABRIC_CHANNEL=coldchain
FABRIC_CHAINCODE=shipment
FABRIC_MSP_ID=Org1MSP
FABRIC_SELLER_CERT=/secrets/seller/cert.pem   FABRIC_SELLER_KEY=/secrets/seller/key.pem
FABRIC_SHIPPER_CERT=/secrets/shipper/cert.pem FABRIC_SHIPPER_KEY=/secrets/shipper/key.pem
FABRIC_USER_CERT=/secrets/user/cert.pem       FABRIC_USER_KEY=/secrets/user/key.pem
```
Store the certs/keys in **AWS Secrets Manager** and mount them (CSI Secrets Store driver, or ECS secret
injection). The backend opens one Gateway connection per role identity (see `internal/ledger/fabric.go`).

---

## 4. Option C (fast PoC): Fabric 2.5 on a single EC2

Best for the first client demo — it reuses `network/*.sh` almost unchanged.

1. **Launch** an EC2 `t3.xlarge` (4 vCPU / 16 GB, 100 GB gp3), Ubuntu 22.04, in a private subnet with a
   NAT gateway; attach a security group that allows only the backend's SG on the peer/orderer ports.
2. **Install** Docker + Docker Compose + Go 1.23 (see `README.md` prerequisites).
3. **Bring up** the network exactly like locally:
   ```bash
   cd network
   ./install-fabric.sh --fabric-version 2.5.10 binary docker samples
   ./setup.sh          # network up + channel "coldchain" + deploy shipment chaincode
   ./enroll-roles.sh   # seller/shipper/user identities with the role attribute
   ./gen-backend-env.sh
   ```
4. **Run the backend** on the same box (or a second instance / ECS) against this network
   (it always uses Fabric — no mock mode — and exits if the peer is unreachable).
5. Put the backend behind an **ALB + ACM cert**; keep Fabric ports private.

Limitations: single‑node (no HA), the ledger lives on one EBS volume — **snapshot it** (see §8). Fine for
a demo, not for production. Migrate to Option B before go‑live.

---

## 5. Backend deployment (Go API)

- **Container:** multi‑stage Docker build of `backend/` → push to **ECR**.
- **Runtime:** **ECS Fargate** (simplest) or as a Deployment in the same EKS cluster (co‑located with
  Fabric → lowest latency to the peer Gateway). 2+ tasks behind the ALB for HA.
- **Config/secrets:** env from SSM Parameter Store; Fabric identities + `JWT_SECRET`
  from **Secrets Manager**. **Rotate the demo `JWT_SECRET` and seeded logins before any real use.**
- **Health check:** ALB target group → `GET /api/health` (already returns ledger mode).
- **Statelessness:** the API endpoints hold no local state (everything lives on the ledger), so tasks
  scale horizontally freely. The only in‑process state is the **sensor engine's** stream registry — if
  you rely on it in production, run it as a single replica (or move stream control to a job runner);
  the data itself is always on-chain regardless of which task wrote it.

---

## 6. Frontend deployment (Next.js)

- **AWS Amplify Hosting** (simplest CI/CD from the repo) or **S3 + CloudFront** for a static export.
- Set `NEXT_PUBLIC_API_URL` / `NEXT_PUBLIC_WS_URL` to the ALB HTTPS/WSS domain.
- Timestamps from the chain are **UTC**; the UI already converts to local time for display via
  `fmtLocal()` in `frontend/lib/api.ts` — no server‑side timezone handling needed.

---

## 7. Multi‑org / consortium (when you outgrow one org)

The S1–S5 flow implies multiple real‑world parties (producer, independent QC = S3, receiver = S5). Model
them as **separate Fabric organizations**, each with its own peers and CA:
- **Same AWS account, multiple namespaces** on one EKS cluster (simplest), **or**
- **Cross‑account**: one org per AWS account, connected via **VPC peering / AWS PrivateLink / Transit
  Gateway**; each account runs its own peer + CA and shares only TLS/MSP material.
- Update the **endorsement policy** (e.g. `AND('ProducerMSP.member','QCMSP.member')`) and add each org to
  the channel config. The Raft orderer set can be run by one org or split across orgs for decentralization.

---

## 8. Cross‑cutting: security, observability, backup, cost

**Security**
- Fabric subnets private; security groups scoped to the backend SG only; no public peer/orderer.
- TLS everywhere (Fabric mutual‑TLS internally; ACM on the ALB). Secrets in Secrets Manager, never in git.
- IAM least‑privilege task roles; enable GuardDuty / Security Hub.
- Replace prototype auth (seeded logins) with Cognito / per‑client credentials; real sensor
  integrations should sign their payloads at the edge.

**Observability**
- Peers/orderers → Prometheus (`operations` endpoint `:9443`) + CloudWatch; dashboards for block height,
  tx latency, endorsement failures (MVCC conflicts on hot `(shipment, stage)` keys — see README note).
- Backend/ALB logs → CloudWatch; alarm on 5xx and Gateway submit errors.

**Backup / DR**
- Ledger data is on EBS gp3 PVs → **scheduled EBS snapshots** (Data Lifecycle Manager). For CouchDB,
  also snapshot its volume. Keep the **channel genesis block + all MSP/TLS material** in Secrets Manager /
  S3 (versioned) — losing identities is unrecoverable.
- Multi‑AZ: spread peers/orderers across ≥3 AZs so Raft keeps quorum through an AZ outage.

**Rough monthly cost (single org, prod‑ish)**
- EKS control plane ~$73 + 3× m5.xlarge ~$420 + EBS/EFS ~$50–150 + ALB ~$20
  ≈ **$570–700/mo** (no database to pay for). EC2 PoC (Option C) is ~**$120–180/mo** (one t3.xlarge +
  EBS + ALB). Managed AMB is billed per‑member + per‑node‑hour + storage (only relevant if you accept
  its constraints in §1).

---

## 9. Go‑live checklist

- [ ] Decide hosting: **EC2 (demo) now → EKS (prod) later** (this plan), or AMB (only with §1 rework).
- [ ] VPC + private subnets (≥3 AZs) + NAT; security groups locked to the backend SG.
- [ ] Fabric 2.5: CA up; **role identities enrolled with `role=<role>:ecert`**; peers (CouchDB) + 3 Raft orderers.
- [ ] Channel `coldchain` created + joined; `shipment` chaincode committed (CCaaS on EKS).
- [ ] Backend image in ECR; `FABRIC_*` env + identities from Secrets Manager; `/api/health` shows `fabric`.
- [ ] Smoke test through the ALB: `POST /api/onchain/shipments` → `POST /api/onchain/stage-data` (S1–S5) →
      sensor engine start (10s) → `GET .../stages`; confirm timestamps are UTC and readings accumulate on-chain.
- [ ] Frontend on Amplify/CloudFront pointed at the ALB; login secrets rotated.
- [ ] EBS snapshot schedule + MSP/genesis backed up to versioned S3; CloudWatch alarms live.

---

### References
- Amazon Managed Blockchain (Fabric) docs & version support — https://docs.aws.amazon.com/managed-blockchain/latest/hyperledger-fabric-dev/what-is-managed-blockchain.html
- `bevel-operator-fabric` (Fabric 2.3–3.1 K8s operator, Raft) — https://github.com/hyperledger-bevel/bevel-operator-fabric
- Hyperledger Fabric "Deploying a production network" — https://hyperledger-fabric.readthedocs.io/en/release-2.5/deployment_guide_overview.html
- `aws-samples/hyperledger-on-kubernetes` (older, Kafka‑based — reference only) — https://github.com/aws-samples/hyperledger-on-kubernetes
- Fabric Gateway (client + peer service, requires Fabric 2.4+) — https://hyperledger.github.io/fabric-gateway/
