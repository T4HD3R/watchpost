package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/T4HD3R/watchpost/internal/auth"
	"github.com/T4HD3R/watchpost/internal/blob"
	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/config"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/metrics"
	"github.com/T4HD3R/watchpost/internal/notify"
	"github.com/T4HD3R/watchpost/internal/queue"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
	"github.com/T4HD3R/watchpost/internal/watcher"
)

type (
	principalCtxKey struct{}
	clientIPCtxKey  struct{}
)

// APIError is the structured Huma error model serialized into OpenAPI and HTTP responses.
// It preserves domain error Code, human Detail, structured Params, and field-level Errors.
type APIError struct {
	Status int                 `json:"status"`
	Title  string              `json:"title"`
	Code   string              `json:"code"`
	Detail string              `json:"detail"`
	Params map[string]any      `json:"params,omitempty"`
	Errors []*huma.ErrorDetail `json:"errors,omitempty"`
}

func (e *APIError) Error() string {
	if e.Detail != "" {
		return e.Detail
	}
	return e.Title
}

func (e *APIError) GetStatus() int {
	if e.Status <= 0 {
		return http.StatusInternalServerError
	}
	return e.Status
}

// Dependencies aggregates all runtime services exposed through HTTP endpoints.
type Dependencies struct {
	Version      string
	Config       config.Config
	Store        *store.Store
	BlobStore    *blob.Store
	Cipher       *security.Cipher
	Sandbox      *security.PathSandbox
	Registry     *channels.Registry
	Planner      *queue.Planner
	Worker       *queue.WorkerPool
	Watcher      *watcher.Service
	Auth         *auth.Service
	OIDC         *auth.OIDCService
	Notify       *notify.Service
	Metrics      *metrics.Metrics
	TicketSecret []byte
	Logger       *slog.Logger
	UI           http.Handler // Optional embedded SPA handler
}

// Server wraps the chi router and Huma v2 OpenAPI 3.1 API instance.
type Server struct {
	uploadLocks [64]sync.Mutex
	admit       func(http.HandlerFunc) http.HandlerFunc
	unlock      *unlockGate
	deps        Dependencies
	router      chi.Router
	huma        huma.API
}

func NewServer(deps Dependencies) *Server {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	r := chi.NewRouter()
	r.Use(requestIDMiddleware)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(domain.WithClientSource(r.Context(), r.Header.Get("X-Watchpost-Client"))))
		})
	})
	r.Use(middleware.Recoverer)
	r.Use(clientIPMiddleware(deps.Auth))
	r.Use(corsMiddleware(deps.Config.CORSOrigins))
	r.Use(accessLogMiddleware(deps.Logger))

	// Infrastructure probes (unauthenticated).
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "version": deps.Version})
	})
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		if err := deps.Store.Ping(req.Context()); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "unavailable", "code": "database_unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ready"})
	})

	metricsHandler := promhttp.Handler()
	if deps.Metrics != nil {
		metricsHandler = deps.Metrics.Handler()
	}
	r.Handle("/metrics", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !deps.Config.MetricsPublic {
			p, err := deps.Auth.Authenticate(req.Context(), req.Header.Get("Authorization"))
			if err != nil {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"code": domain.ErrCodeUnauthorized, "message": err.Error()})
				return
			}
			if p.IngestOnly || len(p.AllowedRuleIDs) > 0 {
				writeJSON(w, http.StatusForbidden, map[string]any{"code": domain.ErrCodeForbidden, "message": "scoped or ingest-only API key cannot access /metrics"})
				return
			}
		} else if authHdr := req.Header.Get("Authorization"); authHdr != "" {
			if p, err := deps.Auth.Authenticate(req.Context(), authHdr); err == nil && (p.IngestOnly || len(p.AllowedRuleIDs) > 0) {
				writeJSON(w, http.StatusForbidden, map[string]any{"code": domain.ErrCodeForbidden, "message": "scoped or ingest-only API key cannot access /metrics"})
				return
			}
		}
		metricsHandler.ServeHTTP(w, req)
	}))

	humaCfg := huma.DefaultConfig("Watchpost API", deps.Version)
	if !deps.Config.DocsEnabled {
		humaCfg.DocsPath = ""
		humaCfg.OpenAPIPath = ""
		humaCfg.SchemasPath = ""
	}
	humaAPI := humachi.New(r, humaCfg)

	s := &Server{
		unlock: newUnlockGate(),
		deps:   deps,
		router: r,
		huma:   humaAPI,
	}

	// Enforce auth & centralized RBAC on all /api/v1 operations except public auth endpoints.
	humaAPI.UseMiddleware(s.authMiddleware)

	s.registerAuthRoutes()
	s.registerOIDCRoutes()
	s.registerResourceRoutes()
	s.registerExtraRoutes()
	s.registerGitOps()
	s.registerRecovery()
	s.registerRuleEnabled()
	s.registerSample()
	s.registerGatewayRoutes()

	if deps.UI != nil {
		r.NotFound(deps.UI.ServeHTTP)
	}
	return s
}

func (s *Server) Handler() http.Handler {
	return s.router
}

// OpenAPIJSON serializes the live Huma v2 OpenAPI 3.1 schema for automated frontend codegen.
func (s *Server) OpenAPIJSON() ([]byte, error) {
	return json.MarshalIndent(s.huma.OpenAPI(), "", "  ")
}

func (s *Server) authMiddleware(ctx huma.Context, next func(huma.Context)) {
	path := ctx.URL().Path
	if !strings.HasPrefix(path, "/api/v1") {
		next(ctx)
		return
	}
	if isPublicAuthPath(path) {
		// On /api/v1/meta, attach authenticated principal when valid credentials are presented,
		// and reject scoped/ingest-only API keys with 403.
		if path == "/api/v1/meta" {
			if authHdr := ctx.Header("Authorization"); authHdr != "" {
				if p, err := s.deps.Auth.Authenticate(ctx.Context(), authHdr); err == nil && !p.Anonymous {
					if p.IngestOnly || len(p.AllowedRuleIDs) > 0 {
						writeHumaAPIError(ctx, domain.ForbiddenError("scoped or ingest-only API key cannot access this endpoint"))
						return
					}
					next(huma.WithValue(ctx, principalCtxKey{}, p))
					return
				}
			}
		}
		next(ctx)
		return
	}

	principal, err := s.deps.Auth.Authenticate(ctx.Context(), ctx.Header("Authorization"))
	if err != nil {
		writeHumaAPIError(ctx, err)
		return
	}

	if err := s.enforceAPIKeyScope(ctx.Context(), principal, ctx.Method(), path); err != nil {
		writeHumaAPIError(ctx, err)
		return
	}

	required := auth.RequiredRole(ctx.Method(), path)
	if principal.Role.Rank() < required.Rank() {
		writeHumaAPIError(ctx, domain.ForbiddenError("insufficient role for this operation"))
		return
	}

	next(huma.WithValue(ctx, principalCtxKey{}, principal))
}

func (s *Server) enforceAPIKeyScope(ctx context.Context, p auth.Principal, method, path string) error {
	if !p.IngestOnly && len(p.AllowedRuleIDs) == 0 {
		return nil
	}
	trimmed := strings.TrimPrefix(path, "/api/v1")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")

	allowedRule := func(ruleID string) bool {
		if len(p.AllowedRuleIDs) == 0 {
			return true
		}
		for _, id := range p.AllowedRuleIDs {
			if id == ruleID {
				return true
			}
		}
		return false
	}

	// A scoped credential may identify itself, not enumerate other accounts or rules.
	if method == http.MethodGet && trimmed == "/auth/me" {
		return nil
	}
	if !p.IngestOnly && method == http.MethodGet && len(parts) == 2 && parts[0] == "rules" && allowedRule(parts[1]) {
		return nil
	}
	if !p.IngestOnly && method == http.MethodPost && trimmed == "/shares" {
		return nil
	} // issueShare rechecks the body-selected delivery scope; multipart forbids scoped keys.
	// Strictly allow POST /api/v1/rules/{id}/ingest, POST /api/v1/rules/{id}/run, and GET /api/v1/deliveries/{id}.
	if method == http.MethodPut && len(parts) == 4 && parts[0] == "rules" && parts[2] == "upload" && allowedRule(parts[1]) {
		return nil
	}
	if method == http.MethodPost && len(parts) == 3 && parts[0] == "rules" && (parts[2] == "ingest" || parts[2] == "run") {
		if allowedRule(parts[1]) {
			return nil
		}
		return domain.ForbiddenError("API key is not authorized for this rule")
	}
	if (method == http.MethodGet || method == http.MethodPost) && len(parts) >= 2 && parts[0] == "deliveries" {
		isInspect := method == http.MethodGet && (len(parts) == 2 || (!p.IngestOnly && len(parts) == 3 && parts[2] == "diagnose"))
		isAttDownload := method == http.MethodGet && len(parts) == 5 && parts[2] == "attachments" && parts[4] == "download"
		isAttTicket := method == http.MethodPost && len(parts) == 5 && parts[2] == "attachments" && parts[4] == "ticket"
		isShare := !p.IngestOnly && method == http.MethodPost && len(parts) == 5 && parts[2] == "attachments" && parts[4] == "share"
		if isInspect || isAttDownload || isAttTicket || isShare {
			if len(p.AllowedRuleIDs) == 0 {
				return nil
			}
			dlv, err := s.deps.Store.GetDelivery(ctx, parts[1])
			if err != nil {
				return domain.ForbiddenError("API key is not authorized for this delivery")
			}
			if dlv.RuleID != nil && allowedRule(*dlv.RuleID) {
				return nil
			}
		}
		return domain.ForbiddenError("API key is not authorized for this delivery")
	}
	return domain.ForbiddenError("scoped or ingest-only API key cannot access this endpoint")
}

func isPublicAuthPath(path string) bool {
	switch path {
	case "/api/v1/auth/status", "/api/v1/auth/setup", "/api/v1/auth/login", "/api/v1/auth/oidc/providers", "/api/v1/meta":
		return true
	}
	if strings.HasPrefix(path, "/api/v1/auth/oidc/") &&
		(strings.HasSuffix(path, "/start") || strings.HasSuffix(path, "/callback")) {
		return true
	}
	return false
}

func principalFromCtx(ctx context.Context) auth.Principal {
	if p, ok := ctx.Value(principalCtxKey{}).(auth.Principal); ok {
		return p
	}
	return auth.Principal{Username: "anonymous", Anonymous: true}
}

func clientIPFromCtx(ctx context.Context) string {
	if ip, ok := ctx.Value(clientIPCtxKey{}).(string); ok && ip != "" {
		return ip
	}
	return "unknown"
}

func clientIPMiddleware(authSvc *auth.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := "unknown"
			if authSvc != nil {
				ip = authSvc.ExtractClientIP(r)
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientIPCtxKey{}, ip)))
		})
	}
}

func toAPIError(err error) *APIError {
	if err == nil {
		return nil
	}
	if appErr, ok := domain.AsAppError(err); ok {
		status := appErr.HTTPStatus
		if status <= 0 {
			status = http.StatusBadRequest
		}
		ae := &APIError{
			Status: status,
			Title:  appErr.Code,
			Code:   appErr.Code,
			Detail: appErr.Message,
			Params: appErr.Params,
		}
		if field, ok := appErr.Params["field"].(string); ok && strings.TrimSpace(field) != "" {
			ae.Errors = []*huma.ErrorDetail{{
				Location: "body." + strings.TrimSpace(field),
				Message:  appErr.Message,
			}}
		}
		return ae
	}
	return &APIError{
		Status: http.StatusInternalServerError,
		Title:  domain.ErrCodeInternal,
		Code:   domain.ErrCodeInternal,
		Detail: "internal server error",
	}
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	return toAPIError(err)
}

func writeHumaAPIError(ctx huma.Context, err error) {
	ae := toAPIError(err)
	ctx.SetHeader("Content-Type", "application/problem+json")
	ctx.SetStatus(ae.Status)
	_ = json.NewEncoder(ctx.BodyWriter()).Encode(ae)
}

func writeAPIErrorHTTP(w http.ResponseWriter, err error) {
	ae := toAPIError(err)
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(ae.Status)
	_ = json.NewEncoder(w).Encode(ae)
}

func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if rid == "" {
			rid = domain.NewID("req")
		}
		w.Header().Set("X-Request-Id", rid)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), middleware.RequestIDKey, rid)))
	})
}

func corsMiddleware(origins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(origins))
	wildcard := false
	for _, o := range origins {
		o = strings.TrimSpace(o)
		if o == "*" {
			wildcard = true
		} else if o != "" {
			allowed[o] = struct{}{}
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" {
				_, ok := allowed[origin]
				if wildcard || ok {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Vary", "Origin")
					w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-Id, Idempotency-Key, X-Filename")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				}
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func accessLogMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)

			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			if (r.URL.Path == "/healthz" || r.URL.Path == "/readyz") && status < 400 {
				return
			}
			logPath := r.URL.Path
			if strings.HasPrefix(logPath, "/d/") || strings.HasPrefix(logPath, "/share/") {
				logPath = "/" + strings.SplitN(logPath, "/", 3)[1] + "/[redacted]"
			}
			attrs := []any{
				"method", r.Method,
				"path", logPath,
				"status", status,
				"duration_ms", time.Since(start).Milliseconds(),
				"request_id", w.Header().Get("X-Request-Id"),
			}
			switch {
			case status >= 500:
				logger.Error("http request", attrs...)
			case status >= 400:
				logger.Warn("http request", attrs...)
			default:
				logger.Info("http request", attrs...)
			}
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// sanitizeDeliveryForAPI strips internal host filesystem snapshot paths before returning deliveries over HTTP.
func sanitizeDeliveryForAPI(d domain.Delivery) domain.Delivery {
	if len(d.Attachments) > 0 {
		atts := make([]domain.AttachmentRecord, len(d.Attachments))
		for i, a := range d.Attachments {
			a.SnapshotPath = ""
			atts[i] = a
		}
		d.Attachments = atts
	}
	return d
}

func sanitizeDeliveriesForAPI(items []domain.Delivery) []domain.Delivery {
	if items == nil {
		return []domain.Delivery{}
	}
	out := make([]domain.Delivery, len(items))
	for i, d := range items {
		out[i] = sanitizeDeliveryForAPI(d)
	}
	return out
}
