"use client";

import { useCallback, useEffect, useState } from "react";
import { sensorSimStart, sensorSimStatus, sensorSimStop, fmtLocal } from "@/lib/api";
import type { Role, SensorSimStatus } from "@/lib/types";

const INTERVALS = [
  { label: "10 sec", value: 10 },
  { label: "30 sec", value: 30 },
  { label: "1 min", value: 60 },
];

const STAGES = ["", "S1", "S2", "S3", "S4", "S5"];

/**
 * Sensor engine rail: mimics a physical probe for the selected shipment. Every
 * generated reading is committed on-chain (one Fabric transaction per reading) —
 * there is no off-chain buffer.
 */
export default function SensorSimPanel({
  shipmentId,
  role,
}: {
  shipmentId: string | null;
  role: Role;
}) {
  const [intervalSec, setIntervalSec] = useState(30);
  const [stage, setStage] = useState(""); // "" = shipment's current stage
  const [baseTempC, setBaseTempC] = useState(5);
  const [noiseC, setNoiseC] = useState(1.5);
  const [statuses, setStatuses] = useState<SensorSimStatus[]>([]);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");

  const canWrite = role === "seller" || role === "shipper" || role === "developer";
  const mine = shipmentId ? statuses.find((s) => s.shipmentId === shipmentId) : undefined;
  const running = !!mine?.running;

  const refresh = useCallback(async () => {
    try {
      setStatuses(await sensorSimStatus());
    } catch {}
  }, []);

  useEffect(() => {
    refresh();
    const t = setInterval(refresh, 3000);
    return () => clearInterval(t);
  }, [refresh]);

  async function act(fn: () => Promise<unknown>, okMsg: string) {
    if (!shipmentId) return;
    setBusy(true);
    setErr("");
    setMsg("");
    try {
      await fn();
      setMsg(okMsg);
      await refresh();
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="card">
      <h3>📡 Sensor engine</h3>

      {!shipmentId && <div className="muted">Select a shipment to stream sensor data.</div>}
      {shipmentId && !canWrite && (
        <div className="muted">Read-only role — the engine is controlled by seller/shipper.</div>
      )}

      {shipmentId && canWrite && (
        <>
          <div className="muted" style={{ fontSize: 12, marginBottom: 10 }}>
            Target: <span className="mono" style={{ color: "var(--text)" }}>{shipmentId}</span>
            {running && (
              <span style={{ marginLeft: 10 }}>
                <span className="sim-dot" />
                <span style={{ color: "var(--green)" }}>
                  on-chain · {mine?.sent ?? 0} committed
                </span>
              </span>
            )}
          </div>

          <label>Reading interval</label>
          <select value={intervalSec} onChange={(e) => setIntervalSec(Number(e.target.value))}>
            {INTERVALS.map((iv) => (
              <option key={iv.value} value={iv.value}>{iv.label}</option>
            ))}
          </select>

          <label>Stage (blank = current)</label>
          <select value={stage} onChange={(e) => setStage(e.target.value)}>
            {STAGES.map((s) => (
              <option key={s} value={s}>{s === "" ? "current stage" : s}</option>
            ))}
          </select>

          <div className="sim-row" style={{ marginTop: 4 }}>
            <div>
              <label>Base °C</label>
              <input type="number" step={0.5} value={baseTempC}
                onChange={(e) => setBaseTempC(Number(e.target.value))} />
            </div>
            <div>
              <label>Noise ±°C</label>
              <input type="number" step={0.1} value={noiseC}
                onChange={(e) => setNoiseC(Number(e.target.value))} />
            </div>
          </div>

          <div style={{ display: "flex", gap: 8, marginTop: 12 }}>
            {!running ? (
              <button className="btn" style={{ flex: 1 }} disabled={busy}
                onClick={() => act(
                  () => sensorSimStart(shipmentId, {
                    intervalSec,
                    stage: stage || undefined,
                    baseTempC,
                    noiseC,
                  }),
                  "sensor engine started"
                )}>
                ▶ Start engine
              </button>
            ) : (
              <button className="btn danger" style={{ flex: 1 }} disabled={busy}
                onClick={() => act(() => sensorSimStop(shipmentId), "sensor engine stopped")}>
                ■ Stop engine
              </button>
            )}
          </div>

          {running && mine && (
            <div className="muted" style={{ fontSize: 11, marginTop: 6 }}>
              every {mine.config.intervalSec}s → stage {mine.config.stage} · base {mine.config.baseTempC}°C ±{mine.config.noiseC}
              {mine.lastTempC !== undefined && mine.lastTs && (
                <> · last {mine.lastTempC}°C @ {fmtLocal(mine.lastTs)}</>
              )}
            </div>
          )}
          {mine?.lastError && (
            <div className="err" style={{ fontSize: 11 }}>last error: {mine.lastError}</div>
          )}

          <div className="muted" style={{ fontSize: 11, marginTop: 10, borderTop: "1px solid var(--border)", paddingTop: 8 }}>
            Every reading is a Fabric transaction — watch the block height grow with{" "}
            <span className="mono">network/verify-chain.sh</span>.
          </div>

          {msg && <div style={{ color: "var(--green)", fontSize: 12, marginTop: 10 }}>{msg}</div>}
          {err && <div className="err">{err}</div>}

          {statuses.filter((s) => s.shipmentId !== shipmentId && s.running).length > 0 && (
            <div className="muted" style={{ fontSize: 11, marginTop: 10 }}>
              also streaming:{" "}
              {statuses.filter((s) => s.shipmentId !== shipmentId && s.running)
                .map((s) => s.shipmentId).join(", ")}
            </div>
          )}
        </>
      )}
    </div>
  );
}
