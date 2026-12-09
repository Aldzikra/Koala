// Package codeinspect measures code size, function shape, duplication, and
// documentation gaps without depending on any other Koala package.
package codeinspect

import "context"

// Severity ranks a finding so the caller can show the most urgent first.
type Severity string

const (
	// SeverityHigh marks a problem that hides bugs or blocks review.
	SeverityHigh Severity = "high"
	// SeverityMedium marks a maintainability problem.
	SeverityMedium Severity = "medium"
	// SeverityLow marks a style or documentation gap.
	SeverityLow Severity = "low"
)

// Limits are the thresholds that turn metrics into findings.
type Limits struct {
	File       int `mapstructure:"file" json:"file"`
	Function   int `mapstructure:"function" json:"function"`
	Complexity int `mapstructure:"complexity" json:"complexity"`
	Nesting    int `mapstructure:"nesting" json:"nesting"`
	Params     int `mapstructure:"params" json:"params"`
}

// DefaultLimits returns the thresholds used when refactor.limits is unset.
func DefaultLimits() Limits {
	return Limits{File: 400, Function: 60, Complexity: 15, Nesting: 4, Params: 5}
}

// WithDefaults fills any unset limit with its default.
func (l Limits) WithDefaults() Limits {
	def := DefaultLimits()
	if l.File <= 0 {
		l.File = def.File
	}
	if l.Function <= 0 {
		l.Function = def.Function
	}
	if l.Complexity <= 0 {
		l.Complexity = def.Complexity
	}
	if l.Nesting <= 0 {
		l.Nesting = def.Nesting
	}
	if l.Params <= 0 {
		l.Params = def.Params
	}
	return l
}

// Options controls one inspection run.
type Options struct {
	Limits Limits `json:"limits"`
}

// Source is what the inspector may read. It matches projectscan.Source, so a
// repository adapter can serve both packages without knowing either type.
type Source interface {
	ReadFile(ctx context.Context, path string) (string, bool, error) // content, exists, err
	Files(ctx context.Context) ([]string, error)                     // repo-relative, .gitignore respected
	Dirs(ctx context.Context, depth int) ([]string, error)
	RemoteURL(ctx context.Context) (string, error)
}

// Report is the deterministic result of one inspection.
type Report struct {
	Files      []FileMetrics `json:"files"`
	Functions  []FuncMetrics `json:"functions"`
	Duplicates []Duplicate   `json:"duplicates"`
	Findings   []Finding     `json:"findings"`
}

// FileMetrics summarizes one source file.
type FileMetrics struct {
	Path               string `json:"path"`
	Language           string `json:"language"`
	Lines              int    `json:"lines"`
	CodeLines          int    `json:"code_lines"`
	LongestFunction    int    `json:"longest_function"`
	FunctionsOverLimit int    `json:"functions_over_limit"`
	Approx             bool   `json:"approx,omitempty"`
}

// FuncMetrics summarizes one function or method.
type FuncMetrics struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
	Lines      int    `json:"lines"`
	Complexity int    `json:"complexity"`
	Params     int    `json:"params"`
	Nesting    int    `json:"nesting"`
	Approx     bool   `json:"approx,omitempty"`
}

// Duplicate is one repeated normalized block. PathA/LineA is the first
// occurrence reported and PathB/LineB the later one.
type Duplicate struct {
	PathA string `json:"path_a"`
	LineA int    `json:"line_a"`
	PathB string `json:"path_b"`
	LineB int    `json:"line_b"`
	Lines int    `json:"lines"`
}

// Finding is one actionable problem with a concrete suggestion.
type Finding struct {
	Kind       string   `json:"kind"`
	Severity   Severity `json:"severity"`
	Path       string   `json:"path"`
	Line       int      `json:"line"`
	Message    string   `json:"message"`
	Suggestion string   `json:"suggestion"`
	Approx     bool     `json:"approx,omitempty"`
}
