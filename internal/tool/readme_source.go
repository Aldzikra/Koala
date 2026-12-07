package tool

import (
	"context"
	"errors"

	"github.com/aldzikra/koala/internal/projectscan"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
)

// readmeSource adapts the repository and git services to projectscan.Source.
type readmeSource struct {
	repoRoot  string
	repoSvc   *repository.Service
	gitClient *git.Client

	loaded  bool
	tree    repository.Tree
	treeErr error
}

func newReadmeSource(repoRoot string, repoSvc *repository.Service, gitClient *git.Client) *readmeSource {
	return &readmeSource{repoRoot: repoRoot, repoSvc: repoSvc, gitClient: gitClient}
}

var (
	_ projectscan.Source    = (*readmeSource)(nil)
	_ projectscan.RootNamer = (*readmeSource)(nil)
)

// loadTree reads the repository tree once and reuses it for files and dirs.
func (s *readmeSource) loadTree(ctx context.Context) (repository.Tree, error) {
	if s.loaded {
		return s.tree, s.treeErr
	}
	s.tree, s.treeErr = s.repoSvc.Tree(ctx, s.repoRoot)
	s.loaded = true
	return s.tree, s.treeErr
}

func (s *readmeSource) ReadFile(ctx context.Context, rel string) (string, bool, error) {
	fc, err := s.repoSvc.ReadFile(ctx, s.repoRoot, rel)
	if err != nil {
		return "", false, err
	}
	if fc.Truncated {
		return "", false, nil
	}
	return fc.Content, true, nil
}

func (s *readmeSource) Files(ctx context.Context) ([]string, error) {
	tree, err := s.loadTree(ctx)
	if err != nil {
		return nil, err
	}
	files := make([]string, 0, len(tree.Entries))
	for _, entry := range tree.Entries {
		if !entry.IsDir {
			files = append(files, entry.Path)
		}
	}
	return files, nil
}

func (s *readmeSource) Dirs(ctx context.Context, _ int) ([]string, error) {
	tree, err := s.loadTree(ctx)
	if err != nil {
		return nil, err
	}
	dirs := make([]string, 0, len(tree.Entries))
	for _, entry := range tree.Entries {
		if entry.IsDir {
			dirs = append(dirs, entry.Path)
		}
	}
	return dirs, nil
}

func (s *readmeSource) RemoteURL(ctx context.Context) (string, error) {
	if s.gitClient == nil {
		return "", errors.New("git client is not configured")
	}
	return s.gitClient.RemoteURL(ctx)
}

func (s *readmeSource) Root() string { return s.repoRoot }
