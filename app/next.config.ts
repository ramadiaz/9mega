import type { NextConfig } from "next";

const exporting = process.env.NEXT_OUTPUT === "export";

const turbopack: NextConfig["turbopack"] = {
  rules: {
    "*.css": {
      loaders: ["@tailwindcss/turbopack"],
      as: "*.css",
    },
  },
};

const nextConfig: NextConfig = exporting
  ? {
      output: "export",
      images: { unoptimized: true },
      turbopack,
    }
  : {
      cacheComponents: true,
      partialPrefetching: true,
      experimental: {
        proxyTimeout: 3_600_000,
      },
      async rewrites() {
        return [
          {
            source: "/api/:path*",
            destination: "http://127.0.0.1:8787/api/:path*",
          },
        ];
      },
      turbopack,
    };

export default nextConfig;
