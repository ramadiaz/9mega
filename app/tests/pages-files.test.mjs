import test from "node:test";
import assert from "node:assert/strict";
import { buildCsp, buildHeaders, normalizeApiOrigin } from "../scripts/headers.mjs";

test("normalizeApiOrigin menolak nilai kosong dan non-https", () => {
  assert.throws(() => normalizeApiOrigin(""));
  assert.throws(() => normalizeApiOrigin(undefined));
  assert.throws(() => normalizeApiOrigin("http://api.example.test"));
  assert.throws(() => normalizeApiOrigin("https://api.example.test/v1"));
  assert.equal(normalizeApiOrigin("https://api.example.test/"), "https://api.example.test");
  assert.equal(normalizeApiOrigin("http://localhost:8787"), "http://localhost:8787");
});

test("buildCsp memuat origin API dan MEGA", () => {
  const csp = buildCsp("https://api.example.test");
  assert.match(csp, /connect-src 'self' https:\/\/api\.example\.test https:\/\/\*\.userstorage\.mega\.co\.nz https:\/\/g\.api\.mega\.co\.nz/);
  assert.match(csp, /worker-src 'self'/);
  assert.match(csp, /frame-ancestors 'none'/);
  assert.match(csp, /img-src 'self' data: blob:/);
});

test("buildHeaders memuat header keamanan dan aturan cache", () => {
  const text = buildHeaders("https://api.example.test");
  assert.match(text, /X-Content-Type-Options: nosniff/);
  assert.match(text, /X-Frame-Options: DENY/);
  assert.match(text, /Strict-Transport-Security/);
  assert.match(text, /\/_next\/static\/\*\n {2}Cache-Control: public, max-age=31536000, immutable/);
  assert.match(text, /\/dl-sw\.js\n {2}Cache-Control: no-cache/);
});
