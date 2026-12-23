import { ImageResponse } from "next/og";
import { readFile } from "node:fs/promises";
import { createElement } from "react";

export const dynamic = "force-static";

// Legacy clients request /favicon.ico even when an SVG is declared.
// ICO supports lossless PNG frames with an alpha channel.
export async function GET() {
  const svg = await readFile("app/icon.svg", "base64");
  const sizes = [16, 32, 48];
  const images = await Promise.all(
    sizes.map(async (width) => {
      const response = new ImageResponse(
        createElement("img", {
          src: `data:image/svg+xml;base64,${svg}`,
          width,
          height: width,
        }),
        { width, height: width },
      );
      return Buffer.from(await response.arrayBuffer());
    }),
  );
  const directory = Buffer.alloc(6 + 16 * sizes.length);
  directory.writeUInt16LE(1, 2);
  directory.writeUInt16LE(sizes.length, 4);
  let offset = directory.length;
  for (const [i, size] of sizes.entries()) {
    const at = 6 + i * 16;
    directory[at] = directory[at + 1] = size;
    directory.writeUInt16LE(1, at + 4);
    directory.writeUInt16LE(32, at + 6);
    directory.writeUInt32LE(images[i].length, at + 8);
    directory.writeUInt32LE(offset, at + 12);
    offset += images[i].length;
  }
  return new Response(Buffer.concat([directory, ...images]), {
    headers: { "Content-Type": "image/x-icon" },
  });
}
