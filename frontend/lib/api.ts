import type {
  Role,
  SensorShipment,
  SensorSimConfig,
  SensorSimStatus,
  ShipmentHistoryEntry,
  StageAttributes,
  StageData,
  StageReading,
  StageSchemaEntry,
} from "./types";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8080";
export const WS_URL = process.env.NEXT_PUBLIC_WS_URL || "ws://localhost:8080/ws";

const TOKEN_KEY = "cc_token";
const ROLE_KEY = "cc_role";
const USER_KEY = "cc_user";

export function getToken(): string | null {
  if (typeof window === "undefined") return null;
  return localStorage.getItem(TOKEN_KEY);
}
export function getRole(): Role | null {
  if (typeof window === "undefined") return null;
  return localStorage.getItem(ROLE_KEY) as Role | null;
}
export function getUser(): string | null {
  if (typeof window === "undefined") return null;
  return localStorage.getItem(USER_KEY);
}
export function logout() {
  localStorage.removeItem(TOKEN_KEY);
  localStorage.removeItem(ROLE_KEY);
  localStorage.removeItem(USER_KEY);
}

async function req<T>(path: string, opts: RequestInit = {}): Promise<T> {
  const token = getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(opts.headers as Record<string, string>),
  };
  if (token) headers["Authorization"] = `Bearer ${token}`;
  const res = await fetch(`${API}${path}`, { ...opts, headers });
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const j = await res.json();
      if (j.error) msg = j.error;
    } catch {}
    throw new Error(msg);
  }
  if (res.status === 204) return undefined as T;
  return res.json() as Promise<T>;
}

export async function login(username: string, password: string) {
  const res = await req<{ token: string; role: Role; user: string }>(
    "/api/auth/login",
    { method: "POST", body: JSON.stringify({ username, password }) }
  );
  localStorage.setItem(TOKEN_KEY, res.token);
  localStorage.setItem(ROLE_KEY, res.role);
  localStorage.setItem(USER_KEY, res.user);
  return res;
}

export const health = () => req<{ status: string; ledger: string }>("/api/health");

// ---- shipments + stages (everything straight from the Fabric ledger) ----

export const getStageSchema = () =>
  req<{ note: string; stages: StageSchemaEntry[] }>("/api/onchain/stage-schema");

export const listShipments = () =>
  req<SensorShipment[] | null>("/api/onchain/shipments");

export const registerShipment = (body: {
  shipmentId: string;
  sensorId: string;
  description?: string;
  attributes?: StageAttributes;
}) =>
  req<SensorShipment>("/api/onchain/shipments", {
    method: "POST",
    body: JSON.stringify(body),
  });

export const getShipment = (shipmentId: string, sensorId?: string) =>
  req<SensorShipment>(
    `/api/onchain/shipments/${encodeURIComponent(shipmentId)}` +
      (sensorId ? `?sensorId=${encodeURIComponent(sensorId)}` : "")
  );

export const getShipmentHistory = (shipmentId: string) =>
  req<ShipmentHistoryEntry[] | null>(
    `/api/onchain/shipments/${encodeURIComponent(shipmentId)}/history`
  );

export interface StagePayload {
  sensorId?: string;
  attributes?: StageAttributes;
  readings?: StageReading[];
}

// Flat form: everything (shipmentId, sensorId, stage, attributes) in one body.
export const postStageData = (
  body: StagePayload & { shipmentId: string; stage: string }
) =>
  req<StageData>("/api/onchain/stage-data", {
    method: "POST",
    body: JSON.stringify(body),
  });

export const getStageData = (shipmentId: string, stage: string) =>
  req<StageData>(
    `/api/onchain/shipments/${encodeURIComponent(
      shipmentId
    )}/stages/${encodeURIComponent(stage)}`
  );

export const getAllStageData = (shipmentId: string) =>
  req<StageData[] | null>(
    `/api/onchain/shipments/${encodeURIComponent(shipmentId)}/stages`
  );

// ---- sensor-reading engine (simulated probes → Fabric) ----

export const sensorSimStart = (shipmentId: string, cfg: SensorSimConfig) =>
  req<SensorSimStatus>(
    `/api/onchain/sensor-sim/${encodeURIComponent(shipmentId)}/start`,
    { method: "POST", body: JSON.stringify(cfg) }
  );

export const sensorSimStop = (shipmentId: string) =>
  req<{ shipmentId: string; running: boolean }>(
    `/api/onchain/sensor-sim/${encodeURIComponent(shipmentId)}/stop`,
    { method: "POST" }
  );

export const sensorSimStatus = () =>
  req<SensorSimStatus[]>("/api/onchain/sensor-sim/status");

// fmtLocal converts a UTC/GMT RFC3339 timestamp from the chain into the viewer's
// local time for display (the API always stores/returns UTC).
export function fmtLocal(utc: string | undefined | null): string {
  if (!utc) return "";
  const d = new Date(utc);
  return Number.isNaN(d.getTime()) ? String(utc) : d.toLocaleString();
}
