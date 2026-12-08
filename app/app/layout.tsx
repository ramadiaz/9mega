import type { Metadata, Viewport } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "9mega",
  description: "Router multi akun MEGA",
  manifest: "/manifest.webmanifest",
};

export const viewport: Viewport = {
  themeColor: "#e6ebe6",
  colorScheme: "light",
};

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html lang="id" className="h-full antialiased">
      <body className="h-full">{children}</body>
    </html>
  );
}
