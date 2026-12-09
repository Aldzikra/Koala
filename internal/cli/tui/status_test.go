package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/config"
)

func TestPhaseForTool(t *testing.T) {
	raw := func(text string) json.RawMessage { return json.RawMessage(text) }
	cases := map[string]struct {
		tool string
		args json.RawMessage
		want phase
	}{
		"read file":         {"read_file", raw(`{"path":"a.go"}`), phaseReading},
		"list dir":          {"list_dir", raw(`{"path":"."}`), phaseReading},
		"grep":              {"grep", raw(`{"pattern":"x"}`), phaseReading},
		"write file":        {"write_file", raw(`{"path":"a.go"}`), phaseWriting},
		"readme scan":       {"readme_generate", raw(`{"mode":"scan"}`), phaseReadme},
		"readme write":      {"readme_generate", raw(`{"mode":"write"}`), phaseReadme},
		"github pr status":  {"github_ops", raw(`{"action":"pr_status"}`), phaseGitHub},
		"github run rerun":  {"github_ops", raw(`{"action":"run_rerun"}`), phaseGitHub},
		"workflow scan":     {"workflow_generate", raw(`{"mode":"scan"}`), phaseGitHub},
		"workflow write":    {"workflow_generate", raw(`{"mode":"write"}`), phaseGitHub},
		"git status":        {"git_status", nil, phaseGitRead},
		"git diff":          {"git_diff", nil, phaseGitRead},
		"git log":           {"git_log", nil, phaseGitRead},
		"git branches":      {"git_branches", nil, phaseGitRead},
		"git add":           {"git_add", nil, phaseGitWrite},
		"git commit":        {"git_commit", nil, phaseGitWrite},
		"git switch":        {"git_switch", nil, phaseGitWrite},
		"git stash":         {"git_stash", nil, phaseGitWrite},
		"git fetch":         {"git_fetch", nil, phaseGitRemote},
		"git pull":          {"git_pull", nil, phaseGitRemote},
		"git push":          {"git_push", nil, phaseGitRemote},
		"ops analyze":       {"git_ops", raw(`{"action":"analyze_diff"}`), phaseGitRead},
		"ops hunks":         {"git_ops", raw(`{"action":"hunks"}`), phaseGitRead},
		"ops conflicts":     {"git_ops", raw(`{"action":"conflicts"}`), phaseConflict},
		"ops branch list":   {"git_ops", raw(`{"action":"branch","sub":"list"}`), phaseGitRead},
		"ops branch create": {"git_ops", raw(`{"action":"branch","sub":"create"}`), phaseGitWrite},
		"ops stash list":    {"git_ops", raw(`{"action":"stash","sub":"list"}`), phaseGitRead},
		"ops stash push":    {"git_ops", raw(`{"action":"stash","sub":"push"}`), phaseGitWrite},
		"ops stage hunks":   {"git_ops", raw(`{"action":"stage_hunks"}`), phaseGitWrite},
		"unknown tool":      {"http_request", nil, phaseThinking},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, phaseForTool(tc.tool, tc.args))
		})
	}
}

func TestGitHubPhasePhrases(t *testing.T) {
	for _, lang := range []string{"en", "id"} {
		assert.NotEmpty(t, statusPhrases[lang][phaseGitHub], lang)
	}
}

func TestStatusRotation(t *testing.T) {
	now := time.Unix(1000, 0)
	p := newStatusPicker("en", 7)
	p.Set(phaseThinking, now)

	first := p.Text(now)
	assert.NotEmpty(t, first)
	assert.Equal(t, first, p.Text(now.Add(2*time.Second)), "no rotation before three seconds")

	second := p.Text(now.Add(3 * time.Second))
	assert.NotEqual(t, first, second)
}

func TestStatusPatience(t *testing.T) {
	now := time.Unix(2000, 0)
	p := newStatusPicker("en", 3)
	p.Set(phaseThinking, now)
	_ = p.Text(now)

	patience := languagePhrases("en", true)
	assert.NotEmpty(t, patience)
	assert.Contains(t, patience, p.Text(now.Add(16*time.Second)))
}

func TestStatusSamePhaseKeepsPhrase(t *testing.T) {
	now := time.Unix(3000, 0)
	p := newStatusPicker("en", 11)
	p.Set(phaseThinking, now)
	first := p.Text(now)

	p.Set(phaseThinking, now.Add(time.Second))
	assert.Equal(t, first, p.Text(now.Add(time.Second)))
}

func TestStatusRestore(t *testing.T) {
	now := time.Unix(4000, 0)
	p := newStatusPicker("en", 5)
	p.Set(phaseReading, now)
	reading := p.Text(now)

	p.Set(phaseWaiting, now.Add(time.Second))
	assert.Equal(t, phaseWaiting, p.phase)
	assert.NotEqual(t, reading, p.Text(now.Add(time.Second)))

	p.Restore(now.Add(2 * time.Second))
	assert.Equal(t, phaseReading, p.phase)
	assert.Contains(t, languagePhrases("en", false), p.Text(now.Add(2*time.Second)))
}

func TestStatusMixDrawsFromBothLanguages(t *testing.T) {
	now := time.Unix(5000, 0)
	p := newStatusPicker("mix", 9)
	p.Set(phaseThinking, now)

	pool := languagePhrases("mix", false)
	require.NotEmpty(t, pool)
	for i := 0; i < 5; i++ {
		phrase := p.Text(now.Add(time.Duration(i) * 3 * time.Second))
		assert.Contains(t, pool, phrase)
	}
	assert.True(t, strings.Contains(strings.Join(pool, "\n"), "Mengunyah eucalyptus"),
		"the mix pool includes Indonesian phrases")
}

func TestStatusLanguageValidation(t *testing.T) {
	base := config.Config{
		Provider: config.Gemini,
		Gemini:   config.GeminiConfig{Model: config.DefaultModel},
		LLM: config.LLMConfig{
			Timeout:         time.Second,
			MaxRetries:      3,
			Temperature:     0.7,
			MaxOutputTokens: 128,
		},
		HTTP: config.HTTPConfig{Addr: "127.0.0.1:8080", Mode: "release"},
		Log:  config.LogConfig{Level: "info", Format: "json"},
	}
	for _, lang := range []string{"en", "id", "mix"} {
		cfg := base
		cfg.UI.StatusLang = lang
		assert.NoError(t, cfg.Validate(), lang)
	}

	cfg := base
	cfg.UI.StatusLang = "fr"
	require.Error(t, cfg.Validate())
	assert.Contains(t, cfg.Validate().Error(), "ui.status_lang")
}
