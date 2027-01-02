import type { Metadata } from "next";
import "@fontsource-variable/inter/index.css";
import "./globals.css";

const title = "Cask — Self-hosted media server";
const description = "Organize your library, handle household requests and stream movies and shows in your browser. Run Cask on your own server.";

export const metadata: Metadata = {
  metadataBase: new URL("https://cask.flagon.io"),
  title,
  description,
  alternates: { canonical: "/" },
  openGraph: {
    type: "website", siteName: "Cask", title, description, url: "/",
    images: [{ url: "/horizon.webp", width: 1881, height: 836, alt: "An astronaut overlooking a sunlit valley" }],
  },
  twitter: { card: "summary_large_image" },
};

export default function Layout({ children }: { children: React.ReactNode }) {
  return <html lang="en"><body>{children}</body></html>;
}
