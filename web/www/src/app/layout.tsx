import type { Metadata, Viewport } from "next";
import "@fontsource-variable/inter/index.css";
import "./globals.css";
import { ThemeScript } from "./theme";

const title = "Cask — Self-hosted media server";
const description = "Organize your library, handle household requests and stream movies and shows in your browser. Run Cask on your own server.";

const card = {
  url: "/share.png", width: 1200, height: 630, type: "image/png",
  alt: "Cask — Your media. Your rules. An astronaut looks out over a sunlit valley.",
};

export const metadata: Metadata = {
  metadataBase: new URL("https://cask.flagon.io"),
  title,
  description,
  applicationName: "Cask",
  publisher: "Flagon, Inc.",
  alternates: { canonical: "/" },
  openGraph: {
    type: "website", siteName: "Cask", title, description, url: "/",
    images: [card],
  },
  twitter: { card: "summary_large_image", title, description, images: [card] },
};

export const viewport: Viewport = {
  themeColor: [
    { media: "(prefers-color-scheme: light)", color: "#fbfbfc" },
    { media: "(prefers-color-scheme: dark)", color: "#0b0c0e" },
  ],
};

export default function Layout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning>
      <head><ThemeScript/></head>
      <body>{children}</body>
    </html>
  );
}
