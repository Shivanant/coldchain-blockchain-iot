"use client";

import { useCallback, useEffect, useState } from "react";
import {
  anchorFiltered,
  deliverShipment,
  getBatches,
  getChainData,
  getEvents,
  getHistory,
  getReadings,
  getShipment,
  transferCustody,
} from "@/lib/api";
import type {
  AnchorResult,
  ChainData,
  HistoryEntry,
  ReadingBatch,
  Role,
  Shipment,
  ShipmentEvent,
} from "@/lib/types";
import TempChart from "./TempChart";

interface Props {
  id: string;
  role: Role;
  refreshKey: number;
  liveReadings: { tempC: number; ts: string }[];
  onChanged: () => void;
}

export default function ShipmentDetail({ id, role, refreshKey, liveReadings, onChanged }: Props) {
  const [sh, setSh] = useState<Shipment | null>(null);
  const [events, setEvents] = useState<ShipmentEvent[]>([]);
  const [batches, setBatches] = useState<ReadingBatch[]>([]);
  const [history, setHistory] = useState<HistoryEntry[]>([]);
  const [readings, setReadings] = useState<{ tempC: number; ts: string }[]>([]);
  const [toParty, setToParty] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [anchorRes, setAnchorRes] = useState<AnchorResult | null>(null);
  const [chainData, setChainData] = useState<ChainData | null>(null);
  const [demoBusy, setDemoBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      const [s, e, b, h, r] = await Promise.all([
        getShipment(id),
        getEvents(id),
        getBatches(id),
        getHistory(id),
        getReadings(id),
      ]);
      setSh(s);
      setEvents(e || []);
      setBatches(b || []);
      setHistory(h || []);
      setReadings((r || []).map((x) => ({ tempC: x.tempC, ts: x.ts })));
    } catch (e: any) {
      setErr(e.message);
    }
  }, [id]);

  useEffect(() => {
    load();
  }, [load, refreshKey]);

  if (!sh) return <div className="card">Loading {id}…</div>;

  const chartData = [...readings, ...liveReadings];
  const lastTemp = chartData.length ? chartData[chartData.length - 1].tempC : null;

  async function doTransfer() {
    if (!toParty) return;
    setBusy(true);
    setErr("");
    try {
      await transferCustody(id, toParty);
      setToParty("");
      await load();
      onChanged();
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setBusy(false);
    }
  }

  async function doDeliver() {
    setBusy(true);
    setErr("");
    try {
      await deliverShipment(id);
      await load();
      onChanged();
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setBusy(false);
    }
  }

  const canTransfer = (role === "seller" || role === "shipper" || role === "developer") && sh.status !== "DELIVERED";
  const canDeliver = (role === "seller" || role === "developer") && sh.status !== "DELIVERED";
  const canAnchor = role === "seller" || role === "shipper" || role === "developer";

  async function doAnchorFiltered() {
    setDemoBusy(true);
    setErr("");
    try {
      const res = await anchorFiltered(id);
      setAnchorRes(res);
      await load();
      onChanged();
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setDemoBusy(false);
    }
  }

  async function doFetchChain() {
    setDemoBusy(true);
    setErr("");
    try {
      setChainData(await getChainData(id));
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setDemoBusy(false);
    }
  }

  return (
    <div>
      <div className="card">
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "start" }}>
          <div>
            <div style={{ fontSize: 18, fontWeight: 700 }}>{sh.shipmentId}</div>
            <div className="muted">{sh.description}</div>
          </div>
          <span className={`badge ${sh.status}`}>{sh.status}</span>
        </div>
        <div className="statgrid" style={{ marginTop: 14 }}>
          <div className="stat">
            <div className={`v ${lastTemp == null ? "" : lastTemp > sh.maxTempC || lastTemp < sh.minTempC ? "red" : "green"}`}>
              {lastTemp == null ? "—" : `${lastTemp.toFixed(1)}°`}
            </div>
            <div className="k">Live temp</div>
          </div>
          <div className="stat">
            <div className="v">{sh.minTempC}–{sh.maxTempC}°</div>
            <div className="k">Allowed</div>
          </div>
          <div className="stat">
            <div className={`v ${sh.breachCount ? "red" : "green"}`}>{sh.breachCount}</div>
            <div className="k">Breaches</div>
          </div>
          <div className="stat">
            <div className="v">{sh.lastBatchSeq}</div>
            <div className="k">Batches on-chain</div>
          </div>
          <div className="stat">
            <div className="v">{new Set(batches.map((b) => b.deviceId)).size || "—"}</div>
            <div className="k">Sensors</div>
          </div>
          <div className="stat">
            <div className="v" style={{ fontSize: 14 }}>{sh.currentCustodian}</div>
            <div className="k">Custodian</div>
          </div>
        </div>

        {(canTransfer || canDeliver) && (
          <div style={{ marginTop: 14, display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
            {canTransfer && (
              <>
                <input
                  style={{ width: 200 }}
                  placeholder="transfer to (e.g. customs)"
                  value={toParty}
                  onChange={(e) => setToParty(e.target.value)}
                />
                <button className="btn secondary" onClick={doTransfer} disabled={busy || !toParty}>
                  Transfer custody
                </button>
              </>
            )}
            {canDeliver && (
              <button className="btn" onClick={doDeliver} disabled={busy}>
                Mark delivered
              </button>
            )}
          </div>
        )}
        {err && <div className="err">{err}</div>}
      </div>

      <div className="card">
        <h3>Blockchain demo</h3>
        <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
          {canAnchor && (
            <button className="btn" onClick={doAnchorFiltered} disabled={demoBusy}>
              ⬆ Upload filtered data to blockchain
            </button>
          )}
          <button className="btn secondary" onClick={doFetchChain} disabled={demoBusy}>
            ⬇ Fetch data from blockchain
          </button>
        </div>
        <div className="muted" style={{ fontSize: 12, marginTop: 8 }}>
          Upload = filters the off-chain readings (out-of-range / breach data) and anchors them
          on-chain per sensor. Fetch = reads everything back directly from the ledger.
        </div>

        {anchorRes && (
          <div style={{ marginTop: 12 }}>
            <div style={{ fontWeight: 600, marginBottom: 6 }}>
              {anchorRes.message} <span className="muted">({anchorRes.filteredCount} reading(s) matched the filter)</span>
            </div>
            {anchorRes.anchored.length > 0 && (
              <table>
                <thead>
                  <tr><th>Seq</th><th>Sensor</th><th>Count</th><th>min/max</th><th>Hash</th><th></th></tr>
                </thead>
                <tbody>
                  {anchorRes.anchored.map((a) => (
                    <tr key={a.seq}>
                      <td>{a.seq}</td>
                      <td className="mono">{a.deviceId}</td>
                      <td>{a.count}</td>
                      <td className="mono">{a.minTempC}/{a.maxTempC}</td>
                      <td className="mono hash" style={{ maxWidth: 160 }}>{a.dataHash.slice(0, 22)}…</td>
                      <td>{a.breach ? <span style={{ color: "var(--red)" }}>BREACH</span> : <span className="pill-ok">ok</span>}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        )}

        {chainData && (
          <div style={{ marginTop: 12 }}>
            <div style={{ fontWeight: 600, marginBottom: 6 }}>
              Data read from the blockchain{" "}
              <button className="btn secondary" style={{ marginLeft: 8, padding: "2px 8px" }} onClick={() => setChainData(null)}>
                hide
              </button>
            </div>
            <pre
              className="mono"
              style={{
                background: "var(--panel2)", border: "1px solid var(--border)", borderRadius: 8,
                padding: 12, maxHeight: 320, overflow: "auto", fontSize: 11, whiteSpace: "pre-wrap",
              }}
            >{JSON.stringify(chainData, null, 2)}</pre>
          </div>
        )}
      </div>

      <div className="card">
        <h3>Live temperature</h3>
        <TempChart data={chartData} min={sh.minTempC} max={sh.maxTempC} />
      </div>

      <div className="grid grid-2" style={{ gridTemplateColumns: "1fr 1fr" }}>
        <div className="card">
          <h3>Provenance (on-chain events)</h3>
          <div className="timeline">
            {events.length === 0 && <div className="muted">No events yet.</div>}
            {events.map((ev) => (
              <div key={ev.txId} className={`ev ${ev.kind}`}>
                <div style={{ fontWeight: 600 }}>{ev.kind.replace("_", " ")}</div>
                <div className="muted" style={{ fontSize: 12 }}>{ev.detail}</div>
                <div className="mono hash">{new Date(ev.timestamp).toLocaleString()} · {ev.actor} · tx {ev.txId.slice(0, 12)}…</div>
              </div>
            ))}
          </div>
        </div>

        <div className="card">
          <h3>Anchored batches (hashes)</h3>
          <table>
            <thead>
              <tr><th>Seq</th><th>Sensor</th><th>min/max/avg</th><th>Hash</th><th></th></tr>
            </thead>
            <tbody>
              {batches.length === 0 && (
                <tr><td colSpan={5} className="muted">No batches anchored yet.</td></tr>
              )}
              {batches.map((b) => (
                <tr key={b.seq}>
                  <td>{b.seq}</td>
                  <td className="mono">{b.deviceId}</td>
                  <td className="mono">{b.minTempC}/{b.maxTempC}/{b.avgTempC.toFixed(1)}</td>
                  <td className="mono hash" style={{ maxWidth: 160 }}>{b.dataHash.slice(0, 22)}…</td>
                  <td>{b.breach ? <span style={{ color: "var(--red)" }}>BREACH</span> : <span className="pill-ok">ok</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <div className="card">
        <h3>On-chain state history</h3>
        <table>
          <thead>
            <tr><th>Tx ID</th><th>Time</th><th>Status</th><th>Custodian</th><th>Breaches</th></tr>
          </thead>
          <tbody>
            {history.map((h) => (
              <tr key={h.txId}>
                <td className="mono hash">{h.txId.slice(0, 14)}…</td>
                <td className="mono">{new Date(h.timestamp).toLocaleString()}</td>
                <td>{h.value && <span className={`badge ${h.value.status}`}>{h.value.status}</span>}</td>
                <td>{h.value?.currentCustodian}</td>
                <td>{h.value?.breachCount}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
