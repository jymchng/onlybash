import { ImageResponse } from "next/og";

export const alt = "OnlyBash — Autonomous agent infrastructure in Go";
export const size = { width: 1200, height: 630 };
export const contentType = "image/png";

export default async function Image() {
  return new ImageResponse(
    (
      <div
        style={{
          width: "100%",
          height: "100%",
          display: "flex",
          flexDirection: "column",
          justifyContent: "space-between",
          padding: "72px 80px",
          background:
            "linear-gradient(160deg, #fbfbfd 0%, #f0f0f3 45%, #e3e3e8 100%)",
          fontFamily: "sans-serif",
          color: "#1d1d1f",
        }}
      >
        <div style={{ display: "flex", alignItems: "center", gap: 18 }}>
          <div
            style={{
              width: 56,
              height: 56,
              borderRadius: 16,
              background: "#1d1d1f",
              color: "#fff",
              display: "flex",
              alignItems: "center",
              justifyContent: "center",
              fontSize: 26,
              fontWeight: 700,
            }}
          >
            &gt;_
          </div>
          <div style={{ fontSize: 30, fontWeight: 600, letterSpacing: -0.5 }}>
            OnlyBash
          </div>
        </div>

        <div style={{ display: "flex", flexDirection: "column", gap: 20 }}>
          <div
            style={{
              fontSize: 72,
              fontWeight: 600,
              letterSpacing: -3,
              lineHeight: 1.05,
              maxWidth: 900,
            }}
          >
            Autonomous agent infrastructure in Go
          </div>
          <div
            style={{
              fontSize: 28,
              color: "#6e6e73",
              maxWidth: 860,
              lineHeight: 1.35,
            }}
          >
            An Agent API over a model-first runtime, wired together by a distributed
            session fabric.
          </div>
        </div>

        <div
          style={{
            display: "flex",
            gap: 12,
            fontSize: 20,
            color: "#6e6e73",
          }}
        >
          {["Agent API", "Agent runtime", "DASF", "MIT"].map((t) => (
            <div
              key={t}
              style={{
                border: "1px solid rgba(0,0,0,0.12)",
                borderRadius: 999,
                padding: "8px 18px",
                background: "rgba(255,255,255,0.6)",
              }}
            >
              {t}
            </div>
          ))}
        </div>
      </div>
    ),
    size,
  );
}
