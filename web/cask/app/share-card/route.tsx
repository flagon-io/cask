import { Lettering } from "../wordmark";
import { readFile } from "node:fs/promises";
import { ImageResponse } from "next/og";

export const dynamic = "force-static";

// Public preview artwork is identical for every link, including invitations.
export async function GET() {
  const mark = await readFile("app/icon.svg", "base64");
  return new ImageResponse(
    <div
      style={{
        display: "flex",
        width: "100%",
        height: "100%",
        flexDirection: "column",
        justifyContent: "center",
        paddingLeft: 82,
        background: "#111216",
        color: "#fffaf4",
      }}
    >
      <svg
        width="1200"
        height="630"
        viewBox="0 0 1200 630"
        style={{ position: "absolute", top: 0, left: 0 }}
      >
        <defs>
          <linearGradient id="light" x1="0" y1="0" x2="1" y2="1">
            <stop stopColor="#ffcf85" />
            <stop offset="1" stopColor="#ff8950" />
          </linearGradient>
        </defs>
        <path
          fill="#542b24"
          d="M715 185Q640 380 731 527L1200 645V485Q760 489 881 320Q931 255 1120 307L1200 195L890 105Z"
        />
        <path
          fill="#ff9552"
          d="M715 185Q644 372 731 527L1160 630L1200 591Q749 515 846 318Q887 240 1024 267L1200 169L890 105Z"
        />
        <path
          fill="url(#light)"
          d="M705 210Q746 -30 1200 -60V214Q957 134 705 210Z"
        />
        <path
          fill="#ff7145"
          d="M695 444Q964 521 1200 428V680H975Q739 638 695 444Z"
        />
        {Array.from({ length: 12 }, (_, i) => (
          <path
            key={i}
            d={`M${816 - i * 16} -50C${620 - i * 16} 62 ${565 - i * 15} 502 ${828 - i * 16} 697`}
            fill="none"
            stroke="#ffad73"
            strokeWidth="1.4"
            opacity={(12 - i) * 0.028}
          />
        ))}
      </svg>
      <div
        style={{
          display: "flex",
          gap: 4,
          alignItems: "center",
        }}
      >
        <img
          src={`data:image/svg+xml;base64,${mark}`}
          width={126}
          height={126}
          alt=""
        />
        <Lettering height={126} />
      </div>
      <div
        style={{
          display: "flex",
          marginTop: 24,
          fontSize: 35,
          letterSpacing: -1.3,
          color: "#d2d0ce",
        }}
      >
        Your home media library
      </div>
    </div>,
    { width: 1200, height: 630 },
  );
}
