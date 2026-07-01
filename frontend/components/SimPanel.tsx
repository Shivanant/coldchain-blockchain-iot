"use client";

import { useCallback, useEffect, useState } from "react";
import { simSpike, simStart, simStatus, simStop } from "@/lib/api";
import type { SimStatus } from "@/lib/api";

/**
 * Data-simulation rail: generates fake sensor readings for the selected
 * shipment through the same ingest pipeline as a real ESP32.
 */
export default function SimPanel({ shipmentId }: { shipmentId: string | null }) {
  const [intervalMs, setIntervalMs] = useState(2000);
  const [deviceId, setDeviceId] = useState("sim-probe-1");
  const [baseTempC, setBaseTempC] = useState(32);
  const [noiseC, setNoiseC] = useState(1.5);
  const [driftCPerMin, setDrift] = useState(0);
  const [spikeTempC, setSpikeTempC] = useState(45);
  const [spikeCount, setSpikeCount] = useState(3);
  const [statuses, setStatuses] = useState<SimStatus[]>([]);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");

  const mine = shipmentId ? statuses.find((s) => s.shipmentId === shipmentId) : undefined;
  const running = !!mine?.running;

  const refresh = useCallback(async () => {
    try {
      setStatuses(await simStatus());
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
      <h3>⚗ Simulation</h3>

      {!shipmentId && <div className="muted">Select a shipment to simulate data.</div>}

      {shipmentId && (
        <>
          <div className="muted" style={{ fontSize: 12, marginBottom: 10 }}>
            Target: <span className="mono" style={{ color: "var(--text)" }}>{shipmentId}</span>
            {running && (
              <span style={{ marginLeft: 10 }}>
                <span className="sim-dot" />
                <span style={{ color: "var(--green)" }}>
                  streaming · {mine?.sent ?? 0} sent
                </span>
              </span>
            )}
          </div>

          {/* ---- stream ---- */}
          <div className="sim-row">
            <div>
              <label>Interval (ms)</label>
              <input type="number" value={intervalMs} min={200}
                onChange={(e) => setIntervalMs(Number(e.target.value))} />
            </div>
            <div>
              <label>Sensor ID</label>
              <input value={deviceId} onChange={(e) => setDeviceId(e.target.value)} />
            </div>
          </div>
          <div className="sim-row">
            <div>
              <label>Base °C</label>
              <input type="number" value={baseTempC}
                onChange={(e) => setBaseTempC(Number(e.target.value))} />
            </div>
            <div>
              <label>Noise ±°C</label>
              <input type="number" step={0.1} value={noiseC}
                onChange={(e) => setNoiseC(Number(e.target.value))} />
            </div>
            <div>
              <label>Drift °C/min</label>
              <input type="number" step={0.1} value={driftCPerMin}
                onChange={(e) => setDrift(Number(e.target.value))} />
            </div>
          </div>

          <div style={{ display: "flex", gap: 8, marginTop: 12 }}>
            {!running ? (
              <button className="btn" style={{ flex: 1 }} disabled={busy}
                onClick={() => act(
                  () => simStart(shipmentId, { intervalMs, deviceId, baseTempC, noiseC, driftCPerMin }),
                  "stream started"
                )}>
                ▶ Start stream
              </button>
            ) : (
              <button className="btn danger" style={{ flex: 1 }} disabled={busy}
                onClick={() => act(() => simStop(shipmentId), "stream stopped")}>
                ■ Stop stream
              </button>
            )}
          </div>
          {running && (
            <div className="muted" style={{ fontSize: 11, marginTop: 6 }}>
              every {mine?.config?.intervalMs}ms · base {mine?.config?.baseTempC}°C ±{mine?.config?.noiseC}
              {mine?.driftC ? ` · drifted ${mine.driftC > 0 ? "+" : ""}${mine.driftC}°C` : ""}
            </div>
          )}

          {/* ---- inject ---- */}
          <div style={{ borderTop: "1px solid var(--border)", marginTop: 14, paddingTop: 10 }}>
            <div className="muted" style={{ fontSize: 11, textTransform: "uppercase", letterSpacing: 1 }}>
              Inject readings
            </div>
            <div className="sim-row">
              <div>
                <label>Temp °C</label>
                <input type="number" step={0.1} value={spikeTempC}
                  onChange={(e) => setSpikeTempC(Number(e.target.value))} />
              </div>
              <div>
                <label>Count</label>
                <input type="number" min={1} max={50} value={spikeCount}
                  onChange={(e) => setSpikeCount(Number(e.target.value))} />
              </div>
            </div>
            <div style={{ display: "flex", gap: 8, marginTop: 10 }}>
              <button className="btn danger" style={{ flex: 1 }} disabled={busy}
                onClick={() => act(() => simSpike(shipmentId, spikeTempC, spikeCount),
                  `injected ${spikeCount} reading(s) @ ${spikeTempC}°C`)}>
                ⚡ Inject breach
              </button>
              <button className="btn secondary" style={{ flex: 1 }} disabled={busy}
                onClick={() => act(() => simSpike(shipmentId, baseTempC, 1), "1 normal reading sent")}>
                ➤ One normal
              </button>
            </div>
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
