package codegen

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.probo.inc/mcpgen/internal/config"
	"go.probo.inc/mcpgen/internal/schema"
	"go.probo.inc/mcpgen/mcp"
)

func TestGenerateMCPFile(t *testing.T) {
	spec, err := config.LoadMCPSpec(filepath.Join("testdata", "mcp_file.yaml"))
	require.NoError(t, err)

	gen := New(&config.Config{}, spec)
	require.NoError(t, gen.loadSchemas())

	t.Run("go types", func(t *testing.T) {
		code, err := gen.typeGen.Generate("test")
		require.NoError(t, err)

		codeStr := string(code)
		assert.Contains(t, codeStr, `"example.com/app/files"`)
		assert.NotContains(t, codeStr, "type Document struct")
		assert.Contains(t, codeStr, "type Avatar struct")
		assert.Regexp(t, `Document\s+files\.FileInput\s`, codeStr)
		assert.Regexp(t, `Avatar\s+\*Avatar\s`, codeStr)
		assert.Regexp(t, `Inline\s+files\.FileInput\s`, codeStr)
		assert.Regexp(t, `Attachments\s+\[\]files\.FileInput\s`, codeStr)
		assert.Regexp(t, `Nullable\s+\*files\.FileInput\s`, codeStr)
		assert.Regexp(t, `ObjectOrNull\s+\*files\.FileInput\s`, codeStr)
		assert.Regexp(t, `NullOrObject\s+\*files\.FileInput\s`, codeStr)
	})

	t.Run("runtime schema", func(t *testing.T) {
		schemaJSON := gen.typeGen.schemaVars["UploadFilesToolInputSchema"]
		require.NotEmpty(t, schemaJSON)
		assert.NotContains(t, schemaJSON, "go.probo.inc/mcpgen/type", "generator annotations must not reach clients")

		input := mcp.MustUnmarshalSchema(schemaJSON)
		nullable := input.Properties["nullable"].AnyOf
		require.Len(t, nullable, 2)

		tests := []struct {
			name   string
			schema *schema.Schema
			want   *schema.MCPFile
		}{
			{"ref", input.Properties["document"], &schema.MCPFile{Accept: []string{"application/pdf"}, MaxSize: 157286400}},
			{"ref without go type", input.Properties["avatar"], &schema.MCPFile{Accept: []string{"image/*"}}},
			{"inline", input.Properties["inline"], &schema.MCPFile{}},
			{"array items", input.Properties["attachments"].Items, &schema.MCPFile{MaxSize: 1024}},
			{"anyOf branch", nullable[1], &schema.MCPFile{}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				file, err := schema.GetMCPFile(tt.schema)
				require.NoError(t, err)
				assert.Equal(t, tt.want, file)

				algorithm := tt.schema.Properties["digest"].Properties["algorithm"]
				require.NotNil(t, algorithm.Const, "const must be preserved")
				assert.Equal(t, "sha-256", *algorithm.Const)
			})
		}
	})
}

func TestGenerateMCPFileErrors(t *testing.T) {
	tests := []struct {
		name     string
		property string
		wantErr  string
	}{
		{
			name:     "non-object schema",
			property: `{"type": "string", "x-mcp-file": {}}`,
			wantErr:  `x-mcp-file is only supported on object schemas, got "string"`,
		},
		{
			name:     "non-object schema behind ref",
			property: `{"$ref": "#/components/schemas/Text"}`,
			wantErr:  `x-mcp-file is only supported on object schemas, got "string"`,
		},
		{
			name:     "non-object oneOf branch",
			property: `{"oneOf": [{"type": "string", "x-mcp-file": {}}, {"type": "integer"}]}`,
			wantErr:  `x-mcp-file is only supported on object schemas, got "string"`,
		},
		{
			name:     "keyword next to ref",
			property: `{"$ref": "#/components/schemas/File", "x-mcp-file": {"maxSize": 5}}`,
			wantErr:  "x-mcp-file is not supported next to $ref",
		},
		{
			name:     "invalid descriptor",
			property: `{"type": "object", "x-mcp-file": true}`,
			wantErr:  "x-mcp-file must be an object",
		},
		{
			name:     "invalid descriptor in array items",
			property: `{"type": "array", "items": {"type": "object", "x-mcp-file": {"maxSize": 0}}}`,
			wantErr:  "x-mcp-file.maxSize must be greater than zero",
		},
		{
			name:     "invalid descriptor in oneOf branch",
			property: `{"oneOf": [{"type": "object", "x-mcp-file": {"accept": "image/*"}}]}`,
			wantErr:  "x-mcp-file.accept must be an array of strings",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := &config.Schema{}
			require.NoError(t, json.Unmarshal([]byte(`{"type": "object", "properties": {"file": `+tt.property+`}}`), input))

			gen := New(&config.Config{}, &config.MCPSpec{
				Components: config.Components{Schemas: map[string]*config.Schema{
					"Text": {Type: "string", Extra: map[string]any{schema.MCPFileKeyword: map[string]any{}}},
					"File": {Type: "object"},
				}},
				Tools: []config.Tool{{Name: "upload", InputSchema: input}},
			})

			err := gen.loadSchemas()
			if err == nil {
				_, err = gen.typeGen.Generate("test")
			}

			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}
