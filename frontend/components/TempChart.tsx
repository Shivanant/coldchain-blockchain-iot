"use client";

import {
  Line,
  LineChart,
  ReferenceArea,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
  CartesianGrid,
} from "recharts";

interface Point {
  tempC: number;
  ts: string;
}

export default function TempChart({
  data,
  min,
  max,
}: {
  data: Point[];
  min: number;
  max: number;
}) {
  const chartData = data.map((d, i) => ({
    i,
    tempC: d.tempC,
    label: new Date(d.ts).toLocaleTimeString(),
  }));

  const temps = data.map((d) => d.tempC);
  const lo = Math.min(min - 5, ...(temps.length ? temps : [min]));
  const hi = Math.max(max + 5, ...(temps.length ? temps : [max]));

  return (
    <div style={{ width: "100%", height: 280 }}>
      <ResponsiveContainer>
        <LineChart data={chartData} margin={{ top: 10, right: 20, bottom: 0, left: -10 }}>
          <CartesianGrid stroke="#1c3424" strokeDasharray="3 3" />
          <XAxis dataKey="label" stroke="#6fa37c" fontSize={11} minTickGap={40} />
          <YAxis stroke="#6fa37c" fontSize={11} domain={[lo, hi]} />
          {/* Allowed temperature band */}
          <ReferenceArea y1={min} y2={max} fill="#00e676" fillOpacity={0.08} />
          <Tooltip
            contentStyle={{ background: "#0f1a12", border: "1px solid #1c3424", borderRadius: 8, color: "#d9f4de" }}
            labelStyle={{ color: "#6fa37c" }}
          />
          <Line
            type="monotone"
            dataKey="tempC"
            stroke="#00e676"
            strokeWidth={2}
            dot={(props: any) => {
              const { cx, cy, payload } = props;
              const out = payload.tempC > max || payload.tempC < min;
              return (
                <circle
                  key={payload.i}
                  cx={cx}
                  cy={cy}
                  r={out ? 4 : 2.5}
                  fill={out ? "#ff5252" : "#00e676"}
                />
              );
            }}
            isAnimationActive={false}
          />
        </LineChart>
      </ResponsiveContainer>
      <div className="muted" style={{ fontSize: 12, marginTop: 4 }}>
        Shaded band = allowed range {min}–{max} °C. Red dots = out of range.
      </div>
    </div>
  );
}
