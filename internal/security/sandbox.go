package security

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/T4HD3R/watchpost/internal/domain"
)

// PathSandbox restricts filesystem access (watch sources, attachments, manual triggers)
// to an explicit set of root directories after resolving symlinks.
type PathSandbox struct {
	unrestricted bool
	roots        []string
	deniedRoots  []string
}

// NewPathSandbox initializes a sandbox from configured root paths and optional denied roots.
// Passing "*" explicitly disables allow-root enforcement, while deniedRoots (such as DataDir)
// are ALWAYS rejected regardless of "*".
func NewPathSandbox(roots []string, deniedRoots ...string) (*PathSandbox, error) {
	if len(roots) == 0 {
		return nil, fmt.Errorf("at least one watch root must be configured")
	}
	resolvedDenied := make([]string, 0, len(deniedRoots))
	for _, d := range deniedRoots {
		trimmed := strings.TrimSpace(d)
		if trimmed == "" {
			continue
		}
		abs, err := resolveCanonicalPath(trimmed)
		if err != nil {
			return nil, fmt.Errorf("resolve denied root %q: %w", trimmed, err)
		}
		resolvedDenied = append(resolvedDenied, abs)
	}

	resolved := make([]string, 0, len(roots))
	for _, r := range roots {
		trimmed := strings.TrimSpace(r)
		if trimmed == "" {
			continue
		}
		if trimmed == "*" {
			return &PathSandbox{unrestricted: true, deniedRoots: resolvedDenied}, nil
		}
		abs, err := resolveCanonicalPath(trimmed)
		if err != nil {
			return nil, fmt.Errorf("resolve watch root %q: %w", trimmed, err)
		}
		resolved = append(resolved, abs)
	}
	if len(resolved) == 0 {
		return nil, fmt.Errorf("no valid watch roots configured")
	}
	return &PathSandbox{roots: resolved, deniedRoots: resolvedDenied}, nil
}

func (s *PathSandbox) DeniedRoots() []string {
	out := make([]string, len(s.deniedRoots))
	copy(out, s.deniedRoots)
	return out
}

func (s *PathSandbox) Unrestricted() bool {
	return s.unrestricted
}

func (s *PathSandbox) Roots() []string {
	out := make([]string, len(s.roots))
	copy(out, s.roots)
	return out
}

// Resolve validates that candidate falls inside an allowed root and returns its canonical absolute path.
func (s *PathSandbox) Resolve(candidate string) (string, error) {
	if strings.TrimSpace(candidate) == "" {
		return "", domain.ValidationError("path must not be empty", map[string]any{"field": "path"})
	}
	resolved, err := resolveCanonicalPath(candidate)
	if err != nil {
		return "", domain.NewError(
			domain.ErrCodePathOutsideSandbox,
			http.StatusForbidden,
			fmt.Sprintf("failed to resolve path %q", candidate),
		).WithCause(err).WithParams(map[string]any{"path": candidate})
	}
	for _, denied := range s.deniedRoots {
		if isWithinRoot(resolved, denied) {
			return "", domain.NewError(
				domain.ErrCodePathOutsideSandbox,
				http.StatusForbidden,
				fmt.Sprintf("path %q is inside a protected Watchpost data directory", candidate),
			).WithParams(map[string]any{"path": candidate})
		}
	}
	if s.unrestricted {
		return resolved, nil
	}
	for _, root := range s.roots {
		if isWithinRoot(resolved, root) {
			return resolved, nil
		}
	}
	return "", domain.NewError(
		domain.ErrCodePathOutsideSandbox,
		http.StatusForbidden,
		fmt.Sprintf("path %q is outside configured watch roots", candidate),
	).WithParams(map[string]any{"path": candidate})
}

// resolveCanonicalPath expands home (~), turns relative paths absolute, and evaluates symlinks.
// If the leaf path does not yet exist, it resolves the deepest existing ancestor and re-attaches remaining segments.
func resolveCanonicalPath(p string) (string, error) {
	if strings.HasPrefix(p, "~"+string(filepath.Separator)) || p == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if p == "~" {
			p = home
		} else {
			p = filepath.Join(home, p[2:])
		}
	}
	abs, err := filepath.Abs(filepath.Clean(p))
	if err != nil {
		return "", err
	}

	if eval, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(eval), nil
	}

	// Walk up until an existing directory is found, evaluate symlinks on it, then re-join missing tail.
	cur := abs
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if eval, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{eval}, tail...)
			return filepath.Clean(filepath.Join(parts...)), nil
		}
	}
}

func isWithinRoot(target, root string) bool {
	if runtime.GOOS == "windows" {
		target = strings.ToLower(target)
		root = strings.ToLower(root)
	}
	if target == root {
		return true
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
