import { getStoredToken } from "@/api/client";

export interface LinkResult {
  id?: string;
  filename: string;
  applied: boolean;
  expires_at: string;
  share_url?: string;
}
export interface ShareOptions {
  ttl_seconds: number;
  max_downloads: number;
  password: string;
  label: string;
  notify_on_first_download: boolean;
}
export async function sendRequest(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers),
    token = getStoredToken();
  if (token) headers.set("Authorization", "Bearer " + token);
  const res = await fetch(path, { ...init, headers, redirect: "error", cache: "no-store" });
  if (!res.ok) {
    const raw = await res.text();
    let detail = raw;
    try {
      detail = JSON.parse(raw).detail ?? raw;
    } catch {}
    throw new Error(detail.slice(0, 220) || String(res.status));
  }
  return res;
}
const bodyJSON = (body: unknown): RequestInit => ({
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify(body),
});
export async function sendFile(
  file: File,
  policy: ShareOptions,
  progress: (n: number) => void,
  signal: AbortSignal,
): Promise<LinkResult> {
  if (file.size <= 16 * 1024 * 1024) {
    const fd = new FormData();
    fd.append("policy", JSON.stringify({ ...policy, apply: true }));
    fd.append("file", file);
    const res = await sendRequest("/api/v1/shares", { method: "POST", body: fd, signal });
    progress(100);
    return res.json();
  }
  const create = await sendRequest("/api/v1/uploads", {
    ...bodyJSON({ quick_share: true, filename: file.name, size: file.size }),
    signal,
  });
  const session = await create.json();
  const endpoint = "/api/v1/uploads/" + encodeURIComponent(session.upload_id);
  let offset = 0,
    failures = 0;
  while (offset < file.size) {
    const chunk = file.slice(offset, offset + Math.min(session.chunk_size, 8 * 1024 * 1024));
    const previous = offset;
    try {
      const r = await sendRequest(endpoint, {
        method: "PATCH",
        headers: {
          "Content-Type": "application/offset+octet-stream",
          "Upload-Offset": String(offset),
        },
        body: chunk,
        signal,
      });
      offset = Number(r.headers.get("Upload-Offset"));
      if (offset !== previous + chunk.size) throw new Error("Invalid Upload-Offset");
      failures = 0;
    } catch (e) {
      if (signal.aborted || ++failures > 3) throw e;
      const r = await sendRequest(endpoint, { method: "HEAD", signal });
      const reported = r.headers.get("Upload-Offset");
      offset = Number(reported);
      if (
        reported === null ||
        !Number.isSafeInteger(offset) ||
        offset < previous ||
        offset > file.size
      )
        throw e;
    }
    progress(Math.round((offset * 100) / file.size));
  }
  return (await sendRequest(endpoint + "/complete", { ...bodyJSON(policy), signal })).json();
}
