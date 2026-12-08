export type Bytes = Uint8Array<ArrayBuffer>;

export type ChunkSpan = { position: number; size: number };

export type FileKeyParts = { aesKey: Bytes; nonce: Bytes; mac: Bytes };

export type CipherKeys = { cbc: CryptoKey; ctr: CryptoKey; nonce: Bytes };

const minChunk = 131072;
const maxChunk = 1048576;
const rampedChunks = 8;
const blockSize = 16;

export function chunkLayout(size: number): ChunkSpan[] {
  const chunks: ChunkSpan[] = [];
  let position = 0;
  let remaining = size;
  for (let index = 1; remaining > 0; index += 1) {
    let length = index <= rampedChunks ? index * minChunk : maxChunk;
    if (remaining < length) length = remaining;
    chunks.push({ position, size: length });
    position += length;
    remaining -= length;
  }
  return chunks;
}

export function b64urlEncode(bytes: Uint8Array): string {
  let text = "";
  const step = 0x8000;
  for (let offset = 0; offset < bytes.length; offset += step) {
    text += String.fromCharCode(...bytes.subarray(offset, offset + step));
  }
  return btoa(text).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function b64urlDecode(text: string): Bytes {
  const normal = text.replace(/=+$/, "").replace(/-/g, "+").replace(/_/g, "/");
  const padded = normal + "=".repeat((4 - (normal.length % 4)) % 4);
  const raw = atob(padded);
  const out = new Uint8Array(raw.length);
  for (let index = 0; index < raw.length; index += 1) out[index] = raw.charCodeAt(index);
  return out;
}

export function hexToBytes(hex: string): Bytes {
  const out = new Uint8Array(hex.length / 2);
  for (let index = 0; index < out.length; index += 1) out[index] = parseInt(hex.slice(index * 2, index * 2 + 2), 16);
  return out;
}

export function bytesToHex(bytes: Uint8Array): string {
  return Array.from(bytes, (value) => value.toString(16).padStart(2, "0")).join("");
}

export function randomBytes(length: number): Bytes {
  const out = new Uint8Array(length);
  crypto.getRandomValues(out);
  return out;
}

export function unpackFileKey(composite: Uint8Array): FileKeyParts {
  if (composite.length !== 32) throw new Error("Invalid file key");
  const aesKey = new Uint8Array(16);
  for (let index = 0; index < 16; index += 1) aesKey[index] = composite[index] ^ composite[16 + index];
  return { aesKey, nonce: composite.slice(16, 24), mac: composite.slice(24, 32) };
}

export function packFileKey(aesKey: Uint8Array, nonce: Uint8Array, mac: Uint8Array): Bytes {
  const out = new Uint8Array(32);
  out.set(aesKey.subarray(0, 16), 0);
  for (let index = 0; index < 8; index += 1) {
    out[index] ^= nonce[index];
    out[8 + index] ^= mac[index];
  }
  out.set(nonce.subarray(0, 8), 16);
  out.set(mac.subarray(0, 8), 24);
  return out;
}

export async function importCtrKey(aesKey: Uint8Array): Promise<CryptoKey> {
  return crypto.subtle.importKey("raw", aesKey as Bytes, "AES-CTR", false, ["encrypt", "decrypt"]);
}

export async function importCipherKeys(aesKey: Uint8Array, nonce: Uint8Array): Promise<CipherKeys> {
  const [cbc, ctr] = await Promise.all([
    crypto.subtle.importKey("raw", aesKey as Bytes, "AES-CBC", false, ["encrypt"]),
    importCtrKey(aesKey),
  ]);
  return { cbc, ctr, nonce: nonce.slice(0, 8) };
}

export function counterBlock(nonce: Uint8Array, position: number): Bytes {
  const block = new Uint8Array(blockSize);
  block.set(nonce.subarray(0, 8), 0);
  const view = new DataView(block.buffer);
  const index = Math.floor(position / blockSize);
  view.setUint32(8, Math.floor(index / 0x100000000));
  view.setUint32(12, index >>> 0);
  return block;
}

export async function ctrApply(key: CryptoKey, nonce: Uint8Array, position: number, data: Bytes): Promise<Bytes> {
  if (position % blockSize !== 0) throw new Error("Position must be a multiple of 16");
  if (data.length === 0) return data;
  const out = await crypto.subtle.encrypt({ name: "AES-CTR", counter: counterBlock(nonce, position), length: 64 }, key, data);
  return new Uint8Array(out);
}

export async function cbcMacChunk(keys: CipherKeys, data: Bytes): Promise<Bytes> {
  const padded = data.length % blockSize === 0 ? data : (() => {
    const copy = new Uint8Array(data.length + blockSize - (data.length % blockSize));
    copy.set(data);
    return copy;
  })();
  const iv = new Uint8Array(blockSize);
  iv.set(keys.nonce, 0);
  iv.set(keys.nonce, 8);
  const out = new Uint8Array(await crypto.subtle.encrypt({ name: "AES-CBC", iv }, keys.cbc, padded));
  return out.slice(padded.length - blockSize, padded.length);
}

export class FileMac {
  private accumulator: Bytes = new Uint8Array(blockSize);

  private keys: CipherKeys;

  constructor(keys: CipherKeys) {
    this.keys = keys;
  }

  async addChunk(data: Bytes): Promise<void> {
    const chunkMac = await cbcMacChunk(this.keys, data);
    const mixed = new Uint8Array(blockSize);
    for (let index = 0; index < blockSize; index += 1) mixed[index] = this.accumulator[index] ^ chunkMac[index];
    const out = new Uint8Array(await crypto.subtle.encrypt({ name: "AES-CBC", iv: new Uint8Array(blockSize) }, this.keys.cbc, mixed));
    this.accumulator = out.slice(0, blockSize);
  }

  finish(): Bytes {
    const out = new Uint8Array(8);
    for (let index = 0; index < 4; index += 1) {
      out[index] = this.accumulator[index] ^ this.accumulator[4 + index];
      out[4 + index] = this.accumulator[8 + index] ^ this.accumulator[12 + index];
    }
    return out;
  }
}

export function createCtrTransform(key: CryptoKey, nonce: Uint8Array, alignedStart: number, skip: number): TransformStream<Uint8Array, Uint8Array> {
  let position = alignedStart;
  let toSkip = skip;
  let carry: Bytes = new Uint8Array(0);
  const emit = async (data: Bytes, controller: TransformStreamDefaultController<Uint8Array>) => {
    const plain = await ctrApply(key, nonce, position, data);
    position += data.length;
    if (toSkip > 0) {
      const drop = Math.min(toSkip, plain.length);
      toSkip -= drop;
      if (drop === plain.length) return;
      controller.enqueue(plain.subarray(drop));
      return;
    }
    controller.enqueue(plain);
  };
  return new TransformStream<Uint8Array, Uint8Array>({
    async transform(chunk, controller) {
      let data: Bytes;
      if (carry.length > 0) {
        data = new Uint8Array(carry.length + chunk.length);
        data.set(carry, 0);
        data.set(chunk, carry.length);
      } else {
        data = chunk as Bytes;
      }
      const whole = data.length - (data.length % blockSize);
      carry = data.slice(whole);
      if (whole > 0) await emit(data.subarray(0, whole), controller);
    },
    async flush(controller) {
      if (carry.length > 0) {
        const rest = carry;
        carry = new Uint8Array(0);
        await emit(rest, controller);
      }
    },
  });
}
