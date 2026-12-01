// Package logger builds structured slog loggers with secret redaction.
package logger

import (
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
)

var (
	googleAPIKeyPattern = regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`)
	vendorKeyPattern    = regexp.MustCompile(`\b(?:sk|gsk|xai)[-_][0-9A-Za-z_-]{16,}|\bAQ\.[0-9A-Za-z_-]{20,}`)
	bearerPattern       = regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=-]+`)
	querySecretPattern  = regexp.MustCompile(`(?i)\b(api[_-]?key|access[_-]?token|token|key|secret|password)=([^&\s"']+)`)
)

// New returns a logger writing to stderr.
func New(level, format string) *slog.Logger {
	return NewWithWriter(os.Stderr, level, format)
}

// NewWithWriter returns a logger writing to w.
func NewWithWriter(w io.Writer, level, format string) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level:       parseLevel(level),
		ReplaceAttr: redactAttr,
	}
	var handler slog.Handler
	if strings.EqualFold(format, "text") {
		handler = slog.NewTextHandler(w, opts)
	} else {
		handler = slog.NewJSONHandler(w, opts)
	}
	return slog.New(handler)
}

// RedactString removes well-known secret shapes from free-form strings.
func RedactString(s string) string {
	s = googleAPIKeyPattern.ReplaceAllString(s, "[REDACTED]")
	s = vendorKeyPattern.ReplaceAllString(s, "[REDACTED]")
	s = bearerPattern.ReplaceAllString(s, "Bearer [REDACTED]")
	s = querySecretPattern.ReplaceAllString(s, "$1=[REDACTED]")
	return s
}

func parseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func redactAttr(_ []string, a slog.Attr) slog.Attr {
	if isSecretKey(a.Key) && a.Value.Kind() == slog.KindString && a.Value.String() != "" {
		return slog.String(a.Key, "[REDACTED]")
	}
	switch a.Value.Kind() {
	case slog.KindString:
		return slog.String(a.Key, RedactString(a.Value.String()))
	case slog.KindGroup:
		group := a.Value.Group()
		for i := range group {
			group[i] = redactAttr(nil, group[i])
		}
		return slog.Group(a.Key, attrsToAny(group)...)
	default:
		return a
	}
}

func attrsToAny(attrs []slog.Attr) []any {
	out := make([]any, len(attrs))
	for i, attr := range attrs {
		out[i] = attr
	}
	return out
}

func isSecretKey(key string) bool {
	k := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
	switch k {
	case "api_key", "apikey", "gemini_api_key", "authorization", "token",
		"access_token", "refresh_token", "password", "secret", "client_secret":
		return true
	}
	return strings.HasSuffix(k, "_api_key") || strings.HasSuffix(k, "_token") ||
		strings.HasSuffix(k, "_secret") || strings.HasSuffix(k, "_password")
}
