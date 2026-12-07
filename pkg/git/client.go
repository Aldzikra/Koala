package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var whitelistedSubcommands = map[string]bool{
	"status":       true,
	"diff":         true,
	"log":          true,
	"add":          true,
	"commit":       true,
	"branch":       true,
	"switch":       true,
	"checkout":     true,
	"stash":        true,
	"fetch":        true,
	"pull":         true,
	"push":         true,
	"apply":        true,
	"restore":      true,
	"blame":        true,
	"show":         true,
	"merge-base":   true,
	"rev-parse":    true,
	"ls-files":     true,
	"update-ref":   true,
	"for-each-ref": true,
	"diff-tree":    true,
	"remote":       true,
}

// Client wraps git operations in a repository sandbox.
type Client struct {
	repoRoot string
}

// New creates a new git client for the given repository root.
func New(repoRoot string) *Client {
	return &Client{repoRoot: repoRoot}
}

func (c *Client) run(ctx context.Context, args ...string) (string, string, error) {
	return c.runInput(ctx, "", args...)
}

// runInput runs git with optional stdin. Arguments are validated exactly like
// run so patch input cannot bypass the subcommand whitelist.
func (c *Client) runInput(ctx context.Context, input string, args ...string) (string, string, error) {
	if len(args) == 0 {
		return "", "", fmt.Errorf("%w: empty subcommand", ErrInvalidSubcommand)
	}
	subcmd := args[0]
	if !whitelistedSubcommands[subcmd] {
		return "", "", fmt.Errorf("%w: %s", ErrInvalidSubcommand, subcmd)
	}

	// Reject force flags
	for _, arg := range args {
		if arg == "--force" || arg == "-f" || strings.HasPrefix(arg, "--force=") || strings.HasPrefix(arg, "--force-with-lease") {
			return "", "", fmt.Errorf("%w: force flag not allowed", ErrForbidden)
		}
	}

	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // git subcommand execution with whitelisted subcommands and args slice
	cmd.Dir = c.repoRoot
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "LC_ALL=C")
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	outStr := stdout.String()
	errStr := stderr.String()

	if err != nil {
		return outStr, errStr, classifyError(err, outStr+errStr)
	}
	return outStr, errStr, nil
}

func classifyError(err error, stderr string) error {
	lower := strings.ToLower(stderr + " " + err.Error())
	if strings.Contains(lower, "authentication failed") ||
		strings.Contains(lower, "permission denied") ||
		strings.Contains(lower, "could not read from remote repository") {
		return fmt.Errorf("%w: %s", ErrAuthFailed, strings.TrimSpace(stderr))
	}
	if strings.Contains(lower, "non-fast-forward") ||
		strings.Contains(lower, "fetch first") ||
		strings.Contains(lower, "updates were rejected because") {
		return fmt.Errorf("%w: %s", ErrNonFastForward, strings.TrimSpace(stderr))
	}
	if strings.Contains(lower, "conflict") ||
		strings.Contains(lower, "automatic merge failed") {
		return fmt.Errorf("%w: %s", ErrConflict, strings.TrimSpace(stderr))
	}
	if strings.Contains(lower, "nothing to commit") {
		return ErrNothingToCommit
	}
	if detail := strings.TrimSpace(stderr); detail != "" {
		return fmt.Errorf("git: %s", detail)
	}
	return err
}

// Status returns the git status.
func (c *Client) Status(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	return out, nil
}

// StatusSnapshot returns the current branch, tracking information, and file
// states from `git status --porcelain=v2 --branch`. It never mutates the
// repository.
func (c *Client) StatusSnapshot(ctx context.Context) (StatusSnapshot, error) {
	out, _, err := c.run(ctx, "status", "--porcelain=v2", "--branch")
	if err != nil {
		return StatusSnapshot{}, err
	}
	snap := ParseStatusSnapshot(out)
	if snap.Base == "" && snap.Branch != "" && snap.Branch != "(detached)" && !snap.NoCommits {
		snap.Base = c.defaultBase(ctx)
	}
	return snap, nil
}

// defaultBase names the branch a new change would most likely target. It is
// best-effort: a repository without main or master simply has no base.
func (c *Client) defaultBase(ctx context.Context) string {
	for _, name := range []string{"main", "master"} {
		if _, _, err := c.run(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err == nil {
			return name
		}
	}
	return ""
}

// ParseStatusSnapshot parses `git status --porcelain=v2 --branch` output.
func ParseStatusSnapshot(out string) StatusSnapshot {
	var snap StatusSnapshot
	for _, raw := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if raw == "" {
			continue
		}
		if strings.HasPrefix(raw, "# ") {
			parseStatusHeader(&snap, strings.TrimPrefix(raw, "# "))
			continue
		}
		switch raw[0] {
		case '1':
			fields := strings.SplitN(raw, " ", 9)
			if len(fields) < 9 || len(fields[1]) < 2 {
				continue
			}
			snap.addFile(fields[8], fields[1][0], fields[1][1])
		case '2':
			fields := strings.SplitN(raw, " ", 10)
			if len(fields) < 10 || len(fields[1]) < 2 {
				continue
			}
			path := fields[9]
			if tab := strings.LastIndexByte(path, '\t'); tab >= 0 {
				path = path[:tab]
			}
			snap.addFile(path, fields[1][0], fields[1][1])
		case 'u':
			fields := strings.SplitN(raw, " ", 11)
			if len(fields) < 11 || len(fields[1]) < 2 {
				continue
			}
			snap.addFile(fields[10], fields[1][0], fields[1][1])
		case '?':
			path := strings.TrimPrefix(raw[1:], " ")
			snap.Files = append(snap.Files, FileState{Path: path, Index: "?", Work: "?"})
			snap.Modified++
		}
	}
	return snap
}

func parseStatusHeader(snap *StatusSnapshot, header string) {
	switch {
	case strings.HasPrefix(header, "branch.oid "):
		if strings.TrimSpace(strings.TrimPrefix(header, "branch.oid ")) == "(initial)" {
			snap.NoCommits = true
		}
	case strings.HasPrefix(header, "branch.head "):
		head := strings.TrimSpace(strings.TrimPrefix(header, "branch.head "))
		if head == "(detached)" {
			snap.Branch = "(detached)"
		} else if head != "" {
			snap.Branch = head
		}
	case strings.HasPrefix(header, "branch.upstream "):
		snap.Upstream = strings.TrimSpace(strings.TrimPrefix(header, "branch.upstream "))
		if idx := strings.IndexByte(snap.Upstream, '/'); idx >= 0 {
			snap.Base = snap.Upstream[idx+1:]
		}
	case strings.HasPrefix(header, "branch.ab "):
		fields := strings.Fields(strings.TrimPrefix(header, "branch.ab "))
		for _, field := range fields {
			value, err := strconv.Atoi(strings.TrimSpace(field[1:]))
			if err != nil || field == "" {
				continue
			}
			switch field[0] {
			case '+':
				snap.Ahead = value
			case '-':
				snap.Behind = value
			}
		}
	}
}

func (s *StatusSnapshot) addFile(path string, index, work byte) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	state := FileState{Path: path, Index: string(index), Work: string(work)}
	s.Files = append(s.Files, state)
	if index != '.' && index != '?' {
		s.Staged++
	}
	if work != '.' && work != '?' {
		s.Modified++
	}
	if index == 'D' || work == 'D' {
		s.Deleted++
	}
}

// Diff returns git diff.
func (c *Client) Diff(ctx context.Context, staged bool) (string, error) {
	args := []string{"diff"}
	if staged {
		args = append(args, "--staged")
	}
	out, _, err := c.run(ctx, args...)
	if err != nil {
		return "", err
	}
	return out, nil
}

// DiffFile returns the diff for one path.
func (c *Client) DiffFile(ctx context.Context, path string, staged bool) (string, error) {
	p, err := checkPath(path)
	if err != nil {
		return "", err
	}
	args := []string{"diff"}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", p)
	out, _, err := c.run(ctx, args...)
	if err != nil {
		return "", fmt.Errorf("diff %s: %w", p, err)
	}
	return out, nil
}

// DiffNumstat returns per-file change counts and statuses. Binary files report
// Added and Deleted as zero with Binary set.
func (c *Client) DiffNumstat(ctx context.Context, staged bool) ([]FileStat, error) {
	flags := []string{}
	if staged {
		flags = append(flags, "--cached")
	}

	nameArgs := append([]string{"diff", "--name-status", "-z"}, flags...)
	nameOut, _, err := c.run(ctx, nameArgs...)
	if err != nil {
		return nil, fmt.Errorf("diff name-status: %w", err)
	}
	stats := parseNameStatus(nameOut)

	numArgs := append([]string{"diff", "--numstat", "-z"}, flags...)
	numOut, _, err := c.run(ctx, numArgs...)
	if err != nil {
		return nil, fmt.Errorf("diff numstat: %w", err)
	}
	counts := parseNumstat(numOut)

	for i := range stats {
		count, ok := counts[stats[i].Path]
		if !ok && stats[i].OldPath != "" {
			count, ok = counts[stats[i].OldPath]
		}
		if !ok {
			continue
		}
		stats[i].Added = count.Added
		stats[i].Deleted = count.Deleted
		stats[i].Binary = count.Binary
	}
	return stats, nil
}

// DiffRangeNumstat returns per-file change counts for a revision range such as
// main..HEAD. It never touches the index or the working tree.
func (c *Client) DiffRangeNumstat(ctx context.Context, rangeSpec string) ([]FileStat, error) {
	if err := checkRange(rangeSpec); err != nil {
		return nil, err
	}
	nameOut, _, err := c.run(ctx, "diff", "--name-status", "-z", rangeSpec, "--")
	if err != nil {
		return nil, fmt.Errorf("diff range name-status: %w", err)
	}
	stats := parseNameStatus(nameOut)

	numOut, _, err := c.run(ctx, "diff", "--numstat", "-z", rangeSpec, "--")
	if err != nil {
		return nil, fmt.Errorf("diff range numstat: %w", err)
	}
	counts := parseNumstat(numOut)
	for i := range stats {
		count, ok := counts[stats[i].Path]
		if !ok && stats[i].OldPath != "" {
			count, ok = counts[stats[i].OldPath]
		}
		if !ok {
			continue
		}
		stats[i].Added = count.Added
		stats[i].Deleted = count.Deleted
		stats[i].Binary = count.Binary
	}
	return stats, nil
}

type numstatCount struct {
	Added   int
	Deleted int
	Binary  bool
}

func parseNameStatus(out string) []FileStat {
	parts := strings.Split(out, "\x00")
	stats := make([]FileStat, 0, len(parts))
	for i := 0; i < len(parts); i++ {
		code := strings.TrimSpace(parts[i])
		if code == "" {
			continue
		}
		status := normalizeStatus(code)
		if status == "R" {
			if i+2 >= len(parts) {
				break
			}
			oldPath, newPath := parts[i+1], parts[i+2]
			i += 2
			stats = append(stats, FileStat{Path: newPath, OldPath: oldPath, Status: status})
			continue
		}
		if i+1 >= len(parts) {
			break
		}
		path := parts[i+1]
		i++
		stats = append(stats, FileStat{Path: path, Status: status})
	}
	return stats
}

func normalizeStatus(code string) string {
	switch code[0] {
	case 'A':
		return "A"
	case 'D':
		return "D"
	case 'R':
		return "R"
	default:
		return "M"
	}
}

func parseNumstat(out string) map[string]numstatCount {
	parts := strings.Split(out, "\x00")
	counts := make(map[string]numstatCount)
	for i := 0; i < len(parts); i++ {
		chunk := parts[i]
		if chunk == "" {
			continue
		}
		fields := strings.SplitN(chunk, "\t", 3)
		if len(fields) < 2 {
			continue
		}
		added, deleted := fields[0], fields[1]
		path := ""
		if len(fields) == 3 && fields[2] != "" {
			path = fields[2]
		} else {
			// A rename is encoded as counts, an empty path, then old and new.
			if i+2 >= len(parts) {
				continue
			}
			path = parts[i+2]
			i += 2
		}
		entry := numstatCount{Binary: added == "-" || deleted == "-"}
		if !entry.Binary {
			entry.Added, _ = strconv.Atoi(added)
			entry.Deleted, _ = strconv.Atoi(deleted)
		}
		counts[path] = entry
	}
	return counts
}

// Hunks splits a one-file unified diff into independently applicable patches.
func (c *Client) Hunks(ctx context.Context, path string, staged bool) ([]Hunk, error) {
	p, err := checkPath(path)
	if err != nil {
		return nil, err
	}
	args := []string{"diff", "-U3"}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", p)
	out, _, err := c.run(ctx, args...)
	if err != nil {
		return nil, fmt.Errorf("diff %s: %w", p, err)
	}
	return splitHunks(out), nil
}

func splitHunks(diff string) []Hunk {
	lines := strings.SplitAfter(diff, "\n")
	var header strings.Builder
	var hunks []Hunk
	var current strings.Builder
	currentHeader := ""
	inHunk := false

	flush := func() {
		if !inHunk {
			return
		}
		hunks = append(hunks, Hunk{
			Index:  len(hunks),
			Header: currentHeader,
			Patch:  header.String() + current.String(),
		})
		current.Reset()
	}

	for _, line := range lines {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "@@") {
			flush()
			inHunk = true
			currentHeader = strings.TrimSuffix(line, "\n")
			current.WriteString(line)
			continue
		}
		if !inHunk {
			header.WriteString(line)
			continue
		}
		current.WriteString(line)
	}
	flush()
	return hunks
}

// ApplyCached applies a patch to the index only. The working tree is untouched,
// which is what makes per-hunk staging safe.
func (c *Client) ApplyCached(ctx context.Context, patch string, reverse bool) error {
	if strings.TrimSpace(patch) == "" {
		return fmt.Errorf("%w: empty patch", ErrForbidden)
	}
	if !strings.HasSuffix(patch, "\n") {
		patch += "\n"
	}
	args := []string{"apply", "--cached"}
	if reverse {
		args = append(args, "--reverse")
	}
	args = append(args, "--whitespace=nowarn", "-")
	_, _, err := c.runInput(ctx, patch, args...)
	if err != nil {
		return fmt.Errorf("apply cached patch: %w", err)
	}
	return nil
}

// RestoreStaged unstages paths without touching the working tree.
func (c *Client) RestoreStaged(ctx context.Context, paths []string) error {
	clean, err := checkPaths(paths)
	if err != nil {
		return err
	}
	if len(clean) == 0 {
		clean = []string{"."}
	}
	args := append([]string{"restore", "--staged", "--"}, clean...)
	_, _, err = c.run(ctx, args...)
	if err != nil {
		return fmt.Errorf("restore staged: %w", err)
	}
	return nil
}

// BranchRename renames a local branch.
func (c *Client) BranchRename(ctx context.Context, from, to string) error {
	if err := checkRef(from); err != nil {
		return err
	}
	if err := checkRef(to); err != nil {
		return err
	}
	_, _, err := c.run(ctx, "branch", "-m", from, to)
	if err != nil {
		return fmt.Errorf("rename branch %s to %s: %w", from, to, err)
	}
	return nil
}

// BranchDeleteMerged deletes a branch only when git considers it merged.
func (c *Client) BranchDeleteMerged(ctx context.Context, name string) error {
	return c.BranchDelete(ctx, name, false)
}

// BranchDelete deletes a branch. force uses -D and therefore discards commits
// that are not merged; callers must gate it behind an explicit policy.
func (c *Client) BranchDelete(ctx context.Context, name string, force bool) error {
	if err := checkRef(name); err != nil {
		return err
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, _, err := c.run(ctx, "branch", flag, name)
	if err != nil {
		return fmt.Errorf("delete branch %s: %w", name, err)
	}
	return nil
}

// StashList returns stash entries, newest first.
func (c *Client) StashList(ctx context.Context) ([]StashEntry, error) {
	out, _, err := c.run(ctx, "stash", "list", "--format=%gd%x1f%s")
	if err != nil {
		return nil, fmt.Errorf("stash list: %w", err)
	}
	var entries []StashEntry
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		ref, message, _ := strings.Cut(line, "\x1f")
		entries = append(entries, StashEntry{Ref: ref, Message: message})
	}
	return entries, nil
}

// StashShow returns the patch for a stash entry.
func (c *Client) StashShow(ctx context.Context, ref string) (string, error) {
	if err := checkRef(ref); err != nil {
		return "", err
	}
	out, _, err := c.run(ctx, "stash", "show", "-p", ref)
	if err != nil {
		return "", fmt.Errorf("stash show %s: %w", ref, err)
	}
	return out, nil
}

// StashApply applies a stash entry, optionally dropping it (pop).
func (c *Client) StashApply(ctx context.Context, ref string, pop bool) error {
	if err := checkRef(ref); err != nil {
		return err
	}
	action := "apply"
	if pop {
		action = "pop"
	}
	_, _, err := c.run(ctx, "stash", action, ref)
	if err != nil {
		return fmt.Errorf("stash %s %s: %w", action, ref, err)
	}
	return nil
}

// StashDrop removes a stash entry.
func (c *Client) StashDrop(ctx context.Context, ref string) error {
	if err := checkRef(ref); err != nil {
		return err
	}
	_, _, err := c.run(ctx, "stash", "drop", ref)
	if err != nil {
		return fmt.Errorf("stash drop %s: %w", ref, err)
	}
	return nil
}

// ConflictFiles lists paths with unmerged index entries.
func (c *Client) ConflictFiles(ctx context.Context) ([]string, error) {
	out, _, err := c.run(ctx, "ls-files", "-u")
	if err != nil {
		return nil, fmt.Errorf("list conflicts: %w", err)
	}
	seen := make(map[string]bool)
	var paths []string
	for _, line := range strings.Split(out, "\n") {
		_, path, ok := strings.Cut(line, "\t")
		if !ok || path == "" || seen[path] {
			continue
		}
		seen[path] = true
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths, nil
}

// ConflictStages returns the base, ours and theirs blobs for a conflicted path.
// Missing stages are returned as empty strings rather than errors.
func (c *Client) ConflictStages(ctx context.Context, path string) (base, ours, theirs string, err error) {
	p, err := checkPath(path)
	if err != nil {
		return "", "", "", err
	}
	stage := func(n int) string {
		out, _, showErr := c.run(ctx, "show", fmt.Sprintf(":%d:%s", n, p))
		if showErr != nil {
			return ""
		}
		return out
	}
	return stage(1), stage(2), stage(3), nil
}

// ConflictBlocks counts conflict marker blocks in a working-tree file.
func (c *Client) ConflictBlocks(ctx context.Context, path string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	p, err := checkPath(path)
	if err != nil {
		return 0, err
	}
	data, err := os.ReadFile(filepath.Join(c.repoRoot, p)) //nolint:gosec // path was sandboxed by checkPath
	if err != nil {
		return 0, fmt.Errorf("read conflict file %s: %w", p, err)
	}
	blocks := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "<<<<<<<") {
			blocks++
		}
	}
	return blocks, nil
}

var blameHeader = regexp.MustCompile(`^([0-9a-fA-F]{40}) \d+ (\d+)`)

// Blame annotates a line range with git blame.
func (c *Client) Blame(ctx context.Context, path string, start, end int) ([]BlameLine, error) {
	p, err := checkPath(path)
	if err != nil {
		return nil, err
	}
	if start <= 0 {
		start = 1
	}
	if end <= 0 {
		end = start
	}
	if end < start {
		return nil, fmt.Errorf("%w: invalid blame range %d,%d", ErrForbidden, start, end)
	}
	out, _, err := c.run(ctx, "blame", "--line-porcelain",
		"-L", fmt.Sprintf("%d,%d", start, end), "--", p)
	if err != nil {
		return nil, fmt.Errorf("blame %s: %w", p, err)
	}
	return parseBlame(out), nil
}

func parseBlame(out string) []BlameLine {
	var lines []BlameLine
	var current *BlameLine
	for _, line := range strings.Split(out, "\n") {
		if m := blameHeader.FindStringSubmatch(line); m != nil {
			if current != nil {
				lines = append(lines, *current)
			}
			number, _ := strconv.Atoi(m[2])
			current = &BlameLine{Commit: m[1], Line: number}
			continue
		}
		if current == nil {
			continue
		}
		switch {
		case strings.HasPrefix(line, "author "):
			current.Author = strings.TrimPrefix(line, "author ")
		case strings.HasPrefix(line, "author-time "):
			if unix, convErr := strconv.ParseInt(strings.TrimPrefix(line, "author-time "), 10, 64); convErr == nil {
				current.Date = time.Unix(unix, 0).UTC().Format(time.RFC3339)
			}
		case strings.HasPrefix(line, "summary "):
			current.Summary = strings.TrimPrefix(line, "summary ")
		case strings.HasPrefix(line, "\t"):
			current.Text = strings.TrimPrefix(line, "\t")
			lines = append(lines, *current)
			current = nil
		}
	}
	if current != nil {
		lines = append(lines, *current)
	}
	return lines
}

// MergeBase returns the merge base of two refs.
func (c *Client) MergeBase(ctx context.Context, a, b string) (string, error) {
	if err := checkRef(a); err != nil {
		return "", err
	}
	if err := checkRef(b); err != nil {
		return "", err
	}
	out, _, err := c.run(ctx, "merge-base", a, b)
	if err != nil {
		return "", fmt.Errorf("merge-base %s %s: %w", a, b, err)
	}
	return strings.TrimSpace(out), nil
}

// LogRange returns commits in a range such as main..HEAD.
func (c *Client) LogRange(ctx context.Context, rangeSpec string, limit int) ([]LogEntry, error) {
	if err := checkRange(rangeSpec); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 10
	}
	out, _, err := c.run(ctx, "log", fmt.Sprintf("-n%d", limit),
		"--pretty=format:%H%x1f%an%x1f%ad%x1f%s", rangeSpec, "--")
	if err != nil {
		return nil, fmt.Errorf("log %s: %w", rangeSpec, err)
	}
	return parseLog(out), nil
}

// DiffRange returns the diff for a range such as main..HEAD.
func (c *Client) DiffRange(ctx context.Context, rangeSpec string) (string, error) {
	if err := checkRange(rangeSpec); err != nil {
		return "", err
	}
	out, _, err := c.run(ctx, "diff", rangeSpec, "--")
	if err != nil {
		return "", fmt.Errorf("diff %s: %w", rangeSpec, err)
	}
	return out, nil
}

// Upstream returns the configured upstream of the current branch.
func (c *Client) Upstream(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil {
		return "", fmt.Errorf("resolve upstream: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// RemoteURL returns the URL of origin with credentials removed.
func (c *Client) RemoteURL(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "remote", "get-url", "origin")
	if err != nil {
		return "", fmt.Errorf("remote url: %w", err)
	}
	return stripCredentials(strings.TrimSpace(out)), nil
}

// ResolveRef expands a ref such as stash@{0} to a commit hash.
func (c *Client) ResolveRef(ctx context.Context, ref string) (string, error) {
	if err := checkRef(ref); err != nil {
		return "", err
	}
	out, _, err := c.run(ctx, "rev-parse", "--verify", ref)
	if err != nil {
		return "", fmt.Errorf("resolve ref %s: %w", ref, err)
	}
	sha := strings.TrimSpace(out)
	if sha == "" {
		return "", fmt.Errorf("resolve ref %s: empty object", ref)
	}
	return sha, nil
}

// RecordBackup records sha under refs/koala/backup with the given label. It
// never modifies the index or working tree.
func (c *Client) RecordBackup(ctx context.Context, label, sha string) (string, error) {
	if strings.TrimSpace(sha) == "" {
		return "", fmt.Errorf("%w: empty backup object", ErrForbidden)
	}
	ref := fmt.Sprintf("refs/koala/backup/%d-%s", time.Now().UnixNano(), sanitizeLabel(label))
	if _, _, err := c.run(ctx, "update-ref", ref, sha); err != nil {
		return "", fmt.Errorf("record backup %s: %w", ref, err)
	}
	return ref, nil
}

// CreateBackup records the current working tree (or HEAD when clean) in a ref
// under refs/koala/backup. It never modifies the index or working tree.
func (c *Client) CreateBackup(ctx context.Context, label string) (string, error) {
	out, _, err := c.run(ctx, "stash", "create")
	if err != nil {
		return "", fmt.Errorf("create backup snapshot: %w", err)
	}
	sha := strings.TrimSpace(out)
	if sha == "" {
		out, _, err = c.run(ctx, "rev-parse", "HEAD")
		if err != nil {
			return "", fmt.Errorf("resolve HEAD for backup: %w", err)
		}
		sha = strings.TrimSpace(out)
	}
	return c.RecordBackup(ctx, label, sha)
}

// ListBackups returns refs recorded by CreateBackup.
func (c *Client) ListBackups(ctx context.Context) ([]Backup, error) {
	out, _, err := c.run(ctx, "for-each-ref", "refs/koala/backup",
		"--format=%(refname) %(objectname:short) %(creatordate:iso8601)")
	if err != nil {
		return nil, fmt.Errorf("list backups: %w", err)
	}
	var backups []Backup
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		backups = append(backups, Backup{
			Ref:  fields[0],
			Hash: fields[1],
			Date: strings.Join(fields[2:], " "),
		})
	}
	return backups, nil
}

func parseLog(out string) []LogEntry {
	var entries []LogEntry
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\x1f")
		if len(parts) >= 4 {
			entries = append(entries, LogEntry{
				Hash:    parts[0],
				Author:  parts[1],
				Date:    parts[2],
				Message: parts[3],
			})
		}
	}
	return entries
}

// Log returns recent commit log entries.
func (c *Client) Log(ctx context.Context, limit int) ([]LogEntry, error) {
	if limit <= 0 {
		limit = 10
	}
	format := "--pretty=format:%H%x1f%an%x1f%ad%x1f%s"
	out, _, err := c.run(ctx, "log", fmt.Sprintf("-n%d", limit), format)
	if err != nil {
		return nil, err
	}
	return parseLog(out), nil
}

// Add stages paths.
func (c *Client) Add(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		paths = []string{"."}
	}
	clean, err := checkPaths(paths)
	if err != nil {
		return err
	}
	args := append([]string{"add", "--"}, clean...)
	_, _, err = c.run(ctx, args...)
	return err
}

// Commit commits staged changes.
func (c *Client) Commit(ctx context.Context, opts CommitOptions) error {
	args := []string{"commit", "-m", opts.Message}
	if opts.All {
		args = append(args, "-a")
	}
	_, _, err := c.run(ctx, args...)
	return err
}

// Branches returns repository branches.
func (c *Client) Branches(ctx context.Context) ([]BranchInfo, error) {
	out, _, err := c.run(ctx, "branch", "-vv")
	if err != nil {
		return nil, err
	}
	var branches []BranchInfo
	lines := strings.Split(out, "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		current := false
		if strings.HasPrefix(line, "*") {
			current = true
			line = line[1:]
		}
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		upstream := ""
		ahead, behind := 0, 0
		// Parse [origin/main: ahead 1, behind 2] or [gone].
		for i, f := range fields {
			if !strings.HasPrefix(f, "[") {
				continue
			}
			info := strings.Join(fields[i:], " ")
			if end := strings.Index(info, "]"); end >= 0 {
				info = info[:end]
			}
			info = strings.Trim(info, "[]")
			if idx := strings.Index(info, ":"); idx >= 0 {
				upstream = info[:idx]
				tail := info[idx+1:]
				ahead = metricValue(tail, "ahead")
				behind = metricValue(tail, "behind")
			} else {
				upstream = info
			}
			break
		}
		branches = append(branches, BranchInfo{
			Name:     name,
			Current:  current,
			Upstream: upstream,
			Ahead:    ahead,
			Behind:   behind,
		})
	}
	return branches, nil
}

// BranchCreate creates a new branch and optionally switches to it.
func (c *Client) BranchCreate(ctx context.Context, opts BranchOptions) error {
	if err := checkRef(opts.Name); err != nil {
		return err
	}
	args := []string{"branch", opts.Name}
	_, _, err := c.run(ctx, args...)
	if err != nil {
		return err
	}
	if opts.Switch {
		return c.Switch(ctx, opts.Name)
	}
	return nil
}

// Switch switches branch.
func (c *Client) Switch(ctx context.Context, branch string) error {
	if err := checkRef(branch); err != nil {
		return err
	}
	_, _, err := c.run(ctx, "switch", branch)
	return err
}

// Stash runs git stash push or pop.
func (c *Client) Stash(ctx context.Context, opts StashOptions) error {
	action := opts.Action
	if action == "" {
		action = "push"
	}
	if action != "push" && action != "pop" {
		return fmt.Errorf("%w: stash %s", ErrForbidden, action)
	}
	args := []string{"stash", action}
	if action == "push" && opts.Message != "" {
		args = append(args, "-m", opts.Message)
	}
	_, _, err := c.run(ctx, args...)
	return err
}

// Fetch fetches from remote.
func (c *Client) Fetch(ctx context.Context, remote string) error {
	if remote == "" {
		remote = "origin"
	}
	if err := checkRef(remote); err != nil {
		return err
	}
	_, _, err := c.run(ctx, "fetch", remote)
	return err
}

// Pull pulls from remote. An empty branch means the current branch.
func (c *Client) Pull(ctx context.Context, opts PullOptions) error {
	remote, branch, hasUpstream, err := c.target(ctx, opts.Remote, opts.Branch)
	if err != nil {
		return err
	}
	// Rebase is out of scope for v1, so divergence is always merged.
	args := []string{"pull", "--no-rebase", "--no-edit"}
	// With nothing specified, follow the configured upstream.
	if opts.Remote != "" || opts.Branch != "" || !hasUpstream {
		args = append(args, remote, branch)
	}
	_, _, err = c.run(ctx, args...)
	return err
}

// Push pushes to remote. An empty branch means the current branch, whose
// upstream is set on the first push.
func (c *Client) Push(ctx context.Context, opts PushOptions) error {
	remote, branch, hasUpstream, err := c.target(ctx, opts.Remote, opts.Branch)
	if err != nil {
		return err
	}
	args := []string{"push"}
	if opts.SetUpstream || (opts.Branch == "" && !hasUpstream) {
		args = append(args, "-u")
	}
	_, _, err = c.run(ctx, append(args, remote, branch)...)
	return err
}

// CurrentBranch returns the checked-out branch, or "" on a detached HEAD.
func (c *Client) CurrentBranch(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "branch", "--show-current")
	return strings.TrimSpace(out), err
}

func (c *Client) target(ctx context.Context, remote, branch string) (string, string, bool, error) {
	if remote == "" {
		remote = "origin"
	}
	if branch == "" {
		current, err := c.CurrentBranch(ctx)
		if err != nil {
			return "", "", false, err
		}
		if current == "" {
			return "", "", false, fmt.Errorf("git: not on a branch; specify one explicitly")
		}
		branch = current
	}
	for _, ref := range []string{remote, branch} {
		if err := checkRef(ref); err != nil {
			return "", "", false, err
		}
	}
	out, _, err := c.run(ctx, "status", "--porcelain", "--branch", "--untracked-files=no")
	if err != nil {
		return "", "", false, err
	}
	header, _, _ := strings.Cut(out, "\n")
	return remote, branch, strings.Contains(header, "..."), nil
}

var refPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./#@+{}-]*$`)

// checkRef guards model-supplied names: a leading "-" would be parsed as an
// option (--upload-pack runs commands), "+ref" force-pushes, ":ref" deletes,
// and "ext::" runs commands.
func checkRef(name string) error {
	if !refPattern.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("%w: invalid remote or branch name %q", ErrForbidden, name)
	}
	return nil
}

// checkRange validates a revision range. Unlike a ref, a range legitimately
// contains "..", but it must still not look like an option or revision syntax
// that could execute or escape the repository.
func checkRange(spec string) error {
	if spec == "" || strings.HasPrefix(spec, "-") ||
		strings.ContainsAny(spec, " \t\r\n~^:\\") ||
		strings.HasPrefix(spec, "..") || strings.HasSuffix(spec, "..") {
		return fmt.Errorf("%w: invalid revision range %q", ErrForbidden, spec)
	}
	return nil
}

// checkPath cleans a repository-relative path and rejects traversal,
// absolute paths and anything that could be parsed as an option.
func checkPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("%w: empty path", ErrForbidden)
	}
	if filepath.IsAbs(path) || strings.HasPrefix(path, "-") {
		return "", fmt.Errorf("%w: invalid path %q", ErrForbidden, path)
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." {
			return "", fmt.Errorf("%w: invalid path %q", ErrForbidden, path)
		}
	}
	cleaned := filepath.Clean(path)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) ||
		strings.HasPrefix(cleaned, "-") {
		return "", fmt.Errorf("%w: invalid path %q", ErrForbidden, path)
	}
	return cleaned, nil
}

func checkPaths(paths []string) ([]string, error) {
	clean := make([]string, 0, len(paths))
	for _, path := range paths {
		p, err := checkPath(path)
		if err != nil {
			return nil, err
		}
		clean = append(clean, p)
	}
	return clean, nil
}

func metricValue(text, name string) int {
	idx := strings.Index(text, name+" ")
	if idx < 0 {
		return 0
	}
	value := text[idx+len(name)+1:]
	end := strings.IndexAny(value, ",]")
	if end >= 0 {
		value = value[:end]
	}
	n, _ := strconv.Atoi(strings.TrimSpace(value))
	return n
}

func stripCredentials(raw string) string {
	scheme := strings.Index(raw, "://")
	if scheme < 0 {
		return raw
	}
	prefix, rest := raw[:scheme+3], raw[scheme+3:]
	at := strings.LastIndex(rest, "@")
	slash := strings.Index(rest, "/")
	if at >= 0 && (slash < 0 || at < slash) {
		rest = rest[at+1:]
	}
	return prefix + rest
}

func sanitizeLabel(label string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(label) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	out = strings.ReplaceAll(out, "..", "-")
	out = strings.Trim(out, "-.")
	if out == "" {
		return "manual"
	}
	return out
}
