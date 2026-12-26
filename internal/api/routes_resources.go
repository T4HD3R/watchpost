package api

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/queue"
	"github.com/T4HD3R/watchpost/internal/scheduler"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
	"github.com/T4HD3R/watchpost/internal/watcher"
)

func (s *Server) registerResourceRoutes() {
	s.registerMetaAndSettingsRoutes()
	s.registerWatchSourceRoutes()
	s.registerChannelRoutes()
	s.registerTemplateRoutes()
	s.registerRuleRoutes()
	s.registerDeliveryAndEventRoutes()
}

func (s *Server) registerMetaAndSettingsRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "meta-get",
		Method:      http.MethodGet,
		Path:        "/api/v1/meta",
		Summary:     "System metadata and capabilities",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			RecipientOrigin     string                 `json:"recipient_origin,omitempty"`
			Product             string                 `json:"product"`
			Version             string                 `json:"version"`
			Environment         string                 `json:"environment,omitempty"`
			DryRun              bool                   `json:"dry_run"`
			SandboxUnrestricted *bool                  `json:"sandbox_unrestricted,omitempty"`
			WatchRoots          []string               `json:"watch_roots,omitempty"`
			Drivers             []domain.ChannelDriver `json:"drivers"`
		}
	}, error) {
		dryRun := s.deps.Config.DryRun
		if !dryRun {
			if m, ok, err := s.deps.Store.GetAppSetting(ctx, "delivery"); err == nil && ok {
				if b, ok := m["dry_run"].(bool); ok {
					dryRun = b
				}
			}
		}
		resp := &struct {
			Body struct {
				RecipientOrigin     string                 `json:"recipient_origin,omitempty"`
				Product             string                 `json:"product"`
				Version             string                 `json:"version"`
				Environment         string                 `json:"environment,omitempty"`
				DryRun              bool                   `json:"dry_run"`
				SandboxUnrestricted *bool                  `json:"sandbox_unrestricted,omitempty"`
				WatchRoots          []string               `json:"watch_roots,omitempty"`
				Drivers             []domain.ChannelDriver `json:"drivers"`
			}
		}{}
		resp.Body.Product = "Watchpost"
		resp.Body.Version = s.deps.Version
		resp.Body.DryRun = dryRun
		if p := principalFromCtx(ctx); !p.Anonymous {
			resp.Body.Environment = s.deps.Config.Environment
			resp.Body.RecipientOrigin = s.deps.Config.WebOrigin
			unrestricted := s.deps.Sandbox.Unrestricted()
			resp.Body.SandboxUnrestricted = &unrestricted
			resp.Body.WatchRoots = s.deps.Sandbox.Roots()
		}
		resp.Body.Drivers = s.deps.Registry.RegisteredDrivers()
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "queue-stats",
		Method:      http.MethodGet,
		Path:        "/api/v1/stats/queue",
		Summary:     "Live queue depth and backlog metrics",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body store.QueueStats
	}, error) {
		st, err := s.deps.Store.QueueStats(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body store.QueueStats }{Body: st}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "analytics-stats",
		Method:      http.MethodGet,
		Path:        "/api/v1/stats/analytics",
		Summary:     "Time-series delivery, attempt latency, driver, and event analytics",
		Tags:        []string{"System"},
	}, func(ctx context.Context, in *struct {
		Window string `query:"window" default:"24h" enum:"24h,7d"`
	}) (*struct {
		Body store.AnalyticsSnapshot
	}, error) {
		snap, err := s.deps.Store.Analytics(ctx, in.Window)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body store.AnalyticsSnapshot }{Body: snap}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "settings-branding-get",
		Method:      http.MethodGet,
		Path:        "/api/v1/settings/branding",
		Summary:     "Get email branding settings",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body map[string]any
	}, error) {
		m, ok, err := s.deps.Store.GetAppSetting(ctx, "brand")
		if err != nil {
			return nil, mapError(err)
		}
		if !ok {
			def := composer.DefaultBrand()
			m = map[string]any{
				"product_name": def.ProductName,
				"logo_url":     def.LogoURL,
				"accent_color": def.AccentColor,
				"footer_text":  def.FooterText,
				"from_name":    def.FromName,
			}
		}
		return &struct{ Body map[string]any }{Body: m}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "settings-branding-put",
		Method:      http.MethodPut,
		Path:        "/api/v1/settings/branding",
		Summary:     "Update email branding settings",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, in *struct {
		Body map[string]any
	}) (*struct {
		Body map[string]any
	}, error) {
		if rawAccent, ok := in.Body["accent_color"].(string); ok && strings.TrimSpace(rawAccent) != "" {
			c := strings.TrimSpace(rawAccent)
			if !isValidHexColor(c) {
				return nil, mapError(domain.ValidationError("accent_color must be a 3- or 6-digit hex color (e.g. #18181b)", map[string]any{"field": "accent_color"}))
			}
			in.Body["accent_color"] = c
		}
		if rawLogo, ok := in.Body["logo_url"].(string); ok && strings.TrimSpace(rawLogo) != "" {
			if !isValidHTTPURL(rawLogo) {
				return nil, mapError(domain.ValidationError("logo_url must be an http:// or https:// URL", map[string]any{"field": "logo_url"}))
			}
		}
		if err := s.deps.Store.SetAppSetting(ctx, "brand", in.Body); err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "settings.branding.update", "settings", "brand", nil)
		return &struct{ Body map[string]any }{Body: in.Body}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "settings-delivery-put",
		Method:      http.MethodPut,
		Path:        "/api/v1/settings/delivery",
		Summary:     "Toggle global delivery dry-run mode",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			DryRun bool `json:"dry_run"`
		}
	}) (*struct {
		Body struct {
			DryRun    bool `json:"dry_run"`
			EnvLocked bool `json:"env_locked"`
		}
	}, error) {
		if err := s.deps.Store.SetAppSetting(ctx, "delivery", map[string]any{"dry_run": in.Body.DryRun}); err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "settings.delivery.update", "settings", "delivery", map[string]any{"dry_run": in.Body.DryRun})
		resp := &struct {
			Body struct {
				DryRun    bool `json:"dry_run"`
				EnvLocked bool `json:"env_locked"`
			}
		}{}
		resp.Body.DryRun = in.Body.DryRun || s.deps.Config.DryRun
		resp.Body.EnvLocked = s.deps.Config.DryRun
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "settings-auth-put",
		Method:      http.MethodPut,
		Path:        "/api/v1/settings/auth",
		Summary:     "Toggle login requirement for trusted private networks",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			RequireLogin bool `json:"require_login"`
		}
	}) (*struct {
		Body struct {
			RequireLogin bool `json:"require_login"`
		}
	}, error) {
		if err := s.deps.Store.SetAppSetting(ctx, "auth", map[string]any{"require_login": in.Body.RequireLogin}); err != nil {
			return nil, mapError(err)
		}
		s.deps.Auth.InvalidateCache()
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "settings.auth.update", "settings", "auth", map[string]any{"require_login": in.Body.RequireLogin})
		resp := &struct {
			Body struct {
				RequireLogin bool `json:"require_login"`
			}
		}{}
		resp.Body.RequireLogin = in.Body.RequireLogin || s.deps.Config.RequireAuth
		return resp, nil
	})
}

func (s *Server) registerWatchSourceRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "watch-sources-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/watch-sources",
		Summary:     "List watch sources",
		Tags:        []string{"Watch Sources"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Items []domain.WatchSource `json:"items"`
		}
	}, error) {
		items, err := s.deps.Store.ListWatchSources(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Items []domain.WatchSource `json:"items"`
			}
		}{}
		resp.Body.Items = items
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "watch-sources-create",
		Method:      http.MethodPost,
		Path:        "/api/v1/watch-sources",
		Summary:     "Create a watched directory source",
		Tags:        []string{"Watch Sources"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			Name          string   `json:"name" minLength:"1"`
			Path          string   `json:"path" minLength:"1"`
			Recursive     bool     `json:"recursive,omitempty" default:"true"`
			IncludeGlobs  []string `json:"include_globs,omitempty"`
			ExcludeGlobs  []string `json:"exclude_globs,omitempty"`
			Events        []string `json:"events,omitempty"`
			IgnoreHidden  bool     `json:"ignore_hidden,omitempty" default:"true"`
			SettleSeconds int      `json:"settle_seconds,omitempty" default:"5"`
			Enabled       bool     `json:"enabled,omitempty" default:"true"`
		}
	}) (*struct {
		Body domain.WatchSource
	}, error) {
		safePath, err := s.deps.Sandbox.Resolve(in.Body.Path)
		if err != nil {
			return nil, mapError(err)
		}
		src, err := s.deps.Store.CreateWatchSource(ctx, domain.WatchSource{
			Name:          in.Body.Name,
			Path:          safePath,
			Recursive:     in.Body.Recursive,
			IncludeGlobs:  in.Body.IncludeGlobs,
			ExcludeGlobs:  in.Body.ExcludeGlobs,
			Events:        in.Body.Events,
			IgnoreHidden:  in.Body.IgnoreHidden,
			SettleSeconds: in.Body.SettleSeconds,
			Enabled:       in.Body.Enabled,
		})
		if err != nil {
			return nil, mapError(err)
		}
		if s.deps.Watcher != nil {
			s.deps.Watcher.RequestReload()
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "watch_source.create", "watch_source", src.ID, map[string]any{"name": src.Name, "path": src.Path})
		return &struct{ Body domain.WatchSource }{Body: src}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "watch-sources-delete",
		Method:      http.MethodDelete,
		Path:        "/api/v1/watch-sources/{id}",
		Summary:     "Delete a watch source",
		Tags:        []string{"Watch Sources"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Deleted bool `json:"deleted"`
		}
	}, error) {
		if err := s.deps.Store.DeleteWatchSource(ctx, in.ID); err != nil {
			return nil, mapError(err)
		}
		if s.deps.Watcher != nil {
			s.deps.Watcher.RequestReload()
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "watch_source.delete", "watch_source", in.ID, nil)
		resp := &struct {
			Body struct {
				Deleted bool `json:"deleted"`
			}
		}{}
		resp.Body.Deleted = true
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "watch-sources-scan",
		Method:      http.MethodPost,
		Path:        "/api/v1/watch-sources/{id}/scan",
		Summary:     "Run on-demand reconcile scan for a watch source",
		Tags:        []string{"Watch Sources"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			LookbackSeconds int `json:"lookback_seconds,omitempty"`
		}
	}) (*struct {
		Body struct {
			FilesScanned int `json:"files_scanned"`
		}
	}, error) {
		if s.deps.Watcher == nil {
			return nil, mapError(domain.ValidationError("watcher service is not active", nil))
		}
		lb := time.Duration(in.Body.LookbackSeconds) * time.Second
		count, err := s.deps.Watcher.ReconcileSource(ctx, in.ID, lb)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				FilesScanned int `json:"files_scanned"`
			}
		}{}
		resp.Body.FilesScanned = count
		return resp, nil
	})
}

func (s *Server) registerChannelRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "channels-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/channels",
		Summary:     "List unified outbound channels",
		Tags:        []string{"Channels"},
	}, func(ctx context.Context, in *struct {
		Category string `query:"category"`
	}) (*struct {
		Body struct {
			Items []domain.Channel `json:"items"`
		}
	}, error) {
		items, err := s.deps.Store.ListChannels(ctx, in.Category)
		if err != nil {
			return nil, mapError(err)
		}
		for i := range items {
			items[i].Config = security.RedactConfig(items[i].Config, s.deps.Registry.SecretFields(items[i].Driver))
		}
		resp := &struct {
			Body struct {
				Items []domain.Channel `json:"items"`
			}
		}{}
		resp.Body.Items = items
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "channels-create",
		Method:      http.MethodPost,
		Path:        "/api/v1/channels",
		Summary:     "Create an outbound channel",
		Tags:        []string{"Channels"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			Name               string               `json:"name" minLength:"1"`
			Driver             domain.ChannelDriver `json:"driver"`
			Enabled            bool                 `json:"enabled,omitempty" default:"true"`
			IsDefault          bool                 `json:"is_default,omitempty"`
			Config             map[string]any       `json:"config"`
			RateLimitPerMinute int                  `json:"rate_limit_per_minute,omitempty"`
		}
	}) (*struct {
		Body domain.Channel
	}, error) {
		drv, ok := s.deps.Registry.Get(in.Body.Driver)
		if !ok {
			return nil, mapError(domain.ValidationError("unsupported channel driver", map[string]any{"driver": string(in.Body.Driver)}))
		}
		if err := drv.ValidateConfig(in.Body.Config); err != nil {
			return nil, mapError(err)
		}
		encCfg, err := s.deps.Cipher.EncryptConfig(in.Body.Config, drv.SecretFields(), nil)
		if err != nil {
			return nil, mapError(err)
		}
		ch, err := s.deps.Store.CreateChannel(ctx, domain.Channel{
			Name:               in.Body.Name,
			Category:           drv.Category(),
			Driver:             in.Body.Driver,
			Enabled:            in.Body.Enabled,
			IsDefault:          in.Body.IsDefault,
			Config:             encCfg,
			RateLimitPerMinute: in.Body.RateLimitPerMinute,
		})
		if err != nil {
			return nil, mapError(err)
		}
		ch.Config = security.RedactConfig(ch.Config, drv.SecretFields())
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "channel.create", "channel", ch.ID, map[string]any{"name": ch.Name, "driver": ch.Driver})
		return &struct{ Body domain.Channel }{Body: ch}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "channels-update",
		Method:      http.MethodPut,
		Path:        "/api/v1/channels/{id}",
		Summary:     "Update an outbound channel (masked secrets are preserved)",
		Tags:        []string{"Channels"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Name               string         `json:"name" minLength:"1"`
			Enabled            bool           `json:"enabled,omitempty"`
			IsDefault          bool           `json:"is_default,omitempty"`
			Config             map[string]any `json:"config"`
			RateLimitPerMinute int            `json:"rate_limit_per_minute,omitempty"`
		}
	}) (*struct {
		Body domain.Channel
	}, error) {
		existing, err := s.deps.Store.GetChannel(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		drv, ok := s.deps.Registry.Get(existing.Driver)
		if !ok {
			return nil, mapError(domain.ValidationError("unsupported channel driver", nil))
		}
		encCfg, err := s.deps.Cipher.EncryptConfig(in.Body.Config, drv.SecretFields(), existing.Config)
		if err != nil {
			return nil, mapError(err)
		}
		decForValidation, err := s.deps.Cipher.DecryptConfig(encCfg, drv.SecretFields())
		if err != nil {
			return nil, mapError(err)
		}
		if err := drv.ValidateConfig(decForValidation); err != nil {
			return nil, mapError(err)
		}

		existing.Name = in.Body.Name
		existing.Enabled = in.Body.Enabled
		existing.IsDefault = in.Body.IsDefault
		existing.Config = encCfg
		existing.RateLimitPerMinute = in.Body.RateLimitPerMinute
		updated, err := s.deps.Store.UpdateChannel(ctx, existing)
		if err != nil {
			return nil, mapError(err)
		}
		updated.Config = security.RedactConfig(updated.Config, drv.SecretFields())
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "channel.update", "channel", updated.ID, map[string]any{"name": updated.Name, "enabled": updated.Enabled})
		return &struct{ Body domain.Channel }{Body: updated}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "channels-delete",
		Method:      http.MethodDelete,
		Path:        "/api/v1/channels/{id}",
		Summary:     "Delete an outbound channel",
		Tags:        []string{"Channels"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Deleted bool `json:"deleted"`
		}
	}, error) {
		if err := s.deps.Store.DeleteChannel(ctx, in.ID); err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "channel.delete", "channel", in.ID, nil)
		resp := &struct {
			Body struct {
				Deleted bool `json:"deleted"`
			}
		}{}
		resp.Body.Deleted = true
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "channels-test",
		Method:      http.MethodPost,
		Path:        "/api/v1/channels/{id}/test",
		Summary:     "Verify connectivity or send a test request on a channel",
		Tags:        []string{"Channels"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body *struct {
			TestRecipient string `json:"test_recipient,omitempty"`
		}
	}) (*struct {
		Body struct {
			OK     bool           `json:"ok"`
			Detail map[string]any `json:"detail,omitempty"`
		}
	}, error) {
		ch, err := s.deps.Store.GetChannel(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		drv, ok := s.deps.Registry.Get(ch.Driver)
		if !ok {
			return nil, mapError(domain.ValidationError("unsupported channel driver", nil))
		}
		dec, err := s.deps.Cipher.DecryptConfig(ch.Config, drv.SecretFields())
		if err != nil {
			return nil, mapError(err)
		}
		testCfg := maps.Clone(dec)
		if testCfg == nil {
			testCfg = map[string]any{}
		}
		if in.Body != nil && strings.TrimSpace(in.Body.TestRecipient) != "" {
			testCfg["test_recipient"] = strings.TrimSpace(in.Body.TestRecipient)
		}
		detail, testErr := drv.Test(ctx, ch, testCfg)
		if testErr != nil {
			s.deps.Registry.RecordHealth(ctx, ch.ID, false, testErr)
			return nil, mapError(testErr)
		}
		if live, hasLive := detail["live_tested"].(bool); !hasLive || live {
			s.deps.Registry.RecordHealth(ctx, ch.ID, false, nil)
		}
		resp := &struct {
			Body struct {
				OK     bool           `json:"ok"`
				Detail map[string]any `json:"detail,omitempty"`
			}
		}{}
		resp.Body.OK = true
		resp.Body.Detail = detail
		return resp, nil
	})
}

func (s *Server) registerTemplateRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "templates-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/templates",
		Summary:     "List content templates",
		Tags:        []string{"Templates"},
	}, func(ctx context.Context, in *struct {
		Category string `query:"category"`
	}) (*struct {
		Body struct {
			Items []domain.ContentTemplate `json:"items"`
		}
	}, error) {
		items, err := s.deps.Store.ListTemplates(ctx, in.Category)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Items []domain.ContentTemplate `json:"items"`
			}
		}{}
		resp.Body.Items = items
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "templates-get",
		Method:      http.MethodGet,
		Path:        "/api/v1/templates/{id}",
		Summary:     "Get a single content template by ID",
		Tags:        []string{"Templates"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body domain.ContentTemplate
	}, error) {
		tpl, err := s.deps.Store.GetTemplate(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body domain.ContentTemplate }{Body: tpl}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "templates-create",
		Method:      http.MethodPost,
		Path:        "/api/v1/templates",
		Summary:     "Create a content template",
		Tags:        []string{"Templates"},
	}, func(ctx context.Context, in *struct {
		Body domain.ContentTemplate
	}) (*struct {
		Body domain.ContentTemplate
	}, error) {
		if strings.TrimSpace(in.Body.Name) == "" {
			return nil, mapError(domain.ValidationError("template name is required", map[string]any{"field": "name"}))
		}
		if strings.TrimSpace(in.Body.Key) == "" {
			return nil, mapError(domain.ValidationError("template key is required", map[string]any{"field": "key"}))
		}
		if !in.Body.Category.Valid() {
			return nil, mapError(domain.ValidationError("invalid template category", map[string]any{"field": "category"}))
		}
		if !in.Body.Mode.Valid() {
			return nil, mapError(domain.ValidationError("invalid template mode", map[string]any{"field": "mode"}))
		}
		// Prevent caller mass assignment of server-owned fields.
		in.Body.ID = ""
		in.Body.IsBuiltin = false
		in.Body.Version = 1
		p := principalFromCtx(ctx)
		tpl, err := s.deps.Store.CreateTemplate(ctx, in.Body, p.Username)
		if err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, p.Username, "template.create", "template", tpl.ID, map[string]any{
			"key":      tpl.Key,
			"name":     tpl.Name,
			"category": tpl.Category,
			"mode":     tpl.Mode,
		})
		return &struct{ Body domain.ContentTemplate }{Body: tpl}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "templates-update",
		Method:      http.MethodPut,
		Path:        "/api/v1/templates/{id}",
		Summary:     "Update a content template (records a new revision)",
		Tags:        []string{"Templates"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body domain.ContentTemplate
	}) (*struct {
		Body domain.ContentTemplate
	}, error) {
		if strings.TrimSpace(in.Body.Name) == "" {
			return nil, mapError(domain.ValidationError("template name is required", map[string]any{"field": "name"}))
		}
		if !in.Body.Mode.Valid() {
			return nil, mapError(domain.ValidationError("invalid template mode", map[string]any{"field": "mode"}))
		}
		p := principalFromCtx(ctx)
		in.Body.ID = in.ID
		tpl, err := s.deps.Store.UpdateTemplate(ctx, in.Body, p.Username)
		if err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, p.Username, "template.update", "template", tpl.ID, map[string]any{
			"key":     tpl.Key,
			"name":    tpl.Name,
			"version": tpl.Version,
		})
		return &struct{ Body domain.ContentTemplate }{Body: tpl}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "templates-preview",
		Method:      http.MethodPost,
		Path:        "/api/v1/templates/preview",
		Summary:     "Render a template draft with sample or real context without sending",
		Tags:        []string{"Templates"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			Template    domain.ContentTemplate    `json:"template"`
			Variables   map[string]any            `json:"variables,omitempty"`
			File        *domain.FileContext       `json:"file,omitempty"`
			Attachments []domain.AttachmentRecord `json:"attachments,omitempty"`
		}
	}) (*struct {
		Body composer.RenderOutput
	}, error) {
		const maxPreviewItems = 100
		if len(in.Body.Template.Blocks) > maxPreviewItems {
			return nil, mapError(domain.ValidationError("too many blocks in preview request", map[string]any{"max": maxPreviewItems}))
		}
		if len(in.Body.Attachments) > maxPreviewItems {
			return nil, mapError(domain.ValidationError("too many attachments in preview request", map[string]any{"max": maxPreviewItems}))
		}
		fileCtx := in.Body.File
		if fileCtx == nil {
			fileCtx = &domain.FileContext{
				Path:         "/watch/reports/daily_sales_20261123.csv",
				RelativePath: "reports/daily_sales_20261123.csv",
				Name:         "daily_sales_20261123.csv",
				Stem:         "daily_sales_20261123",
				Ext:          ".csv",
				Size:         48_210,
				SizeHuman:    domain.FormatBytes(48_210),
				SHA256:       "a3f1b2c4d5e6f708192a3b4c5d6e7f80a1b2c3d4e5f60718293a4b5c6d7e8f90",
				ModTime:      s.deps.Store.Clock().Now(),
				Event:        "created",
			}
		}
		atts := in.Body.Attachments
		if len(atts) == 0 {
			atts = []domain.AttachmentRecord{{
				SourceName:    fileCtx.Name,
				DeliveredName: "Sales-Report-20261123.csv",
				Size:          fileCtx.Size,
				ContentType:   "text/csv",
			}}
		}
		brand := s.loadBrandSettings(ctx)
		plan := domain.DeliveryPlan{
			RuleID:      "rul_preview",
			RuleName:    "Sample Delivery Rule",
			ActionID:    "act_preview",
			ActionName:  "Primary Email",
			TriggerKind: domain.TriggerFileChange,
			Timezone:    s.deps.Config.DefaultTimezone,
			Variables:   in.Body.Variables,
			File:        fileCtx,
		}
		renderCtx := composer.BuildContext(plan, "dlv_preview", 1, atts, s.deps.Store.Clock().Now(), "https://watchpost.local/deliveries/dlv_preview", brand)
		out, err := composer.Render(composer.RenderInput{
			Template:    in.Body.Template,
			Context:     renderCtx,
			Attachments: atts,
			Brand:       brand,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body composer.RenderOutput }{Body: out}, nil
	})
}

var brandHexColorRe = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

func isValidHexColor(s string) bool {
	return brandHexColorRe.MatchString(s)
}

func isValidHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}

func (s *Server) loadBrandSettings(ctx context.Context) composer.BrandSettings {
	brand := composer.DefaultBrand()
	m, ok, err := s.deps.Store.GetAppSetting(ctx, "brand")
	if err != nil || !ok {
		return brand
	}
	if v, ok := m["product_name"].(string); ok && v != "" {
		brand.ProductName = v
	}
	if v, ok := m["logo_url"].(string); ok {
		brand.LogoURL = v
	}
	if v, ok := m["accent_color"].(string); ok && v != "" {
		brand.AccentColor = v
	}
	if v, ok := m["footer_text"].(string); ok && v != "" {
		brand.FooterText = v
	}
	if v, ok := m["from_name"].(string); ok && v != "" {
		brand.FromName = v
	}
	return brand
}

func (s *Server) registerRuleRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "rules-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/rules",
		Summary:     "List delivery rules and their fan-out actions",
		Tags:        []string{"Rules"},
	}, func(ctx context.Context, in *struct {
		TriggerKind string `query:"trigger_kind"`
	}) (*struct {
		Body struct {
			Items []domain.Rule `json:"items"`
		}
	}, error) {
		items, err := s.deps.Store.ListRules(ctx, in.TriggerKind, false)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Items []domain.Rule `json:"items"`
			}
		}{}
		resp.Body.Items = items
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "rules-create",
		Method:      http.MethodPost,
		Path:        "/api/v1/rules",
		Summary:     "Create a delivery rule with 1..N fan-out actions",
		Tags:        []string{"Rules"},
	}, func(ctx context.Context, in *struct {
		Body domain.Rule
	}) (*struct {
		Body domain.Rule
	}, error) {
		if err := s.validateRule(&in.Body); err != nil {
			return nil, mapError(err)
		}
		r, err := s.deps.Store.CreateRule(ctx, in.Body)
		if err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "rule.create", "rule", r.ID, map[string]any{"name": r.Name, "trigger_kind": r.TriggerKind})
		return &struct{ Body domain.Rule }{Body: r}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "rules-update",
		Method:      http.MethodPut,
		Path:        "/api/v1/rules/{id}",
		Summary:     "Update a delivery rule",
		Tags:        []string{"Rules"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body domain.Rule
	}) (*struct {
		Body domain.Rule
	}, error) {
		in.Body.ID = in.ID
		if err := s.validateRule(&in.Body); err != nil {
			return nil, mapError(err)
		}
		r, err := s.deps.Store.UpdateRule(ctx, in.Body)
		if err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "rule.update", "rule", r.ID, map[string]any{"name": r.Name, "enabled": r.Enabled})
		return &struct{ Body domain.Rule }{Body: r}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "rules-delete",
		Method:      http.MethodDelete,
		Path:        "/api/v1/rules/{id}",
		Summary:     "Delete a delivery rule",
		Tags:        []string{"Rules"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Deleted bool `json:"deleted"`
		}
	}, error) {
		if err := s.deps.Store.DeleteRule(ctx, in.ID); err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "rule.delete", "rule", in.ID, nil)
		resp := &struct {
			Body struct {
				Deleted bool `json:"deleted"`
			}
		}{}
		resp.Body.Deleted = true
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "rules-run",
		Method:      http.MethodPost,
		Path:        "/api/v1/rules/{id}/run",
		Summary:     "Manually trigger a rule and fan out deliveries",
		Tags:        []string{"Rules"},
	}, func(ctx context.Context, in *struct {
		ID             string `path:"id"`
		IdempotencyKey string `header:"Idempotency-Key"`
		Body           struct {
			SourcePath     string         `json:"source_path,omitempty"`
			Recipients     []string       `json:"recipients,omitempty"`
			URLOverride    string         `json:"url_override,omitempty"`
			Variables      map[string]any `json:"variables,omitempty"`
			DryRun         bool           `json:"dry_run,omitempty"`
			IdempotencyKey string         `json:"idempotency_key,omitempty"`
		}
	}) (*struct {
		Body struct {
			RuleID            string            `json:"rule_id"`
			DeliveriesCreated int               `json:"deliveries_created"`
			IdempotentReplay  bool              `json:"idempotent_replay"`
			Deliveries        []domain.Delivery `json:"deliveries"`
		}
	}, error) {
		rule, err := s.deps.Store.GetRule(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}

		var fileCtx *domain.FileContext
		if strings.TrimSpace(in.Body.SourcePath) != "" {
			safePath, sbErr := s.deps.Sandbox.Resolve(in.Body.SourcePath)
			if sbErr != nil {
				return nil, mapError(sbErr)
			}
			info, statErr := os.Stat(safePath)
			if statErr != nil || info.IsDir() {
				return nil, mapError(domain.ValidationError("source_path does not exist or is a directory", map[string]any{"source_path": in.Body.SourcePath}))
			}
			hashHex, _ := watcher.HashFileSHA256(safePath)
			ext := filepath.Ext(info.Name())
			fileCtx = &domain.FileContext{
				Path:         safePath,
				Root:         filepath.Dir(safePath),
				RelativePath: info.Name(),
				Name:         info.Name(),
				Stem:         strings.TrimSuffix(info.Name(), ext),
				Ext:          ext,
				Size:         info.Size(),
				SizeHuman:    domain.FormatBytes(info.Size()),
				SHA256:       hashHex,
				ModTime:      info.ModTime().UTC(),
				Event:        "manual",
			}
		}

		idemKey := strings.TrimSpace(in.Body.IdempotencyKey)
		if idemKey == "" {
			idemKey = strings.TrimSpace(in.IdempotencyKey)
		}
		dlvs, err := s.deps.Planner.EnqueueRule(ctx, rule, domain.TriggerManual, fileCtx, &queue.ManualOverrides{
			Recipients:     in.Body.Recipients,
			URLOverride:    in.Body.URLOverride,
			Variables:      in.Body.Variables,
			DryRun:         in.Body.DryRun,
			IdempotencyKey: idemKey,
		}, time.Time{})
		if err != nil {
			return nil, mapError(err)
		}
		deliveriesCreated := len(dlvs)
		idempotentReplay := false
		respDeliveries := dlvs
		if idemKey != "" && deliveriesCreated == 0 {
			existing, lookupErr := s.deps.Store.ListDeliveriesByRuleAndIdempotencySuffix(ctx, rule.ID, "idem:"+idemKey)
			if lookupErr != nil {
				return nil, mapError(lookupErr)
			}
			if len(existing) > 0 {
				idempotentReplay = true
				respDeliveries = existing
			}
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "rule.run", "rule", rule.ID, map[string]any{
			"deliveries_created": deliveriesCreated,
			"idempotent_replay":  idempotentReplay,
			"dry_run":            in.Body.DryRun,
		})
		resp := &struct {
			Body struct {
				RuleID            string            `json:"rule_id"`
				DeliveriesCreated int               `json:"deliveries_created"`
				IdempotentReplay  bool              `json:"idempotent_replay"`
				Deliveries        []domain.Delivery `json:"deliveries"`
			}
		}{}
		resp.Body.RuleID = rule.ID
		resp.Body.DeliveriesCreated = deliveriesCreated
		resp.Body.IdempotentReplay = idempotentReplay
		resp.Body.Deliveries = sanitizeDeliveriesForAPI(respDeliveries)
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "rules-validate-cron",
		Method:      http.MethodPost,
		Path:        "/api/v1/rules/validate-cron",
		Summary:     "Validate a 5-field cron expression and return upcoming execution times",
		Tags:        []string{"Rules"},
	}, func(_ context.Context, in *struct {
		Body struct {
			CronExpression string `json:"cron_expression"`
			Timezone       string `json:"timezone,omitempty"`
		}
	}) (*struct {
		Body struct {
			Valid    bool        `json:"valid"`
			NextRuns []time.Time `json:"next_runs"`
		}
	}, error) {
		runs, err := scheduler.ValidateCron(in.Body.CronExpression, in.Body.Timezone, s.deps.Store.Clock().Now(), 5)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Valid    bool        `json:"valid"`
				NextRuns []time.Time `json:"next_runs"`
			}
		}{}
		resp.Body.Valid = true
		resp.Body.NextRuns = runs
		return resp, nil
	})
}

func (s *Server) validateRule(r *domain.Rule) error {
	if strings.TrimSpace(r.Name) == "" {
		return domain.ValidationError("rule name is required", map[string]any{"field": "name"})
	}
	if !r.TriggerKind.Valid() {
		return domain.ValidationError("invalid trigger_kind", map[string]any{"trigger_kind": string(r.TriggerKind)})
	}
	if r.Timezone == "" {
		r.Timezone = s.deps.Config.DefaultTimezone
	}
	if r.PathPattern != "" {
		if _, err := watcher.MatchRulePattern(r.PathPattern, ""); err != nil {
			return err
		}
	}
	if r.TriggerKind == domain.TriggerSchedule {
		next, err := scheduler.NextRun(r.CronExpression, r.Timezone, s.deps.Store.Clock().Now())
		if err != nil {
			return err
		}
		r.NextRunAt = &next
	}
	for _, a := range r.Actions {
		for _, ar := range a.AttachmentRules {
			if err := watcher.ValidateDatePlaceholders(ar.Pattern); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Server) registerDeliveryAndEventRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "deliveries-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/deliveries",
		Summary:     "List deliveries with pagination and filters",
		Tags:        []string{"Deliveries"},
	}, func(ctx context.Context, in *struct {
		Status    string `query:"status"`
		RuleID    string `query:"rule_id"`
		ErrorCode string `query:"error_code" maxLength:"128"`
		Q         string `query:"q"`
		Limit     int    `query:"limit"`
		Offset    int    `query:"offset"`
	}) (*struct {
		Body struct {
			Items  []domain.Delivery `json:"items"`
			Total  int               `json:"total"`
			Limit  int               `json:"limit"`
			Offset int               `json:"offset"`
		}
	}, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		items, total, err := s.deps.Store.ListDeliveriesSearch(ctx, in.Status, in.RuleID, in.Q, limit, in.Offset, in.ErrorCode)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Items  []domain.Delivery `json:"items"`
				Total  int               `json:"total"`
				Limit  int               `json:"limit"`
				Offset int               `json:"offset"`
			}
		}{}
		resp.Body.Items = sanitizeDeliveriesForAPI(items)
		resp.Body.Total = total
		resp.Body.Limit = limit
		resp.Body.Offset = in.Offset
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "deliveries-get",
		Method:      http.MethodGet,
		Path:        "/api/v1/deliveries/{id}",
		Summary:     "Inspect a delivery record and its attempt timeline",
		Tags:        []string{"Deliveries"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Delivery domain.Delivery          `json:"delivery"`
			Attempts []domain.DeliveryAttempt `json:"attempts"`
		}
	}, error) {
		d, err := s.deps.Store.GetDelivery(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		atts, err := s.deps.Store.ListDeliveryAttempts(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Delivery domain.Delivery          `json:"delivery"`
				Attempts []domain.DeliveryAttempt `json:"attempts"`
			}
		}{}
		resp.Body.Delivery = sanitizeDeliveryForAPI(d)
		resp.Body.Attempts = atts
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "deliveries-retry",
		Method:      http.MethodPost,
		Path:        "/api/v1/deliveries/{id}/retry",
		Summary:     "Re-enqueue a failed or canceled delivery",
		Tags:        []string{"Deliveries"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Retried bool `json:"retried"`
		}
	}, error) {
		ok, err := s.deps.Store.RetryDeliveryNow(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		if ok {
			if s.deps.Worker != nil {
				s.deps.Worker.Notify()
			}
			_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "delivery.retry", "delivery", in.ID, nil)
		}
		resp := &struct {
			Body struct {
				Retried bool `json:"retried"`
			}
		}{}
		resp.Body.Retried = ok
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "deliveries-cancel",
		Method:      http.MethodPost,
		Path:        "/api/v1/deliveries/{id}/cancel",
		Summary:     "Cancel a pending delivery",
		Tags:        []string{"Deliveries"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Canceled bool `json:"canceled"`
		}
	}, error) {
		ok, err := s.deps.Store.CancelDelivery(ctx, in.ID, "Canceled via API")
		if err != nil {
			return nil, mapError(err)
		}
		if ok {
			_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "delivery.cancel", "delivery", in.ID, nil)
		}
		resp := &struct {
			Body struct {
				Canceled bool `json:"canceled"`
			}
		}{}
		resp.Body.Canceled = ok
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "deliveries-reap",
		Method:      http.MethodPost,
		Path:        "/api/v1/deliveries/reap",
		Summary:     "Reclaim running deliveries with expired leases",
		Tags:        []string{"Deliveries"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Reaped int64 `json:"reaped"`
		}
	}, error) {
		n, err := s.deps.Store.ReapExpiredLeases(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		if n > 0 && s.deps.Worker != nil {
			s.deps.Worker.Notify()
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "delivery.reap", "queue", "leases", map[string]any{"reaped": n})
		resp := &struct {
			Body struct {
				Reaped int64 `json:"reaped"`
			}
		}{}
		resp.Body.Reaped = n
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "events-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/events",
		Summary:     "List observed filesystem events",
		Tags:        []string{"Events"},
	}, func(ctx context.Context, in *struct {
		OnlyUnmatched bool   `query:"only_unmatched"`
		Q             string `query:"q"`
		Limit         int    `query:"limit"`
		Offset        int    `query:"offset"`
	}) (*struct {
		Body struct {
			Items  []domain.FileEvent `json:"items"`
			Total  int                `json:"total"`
			Limit  int                `json:"limit"`
			Offset int                `json:"offset"`
		}
	}, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		items, total, err := s.deps.Store.ListFileEventsSearch(ctx, in.OnlyUnmatched, in.Q, limit, in.Offset)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Items  []domain.FileEvent `json:"items"`
				Total  int                `json:"total"`
				Limit  int                `json:"limit"`
				Offset int                `json:"offset"`
			}
		}{}
		resp.Body.Items = items
		resp.Body.Total = total
		resp.Body.Limit = limit
		resp.Body.Offset = in.Offset
		return resp, nil
	})
}
