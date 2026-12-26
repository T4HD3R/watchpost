package api

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/channels/im"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/notify"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

func (s *Server) registerExtraRoutes() {
	s.registerWatchSourceExtras()
	s.registerChannelExtras()
	s.registerTemplateExtras()
	s.registerRuleExtras()
	s.registerNotificationSettingsRoutes()
	s.registerFormatStudioRoutes()
	s.registerExportImportRoutes()
}

// ---------------------------------------------------------------------------
// WatchSource Update & Duplicate
// ---------------------------------------------------------------------------

func (s *Server) registerWatchSourceExtras() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "watch-sources-update",
		Method:      http.MethodPut,
		Path:        "/api/v1/watch-sources/{id}",
		Summary:     "Update a watched directory source",
		Tags:        []string{"Watch Sources"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Name          string   `json:"name" minLength:"1"`
			Path          string   `json:"path" minLength:"1"`
			Recursive     bool     `json:"recursive,omitempty"`
			IncludeGlobs  []string `json:"include_globs,omitempty"`
			ExcludeGlobs  []string `json:"exclude_globs,omitempty"`
			Events        []string `json:"events,omitempty"`
			IgnoreHidden  bool     `json:"ignore_hidden,omitempty"`
			SettleSeconds int      `json:"settle_seconds,omitempty"`
			Enabled       bool     `json:"enabled,omitempty"`
		}
	}) (*struct {
		Body domain.WatchSource
	}, error) {
		safePath, err := s.deps.Sandbox.Resolve(in.Body.Path)
		if err != nil {
			return nil, mapError(err)
		}
		updated, err := s.deps.Store.UpdateWatchSource(ctx, domain.WatchSource{
			ID:            in.ID,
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
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "watch_source.update", "watch_source", updated.ID, map[string]any{"name": updated.Name})
		return &struct{ Body domain.WatchSource }{Body: updated}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "watch-sources-duplicate",
		Method:      http.MethodPost,
		Path:        "/api/v1/watch-sources/{id}/duplicate",
		Summary:     "Duplicate a watch source (created disabled by default)",
		Tags:        []string{"Watch Sources"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Name string `json:"name,omitempty"`
		}
	}) (*struct {
		Body domain.WatchSource
	}, error) {
		orig, err := s.deps.Store.GetWatchSource(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		dup := orig
		dup.ID = ""
		dup.Enabled = false
		dup.Name = strings.TrimSpace(in.Body.Name)
		if dup.Name == "" {
			dup.Name = uniqueCopyName(orig.Name)
		}
		created, err := s.deps.Store.CreateWatchSource(ctx, dup)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body domain.WatchSource }{Body: created}, nil
	})
}

// ---------------------------------------------------------------------------
// Channel Duplicate
// ---------------------------------------------------------------------------

func (s *Server) registerChannelExtras() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "channels-duplicate",
		Method:      http.MethodPost,
		Path:        "/api/v1/channels/{id}/duplicate",
		Summary:     "Duplicate an outbound channel including encrypted credentials (disabled, non-default)",
		Tags:        []string{"Channels"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Name string `json:"name,omitempty"`
		}
	}) (*struct {
		Body domain.Channel
	}, error) {
		orig, err := s.deps.Store.GetChannel(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		dup := domain.Channel{
			Name:               strings.TrimSpace(in.Body.Name),
			Category:           orig.Category,
			Driver:             orig.Driver,
			Enabled:            false,
			IsDefault:          false,
			Config:             maps.Clone(orig.Config),
			RateLimitPerMinute: orig.RateLimitPerMinute,
		}
		if dup.Name == "" {
			dup.Name = uniqueCopyName(orig.Name)
		}
		created, err := s.deps.Store.CreateChannel(ctx, dup)
		if err != nil {
			return nil, mapError(err)
		}
		created.Config = security.RedactConfig(created.Config, s.deps.Registry.SecretFields(created.Driver))
		return &struct{ Body domain.Channel }{Body: created}, nil
	})
}

// ---------------------------------------------------------------------------
// Template Delete, Duplicate, Revisions & Rollback
// ---------------------------------------------------------------------------

func (s *Server) registerTemplateExtras() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "templates-delete",
		Method:      http.MethodDelete,
		Path:        "/api/v1/templates/{id}",
		Summary:     "Delete a non-builtin content template",
		Tags:        []string{"Templates"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Deleted bool `json:"deleted"`
		}
	}, error) {
		tpl, err := s.deps.Store.GetTemplate(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		if tpl.IsBuiltin {
			return nil, mapError(domain.ConflictError("builtin templates cannot be deleted; duplicate and customize instead", nil))
		}
		if err := s.deps.Store.DeleteTemplate(ctx, in.ID); err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "template.delete", "template", in.ID, map[string]any{
			"key":  tpl.Key,
			"name": tpl.Name,
		})
		resp := &struct {
			Body struct {
				Deleted bool `json:"deleted"`
			}
		}{}
		resp.Body.Deleted = true
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "templates-duplicate",
		Method:      http.MethodPost,
		Path:        "/api/v1/templates/{id}/duplicate",
		Summary:     "Duplicate a content template as a new editable custom template",
		Tags:        []string{"Templates"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Name string `json:"name,omitempty"`
			Key  string `json:"key,omitempty"`
		}
	}) (*struct {
		Body domain.ContentTemplate
	}, error) {
		orig, err := s.deps.Store.GetTemplate(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		p := principalFromCtx(ctx)
		dup := orig
		dup.ID = ""
		dup.IsBuiltin = false
		dup.Version = 1
		dup.Name = strings.TrimSpace(in.Body.Name)
		if dup.Name == "" {
			dup.Name = uniqueCopyName(orig.Name)
		}
		dup.Key = strings.TrimSpace(in.Body.Key)
		if dup.Key == "" {
			shortID := strings.TrimPrefix(domain.NewID("c"), "c_")
			if len(shortID) > 6 {
				shortID = shortID[:6]
			}
			dup.Key = orig.Key + "-copy-" + shortID
		}
		created, err := s.deps.Store.CreateTemplate(ctx, dup, p.Username)
		if err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, p.Username, "template.create", "template", created.ID, map[string]any{
			"key":             created.Key,
			"name":            created.Name,
			"duplicated_from": orig.ID,
		})
		return &struct{ Body domain.ContentTemplate }{Body: created}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "templates-revisions-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/templates/{id}/revisions",
		Summary:     "List historical revisions of a content template",
		Tags:        []string{"Templates"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Items []domain.TemplateRevision `json:"items"`
		}
	}, error) {
		items, err := s.deps.Store.ListTemplateRevisions(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Items []domain.TemplateRevision `json:"items"`
			}
		}{}
		resp.Body.Items = items
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "templates-rollback",
		Method:      http.MethodPost,
		Path:        "/api/v1/templates/{id}/rollback",
		Summary:     "Roll back a content template to a previous revision version",
		Tags:        []string{"Templates"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Version int `json:"version" minimum:"1"`
		}
	}) (*struct {
		Body domain.ContentTemplate
	}, error) {
		p := principalFromCtx(ctx)
		restored, err := s.deps.Store.RollbackTemplate(ctx, in.ID, in.Body.Version, p.Username)
		if err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, p.Username, "template.rollback", "template", restored.ID, map[string]any{
			"key":            restored.Key,
			"target_version": in.Body.Version,
			"new_version":    restored.Version,
		})
		return &struct{ Body domain.ContentTemplate }{Body: restored}, nil
	})
}

// ---------------------------------------------------------------------------
// Rule Duplicate
// ---------------------------------------------------------------------------

func (s *Server) registerRuleExtras() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "rules-duplicate",
		Method:      http.MethodPost,
		Path:        "/api/v1/rules/{id}/duplicate",
		Summary:     "Duplicate a delivery rule and all its fan-out actions (created disabled)",
		Tags:        []string{"Rules"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Name string `json:"name,omitempty"`
		}
	}) (*struct {
		Body domain.Rule
	}, error) {
		orig, err := s.deps.Store.GetRule(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		dup := orig
		dup.ID = ""
		dup.Enabled = false
		dup.AutoPausedAt = nil
		dup.AutoPauseReason = ""
		dup.ConsecutiveFailures = 0
		dup.TotalDeliveries = 0
		dup.LastRunAt = nil
		dup.Name = strings.TrimSpace(in.Body.Name)
		if dup.Name == "" {
			dup.Name = uniqueCopyName(orig.Name)
		}
		dup.Actions = make([]domain.RuleAction, len(orig.Actions))
		for i, act := range orig.Actions {
			act.ID = ""
			act.RuleID = ""
			act.TargetConfig = maps.Clone(act.TargetConfig)
			dup.Actions[i] = act
		}
		if err := s.validateRule(&dup); err != nil {
			return nil, mapError(err)
		}
		created, err := s.deps.Store.CreateRule(ctx, dup)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body domain.Rule }{Body: created}, nil
	})
}

// ---------------------------------------------------------------------------
// Bypass Status Notification Settings
// ---------------------------------------------------------------------------

func (s *Server) registerNotificationSettingsRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "settings-notifications-get",
		Method:      http.MethodGet,
		Path:        "/api/v1/settings/notifications",
		Summary:     "Get bypass status notification settings",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body domain.NotificationSettings
	}, error) {
		if s.deps.Notify == nil {
			return &struct{ Body domain.NotificationSettings }{Body: notify.DefaultSettings()}, nil
		}
		cfg, err := s.deps.Notify.GetSettings(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body domain.NotificationSettings }{Body: cfg}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "settings-notifications-put",
		Method:      http.MethodPut,
		Path:        "/api/v1/settings/notifications",
		Summary:     "Update bypass status notification settings",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, in *struct {
		Body domain.NotificationSettings
	}) (*struct {
		Body domain.NotificationSettings
	}, error) {
		if s.deps.Notify == nil {
			return nil, mapError(domain.ValidationError("notification service is not configured", nil))
		}
		for _, chID := range in.Body.ChannelIDs {
			if _, err := s.deps.Store.GetChannel(ctx, chID); err != nil {
				return nil, mapError(domain.ValidationError("notification channel does not exist", map[string]any{"channel_id": chID}))
			}
		}
		saved, err := s.deps.Notify.SaveSettings(ctx, in.Body)
		if err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "settings.notifications.update", "settings", "notifications", map[string]any{"enabled": saved.Enabled})
		return &struct{ Body domain.NotificationSettings }{Body: saved}, nil
	})
}

// ---------------------------------------------------------------------------
// Cross-Channel Format Studio Preview
// ---------------------------------------------------------------------------

func (s *Server) registerFormatStudioRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "composer-summary-fields",
		Method:      http.MethodGet,
		Path:        "/api/v1/composer/summary-fields",
		Summary:     "List available structured summary fields for IM channels",
		Tags:        []string{"Templates"},
	}, func(_ context.Context, in *struct {
		Locale string `query:"locale"`
	}) (*struct {
		Body struct {
			Fields   []composer.SummaryFieldOption `json:"fields"`
			Defaults []string                      `json:"defaults"`
		}
	}, error) {
		resp := &struct {
			Body struct {
				Fields   []composer.SummaryFieldOption `json:"fields"`
				Defaults []string                      `json:"defaults"`
			}
		}{}
		resp.Body.Fields = composer.SummaryFieldCatalogForLocale(in.Locale)
		resp.Body.Defaults = composer.DefaultSummaryFields
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "composer-preview",
		Method:      http.MethodPost,
		Path:        "/api/v1/composer/preview",
		Summary:     "Preview formatted IM, Webhook, or S3 payloads without sending",
		Tags:        []string{"Templates"},
	}, func(_ context.Context, in *struct {
		Body struct {
			Driver        domain.ChannelDriver      `json:"driver"`
			FormatMode    domain.TemplateMode       `json:"format_mode,omitempty"`
			Subject       string                    `json:"subject,omitempty"`
			SummaryFields []string                  `json:"summary_fields,omitempty"`
			MarkdownTpl   string                    `json:"markdown_template,omitempty"`
			RawJSONTpl    string                    `json:"raw_json_template,omitempty"`
			KeyTemplate   string                    `json:"key_template,omitempty"`
			Prefix        string                    `json:"prefix,omitempty"`
			TargetConfig  map[string]any            `json:"target_config,omitempty"`
			Variables     map[string]any            `json:"variables,omitempty"`
			File          *domain.FileContext       `json:"file,omitempty"`
			Attachments   []domain.AttachmentRecord `json:"attachments,omitempty"`
			Timezone      string                    `json:"timezone,omitempty"`
			Locale        string                    `json:"locale,omitempty"`
		}
	}) (*struct {
		Body struct {
			Driver          domain.ChannelDriver `json:"driver"`
			AdaptedMarkdown string               `json:"adapted_markdown,omitempty"`
			Payload         any                  `json:"payload,omitempty"`
			S3Keys          []string             `json:"s3_keys,omitempty"`
		}
	}, error) {
		const maxPreviewAttachments = 100
		if len(in.Body.Attachments) > maxPreviewAttachments {
			return nil, mapError(domain.ValidationError("too many attachments in preview request", map[string]any{"max": maxPreviewAttachments}))
		}
		now := s.deps.Store.Clock().Now()
		tz := in.Body.Timezone
		if tz == "" {
			tz = s.deps.Config.DefaultTimezone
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
				SHA256:       "a3f1b2c4d5e6f708192a3b4c5d6e7f80",
				ModTime:      now,
				Event:        "created",
			}
		}
		atts := make([]domain.AttachmentRecord, len(in.Body.Attachments))
		copy(atts, in.Body.Attachments)
		if len(atts) == 0 {
			atts = []domain.AttachmentRecord{{
				SourceName:    fileCtx.Name,
				DeliveredName: "Sales-Report-20261123.csv",
				Size:          fileCtx.Size,
				ContentType:   "text/csv",
			}}
		}

		targetCfg := maps.Clone(in.Body.TargetConfig)
		if targetCfg == nil {
			targetCfg = map[string]any{}
		}
		if in.Body.FormatMode != "" {
			targetCfg["format_mode"] = string(in.Body.FormatMode)
		}
		if len(in.Body.SummaryFields) > 0 {
			targetCfg["summary_fields"] = in.Body.SummaryFields
		}
		if in.Body.MarkdownTpl != "" {
			targetCfg["markdown_template"] = in.Body.MarkdownTpl
		}
		if in.Body.RawJSONTpl != "" {
			targetCfg["raw_json_template"] = in.Body.RawJSONTpl
		}
		if strings.TrimSpace(in.Body.Locale) != "" {
			targetCfg["locale"] = composer.NormalizeLocale(in.Body.Locale)
		}

		// Populate a sample download_url for IM structured preview when download_url is selected
		// and sample attachments do not already specify one.
		if in.Body.Driver.Category() == domain.CategoryIM && len(atts) > 0 && previewNeedsSampleDownloadURL(targetCfg, atts) {
			atts[0].DownloadURL = "https://watchpost.local/d/wpd_preview"
		}

		plan := domain.DeliveryPlan{
			SchemaVersion:   1,
			RuleID:          "rul_preview",
			RuleName:        "Sample Delivery Rule",
			ActionID:        "act_preview",
			ActionName:      "Preview Action",
			TriggerKind:     domain.TriggerFileChange,
			Timezone:        tz,
			ChannelDriver:   in.Body.Driver,
			ChannelCategory: in.Body.Driver.Category(),
			TargetConfig:    targetCfg,
			Variables:       in.Body.Variables,
			File:            fileCtx,
			PlannedAt:       now,
		}
		detailURL := "https://watchpost.local/deliveries/dlv_preview"
		renderCtx := composer.BuildContext(plan, "dlv_preview", 1, atts, now, detailURL, composer.DefaultBrand())

		resp := &struct {
			Body struct {
				Driver          domain.ChannelDriver `json:"driver"`
				AdaptedMarkdown string               `json:"adapted_markdown,omitempty"`
				Payload         any                  `json:"payload,omitempty"`
				S3Keys          []string             `json:"s3_keys,omitempty"`
			}
		}{}
		resp.Body.Driver = in.Body.Driver

		switch in.Body.Driver {
		case domain.DriverS3:
			keys := make([]string, 0, len(atts))
			for i := range atts {
				k, err := composer.RenderS3Key(in.Body.KeyTemplate, renderCtx, &atts[i], in.Body.Prefix, now, tz)
				if err != nil {
					return nil, mapError(err)
				}
				keys = append(keys, k)
			}
			resp.Body.S3Keys = keys
			return resp, nil

		case domain.DriverWebhook:
			if in.Body.FormatMode == domain.TemplateModeRawJSON || in.Body.RawJSONTpl != "" {
				rendered, err := composer.RenderRawJSON(in.Body.RawJSONTpl, renderCtx)
				if err != nil {
					return nil, mapError(err)
				}
				var obj any
				_ = json.Unmarshal([]byte(rendered), &obj)
				resp.Body.Payload = obj
				return resp, nil
			}
			// Strip host absolute paths from webhook envelope preview.
			safeFile := map[string]any{
				"relative_path": fileCtx.RelativePath,
				"name":          fileCtx.Name,
				"stem":          fileCtx.Stem,
				"ext":           fileCtx.Ext,
				"size":          fileCtx.Size,
				"size_human":    fileCtx.SizeHuman,
				"sha256":        fileCtx.SHA256,
				"mod_time":      fileCtx.ModTime.UTC().Format(time.RFC3339),
				"event":         fileCtx.Event,
			}
			safeAtts := make([]map[string]any, 0, len(atts))
			for _, a := range atts {
				item := map[string]any{
					"source_name":    a.SourceName,
					"delivered_name": a.DeliveredName,
					"size":           a.Size,
					"sha256":         a.SHA256,
					"content_type":   a.ContentType,
				}
				if a.DownloadURL != "" {
					item["download_url"] = a.DownloadURL
				}
				safeAtts = append(safeAtts, item)
			}
			resp.Body.Payload = map[string]any{
				"schema_version": 1,
				"event":          "delivery.dispatched",
				"timestamp":      now.UTC().Format(time.RFC3339),
				"rule":           map[string]any{"id": plan.RuleID, "name": plan.RuleName, "trigger_kind": string(plan.TriggerKind)},
				"file":           safeFile,
				"attachments":    safeAtts,
				"variables":      plan.Variables,
			}
			return resp, nil

		case domain.DriverSlack, domain.DriverDiscord, domain.DriverTelegram, domain.DriverDingTalk, domain.DriverFeishu:
			subj, err := composer.RenderString(in.Body.Subject, renderCtx)
			if err != nil {
				return nil, mapError(err)
			}
			sendReq := channels.SendRequest{
				Delivery:      domain.Delivery{ID: "dlv_preview", Plan: plan},
				AttemptNumber: 1,
				Rendered:      composer.RenderOutput{Subject: strings.TrimSpace(subj)},
				Attachments:   atts,
				DetailURL:     detailURL,
			}
			payload, previewText, err := im.BuildPreviewPayload(in.Body.Driver, sendReq, now)
			if err != nil {
				return nil, mapError(err)
			}
			resp.Body.Payload = payload
			resp.Body.AdaptedMarkdown = previewText
			return resp, nil

		default:
			return nil, mapError(domain.ValidationError("unsupported driver for format studio preview", map[string]any{"driver": string(in.Body.Driver)}))
		}
	})
}

// ---------------------------------------------------------------------------
// Portable Configuration Export & Import
// ---------------------------------------------------------------------------

// ExportBundle is a portable, secret-redacted configuration snapshot for backup or migration.
type ExportBundle struct {
	SchemaVersion int                      `json:"schema_version,omitempty"`
	Version       string                   `json:"version,omitempty"`
	ExportedAt    time.Time                `json:"exported_at,omitempty"`
	WatchSources  []domain.WatchSource     `json:"watch_sources,omitempty"`
	Channels      []domain.Channel         `json:"channels,omitempty"`
	Templates     []domain.ContentTemplate `json:"templates,omitempty"`
	Rules         []ExportRule             `json:"rules,omitempty"`
	Settings      ExportSettings           `json:"settings,omitempty"`
}

type ExportRule struct {
	Name               string             `json:"name"`
	Description        string             `json:"description,omitempty"`
	Enabled            bool               `json:"enabled,omitempty"`
	TriggerKind        domain.TriggerKind `json:"trigger_kind"`
	WatchSourceName    string             `json:"watch_source_name,omitempty"`
	PathPattern        string             `json:"path_pattern,omitempty"`
	CronExpression     string             `json:"cron_expression,omitempty"`
	Timezone           string             `json:"timezone,omitempty"`
	Variables          map[string]any     `json:"variables,omitempty"`
	Priority           int                `json:"priority,omitempty"`
	AutoPauseEnabled   bool               `json:"auto_pause_enabled,omitempty"`
	AutoPauseThreshold int                `json:"auto_pause_threshold,omitempty"`
	Actions            []ExportRuleAction `json:"actions,omitempty"`
}

type ExportRuleAction struct {
	Position            int                     `json:"position,omitempty"`
	Name                string                  `json:"name,omitempty"`
	Enabled             bool                    `json:"enabled,omitempty"`
	ChannelName         string                  `json:"channel_name"`
	FallbackChannelName string                  `json:"fallback_channel_name,omitempty"`
	TemplateKey         string                  `json:"template_key,omitempty"`
	TargetConfig        map[string]any          `json:"target_config,omitempty"`
	AttachmentRules     []domain.AttachmentRule `json:"attachment_rules,omitempty"`
	RetryPolicy         *domain.RetryPolicy     `json:"retry_policy,omitempty"`
}

type ExportSettings struct {
	Branding      map[string]any               `json:"branding,omitempty"`
	Notifications *domain.NotificationSettings `json:"notifications,omitempty"`
}

type ImportSummary struct {
	DryRun   bool           `json:"dry_run"`
	Created  map[string]int `json:"created"`
	Updated  map[string]int `json:"updated"`
	Skipped  map[string]int `json:"skipped"`
	Warnings []string       `json:"warnings,omitempty"`
}

func (s *Server) registerExportImportRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "settings-export",
		Method:      http.MethodGet,
		Path:        "/api/v1/settings/export",
		Summary:     "Export portable Watchpost configuration bundle (secrets are redacted)",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body ExportBundle
	}, error) {
		return s.readExport(ctx, true)
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "settings-import",
		Method:      http.MethodPost,
		Path:        "/api/v1/settings/import",
		Summary:     "Import Watchpost configuration bundle with name-based remapping and optional dry-run",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			DryRun bool         `json:"dry_run,omitempty"`
			Bundle ExportBundle `json:"bundle"`
		}
	}) (*struct {
		Body ImportSummary
	}, error) {
		summary, err := s.applyImportBundle(ctx, in.Body.Bundle, in.Body.DryRun, principalFromCtx(ctx).Username)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body ImportSummary }{Body: summary}, nil
	})
}

func (s *Server) readExport(ctx context.Context, includeSettings bool) (*struct{ Body ExportBundle }, error) {
	sources, err := s.deps.Store.ListWatchSources(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	chs, err := s.deps.Store.ListChannels(ctx, "")
	if err != nil {
		return nil, mapError(err)
	}
	tpls, err := s.deps.Store.ListTemplates(ctx, "")
	if err != nil {
		return nil, mapError(err)
	}
	rules, err := s.deps.Store.ListRules(ctx, "", false)
	if err != nil {
		return nil, mapError(err)
	}

	wsNameByID := make(map[string]string, len(sources))
	for _, src := range sources {
		wsNameByID[src.ID] = src.Name
	}
	chNameByID := make(map[string]string, len(chs))
	for i := range chs {
		chNameByID[chs[i].ID] = chs[i].Name
		chs[i].Config = security.RedactConfig(chs[i].Config, s.deps.Registry.SecretFields(chs[i].Driver))
	}
	tplKeyByID := make(map[string]string, len(tpls))
	exportedTpls := make([]domain.ContentTemplate, 0, len(tpls))
	for _, t := range tpls {
		tplKeyByID[t.ID] = t.Key
		// Export all custom templates plus any builtin template modified by operators.
		if !t.IsBuiltin || t.Version > 1 {
			exportedTpls = append(exportedTpls, t)
		}
	}

	exportedRules := make([]ExportRule, 0, len(rules))
	for _, r := range rules {
		er := ExportRule{
			Name:               r.Name,
			Description:        r.Description,
			Enabled:            r.Enabled,
			TriggerKind:        r.TriggerKind,
			PathPattern:        r.PathPattern,
			CronExpression:     r.CronExpression,
			Timezone:           r.Timezone,
			Variables:          r.Variables,
			Priority:           r.Priority,
			AutoPauseEnabled:   r.AutoPauseEnabled,
			AutoPauseThreshold: r.AutoPauseThreshold,
			Actions:            make([]ExportRuleAction, 0, len(r.Actions)),
		}
		if r.WatchSourceID != nil {
			er.WatchSourceName = wsNameByID[*r.WatchSourceID]
		}
		for _, a := range r.Actions {
			ea := ExportRuleAction{
				Position:        a.Position,
				Name:            a.Name,
				Enabled:         a.Enabled,
				ChannelName:     chNameByID[a.ChannelID],
				TargetConfig:    a.TargetConfig,
				AttachmentRules: a.AttachmentRules,
				RetryPolicy:     a.RetryPolicy,
			}
			if a.FallbackChannelID != nil {
				ea.FallbackChannelName = chNameByID[*a.FallbackChannelID]
			}
			if a.TemplateID != nil {
				ea.TemplateKey = tplKeyByID[*a.TemplateID]
			}
			er.Actions = append(er.Actions, ea)
		}
		exportedRules = append(exportedRules, er)
	}

	var settings ExportSettings
	if includeSettings {
		if brand, ok, err := s.deps.Store.GetAppSetting(ctx, "brand"); err == nil && ok {
			settings.Branding = brand
		}
		if s.deps.Notify != nil {
			if nCfg, err := s.deps.Notify.GetSettings(ctx); err == nil {
				settings.Notifications = &nCfg
			}
		}

		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "settings.export", "settings", "bundle", map[string]any{
			"watch_sources": len(sources),
			"channels":      len(chs),
			"templates":     len(exportedTpls),
			"rules":         len(exportedRules),
		})

	}
	return &struct{ Body ExportBundle }{
		Body: ExportBundle{
			SchemaVersion: 1,
			Version:       s.deps.Version,
			ExportedAt:    s.deps.Store.Clock().Now(),
			WatchSources:  sources,
			Channels:      chs,
			Templates:     exportedTpls,
			Rules:         exportedRules,
			Settings:      settings,
		},
	}, nil
}
func (s *Server) applyImportBundle(ctx context.Context, bundle ExportBundle, dryRun bool, actor string) (ImportSummary, error) {
	return s.applyImportBundleGuard(ctx, bundle, dryRun, actor, nil)
}
func (s *Server) applyImportBundleGuard(ctx context.Context, bundle ExportBundle, dryRun bool, actor string, revision *int64) (ImportSummary, error) {
	if bundle.SchemaVersion != 0 && bundle.SchemaVersion != 1 {
		return ImportSummary{}, domain.ValidationError("unsupported export bundle schema_version", map[string]any{"schema_version": bundle.SchemaVersion})
	}
	res := ImportSummary{
		DryRun:  dryRun,
		Created: map[string]int{"watch_sources": 0, "channels": 0, "templates": 0, "rules": 0},
		Updated: map[string]int{"watch_sources": 0, "channels": 0, "templates": 0, "rules": 0},
		Skipped: map[string]int{"watch_sources": 0, "channels": 0, "templates": 0, "rules": 0},
	}

	wsIDByName := map[string]string{}
	chByName := map[string]domain.Channel{}
	tplIDByKey := map[string]string{}
	ruleIDByName := map[string]string{}

	if list, err := s.deps.Store.ListWatchSources(ctx); err == nil {
		for _, item := range list {
			wsIDByName[item.Name] = item.ID
		}
	}
	if list, err := s.deps.Store.ListChannels(ctx, ""); err == nil {
		for _, item := range list {
			chByName[item.Name] = item
		}
	}
	if list, err := s.deps.Store.ListTemplates(ctx, ""); err == nil {
		for _, item := range list {
			tplIDByKey[item.Key] = item.ID
		}
	}
	if list, err := s.deps.Store.ListRules(ctx, "", false); err == nil {
		for _, item := range list {
			ruleIDByName[item.Name] = item.ID
		}
	}

	var txReq store.ImportTxRequest
	txReq.ExpectedRevision = revision

	// 1. Validate watch sources against PathSandbox before touching SQLite.
	for _, src := range bundle.WatchSources {
		safePath, err := s.deps.Sandbox.Resolve(src.Path)
		if err != nil {
			return res, err
		}
		src.Path = safePath
		if _, exists := wsIDByName[src.Name]; exists {
			res.Updated["watch_sources"]++
		} else {
			res.Created["watch_sources"]++
			wsIDByName[src.Name] = "import_" + src.Name
		}
		txReq.WatchSources = append(txReq.WatchSources, src)
	}

	// 2. Validate channels with drv.ValidateConfig and prepare encrypted configs.
	for _, ch := range bundle.Channels {
		drv, ok := s.deps.Registry.Get(ch.Driver)
		if !ok {
			res.Skipped["channels"]++
			res.Warnings = append(res.Warnings, fmt.Sprintf("skipped channel %q with unsupported driver %q", ch.Name, ch.Driver))
			continue
		}
		ch.Category = drv.Category()
		if existing, exists := chByName[ch.Name]; exists {
			encCfg, err := s.deps.Cipher.EncryptConfig(ch.Config, drv.SecretFields(), existing.Config)
			if err != nil {
				return res, err
			}
			decForValidation, err := s.deps.Cipher.DecryptConfig(encCfg, drv.SecretFields())
			if err != nil {
				return res, err
			}
			if err := drv.ValidateConfig(decForValidation); err != nil {
				return res, err
			}
			ch.Config = encCfg
			res.Updated["channels"]++
		} else {
			hasRedacted := false
			cfgForValidation := maps.Clone(ch.Config)
			if cfgForValidation == nil {
				cfgForValidation = map[string]any{}
			}
			for _, sf := range drv.SecretFields() {
				if v, ok := ch.Config[sf].(string); ok && v == security.RedactedMask {
					hasRedacted = true
					if sf == "url" || strings.HasSuffix(sf, "_url") {
						cfgForValidation[sf] = "https://redacted.invalid"
					}
				}
			}
			if err := drv.ValidateConfig(cfgForValidation); err != nil {
				return res, err
			}
			if hasRedacted {
				ch.Enabled = false
				res.Warnings = append(res.Warnings, fmt.Sprintf("channel %q imported disabled because exported secrets were redacted; enter credentials to enable", ch.Name))
			}
			encCfg, err := s.deps.Cipher.EncryptConfig(ch.Config, drv.SecretFields(), nil)
			if err != nil {
				return res, err
			}
			ch.Config = encCfg
			res.Created["channels"]++
			chByName[ch.Name] = ch
		}
		txReq.Channels = append(txReq.Channels, ch)
	}

	// 3. Validate templates (preserving format_config and modified builtins).
	for _, tpl := range bundle.Templates {
		if strings.TrimSpace(tpl.Key) == "" || strings.TrimSpace(tpl.Name) == "" {
			return res, domain.ValidationError("imported template requires name and key", map[string]any{"field": "templates"})
		}
		if !tpl.Category.Valid() || !tpl.Mode.Valid() {
			return res, domain.ValidationError("imported template has invalid category or mode", map[string]any{"key": tpl.Key})
		}
		if _, exists := tplIDByKey[tpl.Key]; exists {
			res.Updated["templates"]++
		} else {
			res.Created["templates"]++
			tplIDByKey[tpl.Key] = "import_" + tpl.Key
		}
		txReq.Templates = append(txReq.Templates, tpl)
	}

	// 4. Validate rules and action references upfront.
	for _, er := range bundle.Rules {
		rule := domain.Rule{
			Name:               er.Name,
			Description:        er.Description,
			Enabled:            er.Enabled,
			TriggerKind:        er.TriggerKind,
			PathPattern:        er.PathPattern,
			CronExpression:     er.CronExpression,
			Timezone:           er.Timezone,
			Variables:          er.Variables,
			Priority:           er.Priority,
			AutoPauseEnabled:   er.AutoPauseEnabled,
			AutoPauseThreshold: er.AutoPauseThreshold,
		}
		if er.WatchSourceName != "" {
			if _, ok := wsIDByName[er.WatchSourceName]; !ok {
				res.Warnings = append(res.Warnings, fmt.Sprintf("rule %q references unknown watch source %q", er.Name, er.WatchSourceName))
			}
		}
		actionSpecs := make([]store.ImportActionSpec, 0, len(er.Actions))
		for _, ea := range er.Actions {
			if _, ok := chByName[ea.ChannelName]; !ok {
				return res, domain.ValidationError("rule action references unknown channel", map[string]any{"rule": er.Name, "channel_name": ea.ChannelName})
			}
			act := domain.RuleAction{
				Position:        ea.Position,
				Name:            ea.Name,
				Enabled:         ea.Enabled,
				TargetConfig:    ea.TargetConfig,
				AttachmentRules: ea.AttachmentRules,
				RetryPolicy:     ea.RetryPolicy,
			}
			rule.Actions = append(rule.Actions, act)
			actionSpecs = append(actionSpecs, store.ImportActionSpec{
				Action:              act,
				ChannelName:         ea.ChannelName,
				FallbackChannelName: ea.FallbackChannelName,
				TemplateKey:         ea.TemplateKey,
			})
		}
		if err := s.validateRule(&rule); err != nil {
			return res, err
		}
		if _, exists := ruleIDByName[rule.Name]; exists {
			res.Updated["rules"]++
		} else {
			res.Created["rules"]++
			ruleIDByName[rule.Name] = "import_" + rule.Name
		}
		txReq.Rules = append(txReq.Rules, store.ImportRuleSpec{
			Rule:            rule,
			WatchSourceName: er.WatchSourceName,
			Actions:         actionSpecs,
		})
	}

	if dryRun {
		return res, nil
	}

	// 5. Prepare app settings for the same atomic transaction.
	txReq.AppSettings = make(map[string]map[string]any)
	if len(bundle.Settings.Branding) > 0 {
		txReq.AppSettings["brand"] = bundle.Settings.Branding
	}

	txRes, err := s.deps.Store.RunImportTx(ctx, actor, txReq)
	if err != nil {
		return res, err
	}
	res.Created = txRes.Created
	res.Updated = txRes.Updated

	if bundle.Settings.Notifications != nil && s.deps.Notify != nil {
		_, _ = s.deps.Notify.SaveSettings(ctx, *bundle.Settings.Notifications)
	}
	if s.deps.Watcher != nil {
		s.deps.Watcher.RequestReload()
	}
	_ = s.deps.Store.RecordAudit(ctx, actor, "settings.import", "settings", "bundle", map[string]any{
		"created": res.Created,
		"updated": res.Updated,
		"skipped": res.Skipped,
	})
	return res, nil
}

func previewNeedsSampleDownloadURL(targetCfg map[string]any, atts []domain.AttachmentRecord) bool {
	for _, a := range atts {
		if strings.TrimSpace(a.DownloadURL) != "" {
			return false
		}
	}
	fields := composer.ExtractSummaryFields(targetCfg)
	for _, f := range fields {
		if composer.NormalizeSummaryFieldKey(f) == "download_url" {
			return true
		}
	}
	return false
}

func uniqueCopyName(base string) string {
	shortID := strings.TrimPrefix(domain.NewID("c"), "c_")
	if len(shortID) > 4 {
		shortID = shortID[:4]
	}
	return fmt.Sprintf("%s (Copy %s)", base, shortID)
}
