# Error codes

Branch on the stable code, not localized message text.

<ErrorCodeExplorer />


| Code | Operator message |
| --- | --- |
| `ERR_ATTACHMENT_EXPIRED` | Matched file is older than the allowed age limit. |
| `ERR_ATTACHMENT_MISSING` | Required attachment file was not found. |
| `ERR_ATTACHMENT_TOO_LARGE` | Attachment exceeds the configured maximum size limit. |
| `ERR_CHANNEL_CONFIG` | Channel configuration is incomplete or invalid. |
| `ERR_CHANNEL_DISABLED` | Target channel is disabled. Enable it before retrying. |
| `ERR_CHANNEL_NOT_FOUND` | Assigned channel no longer exists. |
| `ERR_CONFLICT` | A conflicting record already exists or this action is blocked by safety rules. |
| `ERR_DELIVERY_PERMANENT` | Target service rejected the request. |
| `ERR_DELIVERY_TRANSIENT` | Target service returned a temporary error; delivery can be retried. |
| `ERR_FORBIDDEN` | Your role does not permit this operation. |
| `ERR_INTERNAL` | Unable to complete the request. Check server logs and try again. |
| `ERR_NOT_FOUND` | The requested record could not be found. Refresh the list and try again. |
| `ERR_OIDC_FAILED` | Identity provider verification failed. Check provider settings and try again. |
| `ERR_PATH_OUTSIDE_SANDBOX` | Path is outside the allowed watch roots configured on the server. |
| `ERR_RATE_LIMITED` | Too many attempts. Wait briefly before trying again. |
| `ERR_SSRF_BLOCKED` | Destination address is blocked by network security policy. |
| `ERR_STAGE_DEPENDENCY_FAILED` | Skipped because the preceding storage upload did not succeed. |
| `ERR_TEMPLATE_SYNTAX` | Template syntax could not be compiled. |
| `ERR_TRANSFER_BUSY` | Transfer slots are busy. Wait for the indicated retry delay. |
| `ERR_UNAUTHORIZED` | Your session has expired or credentials are invalid. Sign in again. |
| `ERR_VALIDATION` | Check the highlighted fields and correct invalid values. |
