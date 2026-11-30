package prompt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/aldzikra/koala/prompts"
)

// DefaultTemplateName is the file loaded from the embedded FS or prompts.dir.
const DefaultTemplateName = "default.md"

// Service renders the system instruction for a chat turn.
type Service struct {
	tmpl   *template.Template
	source string
}

// NewService loads the default template. When dir is empty the embedded
// template is used; otherwise dir/default.md is required.
func NewService(dir string) (*Service, error) {
	source := "embedded:" + DefaultTemplateName
	var raw []byte
	var err error

	if strings.TrimSpace(dir) == "" {
		raw, err = prompts.FS.ReadFile(DefaultTemplateName)
	} else {
		source = filepath.Join(dir, DefaultTemplateName)
		//nolint:gosec // operator-configured prompts directory.
		raw, err = os.ReadFile(source)
	}
	if err != nil {
		return nil, fmt.Errorf("prompt: load %s: %w", source, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("prompt: %s is empty", source)
	}

	tmpl, err := template.New("koala").Option("missingkey=error").Parse(string(raw))
	if err != nil {
		return nil, fmt.Errorf("prompt: parse %s: %w", source, err)
	}
	return &Service{tmpl: tmpl, source: source}, nil
}

// Source reports where the template was loaded from.
func (s *Service) Source() string {
	if s == nil {
		return ""
	}
	return s.source
}

// Render executes the template with data.
func (s *Service) Render(ctx context.Context, data Data) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s == nil || s.tmpl == nil {
		return "", errors.New("prompt: service is not configured")
	}

	var buf bytes.Buffer
	if err := s.tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("prompt: render template: %w", err)
	}
	return strings.TrimSpace(buf.String()) + "\n", nil
}
