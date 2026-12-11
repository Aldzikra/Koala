// journal_diff.go turns two snapshots into the undo data of one entry.
package tool

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/pkg/gitsec"
)

// diff compares the snapshots and returns the change plus the bodies to save.
func (r journalRepo) diff(ctx context.Context, scope journalScope, before, after repoSnapshot) (journal.Change, map[string][]byte) {
	change := journal.Change{Undoable: true}
	blobs := make(map[string][]byte)
	r.diffFiles(&change, blobs, before, after)
	if scope.refs {
		r.diffRefs(ctx, &change, scope, before, after)
	}
	if scope.index {
		diffIndex(&change, before, after)
	}
	if scope.stash {
		r.diffStash(ctx, &change, before, after)
	}
	if scope.action == "stash apply" {
		change.Undoable, change.Reason = false, "stash apply only changed the working tree"
	}
	return change, blobs
}

func (r journalRepo) diffFiles(change *journal.Change, blobs map[string][]byte, before, after repoSnapshot) {
	names := slices.Collect(maps.Keys(after.files))
	slices.Sort(names)
	for _, name := range names {
		old, now := before.files[name], after.files[name]
		if old.sha == now.sha {
			continue
		}
		file := journal.File{Path: name, Mode: max(old.mode, now.mode), BeforeSHA: old.sha, AfterSHA: now.sha}
		reason := old.problem + now.problem
		if reason == "" && sensitiveBody(name, old.body, now.body) {
			reason = name + " matches a sensitive file pattern; its content was not saved"
		}
		if reason != "" {
			change.Undoable, change.Reason = false, reason
		} else {
			id := strconv.Itoa(len(change.Files))
			if old.sha != "" {
				file.BeforeBlob = id + ".before"
				blobs[file.BeforeBlob] = old.body
			}
			if now.sha != "" {
				file.AfterBlob = id + ".after"
				blobs[file.AfterBlob] = now.body
			}
		}
		change.Files = append(change.Files, file)
	}
}

func sensitiveBody(name string, bodies ...[]byte) bool {
	return slices.ContainsFunc(bodies, func(body []byte) bool {
		return gitsec.IsSensitive(name, func(string) (string, bool) { return string(body), true })
	})
}

func (r journalRepo) diffRefs(ctx context.Context, change *journal.Change, scope journalScope, before, after repoSnapshot) {
	names := slices.Collect(maps.Keys(before.tips))
	for name := range after.tips {
		if _, ok := before.tips[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		old, now := before.tips[name], after.tips[name]
		if old == now || (scope.onlyDeleted && now != "") {
			continue
		}
		change.Refs = append(change.Refs, journal.Ref{Name: name, Before: old, After: now})
		if old != "" && now == "" {
			// Keeps the commits reachable for as long as the entry may need them.
			_, _ = r.client.RecordBackup(ctx, "undo-branch-"+name, old)
		}
		if now != "" && name == after.branch && before.branch == after.branch {
			change.Committed, _ = r.client.CommitPaths(ctx, now)
		}
	}
	if !scope.onlyDeleted {
		diffHead(change, before, after)
	}
}

func diffHead(change *journal.Change, before, after repoSnapshot) {
	if before.branch == after.branch {
		return
	}
	change.Head = &journal.Move{Before: before.branch, After: after.branch}
	if before.branch == "" || after.branch == "" {
		change.Undoable, change.Reason = false, "HEAD was detached"
	}
}

func diffIndex(change *journal.Change, before, after repoSnapshot) {
	names := slices.Collect(maps.Keys(before.index))
	for name := range after.index {
		if _, ok := before.index[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		if before.index[name] != after.index[name] {
			change.Index = append(change.Index, journal.IndexPath{Path: name, Before: before.index[name], After: after.index[name]})
		}
	}
	if len(change.Index) == 0 {
		return
	}
	change.IndexHead = after.head
	if before.unmerged {
		change.Undoable, change.Reason = false, "the index had unresolved conflicts"
	}
}

func (r journalRepo) diffStash(ctx context.Context, change *journal.Change, before, after repoSnapshot) {
	had := make(map[string]string, len(before.stashes))
	for _, s := range before.stashes {
		had[s.Hash] = s.Message
	}
	for _, s := range after.stashes {
		if _, ok := had[s.Hash]; !ok {
			change.Stash = &journal.Stash{Op: journal.StashPush, SHA: s.Hash, Message: s.Message}
			return
		}
		delete(had, s.Hash)
	}
	for sha, message := range had {
		_, _ = r.client.RecordBackup(ctx, "undo-stash", sha)
		change.Stash = &journal.Stash{Op: journal.StashRemove, SHA: sha, Message: message}
	}
}

// summarize describes a change in one line, without any file content.
func summarize(change journal.Change) string {
	var parts []string
	if change.Head != nil {
		parts = append(parts, "switched "+change.Head.Before+" → "+change.Head.After)
	}
	for _, ref := range change.Refs {
		switch {
		case ref.Before == "":
			parts = append(parts, "created branch "+ref.Name)
		case ref.After == "":
			parts = append(parts, "deleted branch "+ref.Name+" ("+shortSHA(ref.Before)+")")
		default:
			parts = append(parts, fmt.Sprintf("committed %s on %s", shortSHA(ref.After), ref.Name))
		}
	}
	if change.Stash != nil {
		verb := map[string]string{journal.StashPush: "stashed changes", journal.StashRemove: "removed a stash"}
		parts = append(parts, verb[change.Stash.Op]+" ("+shortSHA(change.Stash.SHA)+")")
	}
	var files []string
	for _, f := range change.Files {
		files = append(files, f.Path)
	}
	parts = appendPaths(parts, "wrote ", files)
	var staged []string
	for _, p := range change.Index {
		staged = append(staged, p.Path)
	}
	parts = appendPaths(parts, "index: ", staged)
	return strings.Join(parts, "; ")
}

func appendPaths(parts []string, verb string, paths []string) []string {
	const shown = 3
	if len(paths) == 0 {
		return parts
	}
	text := verb + strings.Join(paths[:min(len(paths), shown)], ", ")
	if len(paths) > shown {
		text += fmt.Sprintf(" +%d more", len(paths)-shown)
	}
	return append(parts, text)
}
