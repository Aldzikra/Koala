package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
)

func normalize(c *Config) error {
	if err := normalizePaths(c); err != nil {
		return err
	}
	normalizeText(c)
	normalizeProtected(c)
	normalizeGitHub(c)
	c.applyRefactorDefaults()
	return nil
}

func normalizePaths(c *Config) error {
	c.RepoRoot = expandHome(strings.TrimSpace(c.RepoRoot))
	if c.RepoRoot == "" {
		c.RepoRoot = "."
	}
	abs, err := filepath.Abs(c.RepoRoot)
	if err != nil {
		return fmt.Errorf("resolve repo root %s: %w", c.RepoRoot, err)
	}
	c.RepoRoot = abs

	c.DB.Path = expandHome(c.DB.Path)

	c.Prompts.Dir = expandHome(strings.TrimSpace(c.Prompts.Dir))
	if c.Prompts.Dir != "" {
		promptsDir, err := filepath.Abs(c.Prompts.Dir)
		if err != nil {
			return fmt.Errorf("resolve prompts dir %s: %w", c.Prompts.Dir, err)
		}
		c.Prompts.Dir = promptsDir
	}
	return nil
}

func normalizeText(c *Config) {
	c.Provider = strings.ToLower(strings.TrimSpace(c.Provider))
	c.Log.Level = strings.ToLower(strings.TrimSpace(c.Log.Level))
	c.Log.Format = strings.ToLower(strings.TrimSpace(c.Log.Format))
	c.HTTP.Mode = strings.ToLower(strings.TrimSpace(c.HTTP.Mode))
	c.UI.StatusLang = strings.ToLower(strings.TrimSpace(c.UI.StatusLang))
	if c.UI.StatusLang == "" {
		c.UI.StatusLang = "en"
	}
	c.UI.Layout = strings.ToLower(strings.TrimSpace(c.UI.Layout))
	if c.UI.Layout == "" {
		c.UI.Layout = "auto"
	}
	if c.UI.WatchDebounce <= 0 {
		c.UI.WatchDebounce = defaultWatchDebounce
	}
	if c.UI.WatchPoll <= 0 {
		c.UI.WatchPoll = defaultWatchPoll
	}
}

func normalizeProtected(c *Config) {
	protected := make([]string, 0, len(c.Git.ProtectedBranches))
	seen := make(map[string]bool, len(c.Git.ProtectedBranches))
	for _, raw := range c.Git.ProtectedBranches {
		for _, name := range strings.Split(raw, ",") {
			name = strings.TrimSpace(name)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			protected = append(protected, name)
		}
	}
	c.Git.ProtectedBranches = protected
}

func envFiles(configured []string) []string {
	if configured == nil {
		// Never ".env" from the working directory: Koala runs inside arbitrary
		// repositories, and their .env could redirect the API key to another
		// server or set variables such as GIT_SSH_COMMAND that git executes.
		if file := os.Getenv("KOALA_ENV_FILE"); file != "" {
			return []string{file}
		}
		return nil
	}
	return configured
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	return path
}

func isNotFound(err error) bool {
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var notFound viper.ConfigFileNotFoundError
	return errors.As(err, &notFound)
}
