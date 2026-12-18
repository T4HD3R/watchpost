package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/T4HD3R/watchpost/internal/auth"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

func (s *Server) registerAuthRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "auth-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/status",
		Summary:     "Authentication & setup status",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Initialized        bool `json:"initialized"`
			AuthRequired       bool `json:"auth_required"`
			SetupTokenRequired bool `json:"setup_token_required"`
		}
	}, error) {
		count, err := s.deps.Store.CountUsers(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		req, err := s.deps.Auth.AuthRequired(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Initialized        bool `json:"initialized"`
				AuthRequired       bool `json:"auth_required"`
				SetupTokenRequired bool `json:"setup_token_required"`
			}
		}{}
		resp.Body.Initialized = count > 0
		resp.Body.AuthRequired = req
		resp.Body.SetupTokenRequired = count == 0 && s.deps.Auth.SetupTokenRequired(clientIPFromCtx(ctx))
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "auth-setup",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/setup",
		Summary:     "Create initial administrator account",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *struct {
		UserAgent string `header:"User-Agent"`
		Body      struct {
			Username   string `json:"username" minLength:"2" maxLength:"64"`
			Email      string `json:"email,omitempty"`
			Password   string `json:"password" minLength:"8" maxLength:"128"`
			SetupToken string `json:"setup_token,omitempty"`
		}
	}) (*struct {
		Body struct {
			User  domain.User `json:"user"`
			Token string      `json:"token"`
		}
	}, error) {
		user, token, err := s.deps.Auth.SetupAdminWithToken(
			ctx, in.Body.Username, in.Body.Email, in.Body.Password, in.Body.SetupToken, clientIPFromCtx(ctx), in.UserAgent,
		)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				User  domain.User `json:"user"`
				Token string      `json:"token"`
			}
		}{}
		resp.Body.User = user
		resp.Body.Token = token
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "auth-login",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login",
		Summary:     "Sign in with username and password",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *struct {
		UserAgent string `header:"User-Agent"`
		Body      struct {
			Username string `json:"username" minLength:"1"`
			Password string `json:"password" minLength:"1"`
		}
	}) (*struct {
		Body struct {
			User  domain.User `json:"user"`
			Token string      `json:"token"`
		}
	}, error) {
		clientIP := clientIPFromCtx(ctx)
		user, token, err := s.deps.Auth.Login(ctx, in.Body.Username, in.Body.Password, clientIP, in.UserAgent)
		if err != nil {
			reason := domain.ErrCodeUnauthorized
			if appErr, ok := domain.AsAppError(err); ok && appErr.Code != "" {
				reason = appErr.Code
			}
			uname := strings.TrimSpace(in.Body.Username)
			actor := uname
			if actor == "" {
				actor = "anonymous"
			}
			_ = s.deps.Store.RecordAudit(ctx, actor, "auth.login_failed", "user", uname, map[string]any{
				"username": uname,
				"ip":       clientIP,
				"reason":   reason,
			})
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, user.Username, "auth.login", "user", user.ID, map[string]any{
			"username": user.Username,
			"ip":       clientIP,
		})
		resp := &struct {
			Body struct {
				User  domain.User `json:"user"`
				Token string      `json:"token"`
			}
		}{}
		resp.Body.User = user
		resp.Body.Token = token
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "auth-logout",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/logout",
		Summary:     "Revoke current session",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *struct {
		Authorization string `header:"Authorization"`
	}) (*struct {
		Body struct {
			OK bool `json:"ok"`
		}
	}, error) {
		var token string
		if len(in.Authorization) > 7 {
			token = in.Authorization[7:]
		}
		_ = s.deps.Auth.Logout(ctx, token)
		resp := &struct {
			Body struct {
				OK bool `json:"ok"`
			}
		}{}
		resp.Body.OK = true
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "auth-me",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/me",
		Summary:     "Current authenticated principal",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body auth.Principal
	}, error) {
		return &struct{ Body auth.Principal }{Body: principalFromCtx(ctx)}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "auth-update-me",
		Method:      http.MethodPut,
		Path:        "/api/v1/auth/me",
		Summary:     "Update current user's display name, email, and avatar",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			DisplayName string  `json:"display_name,omitempty" maxLength:"80"`
			Email       *string `json:"email,omitempty" maxLength:"160"`
			AvatarURL   *string `json:"avatar_url,omitempty"`
		}
	}) (*struct {
		Body auth.Principal
	}, error) {
		p := principalFromCtx(ctx)
		if p.Anonymous || p.IsMachine || p.UserID == "" {
			return nil, mapError(domain.ForbiddenError("sign in with a user account to update your profile"))
		}
		existing, err := s.deps.Store.GetUserByID(ctx, p.UserID)
		if err != nil {
			return nil, mapError(err)
		}
		nextName := strings.TrimSpace(in.Body.DisplayName)
		nextEmail := existing.Email
		if in.Body.Email != nil {
			nextEmail = strings.TrimSpace(*in.Body.Email)
		}
		nextAvatar := existing.AvatarURL
		if in.Body.AvatarURL != nil {
			validated, vErr := auth.ValidateAvatarURL(*in.Body.AvatarURL)
			if vErr != nil {
				return nil, mapError(vErr)
			}
			nextAvatar = validated
		}
		updated, err := s.deps.Store.UpdateUserProfile(ctx, existing.ID, nextName, nextEmail, nextAvatar)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body auth.Principal }{
			Body: auth.Principal{
				UserID:      updated.ID,
				Username:    updated.Username,
				DisplayName: updated.DisplayName,
				Email:       updated.Email,
				AvatarURL:   updated.AvatarURL,
				Role:        updated.Role,
			},
		}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "users-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/users",
		Summary:     "List users",
		Tags:        []string{"Users"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Items []domain.User `json:"items"`
		}
	}, error) {
		items, err := s.deps.Store.ListUsers(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Items []domain.User `json:"items"`
			}
		}{}
		resp.Body.Items = items
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "users-create",
		Method:      http.MethodPost,
		Path:        "/api/v1/users",
		Summary:     "Create a user account",
		Tags:        []string{"Users"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			Username    string          `json:"username" minLength:"2"`
			Email       string          `json:"email,omitempty"`
			DisplayName string          `json:"display_name,omitempty"`
			Password    string          `json:"password" minLength:"8"`
			Role        domain.UserRole `json:"role"`
		}
	}) (*struct {
		Body domain.User
	}, error) {
		if !in.Body.Role.Valid() {
			return nil, mapError(domain.ValidationError("invalid role (viewer | operator | admin)", nil))
		}
		hash, err := security.HashPassword(in.Body.Password)
		if err != nil {
			return nil, mapError(domain.ValidationError(err.Error(), nil))
		}
		u, err := s.deps.Store.CreateUser(ctx, domain.User{
			Username:     in.Body.Username,
			Email:        in.Body.Email,
			DisplayName:  in.Body.DisplayName,
			PasswordHash: hash,
			Role:         in.Body.Role,
			Enabled:      true,
		})
		if err != nil {
			return nil, mapError(err)
		}
		s.deps.Auth.InvalidateCache()
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "user.create", "user", u.ID, map[string]any{
			"username": u.Username,
			"role":     u.Role,
		})
		return &struct{ Body domain.User }{Body: u}, nil
	})
}
