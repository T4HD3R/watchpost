package watcher

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/T4HD3R/watchpost/internal/domain"
)

var (
	// Matches {date}, {date+2}, {date-1}, {date:%Y%m%d}, {date-1:%Y-%m-%d}
	datePlaceholderRe = regexp.MustCompile(`\{date([+-]\d+)?(?::([^}]+))?\}`)
	// Matches malformed {date...} placeholders so rule validation rejects typos at save time.
	anyDateLikeRe = regexp.MustCompile(`\{date[^}]*\}`)
	// Matches {1}, {2}, or {named_group} in rename replacement strings.
	groupRefRe = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)
)

func normalizeRelPath(relPath string) string {
	slashed := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
	if slashed == "" {
		return ""
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." {
		return ""
	}
	return strings.TrimPrefix(cleaned, "./")
}

// IsHiddenPath reports whether any segment in a relative path starts with '.'.
func IsHiddenPath(relPath string) bool {
	cleaned := normalizeRelPath(relPath)
	for _, seg := range strings.Split(cleaned, "/") {
		if strings.HasPrefix(seg, ".") && seg != "." && seg != ".." {
			return true
		}
	}
	return false
}

// MatchSourceFilters evaluates include_globs, exclude_globs, and ignore_hidden on a slash-normalized relative path,
// expanding any date placeholders using the current UTC time.
func MatchSourceFilters(relPath string, includeGlobs, excludeGlobs []string, ignoreHidden bool) bool {
	return MatchSourceFiltersAt(relPath, includeGlobs, excludeGlobs, ignoreHidden, time.Now().UTC(), "UTC")
}

// MatchSourceFiltersAt evaluates include_globs, exclude_globs, and ignore_hidden at a specific reference time
// and IANA timezone, expanding date tokens ({YYYY}/{MM}/{DD} and {date...}) before glob matching.
func MatchSourceFiltersAt(relPath string, includeGlobs, excludeGlobs []string, ignoreHidden bool, now time.Time, tz string) bool {
	norm := normalizeRelPath(relPath)
	base := path.Base(norm)
	if norm == "" {
		base = ""
	}

	if ignoreHidden && IsHiddenPath(norm) {
		return false
	}

	expandGlob := func(g string) string {
		if !strings.Contains(g, "{") {
			return g
		}
		if expanded, err := ExpandDatePlaceholders(g, now, tz); err == nil {
			return expanded
		}
		if tz != "" && tz != "UTC" {
			if expanded, err := ExpandDatePlaceholders(g, now, "UTC"); err == nil {
				return expanded
			}
		}
		return g
	}

	included := len(includeGlobs) == 0
	for _, g := range includeGlobs {
		if matchGlob(expandGlob(g), norm, base) {
			included = true
			break
		}
	}
	if !included {
		return false
	}

	for _, g := range excludeGlobs {
		if matchGlob(expandGlob(g), norm, base) {
			return false
		}
	}
	return true
}

// MatchGlob evaluates a slash-normalized glob pattern (*, ?, **) against relPath.
func MatchGlob(pattern, relPath string) bool {
	norm := normalizeRelPath(relPath)
	base := path.Base(norm)
	if norm == "" {
		base = ""
	}
	return matchGlob(pattern, norm, base)
}

func matchGlob(pattern, relPath, baseName string) bool {
	p := strings.ReplaceAll(strings.TrimSpace(pattern), "\\", "/")
	p = strings.TrimPrefix(p, "./")
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	if p == "" || p == "*" || p == "**" || p == "**/*" {
		return true
	}
	// If pattern contains no path separator, match against basename (mirrors standard watch glob behavior).
	if !strings.Contains(p, "/") {
		ok, _ := path.Match(p, baseName)
		return ok
	}
	// Simple ** support: convert glob to regex for multi-segment matching.
	reStr := "^" + globToRegex(p) + "$"
	re, err := regexp.Compile(reStr)
	if err != nil {
		return false
	}
	return re.MatchString(relPath)
}

func globToRegex(glob string) string {
	var b strings.Builder
	for i := 0; i < len(glob); i++ {
		ch := glob[i]
		switch ch {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				if i+2 < len(glob) && glob[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '.', '+', '(', ')', '|', '^', '$', '[', ']', '{', '}', '\\':
			b.WriteByte('\\')
			b.WriteByte(ch)
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

// MatchRulePattern evaluates optional rule path_pattern against a slash-normalized relative path,
// expanding any date placeholders using the current UTC time.
func MatchRulePattern(pattern, relPath string) (bool, error) {
	return MatchRulePatternAt(pattern, relPath, time.Now().UTC(), "UTC")
}

// MatchRulePatternAt evaluates optional rule path_pattern against a slash-normalized relative path
// after expanding date placeholders ({YYYY}/{MM}/{DD} and {date...}) in the given timezone.
// Supports:
//   - empty / "*" / "**" / "**/*" -> match all
//   - "regex:<expr>" -> explicit Go regular expression
//   - legacy regex compatibility (patterns starting with ^, ending with $, or containing .*, \., \d, \w, \s)
//   - unified Glob (*, ?, **) for all other patterns, normalizing Windows '\' separators to '/'
func MatchRulePatternAt(pattern, relPath string, now time.Time, tz string) (bool, error) {
	p := strings.TrimSpace(pattern)
	if p == "" || p == "*" || p == "**" || p == "**/*" {
		return true, nil
	}
	if strings.Contains(p, "{") {
		expanded, err := ExpandDatePlaceholders(p, now, tz)
		if err != nil {
			return false, err
		}
		p = expanded
	}
	norm := normalizeRelPath(relPath)
	if strings.HasPrefix(p, "regex:") {
		expr := strings.TrimPrefix(p, "regex:")
		re, err := regexp.Compile(expr)
		if err != nil {
			return false, domain.ValidationError("invalid path_pattern regex", map[string]any{"pattern": pattern, "field": "path_pattern"}).WithCause(err)
		}
		return re.MatchString(norm), nil
	}
	if looksLikeLegacyRegex(p) {
		re, err := regexp.Compile(p)
		if err != nil {
			return false, domain.ValidationError("invalid path_pattern regex", map[string]any{"pattern": pattern, "field": "path_pattern"}).WithCause(err)
		}
		return re.MatchString(norm), nil
	}
	base := path.Base(norm)
	if norm == "" {
		base = ""
	}
	return matchGlob(p, norm, base), nil
}

func looksLikeLegacyRegex(p string) bool {
	if strings.HasPrefix(p, "^") || strings.HasSuffix(p, "$") {
		return true
	}
	if strings.Contains(p, ".*") {
		return true
	}
	if hasWindowsPathBackslash(p) {
		return false
	}
	for _, token := range []string{`\.`, `\d`, `\w`, `\s`} {
		if strings.Contains(p, token) {
			return true
		}
	}
	return false
}

// hasWindowsPathBackslash reports whether p uses '\' as a Windows directory separator
// (for example "ops\nested\deep\*.csv" or "daily\sales\weekly\*.xlsx") rather than as a regex escape.
func hasWindowsPathBackslash(p string) bool {
	for i := 0; i < len(p); i++ {
		if p[i] != '\\' {
			continue
		}
		if i+1 >= len(p) {
			return true
		}
		next := p[i+1]
		if next == '\\' {
			i++
			continue
		}
		switch next {
		case '*', '?', '/':
			return true
		case 'd', 'w', 's', 'D', 'W', 'S':
			if i+2 < len(p) && isASCIILetter(p[i+2]) {
				return true
			}
		case '.', '+', '(', ')', '[', ']', '{', '}', '|', '^', '$', '-':
			// Valid regex metacharacter escape.
		default:
			return true
		}
	}
	return false
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// ValidateDatePlaceholders verifies that every {date...} placeholder in a pattern is syntactically valid.
func ValidateDatePlaceholders(pattern string) error {
	matches := anyDateLikeRe.FindAllString(pattern, -1)
	for _, m := range matches {
		if !datePlaceholderRe.MatchString(m) {
			return domain.ValidationError(
				fmt.Sprintf("invalid date placeholder %q (expected {date}, {date+N}, or {date:%%Y%%m%%d})", m),
				map[string]any{"placeholder": m},
			)
		}
	}
	return nil
}

// ExpandDatePlaceholders resolves unified {YYYY}/{YY}/{MM}/{DD}/{HH}/{mm}/{ss} tokens
// as well as backward-compatible {date}, {date+N}, {date-N}, and {date:%Y%m%d}
// in the rule's configured timezone.
func ExpandDatePlaceholders(pattern string, ref time.Time, tz string) (string, error) {
	if err := ValidateDatePlaceholders(pattern); err != nil {
		return "", err
	}
	loc := time.UTC
	if strings.TrimSpace(tz) != "" {
		loaded, err := time.LoadLocation(tz)
		if err != nil {
			return "", domain.ValidationError("invalid timezone", map[string]any{"timezone": tz}).WithCause(err)
		}
		loc = loaded
	}
	localNow := ref.In(loc)

	expanded := datePlaceholderRe.ReplaceAllStringFunc(pattern, func(match string) string {
		sub := datePlaceholderRe.FindStringSubmatch(match)
		target := localNow
		if len(sub) > 1 && sub[1] != "" {
			if delta, err := strconv.Atoi(sub[1]); err == nil {
				target = target.AddDate(0, 0, delta)
			}
		}
		fmtSpec := "%Y-%m-%d"
		if len(sub) > 2 && sub[2] != "" {
			fmtSpec = sub[2]
		}
		return formatStrftime(target, fmtSpec)
	})

	tokenReplacer := strings.NewReplacer(
		"{YYYY}", localNow.Format("2006"),
		"{YY}", localNow.Format("06"),
		"{MM}", localNow.Format("01"),
		"{DD}", localNow.Format("02"),
		"{HH}", localNow.Format("15"),
		"{mm}", localNow.Format("04"),
		"{ss}", localNow.Format("05"),
	)
	return tokenReplacer.Replace(expanded), nil
}

// formatStrftime converts common strftime tokens (%Y, %m, %d, %H, %M, %S, %y) to Go time layout.
func formatStrftime(t time.Time, spec string) string {
	replacer := strings.NewReplacer(
		"%Y", "2006",
		"%y", "06",
		"%m", "01",
		"%d", "02",
		"%H", "15",
		"%M", "04",
		"%S", "05",
	)
	return t.Format(replacer.Replace(spec))
}

// RenameFilename applies non-destructive regex substitution (re.sub semantics) on a filename.
// Supports numeric capture groups ({1}, {2}), named groups ({date}), {stem}, {ext}, and {date...}.
func RenameFilename(sourceName, renamePattern, renameReplace string, ref time.Time, tz string) (string, error) {
	if strings.TrimSpace(renamePattern) == "" {
		return sourceName, nil
	}
	re, err := regexp.Compile(renamePattern)
	if err != nil {
		return "", domain.ValidationError("invalid rename_pattern regex", map[string]any{"pattern": renamePattern}).WithCause(err)
	}

	ext := filepath.Ext(sourceName)
	stem := strings.TrimSuffix(sourceName, ext)

	expandedRepl, err := ExpandDatePlaceholders(renameReplace, ref, tz)
	if err != nil {
		return "", err
	}

	subexpNames := re.SubexpNames()
	result := re.ReplaceAllStringFunc(sourceName, func(matched string) string {
		groups := re.FindStringSubmatch(matched)
		return groupRefRe.ReplaceAllStringFunc(expandedRepl, func(token string) string {
			key := token[1 : len(token)-1]
			switch key {
			case "stem":
				return stem
			case "ext":
				return ext
			case "name":
				return sourceName
			}
			if idx, numErr := strconv.Atoi(key); numErr == nil && idx >= 0 && idx < len(groups) {
				return groups[idx]
			}
			for i, name := range subexpNames {
				if name != "" && name == key && i < len(groups) {
					return groups[i]
				}
			}
			return token
		})
	})

	// Sanitize against path traversal inside delivered attachment filename.
	result = filepath.Base(strings.ReplaceAll(result, "\\", "/"))
	if result == "" || result == "." || result == ".." {
		return sourceName, nil
	}
	return result, nil
}
