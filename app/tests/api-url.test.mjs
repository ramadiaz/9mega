import test from "node:test";
import assert from "node:assert/strict";
import { apiUrl } from "../lib/api-client.ts";

test("apiUrl relatif bila env kosong", () => {
  delete process.env.NEXT_PUBLIC_API_URL;
  assert.equal(apiUrl("/api/files"), "/api/files");
});

test("apiUrl menggabungkan origin API dan path", () => {
  process.env.NEXT_PUBLIC_API_URL = "https://api.example.test/";
  assert.equal(apiUrl("/api/files?view=trash"), "https://api.example.test/api/files?view=trash");
  assert.equal(apiUrl("api/jobs"), "https://api.example.test/api/jobs");
  assert.equal(apiUrl("https://other.test/x"), "https://other.test/x");
  delete process.env.NEXT_PUBLIC_API_URL;
});
