package domain

import "context"

type clientSource struct{}

// Client attribution is informational, never proof of identity or authorization.
func WithClientSource(ctx context.Context, src string) context.Context {
	switch src {
	case "cli", "mcp":
		return context.WithValue(ctx, clientSource{}, src)
	}
	return ctx
}
func ClientSource(ctx context.Context) string { s, _ := ctx.Value(clientSource{}).(string); return s }
