import { join } from "node:path";
import { ImageResponse } from "next/og";
import sharp from "sharp";

export const dynamic = "force-static";

const width = 1200;
const height = 630;

// Satori needs a supported image format and cannot fetch from our own server at build time.
async function background(file: string, w: number, h: number) {
  const png = await sharp(file)
    .resize(w, h, { position: "right" }).png().toBuffer();
  return `url(data:image/png;base64,${png.toString("base64")})`;
}

export async function GET() {
  const [scene, mark] = await Promise.all([
    background(join(process.cwd(), "public/horizon.webp"), width, height),
    background(join(process.cwd(), "src/app/icon.svg"), 72, 72),
  ]);
  return new ImageResponse(
    <div style={{ display: "flex", width, height, backgroundImage: scene, color: "#faf9f6" }}>
      <div style={{
        display: "flex", flexDirection: "column", justifyContent: "center",
        width, paddingLeft: 76,
        backgroundImage: "linear-gradient(90deg, #090a0ef5 0%, #090a0eaa 42%, #090a0e00 77%)",
      }}>
        <div style={{ display: "flex", alignItems: "center", fontSize: 50, letterSpacing: -2, fontWeight: 700 }}>
          <div style={{ width: 72, height: 72, marginLeft: -8, marginRight: 10, backgroundImage: mark }}/>
          Cask
        </div>
        <div style={{ display: "flex", flexDirection: "column", fontSize: 106, fontWeight: 700,
          letterSpacing: -5, lineHeight: 1.06, marginTop: 38, marginBottom: 38 }}>
          <span>Your media.</span>
          <span style={{ color: "#ff9955" }}>Your rules.</span>
        </div>
        <div style={{ fontSize: 34 }}>Self-hosted media server</div>
      </div>
    </div>,
    { width, height },
  );
}
