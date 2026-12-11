package tool

import (
	"context"
	"encoding/json"

	"github.com/aldzikra/koala/internal/review"
)

// Preview is what a tool will do, for the approval card.
type Preview struct {
	Notes  []string
	Path   string
	Before string
	After  string
	// Patch is a ready unified diff, for changes spanning several files.
	Patch string
	// Report is formatted like the tool's own output.
	Report string
	// Review is set for a pull request review about to be submitted.
	Review *review.Card
}

// Previewer is implemented by tools whose effect is not visible from the
// arguments alone.
type Previewer interface {
	Preview(ctx context.Context, args json.RawMessage) (Preview, error)
}

// PreviewerOf finds the Previewer behind any wrapper around t.
func PreviewerOf(t Tool) (Previewer, bool) { return As[Previewer](t) }

// As finds an optional capability behind any wrapper around t.
func As[T any](t Tool) (T, bool) {
	for {
		if found, ok := t.(T); ok {
			return found, true
		}
		wrapper, ok := t.(interface{ Unwrap() Tool })
		if !ok {
			var none T
			return none, false
		}
		t = wrapper.Unwrap()
	}
}
