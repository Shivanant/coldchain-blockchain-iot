export type Role = "seller" | "shipper" | "user" | "developer";

// Flexible per-stage / per-shipment attributes (S1..S5 params). Kept open because
// the exact request JSON is still being finalised by the data provider.
export type StageAttributes = Record<string, unknown>;

export interface SensorShipment {
  docType: string;
  shipmentId: string;
  sensorId: string;
  description?: string;
  attributes: StageAttributes;
  status: "REGISTERED" | "IN_TRANSIT" | "COMPLETE";
  currentStage?: string;
  stageCount: number;
  createdAt: string; // UTC / GMT (RFC3339) — convert with fmtLocal() for display
  updatedAt: string; // UTC / GMT (RFC3339)
}

export interface StageReading {
  sensorId?: string;
  tempC: number;
  humidity?: number;
  ts: string; // UTC / GMT (RFC3339)
}

export interface StageData {
  docType: string;
  shipmentId: string;
  stage: string;
  sensorId: string;
  attributes: StageAttributes;
  readings?: StageReading[];
  count?: number;
  minTempC?: number;
  maxTempC?: number;
  avgTempC?: number;
  firstTs?: string;
  lastTs?: string;
  createdAt: string; // UTC / GMT (RFC3339)
  updatedAt: string; // UTC / GMT (RFC3339)
}

export interface StageSchemaEntry {
  stage: string;
  title: string;
  description: string;
  attributes: string[];
}

// One version of a shipment's on-chain state (Fabric key history).
export interface ShipmentHistoryEntry {
  txId: string;
  timestamp: string; // UTC / GMT
  isDelete: boolean;
  value: SensorShipment | null;
}

// ---- sensor-reading engine (simulated probes → Fabric) ----

export interface SensorSimConfig {
  intervalSec: number; // 10 | 30 | 60
  sensorId?: string;
  stage?: string;
  baseTempC?: number;
  noiseC?: number;
  baseHumidity?: number;
}

export interface SensorSimStatus {
  shipmentId: string;
  running: boolean;
  config: SensorSimConfig;
  sent: number; // readings committed on-chain
  lastTempC?: number;
  lastTs?: string;
  lastError?: string;
  startedAt?: string;
}

export interface WSMessage {
  type: "shipmentPosted" | "stageUpdate" | "sensorReading";
  payload: any;
}
