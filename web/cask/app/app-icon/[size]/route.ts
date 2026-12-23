import { ImageResponse } from "next/og";
import { readFile } from "node:fs/promises";
import { createElement } from "react";

const sizes = ["180", "192", "512"];
export const dynamic = "force-static";
export const dynamicParams = false;
export const generateStaticParams = () => sizes.map((size) => ({ size }));

// Rasterize the same mark as the favicon at build time. Leave space for
// Android's circular crop and let iOS apply its own corner radius.
export async function GET(
  _: Request,
  { params }: { params: Promise<{ size: string }> },
) {
  const { size } = await params;
  if (!sizes.includes(size)) return new Response(null, { status: 404 });
  const width = Number(size);
  const mark = await readFile("app/icon.svg", "base64");
  const side = Math.round(width * 0.76);
  return new ImageResponse(
    createElement(
      "div",
      {
        style: {
          background: "#101113",
          display: "flex",
          width,
          height: width,
          alignItems: "center",
          justifyContent: "center",
        },
      },
      createElement("img", {
        src: `data:image/svg+xml;base64,${mark}`,
        width: side,
        height: side,
      }),
    ),
    { width, height: width },
  );
}
