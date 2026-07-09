"use client";

import { useState } from "react";
import { login } from "@/lib/api";

const DEMO = [
  { u: "dev", p: "dev123", role: "developer — full access (demo)" },
  { u: "seller", p: "seller123", role: "seller — registers shipments, posts stage data" },
  { u: "shipper", p: "shipper123", role: "shipper — streams sensor data, posts stage data" },
  { u: "auditor", p: "auditor123", role: "user — read-only auditor" },
];

export default function Login({ onLogin }: { onLogin: () => void }) {
  const [username, setUsername] = useState("seller");
  const [password, setPassword] = useState("seller123");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setErr("");
    setBusy(true);
    try {
      await login(username, password);
      onLogin();
    } catch (e: any) {
      setErr(e.message || "login failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="center">
      <div className="card login-card">
        <div className="brand" style={{ marginBottom: 4 }}>
          ❄️ ColdChain
        </div>
        <div className="muted" style={{ marginBottom: 16, fontSize: 12 }}>
          Hyperledger Fabric shipment provenance
        </div>
        <form onSubmit={submit}>
          <label>Username</label>
          <input value={username} onChange={(e) => setUsername(e.target.value)} />
          <label>Password</label>
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
          <button className="btn" style={{ width: "100%", marginTop: 16 }} disabled={busy}>
            {busy ? "Signing in…" : "Sign in"}
          </button>
          {err && <div className="err">{err}</div>}
        </form>
        <div style={{ marginTop: 18 }}>
          <div className="muted" style={{ fontSize: 12, marginBottom: 6 }}>
            Demo accounts (click to fill):
          </div>
          {DEMO.map((d) => (
            <div
              key={d.u}
              className="list-item"
              onClick={() => {
                setUsername(d.u);
                setPassword(d.p);
              }}
            >
              <div className="ttl">{d.u}</div>
              <div className="muted" style={{ fontSize: 12 }}>{d.role}</div>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
