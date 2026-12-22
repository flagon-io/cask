import type { Metadata } from "next";
import "./globals.css";
import "./explore.css";

export const metadata: Metadata = {
  title: "Cask",
  description: "Your media, on your terms.",
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <html lang="en"><body>{children}</body></html>;
}
