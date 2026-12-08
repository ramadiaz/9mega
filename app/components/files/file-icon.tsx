import { kindMeta } from "@/lib/file-kind";
import type { FileKind } from "@/lib/types";

export function FileIcon({ kind, size = 18 }: { kind: FileKind; size?: number }) {
  const meta = kindMeta[kind] ?? kindMeta.other;
  const Glyph = meta.icon;
  return <Glyph size={size} className={`shrink-0 ${meta.tone}`} aria-hidden="true" />;
}
