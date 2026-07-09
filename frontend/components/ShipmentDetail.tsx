"use client";

import { useCallback, useEffect, useState } from "react";
import {
  fmtLocal,
  getAllStageData,
  getShipment,
  getShipmentHistory,
  getStageSchema,
  postStageData,
} from "@/lib/api";
import type {
  Role,
  SensorShipment,
  ShipmentHistoryEntry,
  StageData,
  StageSchemaEntry,
} from "@/lib/types";
import TempChart from "./TempChart";

interface Props {
  id: string;
  role: Role;
  refreshKey: number;
  liveReadings: { tempC: number; humidity?: number; ts: string }[];
  onChanged: () => void;
}

const STAGE_OPTIONS = ["S1", "S2", "S3", "S4", "S5", "complete"];

export default function ShipmentDetail({ id, role, refreshKey, liveReadings, onChanged }: Props) {
  const [sh, setSh] = useState<SensorShipment | null>(null);
  const [stages, setStages] = useState<StageData[]>([]);
  const [history, setHistory] = useState<ShipmentHistoryEntry[]>([]);
  const [schema, setSchema] = useState<StageSchemaEntry[]>([]);
  const [err, setErr] = useState("");
  const [rawView, setRawView] = useState<object | null>(null);

  const load = useCallback(async () => {
    try {
      const [s, st, h] = await Promise.all([
        getShipment(id),
        getAllStageData(id),
        getShipmentHistory(id),
      ]);
      setSh(s);
      setStages(st || []);
      setHistory(h || []);
      setErr("");
    } catch (e: any) {
      setErr(e.message);
    }
  }, [id]);

  useEffect(() => {
    load();
  }, [load, refreshKey]);

  useEffect(() => {
    getStageSchema()
      .then((r) => setSchema(r.stages))
      .catch(() => {});
  }, []);

  if (!sh) return <div className="card">Loading {id} from the ledger… {err && <span className="err">{err}</span>}</div>;

  // Chart data: every on-chain reading across all stages + live pushes, by time.
  const onchainReadings = stages
    .flatMap((s) => s.readings || [])
    .map((r) => ({ tempC: r.tempC, humidity: r.humidity, ts: r.ts }));
  const seen = new Set(onchainReadings.map((r) => r.ts + ":" + r.tempC));
  const chartData = [
    ...onchainReadings,
    ...liveReadings.filter((r) => !seen.has(r.ts + ":" + r.tempC)),
  ].sort((a, b) => a.ts.localeCompare(b.ts));

  const totalReadings = stages.reduce((n, s) => n + (s.count || 0), 0);
  const lastTemp = chartData.length ? chartData[chartData.length - 1].tempC : null;
  const canWrite = role === "seller" || role === "shipper" || role === "developer";

  async function fetchRaw() {
    setRawView({ shipment: sh, stages, history });
  }

  return (
    <div>
      {/* ---- summary ---- */}
      <div className="card">
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "start" }}>
          <div>
            <div style={{ fontSize: 18, fontWeight: 700 }}>{sh.shipmentId}</div>
            <div className="muted">{sh.description || "—"}</div>
          </div>
          <span className={`badge ${sh.status}`}>{sh.status}</span>
        </div>
        <div className="statgrid" style={{ marginTop: 14 }}>
          <div className="stat">
            <div className="v">{lastTemp == null ? "—" : `${lastTemp.toFixed(1)}°`}</div>
            <div className="k">Last reading</div>
          </div>
          <div className="stat">
            <div className="v mono" style={{ fontSize: 14 }}>{sh.sensorId}</div>
            <div className="k">Sensor</div>
          </div>
          <div className="stat">
            <div className="v">{sh.currentStage || "—"}</div>
            <div className="k">Current stage</div>
          </div>
          <div className="stat">
            <div className="v">{sh.stageCount}</div>
            <div className="k">Stages</div>
          </div>
          <div className="stat">
            <div className="v green">{totalReadings}</div>
            <div className="k">Readings on-chain</div>
          </div>
        </div>
        <div className="muted" style={{ fontSize: 11, marginTop: 8 }}>
          Registered {fmtLocal(sh.createdAt)} · updated {fmtLocal(sh.updatedAt)} (shown in your local time; stored on-chain in GMT)
        </div>
        {Object.keys(sh.attributes || {}).length > 0 && (
          <div style={{ marginTop: 8 }}>
            {Object.entries(sh.attributes).map(([k, v]) => (
              <span className="chip" key={k}>
                <span className="k">{k}</span>
                {String(v)}
              </span>
            ))}
          </div>
        )}
        {err && <div className="err">{err}</div>}
      </div>

      {/* ---- live chart from on-chain readings ---- */}
      <div className="card">
        <h3>Sensor readings (from the blockchain)</h3>
        <TempChart data={chartData} />
      </div>

      {/* ---- stage timeline ---- */}
      <div className="card">
        <h3>Stage timeline (S1–S5, on-chain)</h3>
        <div className="timeline">
          {stages.length === 0 && <div className="muted">No stage data posted yet.</div>}
          {stages.map((st) => {
            const meta = schema.find((s) => s.stage === st.stage);
            return (
              <div key={st.stage} className={`ev ${st.stage}`}>
                <div style={{ fontWeight: 600 }}>
                  {st.stage}
                  {meta ? ` — ${meta.title}` : ""}
                </div>
                {Object.keys(st.attributes || {}).length > 0 && (
                  <div style={{ margin: "4px 0" }}>
                    {Object.entries(st.attributes).map(([k, v]) => (
                      <span className="chip" key={k}>
                        <span className="k">{k}</span>
                        {String(v)}
                      </span>
                    ))}
                  </div>
                )}
                {(st.count || 0) > 0 && (
                  <div className="muted" style={{ fontSize: 12 }}>
                    {st.count} reading(s) · min {st.minTempC?.toFixed(1)}° / max {st.maxTempC?.toFixed(1)}° / avg{" "}
                    {st.avgTempC?.toFixed(1)}° · sensor {st.sensorId}
                  </div>
                )}
                <div className="mono hash">
                  {fmtLocal(st.createdAt)} → {fmtLocal(st.updatedAt)}
                </div>
              </div>
            );
          })}
        </div>
      </div>

      {/* ---- post stage data ---- */}
      {canWrite && sh.status !== "COMPLETE" && (
        <PostStageForm shipmentId={id} sensorId={sh.sensorId} schema={schema} onPosted={() => { load(); onChanged(); }} />
      )}

      {/* ---- read raw from chain ---- */}
      <div className="card">
        <h3>Verify on blockchain</h3>
        <button className="btn secondary" onClick={fetchRaw}>⬇ Show raw ledger data</button>
        {rawView && (
          <>
            <button className="btn secondary" style={{ marginLeft: 8, padding: "2px 8px" }} onClick={() => setRawView(null)}>
              hide
            </button>
            <pre
              className="mono"
              style={{
                background: "var(--panel2)", border: "1px solid var(--border)", borderRadius: 8,
                padding: 12, maxHeight: 320, overflow: "auto", fontSize: 11, whiteSpace: "pre-wrap", marginTop: 10,
              }}
            >{JSON.stringify(rawView, null, 2)}</pre>
          </>
        )}
      </div>

      {/* ---- on-chain history ---- */}
      <div className="card">
        <h3>On-chain state history (immutable)</h3>
        <table>
          <thead>
            <tr><th>Tx ID</th><th>Time (local)</th><th>Status</th><th>Stage</th><th>Stages</th></tr>
          </thead>
          <tbody>
            {history.length === 0 && (
              <tr><td colSpan={5} className="muted">No history yet.</td></tr>
            )}
            {history.map((h) => (
              <tr key={h.txId}>
                <td className="mono hash">{h.txId.slice(0, 14)}…</td>
                <td className="mono">{fmtLocal(h.timestamp)}</td>
                <td>{h.value && <span className={`badge ${h.value.status}`}>{h.value.status}</span>}</td>
                <td>{h.value?.currentStage || "—"}</td>
                <td>{h.value?.stageCount ?? "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

// parseVal turns form input text into a sensible JSON value.
function parseVal(s: string): unknown {
  const t = s.trim();
  if (t === "true") return true;
  if (t === "false") return false;
  if (t !== "" && !Number.isNaN(Number(t))) return Number(t);
  return s;
}

function PostStageForm({
  shipmentId,
  sensorId,
  schema,
  onPosted,
}: {
  shipmentId: string;
  sensorId: string;
  schema: StageSchemaEntry[];
  onPosted: () => void;
}) {
  const [stage, setStage] = useState("S1");
  const [rows, setRows] = useState<{ k: string; v: string }[]>([{ k: "", v: "" }]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [ok, setOk] = useState("");

  const meta = schema.find((s) => s.stage === stage);

  function setRow(i: number, field: "k" | "v", val: string) {
    setRows((rs) => rs.map((r, j) => (j === i ? { ...r, [field]: val } : r)));
  }

  async function submit() {
    const attributes: Record<string, unknown> = {};
    for (const r of rows) {
      if (r.k.trim()) attributes[r.k.trim()] = parseVal(r.v);
    }
    if (Object.keys(attributes).length === 0) {
      setErr("add at least one attribute");
      return;
    }
    setBusy(true);
    setErr("");
    setOk("");
    try {
      await postStageData({ shipmentId, sensorId, stage, attributes });
      setOk(`stage ${stage} committed on-chain`);
      setRows([{ k: "", v: "" }]);
      onPosted();
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="card">
      <h3>Post stage data (straight to the blockchain)</h3>
      <div className="row">
        <div className="col">
          <label>Stage</label>
          <select value={stage} onChange={(e) => setStage(e.target.value)}>
            {STAGE_OPTIONS.map((s) => (
              <option key={s} value={s}>{s}</option>
            ))}
          </select>
        </div>
      </div>
      {meta && (
        <div className="muted" style={{ fontSize: 11, marginTop: 6 }}>
          {meta.title}: {meta.description}
          <br />
          Expected params: {meta.attributes.join(", ")}
        </div>
      )}
      {stage === "complete" && (
        <div className="muted" style={{ fontSize: 11, marginTop: 6, color: "var(--amber)" }}>
          Posting “complete” finalises the shipment — no further data will be accepted.
        </div>
      )}
      <label style={{ marginTop: 10 }}>Attributes</label>
      {rows.map((r, i) => (
        <div className="row" key={i} style={{ marginBottom: 6 }}>
          <div className="col">
            <input placeholder="key (e.g. percentAchieved)" value={r.k} onChange={(e) => setRow(i, "k", e.target.value)} />
          </div>
          <div className="col">
            <input placeholder="value (e.g. 92)" value={r.v} onChange={(e) => setRow(i, "v", e.target.value)} />
          </div>
        </div>
      ))}
      <div style={{ display: "flex", gap: 8, marginTop: 8 }}>
        <button className="btn secondary" onClick={() => setRows((rs) => [...rs, { k: "", v: "" }])}>
          + attribute
        </button>
        <button className="btn" style={{ flex: 1 }} onClick={submit} disabled={busy}>
          {busy ? "Committing…" : "⛓ Commit stage on-chain"}
        </button>
      </div>
      {ok && <div style={{ color: "var(--green)", fontSize: 12, marginTop: 8 }}>{ok}</div>}
      {err && <div className="err">{err}</div>}
    </div>
  );
}
