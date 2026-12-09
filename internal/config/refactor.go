package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/aldzikra/koala/internal/checkrun"
)

// defaultChecksTimeout bounds one verification command.
const defaultChecksTimeout = 10 * time.Minute

// RefactorConfig sets the thresholds used by code_inspect.
type RefactorConfig struct {
	Limits RefactorLimits `mapstructure:"limits" json:"limits"`
}

// RefactorLimits mirrors codeinspect.Limits without importing it, so the
// configuration package stays independent of the tool implementation.
type RefactorLimits struct {
	File       int `mapstructure:"file" json:"file"`
	Function   int `mapstructure:"function" json:"function"`
	Complexity int `mapstructure:"complexity" json:"complexity"`
	Nesting    int `mapstructure:"nesting" json:"nesting"`
	Params     int `mapstructure:"params" json:"params"`
}

// ChecksConfig names the only commands run_checks may execute. Empty entries
// disable that check; Koala never falls back to a guessed shell command.
type ChecksConfig struct {
	Test    string        `mapstructure:"test" json:"test"`
	Lint    string        `mapstructure:"lint" json:"lint"`
	Build   string        `mapstructure:"build" json:"build"`
	Timeout time.Duration `mapstructure:"timeout" json:"timeout"`
}

// DefaultRefactorLimits returns the thresholds used when nothing is set.
func DefaultRefactorLimits() RefactorLimits {
	return RefactorLimits{File: 400, Function: 60, Complexity: 15, Nesting: 4, Params: 5}
}

// DefaultChecksConfig returns the safe default: no command runs until the
// developer saves one.
func DefaultChecksConfig() ChecksConfig {
	return ChecksConfig{Timeout: defaultChecksTimeout}
}

// checksView renders the timeout as a duration string for config show.
type checksView struct {
	Test    string `json:"test"`
	Lint    string `json:"lint"`
	Build   string `json:"build"`
	Timeout string `json:"timeout"`
}

func (c ChecksConfig) view() checksView {
	return checksView{Test: c.Test, Lint: c.Lint, Build: c.Build, Timeout: c.Timeout.String()}
}

// applyRefactorDefaults fills unset limits and a usable timeout.
func (c *Config) applyRefactorDefaults() {
	def := DefaultRefactorLimits()
	limits := &c.Refactor.Limits
	if limits.File <= 0 {
		limits.File = def.File
	}
	if limits.Function <= 0 {
		limits.Function = def.Function
	}
	if limits.Complexity <= 0 {
		limits.Complexity = def.Complexity
	}
	if limits.Nesting <= 0 {
		limits.Nesting = def.Nesting
	}
	if limits.Params <= 0 {
		limits.Params = def.Params
	}
	c.Checks.Test = strings.TrimSpace(c.Checks.Test)
	c.Checks.Lint = strings.TrimSpace(c.Checks.Lint)
	c.Checks.Build = strings.TrimSpace(c.Checks.Build)
	if c.Checks.Timeout <= 0 {
		c.Checks.Timeout = defaultChecksTimeout
	}
}

// validateChecks rejects commands that would need a shell before anything is
// saved or run.
func (c *Config) validateChecks() error {
	for _, entry := range []struct {
		name    string
		command string
	}{
		{"test", c.Checks.Test},
		{"lint", c.Checks.Lint},
		{"build", c.Checks.Build},
	} {
		if entry.command == "" {
			continue
		}
		if _, err := checkrun.Split(entry.command); err != nil {
			return fmt.Errorf("checks.%s: %w", entry.name, err)
		}
	}
	return nil
}
