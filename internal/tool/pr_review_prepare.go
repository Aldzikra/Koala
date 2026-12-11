// pr_review_prepare.go gathers a pull request without touching the working
// tree.
package tool

import (
	"context"
	"sort"
	"strconv"

	"github.com/aldzikra/koala/internal/codeinspect"
	"github.com/aldzikra/koala/internal/review"
	"github.com/aldzikra/koala/pkg/gh"
	"github.com/aldzikra/koala/pkg/gitsec"
)

const (
	maxReviewFiles = 200
	maxReviewBytes = 512 << 10
)

func (t *PRReviewTool) prepare(ctx context.Context, in prReviewArgs) (Result, error) {
	input, err := t.collect(ctx, in.Number)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	out := review.Prepare(input, review.Options{Batch: in.Batch - 1})
	t.mu.Lock()
	defer t.mu.Unlock()
	t.prepared[input.Meta.Number] = &prepared{meta: input.Meta, anchors: out.Anchors, hunks: out.All}
	t.last = input.Meta.Number
	return truncated(out.String()), nil
}

func (t *PRReviewTool) collect(ctx context.Context, number int) (review.Input, error) {
	var in review.Input
	ref := ""
	if number > 0 {
		ref = strconv.Itoa(number)
	}
	pr, err := t.client.PRView(ctx, ref)
	if err != nil {
		return in, err
	}
	in.Checks = pr.Checks
	if in.Meta, err = t.client.PRMeta(ctx, pr.Number); err != nil {
		return in, err
	}
	if in.Files, err = t.client.PRFiles(ctx, pr.Number); err != nil {
		return in, err
	}
	if in.Diff, err = t.client.PRDiff(ctx, pr.Number); err != nil {
		return in, err
	}
	in.Secrets = gitsec.ScanDiff(in.Diff)
	in.Contents, in.Findings = t.inspect(ctx, in.Meta, in.Files)
	return in, nil
}

// inspect reads the changed files at the head commit. It is best effort: a
// review still works from the diff alone.
func (t *PRReviewTool) inspect(ctx context.Context, meta gh.PRMeta, files []gh.PRFile) (map[string]string, []codeinspect.Finding) {
	contents := map[string]string{}
	if err := t.gitClient.FetchPR(ctx, meta.Number); err != nil {
		return contents, nil
	}
	for _, file := range files[:min(len(files), maxReviewFiles)] {
		if file.Status == "removed" {
			continue
		}
		content, err := t.gitClient.ShowFile(ctx, meta.HeadSHA, file.Path)
		if err == nil && len(content) <= maxReviewBytes {
			contents[file.Path] = content
		}
	}
	report, err := codeinspect.Inspect(ctx, contentSource(contents), codeinspect.Options{Limits: t.limits})
	if err != nil {
		return contents, nil
	}
	return contents, report.Findings
}

// contentSource serves files already read from a commit.
type contentSource map[string]string

func (s contentSource) ReadFile(_ context.Context, path string) (string, bool, error) {
	content, ok := s[path]
	return content, ok, nil
}

func (s contentSource) Files(context.Context) ([]string, error) {
	files := make([]string, 0, len(s))
	for file := range s {
		files = append(files, file)
	}
	sort.Strings(files)
	return files, nil
}

func (s contentSource) Dirs(context.Context, int) ([]string, error) { return nil, nil }

func (s contentSource) RemoteURL(context.Context) (string, error) { return "", nil }
