import {
  IconCode,
  IconFile,
  IconFileText,
  IconFileZip,
  IconFolder,
  IconMusic,
  IconPhoto,
  IconVideo,
  type Icon,
} from "@tabler/icons-react";
import type { FileItem, FileKind } from "@/lib/types";

export type PreviewKind = "image" | "video" | "audio" | "pdf";

export const kindMeta: Record<FileKind, { label: string; icon: Icon; tone: string }> = {
  folder: { label: "Folder", icon: IconFolder, tone: "text-warn" },
  image: { label: "Image", icon: IconPhoto, tone: "text-ok" },
  video: { label: "Video", icon: IconVideo, tone: "text-destructive" },
  audio: { label: "Audio", icon: IconMusic, tone: "text-ring" },
  document: { label: "Document", icon: IconFileText, tone: "text-secondary-foreground" },
  archive: { label: "Archive", icon: IconFileZip, tone: "text-warn" },
  code: { label: "Code", icon: IconCode, tone: "text-foreground" },
  other: { label: "Files", icon: IconFile, tone: "text-muted-foreground" },
};

export function previewKind(item: Pick<FileItem, "kind" | "name" | "directory">): PreviewKind | null {
  if (item.directory) return null;
  if (item.kind === "image" || item.kind === "video" || item.kind === "audio") return item.kind;
  if (item.name.toLowerCase().endsWith(".pdf")) return "pdf";
  return null;
}
