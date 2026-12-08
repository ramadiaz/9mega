import test from "node:test";
import assert from "node:assert/strict";
import { createCipheriv, createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import {
  FileMac,
  b64urlDecode,
  b64urlEncode,
  bytesToHex,
  chunkLayout,
  counterBlock,
  createCtrTransform,
  ctrApply,
  hexToBytes,
  importCipherKeys,
  importCtrKey,
  packFileKey,
  unpackFileKey,
} from "../lib/mega-crypto.ts";

const vectors = JSON.parse(readFileSync(new URL("./go-vectors.json", import.meta.url), "utf8"));
const key = hexToBytes(vectors.aesHex);
const nonce = hexToBytes(vectors.nonce);

function sample(length) {
  const out = new Uint8Array(length);
  for (let index = 0; index < length; index += 1) out[index] = (index * 131 + Math.floor(index / 7) + 13) & 0xff;
  return out;
}

function sha256(bytes) {
  return createHash("sha256").update(bytes).digest("hex");
}

function ecbBlock(keyBytes, block) {
  const cipher = createCipheriv("aes-128-ecb", keyBytes, null);
  cipher.setAutoPadding(false);
  return new Uint8Array(Buffer.concat([cipher.update(block), cipher.final()]));
}

function referenceMac(keyBytes, nonceBytes, data) {
  let outer = new Uint8Array(16);
  for (const span of chunkLayout(data.length)) {
    let state = new Uint8Array(16);
    state.set(nonceBytes, 0);
    state.set(nonceBytes, 8);
    for (let offset = 0; offset < span.size; offset += 16) {
      const block = new Uint8Array(16);
      block.set(data.subarray(span.position + offset, span.position + Math.min(offset + 16, span.size)));
      state = ecbBlock(keyBytes, state.map((value, index) => value ^ block[index]));
    }
    outer = ecbBlock(keyBytes, outer.map((value, index) => value ^ state[index]));
  }
  const out = new Uint8Array(8);
  for (let index = 0; index < 4; index += 1) {
    out[index] = outer[index] ^ outer[4 + index];
    out[4 + index] = outer[8 + index] ^ outer[12 + index];
  }
  return out;
}

function referenceCtr(keyBytes, nonceBytes, data, position) {
  const out = new Uint8Array(data.length);
  let counter = BigInt(position / 16);
  for (let offset = 0; offset < data.length; offset += 16) {
    const block = new Uint8Array(16);
    block.set(nonceBytes, 0);
    new DataView(block.buffer).setBigUint64(8, counter);
    const stream = ecbBlock(keyBytes, block);
    for (let index = 0; index < 16 && offset + index < data.length; index += 1) out[offset + index] = data[offset + index] ^ stream[index];
    counter += 1n;
  }
  return out;
}

async function webMac(data) {
  const keys = await importCipherKeys(key, nonce);
  const mac = new FileMac(keys);
  for (const span of chunkLayout(data.length)) await mac.addChunk(data.slice(span.position, span.position + span.size));
  return mac.finish();
}

test("chunk layout matches Go", () => {
  const layout = chunkLayout(6000000).map((item) => [item.position, item.size]);
  assert.deepEqual(layout, vectors.layout6000000);
  assert.deepEqual(chunkLayout(0), []);
  assert.deepEqual(chunkLayout(5), [{ position: 0, size: 5 }]);
  const total = chunkLayout(123456789).reduce((sum, item) => sum + item.size, 0);
  assert.equal(total, 123456789);
});

test("base64url", () => {
  assert.equal(b64urlEncode(new Uint8Array([0xfb, 0xff, 0xfe, 1, 2])), vectors.b64);
  assert.deepEqual(Array.from(b64urlDecode(vectors.b64)), [0xfb, 0xff, 0xfe, 1, 2]);
  assert.deepEqual(Array.from(b64urlDecode("+/+/AQI=")), Array.from(b64urlDecode("-_-_AQI")));
  const random = sample(1000);
  assert.deepEqual(b64urlDecode(b64urlEncode(random)), random);
  assert.equal(b64urlEncode(new Uint8Array(0)), "");
});

test("composite key matches Go and round-trips", () => {
  const mac = new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8]);
  const packed = packFileKey(key, nonce, mac);
  assert.equal(bytesToHex(packed), vectors.composite);
  const parts = unpackFileKey(packed);
  assert.equal(bytesToHex(parts.aesKey), vectors.aesHex);
  assert.equal(bytesToHex(parts.nonce), vectors.nonce);
  assert.equal(bytesToHex(parts.mac), "0102030405060708");
  assert.throws(() => unpackFileKey(new Uint8Array(31)));
});

test("counter block is big endian position/16", () => {
  assert.equal(bytesToHex(counterBlock(nonce, 0)), `${vectors.nonce}0000000000000000`);
  assert.equal(bytesToHex(counterBlock(nonce, 16 * 0x123456789)), `${vectors.nonce}0000000123456789`);
});

for (const vector of vectors.vectors) {
  test(`go vector size ${vector.size}`, async () => {
    const data = sample(vector.size);
    const ctr = await importCtrKey(key);
    const cipher = await ctrApply(ctr, nonce, 0, data);
    assert.equal(sha256(cipher), vector.ctSha256);
    if (vector.ct !== undefined) assert.equal(bytesToHex(cipher), vector.ct);
    assert.equal(bytesToHex(await webMac(data)), vector.mac);
    if (vector.size > 0 && vector.size <= 100000) {
      assert.equal(bytesToHex(referenceMac(key, nonce, data)), vector.mac);
      assert.equal(bytesToHex(referenceCtr(key, nonce, data, 0)), bytesToHex(cipher));
    }
    const back = await ctrApply(ctr, nonce, 0, cipher);
    assert.deepEqual(back, data);
    if (vector.ctFrom !== undefined) {
      const part = await ctrApply(ctr, nonce, vector.ctFrom, data.slice(vector.ctFrom));
      assert.equal(sha256(part), vector.ctFromSha256);
    }
  });
}

test("mac and ctr match self-made reference on odd sizes", async () => {
  for (const size of [1, 15, 17, 4096, 131072, 131073, 500001]) {
    const data = sample(size);
    assert.equal(bytesToHex(await webMac(data)), bytesToHex(referenceMac(key, nonce, data)), `mac ${size}`);
    const ctr = await importCtrKey(key);
    const cipher = await ctrApply(ctr, nonce, 32, data);
    assert.equal(bytesToHex(cipher), bytesToHex(referenceCtr(key, nonce, data, 32)), `ctr ${size}`);
  }
});

test("ctr transform with unaligned slices and skip", async () => {
  const data = sample(70000);
  const ctr = await importCtrKey(key);
  const cipher = await ctrApply(ctr, nonce, 0, data);
  const start = 1000;
  const aligned = start - (start % 16);
  const sliced = cipher.slice(aligned, 60001);
  const transform = createCtrTransform(ctr, nonce, aligned, start - aligned);
  const writer = transform.writable.getWriter();
  const pieces = [];
  const reader = transform.readable.getReader();
  const reading = (async () => {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      pieces.push(value);
    }
  })();
  for (let offset = 0; offset < sliced.length; offset += 777) await writer.write(sliced.slice(offset, offset + 777));
  await writer.close();
  await reading;
  const joined = Buffer.concat(pieces);
  assert.deepEqual(new Uint8Array(joined), data.slice(start, 60001));
});
