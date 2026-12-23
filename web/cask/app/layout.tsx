import type { Metadata, Viewport } from "next";
import "@fontsource-variable/inter";
import "./theme.css";
import "./globals.css";
import "./explore.css";
import "./skeletons.css";
import "./controls.css";
import "./library.css";
import "./members.css";

export const metadata: Metadata = {
  title: "Cask",
  appleWebApp: { capable: true, title: "Cask", statusBarStyle: "default" },
  icons: {
    apple: [{ url: "/app-icon/180", sizes: "180x180", type: "image/png" }],
  },
  description: "Discover, request, and manage your home library.",
};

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
