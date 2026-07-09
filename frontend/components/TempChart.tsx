"use client";

import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

interface Point {
  tempC: number;
  humidity?: number;
  ts: string;
}

// Plots the on-chain sensor readings (temperature line; humidity in the tooltip).
export default function TempChart({ data }: { data: Point[] }) {
  const chartData = data.map((d, i) => ({
    i,
    tempC: d.tempC,
    humidity: d.humidity,
    label: new Date(d.ts).toLocaleTimeString(), // GMT from chain → local for display
  }));

  const temps = data.map((d) => d.tempC);
  const lo = temps.length ? Math.floor(Math.min(...temps)) - 2 : 0;
  const hi = temps.length ? Math.ceil(Math.max(...temps)) + 2 : 10;

  return (
    <div style={{ width: "100%", height: 280 }}>
      <ResponsiveContainer>
        <LineChart data={chartData} margin={{ top: 10, right: 20, bottom: 0, left: -10 }}>
          <CartesianGrid stroke="#1c3424" strokeDasharray="3 3" />
          <XAxis dataKey="label" stroke="#6fa37c" fontSize={11} minTickGap={40} />
          <YAxis stroke="#6fa37c" fontSize={11} domain={[lo, hi]} />
          <Tooltip
            contentStyle={{ background: "#0f1a12", border: "1px solid #1c3424", borderRadius: 8, color: "#d9f4de" }}
            labelStyle={{ color: "#6fa37c" }}
            formatter={(value: any, name: any) =>
              name === "tempC" ? [`${value} °C`, "temp"] : [`${value} %`, "humidity"]
            }
          />
          <Line
            type="monotone"
            dataKey="tempC"
            stroke="#00e676"
            strokeWidth={2}
            dot={{ r: 2.5, fill: "#00e676" }}
            isAnimationActive={false}
          />
        </LineChart>
      </ResponsiveContainer>
      <div className="muted" style={{ fontSize: 12, marginTop: 4 }}>
        {data.length
          ? `${data.length} reading(s), every one committed to the ledger · times shown in your local timezone`
          : "No readings on-chain yet — start the sensor engine to stream data."}
      </div>
    </div>
  );
}
