package domain

import (
	"errors"
	"fmt"
	"net/http"
)

// Stable error codes shared between backend API responses and frontend i18n bundles.
const (
	ErrCodeTransferBusy          = "ERR_TRANSFER_BUSY"
	ErrCodeValidation            = "ERR_VALIDATION"
	ErrCodeNotFound              = "ERR_NOT_FOUND"
	ErrCodeConflict              = "ERR_CONFLICT"
	ErrCodeUnauthorized          = "ERR_UNAUTHORIZED"
	ErrCodeForbidden             = "ERR_FORBIDDEN"
	ErrCodeRateLimited           = "ERR_RATE_LIMITED"
	ErrCodePathOutsideSandbox    = "ERR_PATH_OUTSIDE_SANDBOX"
	ErrCodeSSRFBlocked           = "ERR_SSRF_BLOCKED"
	ErrCodeAttachmentMissing     = "ERR_ATTACHMENT_MISSING"
	ErrCodeAttachmentTooLarge    = "ERR_ATTACHMENT_TOO_LARGE"
	ErrCodeAttachmentExpired     = "ERR_ATTACHMENT_EXPIRED"
	ErrCodeChannelDisabled       = "ERR_CHANNEL_DISABLED"
	ErrCodeChannelConfig         = "ERR_CHANNEL_CONFIG"
	ErrCodeChannelNotFound       = "ERR_CHANNEL_NOT_FOUND"
	ErrCodeTemplateSyntax        = "ERR_TEMPLATE_SYNTAX"
	ErrCodeDeliveryTransient     = "ERR_DELIVERY_TRANSIENT"
	ErrCodeDeliveryPermanent     = "ERR_DELIVERY_PERMANENT"
	ErrCodeStageDependencyFailed = "ERR_STAGE_DEPENDENCY_FAILED"
	ErrCodeOIDCFailed            = "ERR_OIDC_FAILED"
	ErrCodeInternal              = "ERR_INTERNAL"
)

// AppError is the structured domain error used across services, workers, and HTTP handlers.
// Retryable controls queue retry semantics and HTTP 5xx vs 4xx mapping.
type AppError struct {
	Code       string         `json:"code"`
	Message    string         `json:"message"`
	HTTPStatus int            `json:"-"`
	Retryable  bool           `json:"-"`
	Params     map[string]any `json:"params,omitempty"`
	Cause      error          `json:"-"`
}

func (e *AppError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error {
	return e.Cause
}

func NewError(code string, status int, message string) *AppError {
	return &AppError{
		Code:       code,
		Message:    message,
		HTTPStatus: status,
	}
}

func (e *AppError) WithParams(params map[string]any) *AppError {
	cp := *e
	cp.Params = params
	return &cp
}

func (e *AppError) WithCause(err error) *AppError {
	cp := *e
	cp.Cause = err
	return &cp
}

func (e *AppError) WithRetryable(retryable bool) *AppError {
	cp := *e
	cp.Retryable = retryable
	return &cp
}

func ValidationError(msg string, params map[string]any) *AppError {
	return NewError(ErrCodeValidation, http.StatusBadRequest, msg).WithParams(params)
}

func NotFoundError(resource, id string) *AppError {
	return NewError(ErrCodeNotFound, http.StatusNotFound, fmt.Sprintf("%s %q not found", resource, id)).
		WithParams(map[string]any{"resource": resource, "id": id})
}

func ConflictError(msg string, params map[string]any) *AppError {
	return NewError(ErrCodeConflict, http.StatusConflict, msg).WithParams(params)
}

func UnauthorizedError(msg string) *AppError {
	return NewError(ErrCodeUnauthorized, http.StatusUnauthorized, msg)
}

func ForbiddenError(msg string) *AppError {
	return NewError(ErrCodeForbidden, http.StatusForbidden, msg)
}

func TransientDeliveryError(msg string, cause error, params map[string]any) *AppError {
	return NewError(ErrCodeDeliveryTransient, http.StatusServiceUnavailable, msg).
		WithRetryable(true).
		WithCause(cause).
		WithParams(params)
}

func PermanentDeliveryError(code, msg string, cause error, params map[string]any) *AppError {
	if code == "" {
		code = ErrCodeDeliveryPermanent
	}
	return NewError(code, http.StatusBadRequest, msg).
		WithRetryable(false).
		WithCause(cause).
		WithParams(params)
}

func AsAppError(err error) (*AppError, bool) {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr, true
	}
	return nil, false
}

func IsRetryable(err error) bool {
	if appErr, ok := AsAppError(err); ok {
		return appErr.Retryable
	}
	return false
}
