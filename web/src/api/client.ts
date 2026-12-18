import createClient, { type Middleware } from "openapi-fetch";
import type { paths, components } from "./schema";

const TOKEN_STORAGE_KEY = "watchpost-session-token";

export type Schemas = components["schemas"];

export interface ApiErrorPayload {
  status: number;
  code: string;
  message: string;
  params?: Record<string, unknown>;
  field?: string;
}

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly params?: Record<string, unknown>;
  readonly field?: string;

  constructor(payload: ApiErrorPayload) {
    super(payload.message);
    this.name = "ApiError";
    this.status = payload.status;
    this.code = payload.code;
    this.params = payload.params;
    this.field = payload.field;
  }
}

export function getStoredToken(): string | null {
  try {
    return localStorage.getItem(TOKEN_STORAGE_KEY);
  } catch {
    return null;
  }
}

export function setStoredToken(token: string | null): void {
  try {
    if (token) {
      localStorage.setItem(TOKEN_STORAGE_KEY, token);
    } else {
      localStorage.removeItem(TOKEN_STORAGE_KEY);
    }
  } catch {
    // Storage may be restricted in private browsing; keep in-memory state working.
  }
}

type UnauthorizedListener = () => void;
const unauthorizedListeners = new Set<UnauthorizedListener>();

export function onUnauthorized(listener: UnauthorizedListener): () => void {
  unauthorizedListeners.add(listener);
  return () => {
    unauthorizedListeners.delete(listener);
  };
}

export function notifyUnauthorized(): void {
  for (const listener of unauthorizedListeners) {
    listener();
  }
}

const authMiddleware: Middleware = {
  async onRequest({ request }) {
    const token = getStoredToken();
    if (token && !request.headers.has("Authorization")) {
      request.headers.set("Authorization", `Bearer ${token}`);
    }
    return request;
  },
  async onResponse({ response }) {
    if (response.status === 401) {
      notifyUnauthorized();
    }
    return response;
  },
};

export const api = createClient<paths>({
  baseUrl: "",
});

api.use(authMiddleware);

function normalizeErrorField(rawLocation: string): string | undefined {
  const trimmed = rawLocation.trim();
  if (!trimmed) return undefined;
  // Strip Huma location prefixes like "body.", "query.", "path.", "header."
  const withoutSource = trimmed.replace(/^(body|query|path|header)\./, "");
  // Return the trailing field name when nested (e.g. "actions[0].target_config.to" -> "to")
  // while keeping top-level names intact.
  const segments = withoutSource.split(".").filter(Boolean);
  const last = segments[segments.length - 1];
  return last ? last.replace(/\[\d+\]$/, "") : withoutSource;
}

export function toApiError(error: unknown, response?: Response): ApiError {
  if (error instanceof ApiError) {
    return error;
  }
  const status = response?.status ?? 500;
  if (error && typeof error === "object") {
    const rec = error as Record<string, unknown>;
    const title = typeof rec.title === "string" ? rec.title : "";
    const detail = typeof rec.detail === "string" ? rec.detail : "";
    const errorsArr = Array.isArray(rec.errors) ? rec.errors : undefined;
    const firstErr =
      errorsArr && errorsArr.length > 0 && typeof errorsArr[0] === "object" && errorsArr[0]
        ? (errorsArr[0] as Record<string, unknown>)
        : undefined;
    const firstErrMsg = firstErr ? String(firstErr.message ?? "") : "";
    const firstErrLoc =
      firstErr && typeof firstErr.location === "string" ? firstErr.location : undefined;

    const rawParams =
      rec.params && typeof rec.params === "object" && !Array.isArray(rec.params)
        ? { ...(rec.params as Record<string, unknown>) }
        : undefined;

    const paramField =
      rawParams && typeof rawParams.field === "string" && rawParams.field.trim()
        ? rawParams.field.trim()
        : undefined;
    const field = paramField ?? (firstErrLoc ? normalizeErrorField(firstErrLoc) : undefined);

    const params: Record<string, unknown> | undefined =
      rawParams || field
        ? {
            ...(rawParams ?? {}),
            ...(field ? { field } : {}),
          }
        : undefined;

    const code = title.startsWith("ERR_")
      ? title
      : status === 401
        ? "ERR_UNAUTHORIZED"
        : status === 403
          ? "ERR_FORBIDDEN"
          : status === 404
            ? "ERR_NOT_FOUND"
            : status === 409
              ? "ERR_CONFLICT"
              : status === 422 || status === 400
                ? "ERR_VALIDATION"
                : status === 429
                  ? "ERR_RATE_LIMITED"
                  : "ERR_INTERNAL";

    return new ApiError({
      status,
      code,
      message: firstErrMsg || detail || title || `Request failed (${status})`,
      params,
      field,
    });
  }
  return new ApiError({
    status,
    code: "ERR_INTERNAL",
    message: typeof error === "string" ? error : "Unable to reach the Watchpost server.",
  });
}

export function unwrap<T>(result: { data?: T; error?: unknown; response: Response }): T {
  if (result.error !== undefined || result.data === undefined) {
    throw toApiError(result.error, result.response);
  }
  return result.data;
}
