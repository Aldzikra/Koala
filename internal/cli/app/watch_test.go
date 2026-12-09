package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/repository"
)

type watchHarness struct {
	app    *App
	cancel context.CancelFunc
	signal <-chan struct{}
}

func newWatchHarness(t *testing.T, forcePoll bool) *watchHarness {
	t.Helper()
	return newWatchHarnessWith(t, forcePoll, nil)
}

func newWatchHarnessWith(t *testing.T, forcePoll bool, setup func(string)) *watchHarness {
	t.Helper()
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	if setup != nil {
		setup(root)
	}

	cfg := &config.Config{}
	cfg.UI.Watch = true
	cfg.UI.WatchDebounce = 100 * time.Millisecond
	cfg.UI.WatchPoll = 50 * time.Millisecond
	application := &App{
		Cfg:       cfg,
		RepoRoot:  root,
		Repo:      repository.NewService(repository.Options{}),
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		forcePoll: forcePoll,
	}
	ctx, cancel := context.WithCancel(context.Background())
	signal, err := application.WatchRepo(ctx)
	require.NoError(t, err)
	require.NotNil(t, signal)
	t.Cleanup(cancel)

	return &watchHarness{app: application, cancel: cancel, signal: signal}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func waitSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case _, ok := <-signal:
		require.True(t, ok, "watcher closed before it reported a change")
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not report a change")
	}
}

func assertNoSignal(t *testing.T, signal <-chan struct{}, window time.Duration) {
	t.Helper()
	select {
	case <-signal:
		t.Fatal("unexpected watcher signal")
	case <-time.After(window):
	}
}

func TestWatchRepoReportsWrites(t *testing.T) {
	h := newWatchHarness(t, false)
	require.Equal(t, "fsnotify", h.app.WatchMode())

	require.NoError(t, os.WriteFile(filepath.Join(h.app.RepoRoot, "tracked.txt"), []byte("one"), 0o600))
	waitSignal(t, h.signal)
}

func TestWatchRepoDebouncesBursts(t *testing.T) {
	h := newWatchHarness(t, false)
	path := filepath.Join(h.app.RepoRoot, "burst.txt")
	for i := 0; i < 5; i++ {
		require.NoError(t, os.WriteFile(path, []byte{byte('a' + i)}, 0o600))
		time.Sleep(10 * time.Millisecond)
	}
	waitSignal(t, h.signal)
	assertNoSignal(t, h.signal, 250*time.Millisecond)
}

func TestWatchRepoIgnoresGitignoredAndTempFiles(t *testing.T) {
	h := newWatchHarnessWith(t, false, func(root string) {
		require.NoError(t, os.WriteFile(filepath.Join(root, ".gitignore"), []byte("ignored.txt\n"), 0o600))
	})
	root := h.app.RepoRoot

	require.NoError(t, os.WriteFile(filepath.Join(root, "ignored.txt"), []byte("no"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "draft.swp"), []byte("no"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "4913"), []byte("no"), 0o600))
	assertNoSignal(t, h.signal, 300*time.Millisecond)

	require.NoError(t, os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("yes"), 0o600))
	waitSignal(t, h.signal)
}

func TestWatchRepoDetectsNewDirectoryContents(t *testing.T) {
	h := newWatchHarness(t, false)
	dir := filepath.Join(h.app.RepoRoot, "newdir")
	require.NoError(t, os.Mkdir(dir, 0o755))
	waitSignal(t, h.signal)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "inside.txt"), []byte("hello"), 0o600))
	waitSignal(t, h.signal)
}

func TestWatchRepoDetectsExternalStaging(t *testing.T) {
	h := newWatchHarness(t, false)
	path := filepath.Join(h.app.RepoRoot, "staged.txt")
	require.NoError(t, os.WriteFile(path, []byte("hello"), 0o600))
	waitSignal(t, h.signal)

	runGit(t, h.app.RepoRoot, "add", "staged.txt")
	waitSignal(t, h.signal)

	runGit(t, h.app.RepoRoot, "-c", "user.name=Koala", "-c", "user.email=koala@example.com",
		"commit", "-q", "-m", "one")
	waitSignal(t, h.signal)
}

func TestWatchRepoPollingFallback(t *testing.T) {
	h := newWatchHarness(t, true)
	require.Equal(t, "poll", h.app.WatchMode())

	time.Sleep(150 * time.Millisecond)
	require.NoError(t, os.WriteFile(filepath.Join(h.app.RepoRoot, "polled.txt"), []byte("one"), 0o600))
	waitSignal(t, h.signal)
}

func TestWatchRepoDisabled(t *testing.T) {
	application := &App{Cfg: &config.Config{}}
	signal, err := application.WatchRepo(context.Background())
	require.NoError(t, err)
	assert.Nil(t, signal)
	assert.Equal(t, "off", application.WatchMode())
}

func TestWatchRepoStopsWithContext(t *testing.T) {
	before := runtime.NumGoroutine()
	h := newWatchHarness(t, false)
	h.cancel()

	require.Eventually(t, func() bool {
		select {
		case _, ok := <-h.signal:
			return !ok
		default:
			return false
		}
	}, 2*time.Second, 10*time.Millisecond, "the signal channel must close")
	require.Eventually(t, func() bool {
		return runtime.NumGoroutine() <= before+3
	}, 2*time.Second, 20*time.Millisecond, "watcher goroutines must stop")
}

func TestResolveGitDirFile(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(t.TempDir(), "worktrees", "wt")
	require.NoError(t, os.MkdirAll(real, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: "+real+"\n"), 0o600))

	dir, ok := resolveGitDir(root)
	require.True(t, ok)
	assert.Equal(t, real, dir)
}

func TestResolveGitDirRejectsMissing(t *testing.T) {
	_, ok := resolveGitDir(t.TempDir())
	assert.False(t, ok)
}
