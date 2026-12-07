package gemini

import (
	"strings"

	"google.golang.org/genai"

	"github.com/aldzikra/koala/pkg/llm"
)

func toChatResponse(resp *genai.GenerateContentResponse) llm.ChatResponse {
	return llm.ChatResponse{
		Content:       responseText(resp),
		FunctionCalls: toFunctionCalls(resp),
		Usage:         toUsage(resp.UsageMetadata),
		FinishReason:  finishReason(resp),
	}
}

// responseText replaces resp.Text(), which logs a warning to stderr whenever a
// response contains function calls.
func responseText(resp *genai.GenerateContentResponse) string {
	if len(resp.Candidates) == 0 || resp.Candidates[0] == nil || resp.Candidates[0].Content == nil {
		return ""
	}
	var sb strings.Builder
	for _, part := range resp.Candidates[0].Content.Parts {
		if !part.Thought {
			sb.WriteString(part.Text)
		}
	}
	return sb.String()
}

func toFunctionCalls(resp *genai.GenerateContentResponse) []llm.ToolCall {
	if len(resp.Candidates) == 0 || resp.Candidates[0] == nil || resp.Candidates[0].Content == nil {
		return nil
	}
	var calls []llm.ToolCall
	for _, part := range resp.Candidates[0].Content.Parts {
		if part.FunctionCall != nil {
			calls = append(calls, llm.ToolCall{
				ID:               part.FunctionCall.ID,
				Name:             part.FunctionCall.Name,
				Args:             part.FunctionCall.Args,
				ThoughtSignature: part.ThoughtSignature,
			})
		}
	}
	return calls
}

func toDeclarations(tools []llm.ToolDeclaration) []*genai.FunctionDeclaration {
	out := make([]*genai.FunctionDeclaration, 0, len(tools))
	for _, t := range tools {
		decl := &genai.FunctionDeclaration{Name: t.Name, Description: t.Description}
		// Gemini rejects an OBJECT schema without properties.
		if t.Parameters != nil && len(t.Parameters.Properties) > 0 {
			decl.Parameters = toSchema(t.Parameters)
		}
		out = append(out, decl)
	}
	return out
}

func toSchema(s *llm.Schema) *genai.Schema {
	if s == nil {
		return nil
	}
	out := &genai.Schema{
		Type:        genai.Type(s.Type),
		Description: s.Description,
		Required:    s.Required,
		Enum:        s.Enum,
		Items:       toSchema(s.Items),
	}
	if len(s.Properties) > 0 {
		out.Properties = make(map[string]*genai.Schema, len(s.Properties))
		for name, property := range s.Properties {
			out.Properties[name] = toSchema(property)
		}
	}
	return out
}

func toParts(msg llm.Message) []*genai.Part {
	var parts []*genai.Part
	if msg.Content != "" {
		parts = append(parts, &genai.Part{Text: msg.Content})
	}
	for _, fc := range msg.FunctionCalls {
		parts = append(parts, &genai.Part{
			ThoughtSignature: fc.ThoughtSignature,
			FunctionCall: &genai.FunctionCall{
				ID:   fc.ID,
				Name: fc.Name,
				Args: fc.Args,
			},
		})
	}
	for _, fr := range msg.FunctionResponses {
		parts = append(parts, &genai.Part{
			FunctionResponse: &genai.FunctionResponse{
				ID:       fr.ID,
				Name:     fr.Name,
				Response: fr.Response,
			},
		})
	}
	return parts
}

func toUsagePtr(resp *genai.GenerateContentResponse) *llm.Usage {
	if resp.UsageMetadata == nil {
		return nil
	}
	usage := toUsage(resp.UsageMetadata)
	return &usage
}

func toUsage(meta *genai.GenerateContentResponseUsageMetadata) llm.Usage {
	if meta == nil {
		return llm.Usage{}
	}
	return llm.Usage{
		InputTokens:  int(meta.PromptTokenCount),
		OutputTokens: int(meta.CandidatesTokenCount),
		TotalTokens:  int(meta.TotalTokenCount),
	}
}

func finishReason(resp *genai.GenerateContentResponse) string {
	if len(resp.Candidates) == 0 || resp.Candidates[0] == nil {
		return ""
	}
	return string(resp.Candidates[0].FinishReason)
}

func blockedError(resp *genai.GenerateContentResponse) *llm.Error {
	if resp.PromptFeedback == nil || resp.PromptFeedback.BlockReason == "" {
		return nil
	}
	reason := string(resp.PromptFeedback.BlockReason)
	if msg := strings.TrimSpace(resp.PromptFeedback.BlockReasonMessage); msg != "" {
		reason = msg
	}
	return &llm.Error{Code: llm.CodeProvider, Message: "Gemini blocked the request: " + reason}
}
