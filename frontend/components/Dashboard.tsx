"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  createShipment,
  getRole,
  getUser,
  health,
  listShipments,
  logout,
  WS_URL,
} from "@/lib/api";
import type { Role, Shipment, WSMessage } from "@/lib/types";
import ShipmentDetail from "./ShipmentDetail";
import SimPanel from "./SimPanel";

export default function Dashboard({ onLogout }: { onLogout: () => void }) {
  const role = (getRole() || "user") as Role;
  const user = getUser();
  const [ledgerMode, setLedgerMode] = useState("");
  const [anchorMode, setAnchorMode] = useState("");
  const [shipments, setShipments] = useState<Shipment[]>([]);
  const [selected, setSelected] = useState<string | null>(null);
  const [refreshKey, setRefreshKey] = useState(0);
  const [alerts, setAlerts] = useState<{ text: string; warn?: boolean }[]>([]);
  const [liveReadings, setLiveReadings] = useState<Record<string, { tempC: number; ts: string }[]>>({});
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
      .then((h: any) => {
        setLedgerMode(h.ledger);
        setAnchorMode(h.anchorMode || "");
      })
      .catch(() => {});
    loadShipments();
  }, [loadShipments]);

  // Websocket for live updates.
  useEffect(() => {
    const ws = new WebSocket(WS_URL);
    wsRef.current = ws;
    ws.onmessage = (e) => {
      try {
        const msg: WSMessage = JSON.parse(e.data);
        if (msg.type === "reading") {
          const p = msg.payload;
          setLiveReadings((prev) => {
            const arr = prev[p.shipmentId] ? [...prev[p.shipmentId]] : [];
            arr.push({ tempC: p.tempC, ts: p.ts });
            return { ...prev, [p.shipmentId]: arr.slice(-200) };
          });
        } else if (msg.type === "breach") {
          const p = msg.payload;
          setAlerts((a) => [
            { text: `⛓ ON-CHAIN BREACH recorded for ${p.shipmentId} (sensor ${p.deviceId ?? "?"}, batch ${p.seq}): ${p.minTempC}–${p.maxTempC} °C` },
            ...a,
          ].slice(0, 8));
          refresh();
          loadShipments();
        } else if (msg.type === "offrange") {
          const p = msg.payload;
          setAlerts((a) => [
            { text: `⚠ Out-of-range reading on ${p.shipmentId} (sensor ${p.deviceId}): ${p.tempC} °C — OFF-CHAIN, press “Upload filtered data” to anchor it`, warn: true },
            ...a.filter((x) => !x.warn || a.indexOf(x) < 2), // keep warnings from flooding
          ].slice(0, 8));
        } else if (msg.type === "shipmentUpdate" || msg.type === "batch") {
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
          <small>
            Hyperledger Fabric provenance · ledger: {ledgerMode || "…"}
            {anchorMode && ` · anchor: ${anchorMode}`}
          </small>
        </div>
        <div style={{ display: "flex", gap: 12, alignItems: "center" }}>
          <span className="muted">
            {user} · <span className={`badge ${role === "user" ? "CREATED" : "IN_TRANSIT"}`}>{role}</span>
          </span>
          <button className="btn secondary" onClick={doLogout}>Sign out</button>
        </div>
      </div>

      <div className="container">
        <div className="layout">
          {/* left: shipments */}
          <div>
            {(role === "seller" || role === "developer") && (
              <CreateShipmentForm onCreated={loadShipments} />
            )}
            <div className="card">
              <h3>Shipments</h3>
              {shipments.length === 0 && <div className="muted">No shipments yet.</div>}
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
                  <div className="muted" style={{ fontSize: 12 }}>{s.description}</div>
                </div>
              ))}
            </div>
          </div>

          {/* center: detail */}
          <div>
            {alerts.length > 0 && (
              <div style={{ marginBottom: 12 }}>
                {alerts.map((a, i) => (
                  <div className={`alert ${a.warn ? "warn" : ""}`} key={i}>{a.text}</div>
                ))}
              </div>
            )}
            {selected ? (
              <ShipmentDetail
                id={selected}
                role={role}
                refreshKey={refreshKey}
                liveReadings={liveReadings[selected] || []}
                onChanged={loadShipments}
              />
            ) : (
              <div className="card muted">Select or create a shipment.</div>
            )}
          </div>

          {/* right: simulation rail */}
          <div className="rail">
            <SimPanel shipmentId={selected} />
          </div>
        </div>
      </div>
    </div>
  );
}

function CreateShipmentForm({ onCreated }: { onCreated: () => void }) {
  const [id, setId] = useState("");
  const [description, setDescription] = useState("");
  const [minTempC, setMin] = useState(25);
  const [maxTempC, setMax] = useState(40);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  async function submit() {
    setBusy(true);
    setErr("");
    try {
      await createShipment({ id, description, minTempC, maxTempC, custodian: "seller" });
      setId("");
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
      <h3>Create shipment</h3>
      <label>Shipment ID</label>
      <input value={id} onChange={(e) => setId(e.target.value)} placeholder="SHP-001" />
      <label>Description</label>
      <input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Orchid plants, 12 pallets" />
      <div className="row">
        <div className="col">
          <label>Min °C</label>
          <input type="number" value={minTempC} onChange={(e) => setMin(Number(e.target.value))} />
        </div>
        <div className="col">
          <label>Max °C</label>
          <input type="number" value={maxTempC} onChange={(e) => setMax(Number(e.target.value))} />
        </div>
      </div>
      <button className="btn" style={{ width: "100%", marginTop: 12 }} onClick={submit} disabled={busy || !id}>
        {busy ? "Creating…" : "Create"}
      </button>
      {err && <div className="err">{err}</div>}
    </div>
  );
}
