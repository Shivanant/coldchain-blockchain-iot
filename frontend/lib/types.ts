export type Role = "seller" | "shipper" | "user" | "developer";

export interface AnchorResult {
  filteredCount: number;
  anchored: {
    seq: number;
    deviceId: string;
    count: number;
    dataHash: string;
    minTempC: number;
    maxTempC: number;
    breach: boolean;
  }[];
  message: string;
}

export interface ChainData {
  shipment: any;
  batches: any[];
  events: any[];
  history: any[];
}

export interface Shipment {
  shipmentId: string;
  description: string;
  minTempC: number;
  maxTempC: number;
  owner: string;
  currentCustodian: string;
  status: "CREATED" | "IN_TRANSIT" | "BREACHED" | "DELIVERED";
  breachCount: number;
  lastBatchSeq: number;
  createdAt: string;
  updatedAt: string;
}

export interface ReadingBatch {
  shipmentId: string;
  seq: number;
  fromTs: string;
  toTs: string;
  dataHash: string;
  count: number;
  minTempC: number;
  maxTempC: number;
  avgTempC: number;
  deviceId: string;
  breach: boolean;
  recordedAt: string;
}

export interface ShipmentEvent {
  shipmentId: string;
  kind: "CREATED" | "TEMP_BREACH" | "CUSTODY_TRANSFER" | "DELIVERED";
  detail: string;
  actor: string;
  txId: string;
  timestamp: string;
}

export interface HistoryEntry {
  txId: string;
  timestamp: string;
  isDelete: boolean;
  value: Shipment | null;
}

export interface Reading {
  id: number;
  shipmentId: string;
  deviceId: string;
  tempC: number;
  ts: string;
  receivedAt: string;
}

export interface WSMessage {
  type: "reading" | "breach" | "offrange" | "shipmentUpdate" | "batch";
  payload: any;
}
