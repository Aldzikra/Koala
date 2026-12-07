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
