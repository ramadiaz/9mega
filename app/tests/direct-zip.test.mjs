import test from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createHash } from "node:crypto";
import { crc32 as nodeCrc32 } from "node:zlib";
import { ZipWriter, crc32, crc32Update } from "../lib/zip-writer.ts";

function memorySink() {
  const parts = [];
  return {
    sink: { write: async (chunk) => void parts.push(Buffer.from(chunk)), close: async () => undefined, abort: async () => undefined },
    bytes: () => Buffer.concat(parts),
  };
}

function streamOf(buffer, step) {
  let offset = 0;
  return new ReadableStream({
    pull(controller) {
      if (offset >= buffer.length) return controller.close();
      controller.enqueue(new Uint8Array(buffer.subarray(offset, offset + step)));
      offset += step;
    },
  });
}

function parse(buffer) {
  const eocd = buffer.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
  assert.ok(eocd >= 0);
  let count = buffer.readUInt16LE(eocd + 10);
  let directory = buffer.readUInt32LE(eocd + 16);
  if (count === 0xffff || directory === 0xffffffff) {
    const loc = eocd - 20;
    assert.equal(buffer.readUInt32LE(loc), 0x07064b50);
    const eocd64 = Number(buffer.readBigUInt64LE(loc + 8));
    assert.equal(buffer.readUInt32LE(eocd64), 0x06064b50);
    count = Number(buffer.readBigUInt64LE(eocd64 + 32));
    directory = Number(buffer.readBigUInt64LE(eocd64 + 48));
  }
  const files = [];
  let position = directory;
  for (let index = 0; index < count; index += 1) {
    assert.equal(buffer.readUInt32LE(position), 0x02014b50);
    const flags = buffer.readUInt16LE(position + 8);
    const method = buffer.readUInt16LE(position + 10);
    const crc = buffer.readUInt32LE(position + 16);
    let compressed = buffer.readUInt32LE(position + 20);
    const nameLength = buffer.readUInt16LE(position + 28);
    const extraLength = buffer.readUInt16LE(position + 30);
    let offset = buffer.readUInt32LE(position + 42);
    const name = buffer.toString("utf8", position + 46, position + 46 + nameLength);
    if (compressed === 0xffffffff) {
      const extra = buffer.subarray(position + 46 + nameLength, position + 46 + nameLength + extraLength);
      assert.equal(extra.readUInt16LE(0), 1);
      compressed = Number(extra.readBigUInt64LE(12));
    }
    assert.equal(flags & 0x808, 0x808);
    assert.equal(method, 0);
    assert.equal(buffer.readUInt32LE(offset), 0x04034b50);
    const localName = buffer.readUInt16LE(offset + 26);
    const localExtra = buffer.readUInt16LE(offset + 28);
    const dataStart = offset + 30 + localName + localExtra;
    files.push({ name, crc, data: buffer.subarray(dataStart, dataStart + compressed), descriptorAt: dataStart + compressed });
    position += 46 + nameLength + extraLength;
  }
  return files;
}

test("crc32 known values and incremental", () => {
  assert.equal(crc32(Buffer.from("123456789")), 0xcbf43926);
  assert.equal(crc32(new Uint8Array(0)), 0);
  const data = Buffer.alloc(100000, 7);
  data.write("hello", 500);
  assert.equal(crc32Update(crc32Update(0, data.subarray(0, 333)), data.subarray(333)), nodeCrc32(data));
});

for (const forceZip64 of [false, true]) {
  test(`zip structure zip64=${forceZip64}`, async () => {
    const big = Buffer.alloc(2_500_000);
    for (let index = 0; index < big.length; index += 1) big[index] = (index * 31 + 5) & 0xff;
    const inputs = [
      ["a.txt", Buffer.from("halo dunia")],
      ["folder/kosong.bin", Buffer.alloc(0)],
      ["folder/ünïcode ✓.dat", big],
    ];
    const { sink, bytes } = memorySink();
    const writer = new ZipWriter(sink, { forceZip64 });
    for (const [name, data] of inputs) await writer.addFile(name, data.length, data.length ? streamOf(data, 65536) : null);
    await writer.finish();
    const zip = bytes();
    const files = parse(zip);
    assert.equal(files.length, 3);
    files.forEach((file, index) => {
      assert.equal(file.name, inputs[index][0]);
      assert.deepEqual(Buffer.from(file.data), inputs[index][1]);
      assert.equal(file.crc, nodeCrc32(inputs[index][1]));
      assert.equal(zip.readUInt32LE(file.descriptorAt), 0x08074b50);
    });
    try {
      const dir = mkdtempSync(join(tmpdir(), "zip-"));
      const path = join(dir, "t.zip");
      writeFileSync(path, zip);
      const out = execFileSync("unzip", ["-t", path], { encoding: "utf8" });
      assert.match(out, /No errors detected/);
      const extracted = execFileSync("unzip", ["-p", path, "folder/*.dat"], { maxBuffer: 10_000_000 });
      assert.equal(createHash("sha256").update(extracted).digest("hex"), createHash("sha256").update(big).digest("hex"));
    } catch (error) {
      if (error.code === "ENOENT") return;
      throw error;
    }
  });
}

test("zip rejects size mismatch", async () => {
  const { sink } = memorySink();
  const writer = new ZipWriter(sink);
  await assert.rejects(writer.addFile("x", 10, streamOf(Buffer.from("abc"), 2)));
});

test("zip with no files", async () => {
  const { sink, bytes } = memorySink();
  await new ZipWriter(sink).finish();
  assert.equal(bytes().length, 22);
  assert.deepEqual(parse(bytes()), []);
});
