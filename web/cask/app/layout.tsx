import type { Metadata, Viewport } from "next";
import "@fontsource-variable/inter";
import "./theme.css";
import "./globals.css";
import "./explore.css";
import "./skeletons.css";
import "./controls.css";
import "./library.css";
import "./members.css";

export function generateMetadata(): Metadata {
  // Use the installer's trusted origin at runtime. Never reflect Host or a
  // request path, which may refer to a private resource.
  const origin = new URL(process.env.CASK_BASE_URL ?? "http://localhost:8080")
    .origin;
  const title = "Cask";
  const description =
    "Discover, request and watch movies and series in your home library.";
  const image = {
    url: origin + "/share-card",
    width: 1200,
    height: 630,
    alt: "Cask · Your home media library",
  };
  return {
    title,
    description,
    applicationName: title,
    metadataBase: new URL(origin),
    openGraph: {
      type: "website",
      title,
      description,
      siteName: title,
      url: origin,
      images: [image],
    },
    twitter: {
      card: "summary_large_image",
      title,
      description,
      images: [image],
    },
    appleWebApp: { capable: true, title, statusBarStyle: "default" },
    icons: {
      icon: [
        {
          url: "/favicon.ico",
          sizes: "16x16 32x32 48x48",
          type: "image/x-icon",
        },
        { url: "/icon.svg", sizes: "any", type: "image/svg+xml" },
      ],
      apple: [{ url: "/app-icon/180", sizes: "180x180", type: "image/png" }],
    },
  };
}

export default function RootLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="en">
      <body>{children}</body>
    </html>
  );
}
export const viewport: Viewport = {
  themeColor: "#101113",
  viewportFit: "cover",
};
