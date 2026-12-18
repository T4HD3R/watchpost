package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/T4HD3R/watchpost/internal/auth"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

func redactOIDCProvider(p domain.OIDCProvider) domain.OIDCProvider {
	if p.ClientSecret != "" {
		p.ClientSecret = security.RedactedMask
	}
	return p
}

func (s *Server) registerOIDCRoutes() {
	// Public: list enabled OIDC login buttons (safe minimal fields only).
	huma.Register(s.huma, huma.Operation{
		OperationID: "auth-oidc-providers-public",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/oidc/providers",
		Summary:     "List enabled OIDC login providers for sign-in screen",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Items []struct {
				ID   string `json:"id"`
				Slug string `json:"slug"`
				Name string `json:"name"`
			} `json:"items"`
		}
	}, error) {
		list, err := s.deps.Store.ListOIDCProviders(ctx, true)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Items []struct {
					ID   string `json:"id"`
					Slug string `json:"slug"`
					Name string `json:"name"`
				} `json:"items"`
			}
		}{}
		resp.Body.Items = make([]struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
			Name string `json:"name"`
		}, 0, len(list))
		for _, p := range list {
			resp.Body.Items = append(resp.Body.Items, struct {
				ID   string `json:"id"`
				Slug string `json:"slug"`
				Name string `json:"name"`
			}{ID: p.ID, Slug: p.Slug, Name: p.Name})
		}
		return resp, nil
	})

	// Public: initiate PKCE S256 + HMAC-signed state flow.
	huma.Register(s.huma, huma.Operation{
		OperationID: "auth-oidc-start",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/oidc/{slug}/start",
		Summary:     "Start OIDC/OAuth2 PKCE login flow",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *struct {
		Slug        string `path:"slug"`
		RedirectURI string `query:"redirect_uri" required:"true"`
		ReturnTo    string `query:"return_to"`
	}) (*struct {
		Body auth.StartResult
	}, error) {
		if s.deps.OIDC == nil {
			return nil, mapError(domain.ValidationError("OIDC service is not configured", nil))
		}
		res, err := s.deps.OIDC.StartLogin(ctx, in.Slug, in.RedirectURI, in.ReturnTo)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body auth.StartResult }{Body: res}, nil
	})

	// Public: complete OIDC callback with authorization code & HMAC state.
	huma.Register(s.huma, huma.Operation{
		OperationID: "auth-oidc-callback",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/oidc/{slug}/callback",
		Summary:     "Complete OIDC/OAuth2 callback and issue Watchpost session",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *struct {
		Slug      string `path:"slug"`
		UserAgent string `header:"User-Agent"`
		Body      struct {
			Code        string `json:"code" minLength:"1"`
			State       string `json:"state" minLength:"1"`
			RedirectURI string `json:"redirect_uri,omitempty"`
		}
	}) (*struct {
		Body auth.CallbackResult
	}, error) {
		if s.deps.OIDC == nil {
			return nil, mapError(domain.ValidationError("OIDC service is not configured", nil))
		}
		clientIP := clientIPFromCtx(ctx)
		res, err := s.deps.OIDC.CompleteCallback(ctx, in.Slug, in.Body.Code, in.Body.State, in.Body.RedirectURI, clientIP, in.UserAgent)
		if err != nil {
			reason := domain.ErrCodeUnauthorized
			if appErr, ok := domain.AsAppError(err); ok && appErr.Code != "" {
				reason = appErr.Code
			}
			_ = s.deps.Store.RecordAudit(ctx, "anonymous", "auth.login_failed", "oidc_provider", in.Slug, map[string]any{
				"provider": in.Slug,
				"ip":       clientIP,
				"reason":   reason,
			})
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, res.User.Username, "auth.login", "user", res.User.ID, map[string]any{
			"username": res.User.Username,
			"provider": in.Slug,
			"ip":       clientIP,
		})
		return &struct{ Body auth.CallbackResult }{Body: res}, nil
	})

	// Admin CRUD for OIDC providers.
	huma.Register(s.huma, huma.Operation{
		OperationID: "oidc-providers-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/settings/oidc-providers",
		Summary:     "List configured OIDC/OAuth2 providers",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Items []domain.OIDCProvider `json:"items"`
		}
	}, error) {
		items, err := s.deps.Store.ListOIDCProviders(ctx, false)
		if err != nil {
			return nil, mapError(err)
		}
		for i := range items {
			items[i] = redactOIDCProvider(items[i])
		}
		resp := &struct {
			Body struct {
				Items []domain.OIDCProvider `json:"items"`
			}
		}{}
		resp.Body.Items = items
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "oidc-providers-create",
		Method:      http.MethodPost,
		Path:        "/api/v1/settings/oidc-providers",
		Summary:     "Create an OIDC/OAuth2 login provider",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, in *struct {
		Body domain.OIDCProvider
	}) (*struct {
		Body domain.OIDCProvider
	}, error) {
		if err := auth.ValidateOIDCProvider(in.Body); err != nil {
			return nil, mapError(err)
		}
		if in.Body.ClientSecret != "" {
			enc, err := s.deps.Cipher.EncryptString(in.Body.ClientSecret)
			if err != nil {
				return nil, mapError(err)
			}
			in.Body.ClientSecret = enc
		}
		created, err := s.deps.Store.CreateOIDCProvider(ctx, in.Body)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body domain.OIDCProvider }{Body: redactOIDCProvider(created)}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "oidc-providers-update",
		Method:      http.MethodPut,
		Path:        "/api/v1/settings/oidc-providers/{id}",
		Summary:     "Update an OIDC/OAuth2 login provider (masked client_secret is preserved)",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body domain.OIDCProvider
	}) (*struct {
		Body domain.OIDCProvider
	}, error) {
		existing, err := s.deps.Store.GetOIDCProvider(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		in.Body.ID = in.ID
		if err := auth.ValidateOIDCProvider(in.Body); err != nil {
			return nil, mapError(err)
		}
		switch in.Body.ClientSecret {
		case security.RedactedMask:
			in.Body.ClientSecret = existing.ClientSecret
		case "":
			// Explicitly cleared.
		default:
			enc, encErr := s.deps.Cipher.EncryptString(in.Body.ClientSecret)
			if encErr != nil {
				return nil, mapError(encErr)
			}
			in.Body.ClientSecret = enc
		}
		updated, err := s.deps.Store.UpdateOIDCProvider(ctx, in.Body)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body domain.OIDCProvider }{Body: redactOIDCProvider(updated)}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "oidc-providers-delete",
		Method:      http.MethodDelete,
		Path:        "/api/v1/settings/oidc-providers/{id}",
		Summary:     "Delete an OIDC/OAuth2 login provider",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Deleted bool `json:"deleted"`
		}
	}, error) {
		if err := s.deps.Store.DeleteOIDCProvider(ctx, in.ID); err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Deleted bool `json:"deleted"`
			}
		}{}
		resp.Body.Deleted = true
		return resp, nil
	})

	// Complete Users management: update & delete.
	huma.Register(s.huma, huma.Operation{
		OperationID: "users-update",
		Method:      http.MethodPut,
		Path:        "/api/v1/users/{id}",
		Summary:     "Update user role, status, profile, or password",
		Tags:        []string{"Users"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Email       string          `json:"email,omitempty"`
			DisplayName string          `json:"display_name,omitempty"`
			AvatarURL   *string         `json:"avatar_url,omitempty"`
			Role        domain.UserRole `json:"role"`
			Enabled     bool            `json:"enabled"`
			Password    string          `json:"password,omitempty"`
		}
	}) (*struct {
		Body domain.User
	}, error) {
		if !in.Body.Role.Valid() {
			return nil, mapError(domain.ValidationError("invalid role (viewer | operator | admin)", nil))
		}
		existing, err := s.deps.Store.GetUserByID(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		// Prevent demoting or disabling the last active admin.
		if existing.Role == domain.RoleAdmin && existing.Enabled && (in.Body.Role != domain.RoleAdmin || !in.Body.Enabled) {
			admins, cErr := s.deps.Store.CountAdmins(ctx)
			if cErr != nil {
				return nil, mapError(cErr)
			}
			if admins <= 1 {
				return nil, mapError(domain.ConflictError("cannot disable or demote the last active administrator", nil))
			}
		}
		if in.Body.AvatarURL != nil {
			validated, vErr := auth.ValidateAvatarURL(*in.Body.AvatarURL)
			if vErr != nil {
				return nil, mapError(vErr)
			}
			existing.AvatarURL = validated
		}
		existing.Email = in.Body.Email
		existing.DisplayName = in.Body.DisplayName
		existing.Role = in.Body.Role
		existing.Enabled = in.Body.Enabled
		updated, err := s.deps.Store.UpdateUser(ctx, existing)
		if err != nil {
			return nil, mapError(err)
		}
		if in.Body.Password != "" {
			hash, hErr := security.HashPassword(in.Body.Password)
			if hErr != nil {
				return nil, mapError(domain.ValidationError(hErr.Error(), map[string]any{"field": "password"}))
			}
			if pErr := s.deps.Store.UpdateUserPassword(ctx, updated.ID, hash); pErr != nil {
				return nil, mapError(pErr)
			}
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "user.update", "user", updated.ID, map[string]any{
			"username":         updated.Username,
			"role":             updated.Role,
			"enabled":          updated.Enabled,
			"password_changed": in.Body.Password != "",
		})
		return &struct{ Body domain.User }{Body: updated}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "users-delete",
		Method:      http.MethodDelete,
		Path:        "/api/v1/users/{id}",
		Summary:     "Delete a user account",
		Tags:        []string{"Users"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Deleted bool `json:"deleted"`
		}
	}, error) {
		p := principalFromCtx(ctx)
		if p.UserID != "" && p.UserID == in.ID {
			return nil, mapError(domain.ConflictError("cannot delete your own account", nil))
		}
		existing, err := s.deps.Store.GetUserByID(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		if existing.Role == domain.RoleAdmin && existing.Enabled {
			admins, cErr := s.deps.Store.CountAdmins(ctx)
			if cErr != nil {
				return nil, mapError(cErr)
			}
			if admins <= 1 {
				return nil, mapError(domain.ConflictError("cannot delete the last active administrator", nil))
			}
		}
		if err := s.deps.Store.DeleteUser(ctx, in.ID); err != nil {
			return nil, mapError(err)
		}
		s.deps.Auth.InvalidateCache()
		_ = s.deps.Store.RecordAudit(ctx, p.Username, "user.delete", "user", in.ID, map[string]any{
			"username": existing.Username,
		})
		resp := &struct {
			Body struct {
				Deleted bool `json:"deleted"`
			}
		}{}
		resp.Body.Deleted = true
		return resp, nil
	})
}
