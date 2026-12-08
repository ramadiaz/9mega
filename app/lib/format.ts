const units = ["B", "KB", "MB", "GB", "TB", "PB"];

export function formatBytes(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "-";
  let size = Math.max(0, value);
  let index = 0;
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024;
    index += 1;
  }
  const digits = index === 0 || size >= 100 ? 0 : size >= 10 ? 1 : 2;
  return `${size.toLocaleString("id-ID", { maximumFractionDigits: digits })} ${units[index]}`;
}

export function formatDate(unixSeconds: number | null | undefined): string {
  if (!unixSeconds) return "-";
  return new Date(unixSeconds * 1000).toLocaleString("id-ID", {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function formatPercent(used: number, total: number): string {
  if (!total || total <= 0) return "0%";
  const value = (used / total) * 100;
  return `${value.toLocaleString("id-ID", { maximumFractionDigits: value < 10 ? 1 : 0 })}%`;
}
