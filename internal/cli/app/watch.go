package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	watchOff int32 = iota
	watchFSNotify
	watchPolling
)

// WatchMode reports how the current watcher receives changes: "fsnotify",
// "poll", or "off" when watching is disabled or unavailable.
func (a *App) WatchMode() string {
	if a == nil {
		return "off"
	}
	switch a.watch.Load() {
	case watchFSNotify:
		return "fsnotify"
	case watchPolling:
		return "poll"
	default:
		return "off"
	}
}

func (a *App) setWatchMode(mode int32) {
	a.watch.Store(mode)
}

func (a *App) logger() *slog.Logger {
	if a.log != nil {
		return a.log
	}
	return slog.Default()
}

// WatchRepo reports, debounced, that the working tree or the git index changed.
// The channel closes when ctx is done. It falls back to polling when fsnotify
// cannot watch the repository.
func (a *App) WatchRepo(ctx context.Context) (<-chan struct{}, error) {
	if a == nil || a.Cfg == nil || !a.Cfg.UI.Watch {
		return nil, nil
	}
	a.setWatchMode(watchOff)
	root := filepath.Clean(a.RepoRoot)
	gitDir, ok := resolveGitDir(root)
	if !ok {
		return nil, nil
	}
	if a.forcePoll {
		return a.startPolling(ctx, root, gitDir), nil
	}
	signal, err := a.startFSNotify(ctx, root, gitDir)
	if err == nil {
		return signal, nil
	}
	a.logger().Info("git watch: polling fallback", "reason", err, "interval", a.pollInterval())
	return a.startPolling(ctx, root, gitDir), nil
}

func (a *App) startFSNotify(ctx context.Context, root, gitDir string) (<-chan struct{}, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w := &repoWatcher{
		app:      a,
		watcher:  watcher,
		root:     root,
		gitDir:   gitDir,
		signal:   make(chan struct{}, 1),
		debounce: a.debounce(),
	}
	if err := w.watchTree(ctx, "."); err != nil {
		_ = watcher.Close()
		return nil, err
	}
	if err := w.watchGit(); err != nil {
		_ = watcher.Close()
		return nil, err
	}
	a.setWatchMode(watchFSNotify)
	go w.run(ctx)
	return w.signal, nil
}

func (a *App) startPolling(ctx context.Context, root, gitDir string) <-chan struct{} {
	signal := make(chan struct{}, 1)
	w := &repoWatcher{app: a, root: root, gitDir: gitDir, signal: signal}
	a.setWatchMode(watchPolling)
	go func() {
		defer close(signal)
		w.poll(ctx)
	}()
	return signal
}

func (a *App) debounce() time.Duration {
	if d := a.Cfg.UI.WatchDebounce; d > 0 {
		return d
	}
	return 300 * time.Millisecond
}

func (a *App) pollInterval() time.Duration {
	if d := a.Cfg.UI.WatchPoll; d > 0 {
		return d
	}
	return 2 * time.Second
}

type repoWatcher struct {
	app      *App
	watcher  *fsnotify.Watcher
	root     string
	gitDir   string
	signal   chan struct{}
	debounce time.Duration
}

func (w *repoWatcher) run(ctx context.Context) {
	defer close(w.signal)
	if w.watcher != nil {
		defer func() { _ = w.watcher.Close() }()
	}
	if !w.watchEvents(ctx) {
		w.app.setWatchMode(watchPolling)
		w.poll(ctx)
	}
}

func (w *repoWatcher) watchEvents(ctx context.Context) bool {
	var timer *time.Timer
	var tick <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return true
		case event, ok := <-w.watcher.Events:
			if !ok {
				return true
			}
			if !w.relevant(event) {
				continue
			}
			if !w.process(ctx, event) {
				return false
			}
			timer, tick = resetTimer(timer, tick, w.debounce)
		case err, ok := <-w.watcher.Errors:
			if !ok {
				return true
			}
			if !w.processError(err) {
				return false
			}
		case <-tick:
			w.notify()
			timer, tick = nil, nil
		}
	}
}

func (w *repoWatcher) process(ctx context.Context, event fsnotify.Event) bool {
	if err := w.handle(ctx, event); err != nil {
		if isWatchLimit(err) {
			w.fallback(err)
			return false
		}
		w.app.logger().Warn("git watch: event failed", "error", err)
	}
	return true
}

func (w *repoWatcher) processError(err error) bool {
	if !isWatchLimit(err) {
		w.app.logger().Warn("git watch: fsnotify error", "error", err)
		return true
	}
	w.fallback(err)
	return false
}

func (w *repoWatcher) fallback(err error) {
	w.app.logger().Info("git watch: polling fallback", "reason", err, "interval", w.app.pollInterval())
}

func resetTimer(timer *time.Timer, tick <-chan time.Time, d time.Duration) (*time.Timer, <-chan time.Time) {
	if timer == nil {
		timer = time.NewTimer(d)
		return timer, timer.C
	}
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(d)
	return timer, tick
}

func (w *repoWatcher) notify() {
	select {
	case w.signal <- struct{}{}:
	default:
	}
}

func (w *repoWatcher) watchTree(ctx context.Context, rel string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := w.watcher.Add(w.path(rel)); err != nil {
		return err
	}
	entries, err := w.app.Repo.ListDir(ctx, w.root, rel)
	if err != nil {
		if rel == "." {
			return err
		}
		return nil
	}
	for _, entry := range entries {
		if entry.IsDir {
			if err := w.watchTree(ctx, joinRel(rel, entry.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *repoWatcher) watchGit() error {
	if err := w.watcher.Add(w.gitDir); err != nil {
		return err
	}
	return w.watchRefs(filepath.Join(w.gitDir, "refs", "heads"))
}

func (w *repoWatcher) watchRefs(dir string) error {
	if err := w.watcher.Add(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
			if err := w.watchRefs(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *repoWatcher) relevant(event fsnotify.Event) bool {
	name := filepath.Clean(event.Name)
	if w.underGit(name) {
		return w.gitChanged(name)
	}
	return w.worktreeChanged(event)
}

func (w *repoWatcher) underGit(name string) bool {
	return name == w.gitDir || strings.HasPrefix(name, w.gitDir+string(os.PathSeparator))
}

func (w *repoWatcher) gitChanged(name string) bool {
	if name == filepath.Join(w.gitDir, "index") || name == filepath.Join(w.gitDir, "HEAD") {
		return true
	}
	refs := filepath.Join(w.gitDir, "refs", "heads")
	return strings.HasPrefix(name, refs+string(os.PathSeparator))
}

func (w *repoWatcher) worktreeChanged(event fsnotify.Event) bool {
	if event.Op&^fsnotify.Chmod == 0 {
		return false
	}
	rel, ok := w.relative(event.Name)
	if !ok || w.ignoredTemp(filepath.Base(event.Name)) {
		return false
	}
	isDir := event.Op&fsnotify.Create != 0 && isDirPath(event.Name)
	return !w.app.Repo.Ignored(w.root, rel, isDir)
}

func (w *repoWatcher) ignoredTemp(name string) bool {
	return name == "4913" || strings.HasPrefix(name, ".#") ||
		strings.HasSuffix(name, "~") || strings.HasSuffix(name, ".swp")
}

func (w *repoWatcher) relative(name string) (string, bool) {
	rel, err := filepath.Rel(w.root, name)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func (w *repoWatcher) handle(ctx context.Context, event fsnotify.Event) error {
	name := filepath.Clean(event.Name)
	if event.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
		w.dropTree(name)
		return nil
	}
	if event.Op&fsnotify.Create == 0 || !isDirPath(name) {
		return nil
	}
	rel, ok := w.relative(name)
	if !ok {
		return nil
	}
	return w.watchTree(ctx, rel)
}

func (w *repoWatcher) dropTree(name string) {
	prefix := name + string(os.PathSeparator)
	for _, watched := range w.watcher.WatchList() {
		if watched == name || strings.HasPrefix(watched, prefix) {
			_ = w.watcher.Remove(watched)
		}
	}
}

func (w *repoWatcher) path(rel string) string {
	if rel == "" || rel == "." {
		return w.root
	}
	return filepath.Join(w.root, filepath.FromSlash(rel))
}
