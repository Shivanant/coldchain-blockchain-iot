import type {
  HistoryEntry,
  Reading,
  ReadingBatch,
  Role,
  Shipment,
  ShipmentEvent,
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
export const listShipments = () => req<Shipment[] | null>("/api/shipments");
export const getShipment = (id: string) => req<Shipment>(`/api/shipments/${id}`);
export const getHistory = (id: string) => req<HistoryEntry[] | null>(`/api/shipments/${id}/history`);
export const getBatches = (id: string) => req<ReadingBatch[] | null>(`/api/shipments/${id}/batches`);
export const getEvents = (id: string) => req<ShipmentEvent[] | null>(`/api/shipments/${id}/events`);
export const getReadings = (id: string) => req<Reading[] | null>(`/api/shipments/${id}/readings`);

export const createShipment = (body: {
  id: string;
  description: string;
  minTempC: number;
  maxTempC: number;
  custodian: string;
}) => req<Shipment>("/api/shipments", { method: "POST", body: JSON.stringify(body) });

export const transferCustody = (id: string, toParty: string) =>
  req<Shipment>(`/api/shipments/${id}/transfer`, {
    method: "POST",
    body: JSON.stringify({ toParty }),
  });

export const deliverShipment = (id: string) =>
  req<Shipment>(`/api/shipments/${id}/deliver`, { method: "POST" });

// ---- data simulation ----
export interface SimConfig {
  intervalMs?: number;
  deviceId?: string;
  baseTempC?: number;
  noiseC?: number;
  driftCPerMin?: number;
}
export interface SimStatus {
  shipmentId: string;
  running: boolean;
  config?: SimConfig;
  sent?: number;
  startedAt?: string;
  driftC?: number;
}

export const simStart = (id: string, cfg: SimConfig) =>
  req<SimStatus>(`/api/sim/${id}/start`, { method: "POST", body: JSON.stringify(cfg) });
export const simStop = (id: string) =>
  req<{ running: boolean }>(`/api/sim/${id}/stop`, { method: "POST" });
export const simSpike = (id: string, tempC: number, count: number) =>
  req<{ injected: number }>(`/api/sim/${id}/spike`, {
    method: "POST",
    body: JSON.stringify({ tempC, count }),
  });
export const simStatus = () => req<SimStatus[]>("/api/sim/status");

// Demo buttons: anchor filtered (breach) data on-chain / fetch all data from chain.
export const anchorFiltered = (id: string) =>
  req<import("./types").AnchorResult>(`/api/shipments/${id}/anchor-filtered`, { method: "POST" });

export const getChainData = (id: string) =>
  req<import("./types").ChainData>(`/api/shipments/${id}/chain`);
