package assistant

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aldzikra/koala/internal/prompt"
	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/pkg/llm"
)

func (s *Service) request(history []session.Message, userMessage session.Message, systemInstruction string, disableTools bool) llm.ChatRequest {
	messages := make([]llm.Message, 0, len(history)+1)
	for _, m := range history {
		role := llm.RoleUser
		if m.Role == session.RoleAssistant {
			role = llm.RoleAssistant
		}
		messages = append(messages, llm.Message{Role: role, Content: m.Content})
	}
	messages = append(messages, llm.Message{Role: llm.RoleUser, Content: userMessage.Content})

	req := llm.ChatRequest{
		Model:             s.options.Model,
		SystemInstruction: systemInstruction,
		Messages:          messages,
	}
	if s.tools != nil && !disableTools {
		req.Tools = s.tools.Declarations()
	}
	return req
}

// prepare loads the active session and builds the system instruction from the
// repository tree and any requested files.
func (s *Service) prepare(ctx context.Context, repoRoot string, files []string) (session.Session, []session.Message, string, error) {
	if s.sessions == nil {
		return session.Session{}, nil, "", &Error{Kind: KindInternal, Message: "session store is not configured"}
	}

	sess, err := s.sessions.Current(ctx, repoRoot)
	if err != nil {
		return session.Session{}, nil, "", sessionFailure(err, "failed to load session")
	}
	history, err := s.sessions.History(ctx, sess.ID)
	if err != nil {
		return session.Session{}, nil, "", sessionFailure(err, "failed to load session history")
	}

	data, err := s.promptData(ctx, repoRoot, files)
	if err != nil {
		return session.Session{}, nil, "", err
	}

	instruction := s.options.SystemInstruction
	if s.prompts != nil {
		instruction, err = s.prompts.Render(ctx, data)
		if err != nil {
			return session.Session{}, nil, "", &Error{Kind: KindInternal, Message: "failed to render system prompt", Err: err}
		}
	}
	return sess, history, instruction, nil
}

func (s *Service) promptData(ctx context.Context, repoRoot string, files []string) (prompt.Data, error) {
	data := prompt.Data{
		RepoName: filepath.Base(repoRoot),
		RepoRoot: repoRoot,
		Date:     s.options.Now().Format("2006-01-02"),
	}

	if s.repo != nil {
		tree, err := s.repo.Tree(ctx, repoRoot)
		if err != nil {
			return prompt.Data{}, &Error{Kind: KindInternal, Message: "failed to build repository tree", Err: err}
		}
		data.Tree = truncateTree(tree.String(), s.options.MaxTreeBytes, tree.Truncated)
	}

	fileContents, err := s.readContextFiles(ctx, repoRoot, files)
	if err != nil {
		return prompt.Data{}, err
	}
	data.Files = fileContents
	return data, nil
}

func (s *Service) readContextFiles(ctx context.Context, repoRoot string, files []string) ([]prompt.File, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if s.repo == nil {
		return nil, &Error{Kind: KindInternal, Message: "repository context is not configured"}
	}
	if len(files) > s.options.MaxContextFiles {
		return nil, &Error{
			Kind:    KindValidation,
			Message: fmt.Sprintf("at most %d context files are allowed", s.options.MaxContextFiles),
		}
	}

	seen := make(map[string]bool, len(files))
	var (
		out   []prompt.File
		total int
	)
	for _, raw := range files {
		requested := strings.TrimSpace(raw)
		if requested == "" || seen[requested] {
			continue
		}
		seen[requested] = true

		content, err := s.repo.ReadFile(ctx, repoRoot, requested)
		if err != nil {
			return nil, &Error{
				Kind:    KindValidation,
				Message: fmt.Sprintf("cannot read context file %q: %v", requested, err),
				Err:     err,
			}
		}
		total += len(content.Content)
		if total > s.options.MaxContextBytes {
			return nil, &Error{
				Kind:    KindValidation,
				Message: "repository context is too large; include fewer or smaller files",
			}
		}
		out = append(out, prompt.File{
			Path:      content.Path,
			Content:   content.Content,
			Truncated: content.Truncated,
		})
	}
	return out, nil
}
