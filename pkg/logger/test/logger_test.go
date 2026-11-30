package logger_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/logger"
)

func TestLoggerRedactsSecrets(t *testing.T) {
	var buf bytes.Buffer
	log := logger.NewWithWriter(&buf, "info", "json")
	apiKey := "AIza" + strings.Repeat("a", 35)

	log.Info("request",
		"api_key", apiKey,
		"authorization", "Bearer abc.def.ghi",
		"message", "failed https://example.test/?key=secret-value&x=1",
	)

	out := buf.String()
	assert.Contains(t, out, "[REDACTED]")
	assert.NotContains(t, out, apiKey)
	assert.NotContains(t, out, "abc.def.ghi")
	assert.NotContains(t, out, "secret-value")
}

func TestLoggerRedactsGroupAttrs(t *testing.T) {
	var buf bytes.Buffer
	log := logger.NewWithWriter(&buf, "info", "text")

	log.WithGroup("gemini").Info("call", "token", "super-secret")

	out := buf.String()
	assert.Contains(t, out, "[REDACTED]")
	assert.NotContains(t, out, "super-secret")
}

func TestLoggerHonorsLevel(t *testing.T) {
	var buf bytes.Buffer
	log := logger.NewWithWriter(&buf, "warn", "json")

	log.Debug("debug line")
	log.Info("info line")
	log.Warn("warn line")

	out := buf.String()
	assert.NotContains(t, out, "debug line")
	assert.NotContains(t, out, "info line")
	assert.Contains(t, out, "warn line")
}

func TestRedactString(t *testing.T) {
	apiKey := "AIza" + strings.Repeat("b", 35)

	got := logger.RedactString("key=" + apiKey + "&access_token=abc")

	require.NotContains(t, got, apiKey)
	assert.NotContains(t, got, "abc")
	assert.Contains(t, got, "[REDACTED]")
}
