import type { Metadata } from "next";
import "@fontsource-variable/inter";
import "./globals.css";
import "./explore.css";

export const metadata: Metadata = {
  title: "Cask",
  description: "Discover, request, and manage your home library.",
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <html lang="en"><body>{children}</body></html>;
}
