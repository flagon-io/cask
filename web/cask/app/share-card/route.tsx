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
      <img
        src={`data:image/svg+xml;base64,${mark}`}
        width={610}
        height={610}
        style={{ position: "absolute", right: 8, top: 10, transform: "rotate(10deg)" }}
        alt=""
      />
      <Lettering height={148} />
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
