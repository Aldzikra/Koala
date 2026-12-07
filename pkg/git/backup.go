// backup.go records working-tree snapshots under refs/koala/backup and lists
// them.
package git

import (
	"context"
	"fmt"
	"strings"
	"time"
)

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
	for _, line := range nonEmptyLines(strings.TrimSpace(out)) {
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
