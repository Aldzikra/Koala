// security_watch.go keeps the sidebar audit fresh. Ignore-file edits are the
// ones that can change a result without changing a tracked file, so they get an
// immediate audit; everything else is throttled and a slow poll still catches
// changes the watcher misses.
package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	securityPollInterval = 60 * time.Second
	securityRetryDelay   = 30 * time.Second
)

// securityPoll schedules the next light audit while the TUI is open.
func (m *model) securityPoll() tea.Cmd {
	if m.app.Repo == nil {
		return nil
	}
	return tea.Tick(securityPollInterval, func(time.Time) tea.Msg { return securityPollMsg{} })
}

// watchIgnores fingerprints the ignore files in the background, so repo change
// signals can tell whether the SECURITY findings need a fresh audit.
func (m *model) watchIgnores() tea.Cmd {
	if m.app.Repo == nil {
		return nil
	}
	root := m.app.RepoRoot
	return func() tea.Msg {
		return ignoreStampMsg{stamp: ignoreStamp(root)}
	}
}

// applyIgnoreStamp audits immediately when an ignore file changed and falls
// back to the normal throttle otherwise.
func (m *model) applyIgnoreStamp(stamp string) tea.Cmd {
	changed := m.audit.stamp != "" && stamp != m.audit.stamp
	m.audit.stamp = stamp
	if !changed {
		return m.auditThrottled()
	}
	// A new ignore rule changes completion results too, not just findings.
	return tea.Batch(m.loadFiles, m.loadSecurity())
}

// retrySecurity schedules one retry after a failed audit.
func (m *model) retrySecurity() tea.Cmd {
	if m.audit.scheduled {
		return nil
	}
	m.audit.scheduled = true
	return tea.Tick(securityRetryDelay, func(time.Time) tea.Msg { return securityDueMsg{} })
}

// ignoreStamp hashes the mtime and size of every ignore source that applies to
// the repository: .gitignore files at any depth, .koala.yaml, the repository
// exclude file, and the global excludes file.
func ignoreStamp(root string) string {
	paths := ignoreFiles(root)
	sum := sha256.New()
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		sum.Write([]byte(path))
		sum.Write([]byte(strconv.FormatInt(info.ModTime().UnixNano(), 10)))
		sum.Write([]byte(strconv.FormatInt(info.Size(), 10)))
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func ignoreFiles(root string) []string {
	var paths []string
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if path == root {
				return nil
			}
			name := entry.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" || name == ".cache" {
				return filepath.SkipDir
			}
			return nil
		}
		switch entry.Name() {
		case ".gitignore", ".koala.yaml":
			paths = append(paths, path)
		}
		return nil
	})
	paths = append(paths, filepath.Join(root, ".git", "info", "exclude"))
	paths = append(paths, globalExcludes(root)...)
	sort.Strings(paths)
	return paths
}

func globalExcludes(root string) []string {
	var out []string
	if configured := gitExcludesPath(root); configured != "" {
		out = append(out, configured)
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		out = append(out, filepath.Join(xdg, "git", "ignore"))
	} else if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".config", "git", "ignore"))
	}
	return out
}

func gitExcludesPath(root string) string {
	cmd := exec.Command("git", "-C", root, "config", "--path", "--get", "core.excludesFile") //nolint:gosec // root is the trusted repository path from the app
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	path := strings.TrimSpace(string(out))
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[2:])
		}
	}
	return path
}
