const apiUrlPattern = /^https:\/\/[^\s/]+$|^http:\/\/(localhost|127\.0\.0\.1)(:\d+)?$/;

export function normalizeApiOrigin(value) {
  const trimmed = (value ?? "").trim().replace(/\/+$/, "");
  if (!trimmed) throw new Error("NEXT_PUBLIC_API_URL kosong. Isi dengan origin API, contoh https://api-9mega.xann.my.id");
  if (!apiUrlPattern.test(trimmed)) {
    throw new Error(`NEXT_PUBLIC_API_URL harus berupa origin https tanpa path (kecuali localhost), nilai saat ini: ${trimmed}`);
  }
  return trimmed;
}

export function buildCsp(apiOrigin) {
  const directives = [
    ["default-src", "'self'"],
    ["connect-src", "'self'", apiOrigin, "https://*.userstorage.mega.co.nz", "https://g.api.mega.co.nz"],
    ["img-src", "'self'", "data:", "blob:", apiOrigin],
    ["media-src", "'self'", "blob:", apiOrigin],
    ["frame-src", "'self'", apiOrigin],
    ["style-src", "'self'", "'unsafe-inline'"],
    ["script-src", "'self'", "'unsafe-inline'"],
    ["font-src", "'self'"],
    ["worker-src", "'self'"],
    ["frame-ancestors", "'none'"],
    ["object-src", "'none'"],
    ["base-uri", "'self'"],
    ["form-action", "'self'"],
  ];
  return directives.map((parts) => parts.join(" ")).join("; ");
}

export function buildHeaders(apiUrl) {
  const apiOrigin = normalizeApiOrigin(apiUrl);
  const immutable = "  Cache-Control: public, max-age=31536000, immutable";
  return [
    "/*",
    "  X-Content-Type-Options: nosniff",
    "  X-Frame-Options: DENY",
    "  Referrer-Policy: strict-origin-when-cross-origin",
    "  Permissions-Policy: camera=(), microphone=(), geolocation=()",
    "  Strict-Transport-Security: max-age=31536000; includeSubDomains",
    `  Content-Security-Policy: ${buildCsp(apiOrigin)}`,
    "",
    "/_next/static/*",
    immutable,
    "",
    "/art/*",
    immutable,
    "",
    "/fonts/*",
    immutable,
    "",
    "/icons/*",
    immutable,
    "",
    "/dl-sw.js",
    "  Cache-Control: no-cache",
    "",
  ].join("\n");
}
