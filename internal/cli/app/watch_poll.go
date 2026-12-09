package app

import (
	"context"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aldzikra/koala/pkg/git"
)

func (w *repoWatcher) poll(ctx context.Context) {
	last := w.fingerprint(ctx)
	ticker := time.NewTicker(w.app.pollInterval())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			next := w.fingerprint(ctx)
			if next != last {
				last = next
				w.notify()
			}
		}
	}
}

func (w *repoWatcher) fingerprint(ctx context.Context) string {
	timeout, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := git.New(w.root).StatusPorcelainZ(timeout)
	if err != nil {
		out = ""
	}
	var mtime int64
	if info, statErr := os.Stat(filepath.Join(w.gitDir, "index")); statErr == nil {
		mtime = info.ModTime().UnixNano()
	}
	hash := fnv.New64a()
	_, _ = io.WriteString(hash, out)
	_, _ = io.WriteString(hash, "|"+strconv.FormatInt(mtime, 10))
	return strconv.FormatUint(hash.Sum64(), 16)
}

func resolveGitDir(root string) (string, bool) {
	rootFS, err := os.OpenRoot(root)
	if err != nil {
		return "", false
	}
	defer func() { _ = rootFS.Close() }()
	info, err := rootFS.Stat(".git")
	if err != nil {
		return "", false
	}
	if info.IsDir() {
		return filepath.Join(root, ".git"), true
	}
	file, err := rootFS.Open(".git")
	if err != nil {
		return "", false
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, 4096))
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(data))
	target, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return "", false
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return "", false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, target)
	}
	return filepath.Clean(target), true
}

func isDirPath(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.IsDir()
}

func isWatchLimit(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "no space left") ||
		strings.Contains(lower, "too many open files") ||
		strings.Contains(lower, "inotify")
}

func joinRel(rel, name string) string {
	if rel == "" || rel == "." {
		return name
	}
	return rel + "/" + name
}
