---
description: "Watchpost OpenAPI 3.1 authentication guide: session tokens, rule-scoped wpk_ API keys, RBAC roles, structured problem+json error codes, and Idempotency-Key replay safety."
---

# API Overview & Authentication

Watchpost exposes a typed **OpenAPI 3.1** JSON API generated directly by `huma/v2`, alongside dedicated streaming endpoints for HTTP artifact ingest, signed downloads, health probes, and Prometheus metrics.

When `WATCHPOST_DOCS_ENABLED=true` (the default), every running Watchpost instance serves interactive OpenAPI docs at `/docs` and the live schema at `/openapi.json`.

## Authentication Methods

All protected endpoints authenticate via the `Authorization: Bearer <token>` header (`internal/auth/service.go`). Watchpost supports three credential types:

### 1. User Session Bearer Tokens (`wps_...`)

Issued by:
- `POST /api/v1/auth/setup` (initial admin creation)
- `POST /api/v1/auth/login` (local username + password)
- `POST /api/v1/auth/oidc/{slug}/callback` (OIDC PKCE flow)

Sessions are opaque tokens prefixed with `wps_`, stored as SHA-256 hashes in SQLite `user_sessions`, valid for `WATCHPOST_SESSION_TTL` (default `72h`), and immediately revocable via `POST /api/v1/auth/logout`.

### 2. Database-Managed Scoped API Keys (`wpk_...`) — Recommended for Automation

Created by an Admin in **Settings &rarr; API Keys** or via `POST /api/v1/api-keys` (the raw `wpk_...` token is displayed **once** and stored strictly as a SHA-256 hash):

```json
{
  "name": "github-actions-release",
  "role": "operator",
  "ingest_only": true,
  "allowed_rule_ids": ["rul_01J..."],
  "expires_at": "2027-01-01T00:00:00Z"
}
```

**Strict scope enforcement (`internal/api/server.go`)**:
- When `ingest_only: true` or `allowed_rule_ids` is non-empty, the key is **strictly restricted** to:
  - `POST /api/v1/rules/{id}/ingest`
  - `POST /api/v1/rules/{id}/run`
  - `GET /api/v1/deliveries/{id}` (and attachment download/ticket for deliveries owned by an allowed rule)
- Calling any management endpoint, `/api/v1/meta`, or `/metrics` with a scoped or ingest-only key returns **`403 Forbidden`**.

### 3. Static Admin API Token (`WATCHPOST_API_TOKEN`)

Optional environment variable granting full `admin` role via `Authorization: Bearer <WATCHPOST_API_TOKEN>` (compared in constant time). Prefer database-managed `wpk_` API keys for CI/CD and external producers because they support least-privilege scoping, expiry dates, last-used tracking, and instant revocation without restarting Watchpost.

## Role-Based Access Control (RBAC)

Watchpost enforces centralized RBAC (`auth.RequiredRole`) across three roles:

| Role | Access Level |
| :--- | :--- |
| **`viewer`** | Read-only `GET` access across watch sources, channels, templates, rules, deliveries, events, queue/analytics stats; update own profile (`PUT /api/v1/auth/me`); run non-mutating previews (`templates/preview`, `composer/preview`, `watch-sources/preview-match`). |
| **`operator`** | All `viewer` permissions plus creating/updating/deleting/duplicating watch sources, channels, templates, and rules; testing channels; scanning watch sources; triggering `/run` and `/ingest`; canceling/retrying/reaping deliveries; updating branding settings. |
| **`admin`** | Full access including `/users`, `/api-keys`, `/audit-logs`, `/storage/stats`, `/storage/gc`, `/settings/auth`, `/settings/delivery`, `/settings/notifications`, `/settings/oidc-providers`, `/settings/export`, and `/settings/import`. |

::: info Pre-Setup Closed-by-Default Security
Before the first administrator account exists (`CountUsers == 0`), Watchpost keeps authentication **closed**—anonymous requests to protected `/api/v1/*` routes always return `401 Unauthorized` rather than granting fallback admin rights.
:::

## Structured Error Schema

All API errors return `Content-Type: application/problem+json` following Huma's `APIError` contract (`internal/api/server.go`):

```json
{
  "status": 400,
  "title": "ERR_VALIDATION",
  "code": "ERR_VALIDATION",
  "detail": "SMTP host is required",
  "params": {
    "field": "host"
  },
  "errors": [
    {
      "location": "body.host",
      "message": "SMTP host is required"
    }
  ]
}
```

### Stable Error Codes (`internal/domain/errors.go`)

| Code | Typical HTTP Status | Retryable Semantics |
| :--- | :--- | :--- |
| `ERR_VALIDATION` | `400` | Permanent — fix request or config payload. |
| `ERR_UNAUTHORIZED` | `401` | Permanent — missing, invalid, or expired token/setup token. |
| `ERR_FORBIDDEN` | `403` | Permanent — insufficient role or API key scope violation. |
| `ERR_PATH_OUTSIDE_SANDBOX` | `403` | Permanent — path falls outside `WATCHPOST_WATCH_ROOTS` or inside `DataDir`. |
| `ERR_NOT_FOUND` | `404` / `410` | Permanent — resource not found or download link expired/exhausted. |
| `ERR_CONFLICT` | `409` | Permanent — duplicate name/key, disabled/auto-paused rule, or already initialized. |
| `ERR_RATE_LIMITED` | `429` | Retry after `params.retry_after_seconds` (login lockout). |
| `ERR_SSRF_BLOCKED` | `400` | Permanent — outbound target resolved to a blocked non-public IP. |
| `ERR_ATTACHMENT_MISSING` | `400` | Permanent — required attachment matched no files or blob missing. |
| `ERR_ATTACHMENT_TOO_LARGE` | `400` | Permanent — payload exceeds `max_ingest_bytes`, `max_webhook_bytes`, or `max_attachment_bytes` without link fallback. |
| `ERR_ATTACHMENT_EXPIRED` | `400` | Permanent — matched files were all older than `max_age_minutes`. |
| `ERR_CHANNEL_DISABLED` / `ERR_CHANNEL_CONFIG` / `ERR_CHANNEL_NOT_FOUND` | `400` | Permanent — channel state or configuration issue. |
| `ERR_TEMPLATE_SYNTAX` | `400` | Permanent — Pongo2 syntax error, invalid JSON output, or `> 512 KiB` rendered body. |
| `ERR_STAGE_DEPENDENCY_FAILED` | `400` | Permanent — Stage 1 S3 upload failed or was canceled. |
| `ERR_DELIVERY_TRANSIENT` | `503` | **Retryable** — temporary network, 429, or 5xx error; queued for exponential backoff retry. |
| `ERR_DELIVERY_PERMANENT` | `400` | Permanent — upstream 4xx rejection; never retried. |
| `ERR_OIDC_FAILED` | `502` / `401` | Upstream IdP discovery, token exchange, or JWKS failure. |
| `ERR_INTERNAL` | `500` | Unexpected internal error (inspect server logs with `X-Request-Id`). |

## Idempotency (`Idempotency-Key`)

Both `POST /api/v1/rules/{id}/ingest` and `POST /api/v1/rules/{id}/run` support idempotent retries:

- **`POST /api/v1/rules/{id}/ingest`** accepts the key via the `Idempotency-Key` HTTP header, `?idempotency_key=` query parameter, or `idempotency_key` multipart form field.
- **`POST /api/v1/rules/{id}/run`** accepts the key via the `Idempotency-Key` HTTP header or the JSON request body field `idempotency_key` (query parameters are ignored on `/run`).

- Watchpost derives a unique per-action key `<rule_id>:<action_id>:idem:<key>`.
- Repeating a request with the same key after a network timeout will **not** enqueue duplicate deliveries. Instead, Watchpost returns `200 OK` with `"deliveries_created": 0`, `"idempotent_replay": true`, and the existing `deliveries` array so CI/CD jobs can retry safely.
- Every response also echoes `X-Request-Id` for log correlation.
