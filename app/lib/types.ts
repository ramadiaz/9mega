export type AccountStatus = "ready" | "error";

export type AccountSummary = {
  id: string;
  email: string;
  label: string;
  status: AccountStatus;
  planName?: string;
  spaceUsed?: number;
  spaceTotal?: number;
  bandwidthUsed?: number;
  bandwidthTotal?: number;
  message?: string;
};

export type FileKind = "folder" | "image" | "video" | "audio" | "document" | "archive" | "code" | "other";

export type FileItem = {
  id: string;
  accountId: string;
  accountLabel: string;
  name: string;
  directory: boolean;
  kind: FileKind;
  size: number | null;
  timestamp: number | null;
  favorite: boolean;
  shared: boolean;
  parentId: string | null;
};

export type Crumb = {
  accountId: string | null;
  folderId: string | null;
  name: string;
};

export type FileView = "browse" | "trash" | "favorites" | "recent";

export type FileListResponse = {
  items: FileItem[];
  path: Crumb[];
};

export type NodeRef = {
  accountId: string;
  nodeId: string;
};

export type FolderTarget = {
  accountId: string;
  folderId: string | null;
};

export type TransferOperation = "upload" | "copy" | "move" | "download";

export type JobStatus = "queued" | "running" | "done" | "error" | "cancelled";

export type Job = {
  id: string;
  operation: TransferOperation;
  title: string;
  status: JobStatus;
  bytesDone: number;
  bytesTotal: number;
  itemsDone: number;
  itemsTotal: number;
  sourceAccountLabel: string | null;
  targetAccountLabel: string | null;
  message: string | null;
  startedAt: number;
  finishedAt: number | null;
};

export type RoutingStrategy = "most-free" | "fill-first" | "round-robin";

export type Settings = {
  routingStrategy: RoutingStrategy;
  reserveBytes: number;
  excludedAccountIds: string[];
};

export type OverviewResponse = {
  accounts: AccountSummary[];
  totals: { used: number; total: number; free: number; accountCount: number; readyCount: number };
  kindBreakdown: { kind: FileKind; bytes: number; count: number }[];
  recent: FileItem[];
};

export type ApiError = { message: string };

export type AuthStatus = {
  configured: boolean;
  pendingTotp: boolean;
  authenticated: boolean;
};

export type IntegrationClient = {
  id: string;
  name: string;
  rootPath: string;
  lastUsedAt: string | null;
  createdAt: string;
};
