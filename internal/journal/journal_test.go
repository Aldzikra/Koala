package journal

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/session"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	db, err := session.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewService(NewRepository(db), t.TempDir())
}

func TestRecordSavesPrivateBodies(t *testing.T) {
	ctx, svc := context.Background(), newTestService(t)
	id, err := svc.Record(ctx, Entry{RepoRoot: "/r", Kind: KindAction, Tool: "write_file"},
		map[string][]byte{"0.before": []byte("old")})
	require.NoError(t, err)

	info, err := os.Stat(filepath.Join(svc.entryDir("/r", id), "0.before"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	body, err := svc.Blob("/r", id, "0.before")
	require.NoError(t, err)
	assert.Equal(t, "old", string(body))

	_, err = svc.Get(ctx, "/other", id)
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestRetentionByAgeAndCount(t *testing.T) {
	ctx, svc := context.Background(), newTestService(t)
	now := time.Now()
	svc.now = func() time.Time { return now.Add(-31 * 24 * time.Hour) }
	old, err := svc.Record(ctx, Entry{RepoRoot: "/r", Kind: KindAction}, map[string][]byte{"b": nil})
	require.NoError(t, err)

	svc.now = func() time.Time { return now }
	for range maxEntries + 3 {
		_, err = svc.Record(ctx, Entry{RepoRoot: "/r", Kind: KindAction}, nil)
		require.NoError(t, err)
	}
	entries, err := svc.List(ctx, "/r", 0)
	require.NoError(t, err)
	assert.Len(t, entries, maxEntries)
	_, err = svc.Get(ctx, "/r", old)
	assert.ErrorIs(t, err, ErrNotFound)
	assert.NoDirExists(t, svc.entryDir("/r", old))
}

func TestInvertIsItsOwnInverse(t *testing.T) {
	change := Change{
		Head:  &Move{Before: "a", After: "b"},
		Refs:  []Ref{{Name: "b", After: "1"}},
		Index: []IndexPath{{Path: "f", Before: "x"}},
		Files: []File{{Path: "f", BeforeSHA: "1", AfterSHA: "2", BeforeBlob: "p", AfterBlob: "q"}},
		Stash: &Stash{Op: StashPush, SHA: "s"},
	}
	assert.Equal(t, change, change.Invert().Invert())
	assert.Equal(t, StashUnpush, change.Invert().Stash.Op)
	assert.Equal(t, StashPush, change.Stash.Op, "invert must not modify the original")
}
