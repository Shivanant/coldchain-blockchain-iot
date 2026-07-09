"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  getRole,
  getUser,
  health,
  listShipments,
  logout,
  registerShipment,
  WS_URL,
} from "@/lib/api";
import type { Role, SensorShipment, WSMessage } from "@/lib/types";
import ShipmentDetail from "./ShipmentDetail";
import SensorSimPanel from "./SensorSimPanel";

export default function Dashboard({ onLogout }: { onLogout: () => void }) {
  const role = (getRole() || "user") as Role;
  const user = getUser();
  const [ledgerMode, setLedgerMode] = useState("");
  const [shipments, setShipments] = useState<SensorShipment[]>([]);
  const [selected, setSelected] = useState<string | null>(null);
  const [refreshKey, setRefreshKey] = useState(0);
  const [liveReadings, setLiveReadings] = useState<
    Record<string, { tempC: number; humidity?: number; ts: string }[]>
  >({});
  const wsRef = useRef<WebSocket | null>(null);

  const refresh = useCallback(() => setRefreshKey((k) => k + 1), []);

  const loadShipments = useCallback(async () => {
    try {
      const list = (await listShipments()) || [];
      setShipments(list);
      setSelected((cur) => cur ?? (list.length ? list[0].shipmentId : null));
    } catch {}
  }, []);

  useEffect(() => {
    health()
      .then((h) => setLedgerMode(h.ledger))
      .catch(() => {});
    loadShipments();
  }, [loadShipments]);

  // Websocket for live updates pushed as the engine commits readings on-chain.
  useEffect(() => {
    const ws = new WebSocket(WS_URL);
    wsRef.current = ws;
    ws.onmessage = (e) => {
      try {
        const msg: WSMessage = JSON.parse(e.data);
        if (msg.type === "sensorReading") {
          const p = msg.payload;
          setLiveReadings((prev) => {
            const arr = prev[p.shipmentId] ? [...prev[p.shipmentId]] : [];
            arr.push({ tempC: p.tempC, humidity: p.humidity, ts: p.ts });
            return { ...prev, [p.shipmentId]: arr.slice(-200) };
          });
          refresh(); // the reading is already committed on-chain — re-pull ledger state
        } else if (msg.type === "stageUpdate" || msg.type === "shipmentPosted") {
          refresh();
          loadShipments();
        }
      } catch {}
    };
    return () => ws.close();
  }, [refresh, loadShipments]);

  function doLogout() {
    logout();
    onLogout();
  }

  return (
    <div>
      <div className="topbar">
        <div className="brand">
          ❄️ ColdChain
          <small>Hyperledger Fabric provenance · ledger: {ledgerMode || "…"} · no database</small>
        </div>
        <div style={{ display: "flex", gap: 12, alignItems: "center" }}>
          <span className="muted">
            {user} · <span className={`badge ${role === "user" ? "REGISTERED" : "IN_TRANSIT"}`}>{role}</span>
          </span>
          <button className="btn secondary" onClick={doLogout}>Sign out</button>
        </div>
      </div>

      <div className="container">
        <div className="layout">
          {/* left: shipments */}
          <div>
            {(role === "seller" || role === "shipper" || role === "developer") && (
              <RegisterShipmentForm onCreated={loadShipments} />
            )}
            <div className="card">
              <h3>Shipments (on-chain)</h3>
              {shipments.length === 0 && <div className="muted">No shipments on the ledger yet.</div>}
              {shipments.map((s) => (
                <div
                  key={s.shipmentId}
                  className={`list-item ${selected === s.shipmentId ? "active" : ""}`}
                  onClick={() => setSelected(s.shipmentId)}
                >
                  <div style={{ display: "flex", justifyContent: "space-between" }}>
                    <span className="ttl">{s.shipmentId}</span>
                    <span className={`badge ${s.status}`}>{s.status}</span>
                  </div>
                  <div className="muted" style={{ fontSize: 12 }}>
                    {s.description || "—"}
                    {s.currentStage ? ` · stage ${s.currentStage}` : ""}
                  </div>
                </div>
              ))}
            </div>
          </div>

          {/* center: detail */}
          <div>
            {selected ? (
              <ShipmentDetail
                id={selected}
                role={role}
                refreshKey={refreshKey}
                liveReadings={liveReadings[selected] || []}
                onChanged={loadShipments}
              />
            ) : (
              <div className="card muted">Select or register a shipment.</div>
            )}
          </div>

          {/* right: sensor engine rail */}
          <div className="rail">
            <SensorSimPanel shipmentId={selected} role={role} />
          </div>
        </div>
      </div>
    </div>
  );
}

function RegisterShipmentForm({ onCreated }: { onCreated: () => void }) {
  const [shipmentId, setShipmentId] = useState("");
  const [sensorId, setSensorId] = useState("");
  const [description, setDescription] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  async function submit() {
    setBusy(true);
    setErr("");
    try {
      await registerShipment({ shipmentId, sensorId, description });
      setShipmentId("");
      setSensorId("");
      setDescription("");
      onCreated();
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="card">
      <h3>Register shipment (on-chain)</h3>
      <label>Shipment ID</label>
      <input value={shipmentId} onChange={(e) => setShipmentId(e.target.value)} placeholder="SHP-001" />
      <label>Sensor ID</label>
      <input value={sensorId} onChange={(e) => setSensorId(e.target.value)} placeholder="SENS-1" />
      <label>Description</label>
      <input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Organic coffee lot" />
      <button
        className="btn"
        style={{ width: "100%", marginTop: 12 }}
        onClick={submit}
        disabled={busy || !shipmentId || !sensorId}
      >
        {busy ? "Committing…" : "Register on blockchain"}
      </button>
      {err && <div className="err">{err}</div>}
    </div>
  );
}
