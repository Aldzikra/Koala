package gitsec

import (
	"strconv"
	"strings"
)

// Location is "path" or "path:line".
func (f Finding) Location() string {
	if f.Line > 0 {
		return f.Path + ":" + strconv.Itoa(f.Line)
	}
	return f.Path
}

// Summary is the short reminder shown in the sidebar.
func (f Finding) Summary() string {
	switch f.Kind {
	case UnignoredSecretFile:
		return f.Path + " not ignored"
	case TrackedSecretFile:
		return f.Path + " is tracked"
	case SecretInStaged:
		return "secret staged: " + f.Location()
	case SecretInHistory:
		return "secret in history: " + f.Path
	case GitignoreMissing:
		if detail, ok := strings.CutPrefix(f.Detail, "missing: "); ok && detail != "" {
			return ".gitignore missing: " + detail
		}
		return ".gitignore missing entries"
	case RemoteURLAuth:
		return "credential in remote URL"
	case ConfigAuth:
		return "credential in git config"
	default:
		return f.Kind
	}
}

// Actionable drops the Info findings, which only record what was allowed.
func Actionable(findings []Finding) []Finding {
	out := make([]Finding, 0, len(findings))
	for _, f := range findings {
		if f.Severity > Info {
			out = append(out, f)
		}
	}
	return out
}

// HasCritical reports whether any finding should block.
func HasCritical(findings []Finding) bool {
	for _, f := range findings {
		if f.Severity == Critical {
			return true
		}
	}
	return false
}
