// draft.go validates the model's comments against the diff and merges
// duplicates.
package review

import (
	"fmt"
	"slices"
	"strings"

	"github.com/aldzikra/koala/pkg/gh"
)

// Severities lists comment severities, worst first.
var Severities = []string{"blocker", "suggestion", "nit", "question"}

// Comment is one drafted inline comment.
type Comment struct {
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Side      string `json:"side,omitempty"`
	StartLine int    `json:"start_line,omitempty"`
	Body      string `json:"body"`
	Severity  string `json:"severity"`
}

// Draft is a validated review waiting to be submitted.
type Draft struct {
	Summary  string
	Event    string
	Comments []Comment
}

func validate(anchors Anchors, c Comment) error {
	if !slices.Contains(Severities, c.Severity) {
		return fmt.Errorf("severity must be one of %s", strings.Join(Severities, ", "))
	}
	if strings.TrimSpace(c.Body) == "" {
		return fmt.Errorf("body is empty")
	}
	if c.Side != SideRight && c.Side != SideLeft {
		return fmt.Errorf("side must be RIGHT or LEFT")
	}
	if _, ok := anchors[c.Path]; !ok {
		return fmt.Errorf("path is not in the diff")
	}
	hunk, ok := anchors.Hunk(c.Path, c.Side, c.Line)
	if !ok {
		return fmt.Errorf("line is not in the diff on side %s", c.Side)
	}
	if c.StartLine == 0 {
		return nil
	}
	start, ok := anchors.Hunk(c.Path, c.Side, c.StartLine)
	if !ok || start != hunk || c.StartLine >= c.Line {
		return fmt.Errorf("start_line must be before line and in the same hunk")
	}
	return nil
}

// Comments validates every comment, then merges those on the same line. The
// errors name each rejected item so the model can fix them.
func Comments(anchors Anchors, in []Comment) ([]Comment, []string) {
	var out []Comment
	var problems []string
	at := make(map[string]int)
	for i, c := range in {
		c.Side = strings.ToUpper(strings.TrimSpace(c.Side))
		if c.Side == "" {
			c.Side = SideRight
		}
		c.Severity = strings.ToLower(strings.TrimSpace(c.Severity))
		if c.StartLine == c.Line {
			c.StartLine = 0
		}
		if err := validate(anchors, c); err != nil {
			problems = append(problems, fmt.Sprintf("comments[%d] %s:%d: %v", i, c.Path, c.Line, err))
			continue
		}
		key := fmt.Sprintf("%s\x00%s\x00%d", c.Path, c.Side, c.Line)
		if j, ok := at[key]; ok {
			out[j] = merge(out[j], c)
			continue
		}
		at[key] = len(out)
		out = append(out, c)
	}
	return out, problems
}

func merge(a, b Comment) Comment {
	if !strings.Contains(a.Body, b.Body) {
		a.Body += "\n\n" + b.Body
	}
	if slices.Index(Severities, b.Severity) < slices.Index(Severities, a.Severity) {
		a.Severity = b.Severity
	}
	if b.StartLine > 0 && (a.StartLine == 0 || b.StartLine < a.StartLine) {
		a.StartLine = b.StartLine
	}
	return a
}

// Counts summarises severities, such as "1 blocker, 2 nit".
func (d Draft) Counts() string {
	var parts []string
	for _, severity := range Severities {
		count := 0
		for _, c := range d.Comments {
			if c.Severity == severity {
				count++
			}
		}
		if count > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count, severity))
		}
	}
	if len(parts) == 0 {
		return "no inline comments"
	}
	return strings.Join(parts, ", ")
}

// Submission converts the draft into the GitHub request.
func (d Draft) Submission(commit, event, signature string) gh.Review {
	review := gh.Review{CommitID: commit, Event: event, Body: d.Summary + signature}
	for _, c := range d.Comments {
		comment := gh.LineComment{Path: c.Path, Line: c.Line, Side: c.Side, Body: c.Body + signature}
		if c.StartLine > 0 {
			comment.StartLine, comment.StartSide = c.StartLine, c.Side
		}
		review.Comments = append(review.Comments, comment)
	}
	return review
}
