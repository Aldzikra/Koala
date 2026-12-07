package cli_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/cli"
	"github.com/aldzikra/koala/internal/config"
)

func TestPhaseForTool(t *testing.T) {
	raw := func(text string) json.RawMessage { return json.RawMessage(text) }
	cases := map[string]struct {
		tool string
		args json.RawMessage
		want cli.StatusPhase
	}{
		"read file":         {"read_file", raw(`{"path":"a.go"}`), cli.PhaseReading},
		"list dir":          {"list_dir", raw(`{"path":"."}`), cli.PhaseReading},
		"grep":              {"grep", raw(`{"pattern":"x"}`), cli.PhaseReading},
		"write file":        {"write_file", raw(`{"path":"a.go"}`), cli.PhaseWriting},
		"readme scan":       {"readme_generate", raw(`{"mode":"scan"}`), cli.PhaseReadme},
		"readme write":      {"readme_generate", raw(`{"mode":"write"}`), cli.PhaseReadme},
		"git status":        {"git_status", nil, cli.PhaseGitRead},
		"git diff":          {"git_diff", nil, cli.PhaseGitRead},
		"git log":           {"git_log", nil, cli.PhaseGitRead},
		"git branches":      {"git_branches", nil, cli.PhaseGitRead},
		"git add":           {"git_add", nil, cli.PhaseGitWrite},
		"git commit":        {"git_commit", nil, cli.PhaseGitWrite},
		"git switch":        {"git_switch", nil, cli.PhaseGitWrite},
		"git stash":         {"git_stash", nil, cli.PhaseGitWrite},
		"git fetch":         {"git_fetch", nil, cli.PhaseGitRemote},
		"git pull":          {"git_pull", nil, cli.PhaseGitRemote},
		"git push":          {"git_push", nil, cli.PhaseGitRemote},
		"ops analyze":       {"git_ops", raw(`{"action":"analyze_diff"}`), cli.PhaseGitRead},
		"ops hunks":         {"git_ops", raw(`{"action":"hunks"}`), cli.PhaseGitRead},
		"ops conflicts":     {"git_ops", raw(`{"action":"conflicts"}`), cli.PhaseConflict},
		"ops branch list":   {"git_ops", raw(`{"action":"branch","sub":"list"}`), cli.PhaseGitRead},
		"ops branch create": {"git_ops", raw(`{"action":"branch","sub":"create"}`), cli.PhaseGitWrite},
		"ops stash list":    {"git_ops", raw(`{"action":"stash","sub":"list"}`), cli.PhaseGitRead},
		"ops stash push":    {"git_ops", raw(`{"action":"stash","sub":"push"}`), cli.PhaseGitWrite},
		"ops stage hunks":   {"git_ops", raw(`{"action":"stage_hunks"}`), cli.PhaseGitWrite},
		"unknown tool":      {"http_request", nil, cli.PhaseThinking},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, cli.PhaseForTool(tc.tool, tc.args))
		})
	}
}

func TestStatusRotation(t *testing.T) {
	now := time.Unix(1000, 0)
	p := cli.NewStatusPicker("en", 7)
	p.Set(cli.PhaseThinking, now)

	first := p.Text(now)
	assert.NotEmpty(t, first)
	assert.Equal(t, first, p.Text(now.Add(2*time.Second)), "no rotation before three seconds")

	second := p.Text(now.Add(3 * time.Second))
	assert.NotEqual(t, first, second)
}

func TestStatusPatience(t *testing.T) {
	now := time.Unix(2000, 0)
	p := cli.NewStatusPicker("en", 3)
	p.Set(cli.PhaseThinking, now)
	_ = p.Text(now)

	patience := cli.StatusPhrases("en", true)
	assert.NotEmpty(t, patience)
	assert.Contains(t, patience, p.Text(now.Add(16*time.Second)))
}

func TestStatusSamePhaseKeepsPhrase(t *testing.T) {
	now := time.Unix(3000, 0)
	p := cli.NewStatusPicker("en", 11)
	p.Set(cli.PhaseThinking, now)
	first := p.Text(now)

	p.Set(cli.PhaseThinking, now.Add(time.Second))
	assert.Equal(t, first, p.Text(now.Add(time.Second)))
}

func TestStatusRestore(t *testing.T) {
	now := time.Unix(4000, 0)
	p := cli.NewStatusPicker("en", 5)
	p.Set(cli.PhaseReading, now)
	reading := p.Text(now)

	p.Set(cli.PhaseWaiting, now.Add(time.Second))
	assert.Equal(t, cli.PhaseWaiting, p.Phase())
	assert.NotEqual(t, reading, p.Text(now.Add(time.Second)))

	p.Restore(now.Add(2 * time.Second))
	assert.Equal(t, cli.PhaseReading, p.Phase())
	assert.Contains(t, cli.StatusPhrases("en", false), p.Text(now.Add(2*time.Second)))
}

func TestStatusMixDrawsFromBothLanguages(t *testing.T) {
	now := time.Unix(5000, 0)
	p := cli.NewStatusPicker("mix", 9)
	p.Set(cli.PhaseThinking, now)

	pool := cli.StatusPhrases("mix", false)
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
