export class ApiRequestError extends Error {
  status: number;

  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiRequestError";
    this.status = status;
  }
}

export function apiUrl(path: string): string {
  if (/^https?:\/\//i.test(path)) return path;
  const base = (process.env.NEXT_PUBLIC_API_URL ?? "").trim().replace(/\/+$/, "");
  if (!base) return path;
  return `${base}${path.startsWith("/") ? "" : "/"}${path}`;
}

export async function requestJson<T>(url: string, init?: RequestInit, fallbackMessage = "Permintaan gagal"): Promise<T> {
  let response: Response;
  try {
    response = await fetch(apiUrl(url), {
      ...init,
      credentials: "include",
      headers: {
        ...(init?.body && typeof init.body === "string" ? { "Content-Type": "application/json" } : {}),
        ...init?.headers,
      },
    });
  } catch {
    throw new ApiRequestError("Tidak dapat terhubung ke server. Periksa koneksi lalu coba lagi.", 0);
  }
  let data: unknown = null;
  try {
    data = await response.json();
  } catch {
    data = null;
  }
  if (!response.ok) {
    const message =
      data && typeof data === "object" && "message" in data && typeof (data as { message: unknown }).message === "string"
        ? (data as { message: string }).message
        : fallbackMessage;
    throw new ApiRequestError(message, response.status);
  }
  return data as T;
}

export function errorMessage(error: unknown, fallback = "Terjadi kesalahan"): string {
  return error instanceof Error && error.message ? error.message : fallback;
}
