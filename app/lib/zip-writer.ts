export type ZipSink = {
  write(chunk: Uint8Array): Promise<void>;
  close(): Promise<void>;
  abort(): Promise<void>;
};

type CentralRecord = {
  name: Uint8Array;
  crc: number;
  size: number;
  offset: number;
  zip64: boolean;
  time: number;
  date: number;
};

const limit32 = 0xffffffff;
const limit16 = 0xffff;

let crcTable: Uint32Array | null = null;

function table(): Uint32Array {
  if (crcTable) return crcTable;
  const made = new Uint32Array(256);
  for (let index = 0; index < 256; index += 1) {
    let value = index;
    for (let bit = 0; bit < 8; bit += 1) value = value & 1 ? 0xedb88320 ^ (value >>> 1) : value >>> 1;
    made[index] = value >>> 0;
  }
  crcTable = made;
  return made;
}

export function crc32Update(crc: number, data: Uint8Array): number {
  const lookup = table();
  let value = ~crc >>> 0;
  for (let index = 0; index < data.length; index += 1) value = lookup[(value ^ data[index]) & 0xff] ^ (value >>> 8);
  return ~value >>> 0;
}

export function crc32(data: Uint8Array): number {
  return crc32Update(0, data);
}

function dosStamp(moment: Date): { time: number; date: number } {
  const year = Math.max(1980, moment.getFullYear());
  return {
    time: (moment.getHours() << 11) | (moment.getMinutes() << 5) | Math.floor(moment.getSeconds() / 2),
    date: ((year - 1980) << 9) | ((moment.getMonth() + 1) << 5) | moment.getDate(),
  };
}

function u64(view: DataView, offset: number, value: number) {
  view.setUint32(offset, value % 0x100000000, true);
  view.setUint32(offset + 4, Math.floor(value / 0x100000000), true);
}

export class ZipWriter {
  private sink: ZipSink;
  private forceZip64: boolean;
  private offset = 0;
  private records: CentralRecord[] = [];
  private encoder = new TextEncoder();

  constructor(sink: ZipSink, options: { forceZip64?: boolean } = {}) {
    this.sink = sink;
    this.forceZip64 = options.forceZip64 ?? false;
  }

  private async emit(chunk: Uint8Array) {
    await this.sink.write(chunk);
    this.offset += chunk.length;
  }

  async addFile(path: string, size: number, source: ReadableStream<Uint8Array> | null, onBytes: (count: number) => void = () => undefined): Promise<void> {
    const name = this.encoder.encode(path);
    const zip64 = this.forceZip64 || size >= limit32;
    const stamp = dosStamp(new Date());
    const start = this.offset;
    const extraLength = zip64 ? 20 : 0;
    const header = new Uint8Array(30 + name.length + extraLength);
    const view = new DataView(header.buffer);
    view.setUint32(0, 0x04034b50, true);
    view.setUint16(4, zip64 ? 45 : 20, true);
    view.setUint16(6, 0x0808, true);
    view.setUint16(8, 0, true);
    view.setUint16(10, stamp.time, true);
    view.setUint16(12, stamp.date, true);
    view.setUint32(14, 0, true);
    view.setUint32(18, zip64 ? limit32 : 0, true);
    view.setUint32(22, zip64 ? limit32 : 0, true);
    view.setUint16(26, name.length, true);
    view.setUint16(28, extraLength, true);
    header.set(name, 30);
    if (zip64) {
      view.setUint16(30 + name.length, 1, true);
      view.setUint16(32 + name.length, 16, true);
    }
    await this.emit(header);

    let crc = 0;
    let written = 0;
    if (source) {
      const reader = source.getReader();
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        if (value.length === 0) continue;
        crc = crc32Update(crc, value);
        written += value.length;
        await this.emit(value);
        onBytes(value.length);
      }
    }
    if (written !== size) throw new Error(`Size of ${path} does not match the archive plan`);

    const descriptor = new Uint8Array(zip64 ? 24 : 16);
    const dview = new DataView(descriptor.buffer);
    dview.setUint32(0, 0x08074b50, true);
    dview.setUint32(4, crc, true);
    if (zip64) {
      u64(dview, 8, written);
      u64(dview, 16, written);
    } else {
      dview.setUint32(8, written, true);
      dview.setUint32(12, written, true);
    }
    await this.emit(descriptor);
    this.records.push({ name, crc, size: written, offset: start, zip64, time: stamp.time, date: stamp.date });
  }

  async finish(): Promise<void> {
    const directoryStart = this.offset;
    for (const record of this.records) {
      const needOffset = record.offset >= limit32;
      const fields = (record.zip64 ? 2 : 0) + (needOffset ? 1 : 0);
      const extraLength = fields > 0 ? 4 + fields * 8 : 0;
      const entry = new Uint8Array(46 + record.name.length + extraLength);
      const view = new DataView(entry.buffer);
      view.setUint32(0, 0x02014b50, true);
      view.setUint16(4, 45, true);
      view.setUint16(6, record.zip64 || needOffset ? 45 : 20, true);
      view.setUint16(8, 0x0808, true);
      view.setUint16(10, 0, true);
      view.setUint16(12, record.time, true);
      view.setUint16(14, record.date, true);
      view.setUint32(16, record.crc, true);
      view.setUint32(20, record.zip64 ? limit32 : record.size, true);
      view.setUint32(24, record.zip64 ? limit32 : record.size, true);
      view.setUint16(28, record.name.length, true);
      view.setUint16(30, extraLength, true);
      view.setUint32(42, needOffset ? limit32 : record.offset, true);
      entry.set(record.name, 46);
      if (fields > 0) {
        let position = 46 + record.name.length;
        view.setUint16(position, 1, true);
        view.setUint16(position + 2, fields * 8, true);
        position += 4;
        if (record.zip64) {
          u64(view, position, record.size);
          u64(view, position + 8, record.size);
          position += 16;
        }
        if (needOffset) u64(view, position, record.offset);
      }
      await this.emit(entry);
    }
    const directorySize = this.offset - directoryStart;
    const count = this.records.length;
    const needZip64 = count >= limit16 || directoryStart >= limit32 || directorySize >= limit32;
    if (needZip64) {
      const eocd64 = new Uint8Array(56 + 20);
      const view = new DataView(eocd64.buffer);
      view.setUint32(0, 0x06064b50, true);
      u64(view, 4, 44);
      view.setUint16(12, 45, true);
      view.setUint16(14, 45, true);
      u64(view, 24, count);
      u64(view, 32, count);
      u64(view, 40, directorySize);
      u64(view, 48, directoryStart);
      view.setUint32(56, 0x07064b50, true);
      view.setUint32(60, 0, true);
      u64(view, 64, this.offset);
      view.setUint32(72, 1, true);
      await this.emit(eocd64);
    }
    const end = new Uint8Array(22);
    const view = new DataView(end.buffer);
    view.setUint32(0, 0x06054b50, true);
    view.setUint16(8, needZip64 ? limit16 : count, true);
    view.setUint16(10, needZip64 ? limit16 : count, true);
    view.setUint32(12, needZip64 ? limit32 : directorySize, true);
    view.setUint32(16, needZip64 ? limit32 : directoryStart, true);
    await this.emit(end);
    await this.sink.close();
  }
}
