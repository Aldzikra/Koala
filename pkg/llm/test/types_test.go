package llm_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/llm"
)

// TestRoleAssistantKeepsWireValue guards stored history and provider payloads:
// the neutral role was renamed but its string value must stay "model".
func TestRoleAssistantKeepsWireValue(t *testing.T) {
	assert.Equal(t, llm.Role("model"), llm.RoleAssistant)
	assert.Equal(t, llm.Role("user"), llm.RoleUser)
}

func TestSchemaJSONUsesStandardJSONSchema(t *testing.T) {
	schema := &llm.Schema{
		Type:     llm.SchemaObject,
		Required: []string{"path"},
		Properties: map[string]*llm.Schema{
			"path": {Type: llm.SchemaString, Description: "Relative path"},
			"tags": {Type: llm.SchemaArray, Items: &llm.Schema{Type: llm.SchemaString}},
		},
	}

	out := schema.JSON()

	assert.Equal(t, "object", out["type"])
	assert.Equal(t, []string{"path"}, out["required"])
	properties, ok := out["properties"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, map[string]any{"type": "string", "description": "Relative path"}, properties["path"])
	assert.Equal(t, map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, properties["tags"])
}

func TestNilSchemaJSON(t *testing.T) {
	var schema *llm.Schema

	assert.Equal(t, map[string]any{"type": "object", "properties": map[string]any{}}, schema.JSON())
}

func TestSchemaJSONScalarAndEnum(t *testing.T) {
	schema := &llm.Schema{
		Type:        llm.SchemaString,
		Description: "Mode name",
		Enum:        []string{"scan", "write"},
	}

	out := schema.JSON()

	assert.Equal(t, "string", out["type"])
	assert.Equal(t, "Mode name", out["description"])
	assert.Equal(t, []string{"scan", "write"}, out["enum"])
	assert.NotContains(t, out, "properties")
	assert.NotContains(t, out, "required")
	assert.NotContains(t, out, "items")
}

func TestSchemaJSONEmptyObjectHasProperties(t *testing.T) {
	schema := &llm.Schema{Type: llm.SchemaObject}

	out := schema.JSON()

	assert.Equal(t, map[string]any{}, out["properties"])
}

func TestSchemaJSONNestedItems(t *testing.T) {
	schema := &llm.Schema{
		Type:  llm.SchemaArray,
		Items: &llm.Schema{Type: llm.SchemaInteger},
	}

	assert.Equal(t, map[string]any{"type": "array", "items": map[string]any{"type": "integer"}}, schema.JSON())
}

func TestBasicTypeConversions(t *testing.T) {
	assert.Equal(t, "user", string(llm.RoleUser))
	assert.Equal(t, "model", string(llm.RoleAssistant))
	assert.Equal(t, llm.Role("user"), llm.RoleUser)

	call := llm.ToolCall{ID: "c1", Name: "grep", Args: map[string]any{"pattern": "x"}}
	assert.Equal(t, "grep", call.Name)
	assert.Equal(t, map[string]any{"pattern": "x"}, call.Args)

	result := llm.ToolResult{ID: "c1", Name: "grep", Response: map[string]any{"content": "ok"}}
	assert.Equal(t, "c1", result.ID)
	assert.Equal(t, map[string]any{"content": "ok"}, result.Response)
}
