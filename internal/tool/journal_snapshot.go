// journal_snapshot.go captures repository state around a tool call.
package tool

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
)

// maxUndoFile is the largest file body kept for undo.
const maxUndoFile = 2 << 20

// journalRepo is the repository the recorder and the undo tool look at.
type journalRepo struct {
	root    string
	repoSvc *repository.Service
	client  *git.Client
}

type fileSnapshot struct {
	body []byte
	sha  string
	mode uint32
	// problem explains why this file cannot be restored.
	problem string
}

type repoSnapshot struct {
	branch, head string
	tips         map[string]string
	index        map[string]string
	unmerged     bool
	stashes      []git.LogEntry
	files        map[string]fileSnapshot
}

func (r journalRepo) snapshot(ctx context.Context, scope journalScope, paths []string) (repoSnapshot, error) {
	s := repoSnapshot{files: make(map[string]fileSnapshot)}
	for _, p := range paths {
		s.files[p] = r.readFile(p)
	}
	if !scope.refs && !scope.index && !scope.stash {
		return s, nil
	}
	var err error
	if s.branch, err = r.client.CurrentBranch(ctx); err != nil {
		return s, err
	}
	// A repository without commits has no HEAD yet.
	s.head, _ = r.client.ResolveRef(ctx, "HEAD")
	if s.tips, err = r.client.BranchTips(ctx); err != nil {
		return s, err
	}
	if s.index, s.unmerged, err = r.client.IndexEntries(ctx); err != nil {
		return s, err
	}
	s.stashes, err = r.client.Stashes(ctx)
	return s, err
}

// paths resolves the files a scope names, plus what its directories hold now.
func (r journalRepo) paths(scope journalScope) []string {
	var out []string
	for _, p := range scope.files {
		if rel, err := r.repoSvc.ResolveWrite(r.root, p); err == nil {
			out = append(out, rel)
		}
	}
	for _, dir := range scope.dirs {
		entries, err := os.ReadDir(r.root + "/" + dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				out = append(out, path.Join(dir, e.Name()))
			}
		}
	}
	return out
}

// readFile reads through os.Root, so a symlink cannot lead outside the
// repository. A missing file has an empty hash.
func (r journalRepo) readFile(rel string) fileSnapshot {
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return fileSnapshot{problem: err.Error()}
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return fileSnapshot{}
	}
	if err != nil || !info.Mode().IsRegular() {
		return fileSnapshot{sha: "?", problem: rel + " is not a regular file"}
	}
	body, err := root.ReadFile(rel)
	if err != nil {
		return fileSnapshot{sha: "?", problem: err.Error()}
	}
	snap := fileSnapshot{body: body, sha: hashBytes(body), mode: uint32(info.Mode().Perm())}
	if len(body) > maxUndoFile {
		snap.body, snap.problem = nil, rel+" is larger than 2 MB"
	}
	return snap
}

func hashBytes(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return strings.TrimSpace(sha)
}
