// prepare.go builds the Context: filter, order by risk, batch, and collect
// hotspots.
package review

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/aldzikra/koala/internal/codeinspect"
	"github.com/aldzikra/koala/pkg/gh"
	"github.com/aldzikra/koala/pkg/git"
)

// Default batch size: what a model can review well and a tool result can hold.
const (
	DefaultMaxLines = 3000
	DefaultMaxBytes = 70 << 10
)

// Prepare builds the review context of one batch. Secrets are masked in
// everything it returns.
func Prepare(in Input, opts Options) Context {
	if opts.MaxLines <= 0 {
		opts.MaxLines = DefaultMaxLines
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = DefaultMaxBytes
	}
	out := Context{Meta: maskMeta(in), Anchors: Anchors{}}
	files := parseDiff(in.Diff)
	var kept []fileDiff
	for _, file := range files {
		anchor(out.Anchors, file)
		out.All = append(out.All, maskHunks(file.hunks, len(in.Diff)*2+1)...)
		if reason := skipReason(file, in.Contents[file.path]); reason != "" {
			out.Skipped = append(out.Skipped, Skipped{Path: file.path, Reason: reason})
			continue
		}
		kept = append(kept, file)
	}
	changed := changedPaths(in, files)
	sortByRisk(kept, in, changed)

	batches := batch(kept, opts)
	out.Batches = max(len(batches), 1)
	out.Batch = min(max(opts.Batch, 0), out.Batches-1)
	for i, group := range batches {
		for _, file := range group {
			if i != out.Batch {
				out.Unreviewed = append(out.Unreviewed, file.path)
				continue
			}
			out.Hunks = append(out.Hunks, maskHunks(file.hunks, opts.MaxBytes)...)
		}
	}
	out.Hotspots = hotspots(in, kept, changed)
	out.Risk = risk(in, kept, changed)
	out.Summary = summary(in, files)
	return out
}

func anchor(anchors Anchors, file fileDiff) {
	for i, hunk := range file.hunks {
		for _, line := range hunk.Lines {
			if line.Right > 0 {
				anchors.add(file.path, SideRight, line.Right, i)
			}
			if line.Left > 0 {
				anchors.add(file.path, SideLeft, line.Left, i)
			}
		}
	}
}

func changedPaths(in Input, files []fileDiff) []string {
	var paths []string
	for _, file := range in.Files {
		paths = append(paths, file.Path)
	}
	for _, file := range files {
		if !slices.Contains(paths, file.path) {
			paths = append(paths, file.path)
		}
	}
	return paths
}

func hasSecret(in Input, file string) bool {
	for _, finding := range in.Secrets {
		if finding.Path == file {
			return true
		}
	}
	return false
}

func sortByRisk(files []fileDiff, in Input, changed []string) {
	slices.SortStableFunc(files, func(a, b fileDiff) int {
		return cmp.Or(
			cmp.Compare(rank(a.path, hasSecret(in, a.path), changed), rank(b.path, hasSecret(in, b.path), changed)),
			cmp.Compare(a.path, b.path),
		)
	})
}

func size(file fileDiff) int {
	total := 0
	for _, hunk := range file.hunks {
		total += len(hunk.Header)
		for _, line := range hunk.Lines {
			total += len(line.Text) + 12
		}
	}
	return total
}

// batch packs files in order. A file larger than a batch gets its own.
func batch(files []fileDiff, opts Options) [][]fileDiff {
	var out [][]fileDiff
	lines, bytes := 0, 0
	for _, file := range files {
		n, b := file.changed(), size(file)
		if len(out) == 0 || lines+n > opts.MaxLines || bytes+b > opts.MaxBytes {
			out = append(out, nil)
			lines, bytes = 0, 0
		}
		out[len(out)-1] = append(out[len(out)-1], file)
		lines, bytes = lines+n, bytes+b
	}
	return out
}

// maskHunks redacts secrets and cuts a single oversized file, saying so.
func maskHunks(hunks []Hunk, maxBytes int) []Hunk {
	used := 0
	var out []Hunk
	for _, hunk := range hunks {
		texts := make([]string, len(hunk.Lines))
		for i, line := range hunk.Lines {
			texts[i] = string(line.Kind) + line.Text
		}
		masked := strings.Split(git.MaskSecrets(strings.Join(texts, "\n")), "\n")
		lines := make([]Line, 0, len(hunk.Lines))
		for i, line := range hunk.Lines {
			if used += len(line.Text) + 12; used > maxBytes {
				lines = append(lines, Line{Kind: ' ', Text: "… the rest of this file is too large and was not reviewed"})
				hunk.Lines = lines
				return append(out, hunk)
			}
			line.Text = masked[i][1:]
			lines = append(lines, line)
		}
		hunk.Lines = lines
		out = append(out, hunk)
	}
	return out
}

func maskMeta(in Input) gh.PRMeta {
	meta := in.Meta
	meta.Title = git.MaskSecrets(meta.Title)
	meta.Body = git.MaskSecrets(meta.Body)
	return meta
}

func failed(conclusion string) bool {
	switch strings.ToUpper(conclusion) {
	case "FAILURE", "FAIL", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE", "ERROR":
		return true
	}
	return false
}

func hotspots(in Input, files []fileDiff, changed []string) []Hotspot {
	var out []Hotspot
	for _, check := range in.Checks {
		if failed(check.Conclusion) {
			out = append(out, Hotspot{Reason: "CI check failed: " + check.Name})
		}
	}
	for _, s := range in.Secrets {
		out = append(out, Hotspot{Path: s.Path, Line: s.Line, Reason: s.Detail})
	}
	for _, file := range files {
		if untested(file.path, changed) {
			out = append(out, Hotspot{Path: file.path, Reason: "code changed without a matching test change"})
		}
		out = append(out, findingSpots(file, in.Findings)...)
	}
	return out
}

// findingSpots keeps findings that point into the diff, or at the whole file.
func findingSpots(file fileDiff, findings []codeinspect.Finding) []Hotspot {
	touched := Anchors{}
	anchor(touched, file)
	var out []Hotspot
	for _, f := range findings {
		if f.Path != file.path {
			continue
		}
		if _, ok := touched.Hunk(f.Path, SideRight, f.Line); !ok && f.Line > 1 {
			continue
		}
		out = append(out, Hotspot{Path: f.Path, Line: f.Line, Reason: f.Message})
	}
	return out
}

func risk(in Input, files []fileDiff, changed []string) string {
	var high, medium []string
	if len(in.Secrets) > 0 {
		high = append(high, "possible secret in the diff")
	}
	if slices.ContainsFunc(files, func(f fileDiff) bool { return securityPath.MatchString(f.path) }) {
		high = append(high, "security-related files")
	}
	if slices.ContainsFunc(in.Checks, func(c gh.Check) bool { return failed(c.Conclusion) }) {
		high = append(high, "failing CI")
	}
	if slices.ContainsFunc(files, func(f fileDiff) bool { return rank(f.path, false, changed) == rankMigration }) {
		medium = append(medium, "database migration")
	}
	if slices.ContainsFunc(files, func(f fileDiff) bool { return untested(f.path, changed) }) {
		medium = append(medium, "code without tests")
	}
	switch {
	case len(high) > 0:
		return "high: " + strings.Join(append(high, medium...), ", ")
	case len(medium) > 0:
		return "medium: " + strings.Join(medium, ", ")
	}
	return "low"
}

func summary(in Input, files []fileDiff) string {
	added, removed := 0, 0
	for _, file := range files {
		for _, hunk := range file.hunks {
			for _, line := range hunk.Lines {
				switch line.Kind {
				case '+':
					added++
				case '-':
					removed++
				}
			}
		}
	}
	draft := ""
	if in.Meta.IsDraft {
		draft = " (draft)"
	}
	return fmt.Sprintf("PR #%d%s by %s · %s ← %s · +%d -%d in %d files",
		in.Meta.Number, draft, in.Meta.Author, in.Meta.Base, in.Meta.Head, added, removed, len(files))
}
