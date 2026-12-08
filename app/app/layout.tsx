import type { Metadata, Viewport } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "9mega",
  description: "Multi-account MEGA router",
  manifest: "/manifest.webmanifest",
};

export const viewport: Viewport = {
  themeColor: "#e6ebe6",
  colorScheme: "light",
};

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html lang="en" className="h-full antialiased">
      <body className="h-full">{children}</body>
    </html>
  );
}
