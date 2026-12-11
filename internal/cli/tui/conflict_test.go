package tui

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/aldzikra/koala/internal/cli/app"
	toolpkg "github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/git"
)

var goldenConflict = conflictState{
	kind: git.OpMerge, branch: "main", source: "feature/x",
	files: []conflictEntry{{path: "internal/a.go", blocks: 2}, {path: "logo.png"}},
}

func TestGoldenConflictSidebar(t *testing.T) {
	m := goldenModel(t, true, nil)
	m.git = gitSnapshot{isRepo: true, branch: "main", conflict: goldenConflict}

	checkGolden(t, "conflict_sidebar", m.View())
}

func TestConflictSegmentAndTitles(t *testing.T) {
	rebase := conflictState{kind: git.OpRebase, progress: "3/7", files: goldenConflict.files}
	assert.Equal(t, "rebase 3/7 2!", rebase.segment())
	assert.Equal(t, "rebasing 3/7", rebase.title())
	assert.Equal(t, "merge 2!", goldenConflict.segment())
	assert.Equal(t, "merging feature/x into main", goldenConflict.title())
}

func TestConflictPlanAndCard(t *testing.T) {
	m := &model{app: &app.App{Tools: toolpkg.NewService("")}, height: 24, turn: turnState{status: newStatusPicker("en", 1)}}
	m.git.conflict = goldenConflict
	m.setPlan("resolve internal/a.go", planNow)
	m.setPlan("resolve logo.png", planTodo)
	m.finishResolved(conflictState{files: goldenConflict.files[1:]})
	assert.Equal(t, planDone, m.split.side.plan[0].State)
	assert.Equal(t, planTodo, m.split.side.plan[1].State)

	reply := make(chan bool, 1)
	m.dialog = &dialog{req: app.ConfirmRequest{Tool: conflictTool, Args: json.RawMessage(`{"action":"apply"}`), Reply: reply}}
	assert.Equal(t, applyOptions, m.options())
	tapKey(m, "a")
	assert.NotNil(t, m.dialog, "no allow-all on a conflict card")
	tapKey(m, "e")
	tapKey(m, "y")
	assert.True(t, m.dialog.editing)
	assert.Empty(t, reply, "typing an instruction never applies")

	m.dialog = &dialog{req: app.ConfirmRequest{Tool: conflictTool, Args: json.RawMessage(`{"action":"abort"}`), Reply: reply}}
	assert.Equal(t, yesNoOptions, m.options())
}
