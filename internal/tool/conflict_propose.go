// conflict_propose.go validates resolutions and takes the user's answers from
// the approval card. Nothing here writes a file.
package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/conflict"
	"github.com/aldzikra/koala/internal/editplan"
	"github.com/aldzikra/koala/pkg/git"
)

const redacted = "[REDACTED]"

type proposal struct {
	file        conflictFile
	resolutions []conflict.Resolution
	result      string
	// feedback and skipped are the user's answers on the approval card.
	feedback string
	skipped  bool
}

func resolve(f conflictFile, res []conflict.Resolution) (string, error) {
	for _, r := range res {
		if strings.TrimSpace(r.Rationale) == "" {
			return "", fmt.Errorf("block %d: rationale is required", r.BlockIndex)
		}
		// Masked text written back would destroy the real value.
		if strings.Contains(strings.Join(r.Lines, "\n"), redacted) {
			return "", fmt.Errorf("block %d: custom lines hold %s; use ours or theirs to keep the real value", r.BlockIndex, redacted)
		}
	}
	return conflict.Apply(f.FileConflict, f.content, res)
}

func (t *ConflictResolveTool) propose(ctx context.Context, in conflictArgs) (string, error) {
	f, err := t.mergeable(ctx, in.Path)
	if err != nil {
		return "", err
	}
	result, err := resolve(f, in.Resolutions)
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seq++
	id := fmt.Sprintf("res-%d", t.seq)
	p := &proposal{file: f, resolutions: in.Resolutions, result: result}
	t.proposals[id] = p
	return fmt.Sprintf("Proposal %s · %s\n%s\nNot written yet. Call action=apply with this proposal id to ask the user.\n",
		id, f.Path, p.report()), nil
}

// report shows every block and the whole result against both sides. It is read
// by the model and by the user on the approval card.
func (p *proposal) report() string {
	var b strings.Builder
	for _, r := range p.resolutions {
		block := p.file.Blocks[r.BlockIndex]
		lines, _ := block.Lines(r)
		fmt.Fprintf(&b, "\n## block %d · %s\nwhy: %s\n", r.BlockIndex, r.Strategy, strings.ReplaceAll(r.Rationale, "\n", " "))
		writeSide(&b, "ours", block.Ours)
		writeSide(&b, "theirs", block.Theirs)
		writeSide(&b, "result", lines)
	}
	for _, side := range []struct{ name, body string }{{"ours", p.file.stages.Ours}, {"theirs", p.file.stages.Theirs}} {
		fmt.Fprintf(&b, "\nresult vs %s:\n%s", side.name, editplan.Unified(p.file.Path, side.body, p.result))
	}
	return git.MaskSecrets(b.String())
}

// ConflictCard is what the approval card of apply can change.
type ConflictCard interface {
	// Override resolves every block with one side, to be approved again.
	Override(raw json.RawMessage, side string) error
	// Revise sends the proposals back to the model with an instruction.
	Revise(raw json.RawMessage, instruction string) error
	// Skip leaves the files in conflict.
	Skip(raw json.RawMessage) error
}

// selected returns the proposals a call names. The caller holds the lock.
func (t *ConflictResolveTool) selected(ids []string) ([]*proposal, error) {
	if len(ids) == 0 {
		return nil, errors.New("proposal_ids is empty")
	}
	var out []*proposal
	for _, id := range ids {
		p, ok := t.proposals[id]
		if !ok {
			return nil, fmt.Errorf("unknown proposal %q; propose again", id)
		}
		out = append(out, p)
	}
	return out, nil
}

func (t *ConflictResolveTool) edit(raw json.RawMessage, change func(*proposal) error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	proposals, err := t.selected(decodeArgsLenient[conflictArgs](raw).ProposalIDs)
	if err != nil {
		return err
	}
	for _, p := range proposals {
		if err := change(p); err != nil {
			return err
		}
	}
	return nil
}

// Override implements ConflictCard. Only the user reaches it.
func (t *ConflictResolveTool) Override(raw json.RawMessage, side string) error {
	if side != conflict.Ours && side != conflict.Theirs {
		return fmt.Errorf("unknown side %q", side)
	}
	return t.edit(raw, func(p *proposal) error {
		res := make([]conflict.Resolution, len(p.file.Blocks))
		for i := range res {
			res[i] = conflict.Resolution{BlockIndex: i, Strategy: side, Rationale: "you chose " + side}
		}
		result, err := resolve(p.file, res)
		if err != nil {
			return err
		}
		p.resolutions, p.result = res, result
		return nil
	})
}

// Revise implements ConflictCard.
func (t *ConflictResolveTool) Revise(raw json.RawMessage, instruction string) error {
	return t.edit(raw, func(p *proposal) error {
		p.feedback = strings.TrimSpace(instruction)
		return nil
	})
}

// Skip implements ConflictCard.
func (t *ConflictResolveTool) Skip(raw json.RawMessage) error {
	return t.edit(raw, func(p *proposal) error {
		p.skipped = true
		return nil
	})
}
