package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/tool"
)

type undoOptions struct {
	last, yes, revert bool
}

func newUndoCmd() *cobra.Command {
	var o undoOptions
	cmd := &cobra.Command{
		Use:   "undo [list|<id>]",
		Short: "List and undo the actions Koala made in this repository",
		Long:  "Without arguments or with list, shows the latest actions. Remote actions cannot be undone.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			request, err := undoRequest(args, o)
			if err != nil {
				return err
			}
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			application, err := app.OpenTools(cfg)
			if err != nil {
				return err
			}
			defer func() { _ = application.Close() }()
			return runUndo(cmd.Context(), cmd.OutOrStdout(), application, request, o.yes)
		},
	}
	cmd.Flags().BoolVar(&o.last, "last", false, "undo the newest action that can be undone")
	cmd.Flags().BoolVarP(&o.yes, "yes", "y", false, "skip confirmation")
	cmd.Flags().BoolVar(&o.revert, "revert", false, "for a pushed commit: create a revert commit")
	return cmd
}

// undoRequest builds the undo tool arguments from the command line.
func undoRequest(args []string, o undoOptions) (json.RawMessage, error) {
	request := map[string]any{"action": "list"}
	switch {
	case o.last && len(args) > 0:
		return nil, errors.New("pass an id or --last, not both")
	case o.last:
		request = map[string]any{"action": "undo", "last": true, "revert": o.revert}
	case len(args) == 1 && args[0] != "list":
		id, err := strconv.Atoi(strings.TrimPrefix(args[0], "#"))
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("unknown undo argument %q (use list, an id, or --last)", args[0])
		}
		request = map[string]any{"action": "undo", "id": id, "revert": o.revert}
	}
	return json.Marshal(request)
}

func runUndo(ctx context.Context, out io.Writer, application *app.App, args json.RawMessage, yes bool) error {
	undo, ok := application.Tools.Get("undo")
	if !ok {
		return errors.New("undo is not available")
	}
	if tool.NeedsConfirmation(undo, args) && !yes {
		approved, err := approveUndo(ctx, out, application, undo, args)
		if err != nil || !approved {
			return err
		}
	}
	result, err := undo.Run(ctx, args)
	if err != nil {
		return err
	}
	if result.Error != "" {
		return errors.New(result.Error)
	}
	lines := render.FormatToolOutput("undo", args, result.Content)
	_, _ = fmt.Fprintln(out, strings.Join(lines, "\n"))
	return nil
}

// approveUndo shows what would be restored and asks. A refusal is reported
// before asking, not after.
func approveUndo(ctx context.Context, out io.Writer, application *app.App, undo tool.Tool, args json.RawMessage) (bool, error) {
	if !isInteractive() {
		return false, errNeedsYes
	}
	if previewer, ok := tool.PreviewerOf(undo); ok {
		if _, err := previewer.Preview(ctx, args); err != nil {
			return false, err
		}
	}
	_, _ = fmt.Fprintln(out, application.RenderPreview(ctx, "undo", args, termWidth()))
	approved := confirm(ctx, "  Undo?")
	if !approved {
		printSystem("  cancelled")
	}
	return approved, nil
}
