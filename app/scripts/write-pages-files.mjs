import { mkdirSync, writeFileSync, existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { buildHeaders } from "./headers.mjs";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const out = join(root, "out");

if (!existsSync(out)) {
  console.error("Folder out/ tidak ditemukan. Jalankan build export lebih dulu.");
  process.exit(1);
}

let content;
try {
  content = buildHeaders(process.env.NEXT_PUBLIC_API_URL);
} catch (error) {
  console.error(error instanceof Error ? error.message : String(error));
  process.exit(1);
}

mkdirSync(out, { recursive: true });
writeFileSync(join(out, "_headers"), content);
console.log("out/_headers ditulis");
