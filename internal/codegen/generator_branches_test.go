package codegen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.probo.inc/mcpgen/internal/config"
	"go.probo.inc/mcpgen/internal/schema"
)

func parseSchema(t *testing.T, schemaJSON string) *config.Schema {
	t.Helper()

	s := &config.Schema{}
	require.NoError(t, json.Unmarshal([]byte(schemaJSON), s))

	return s
}

func newTestConfig(output string) *config.Config {
	return &config.Config{
		Output:   output,
		Exec:     config.ExecConfig{Package: "server", Filename: "server/server.go"},
		Resolver: config.ResolverConfig{Package: "generated", Filename: "resolver.go", Type: "Resolver", Preserve: true},
		Model:    config.ModelConfig{Package: "types", Filename: "types/types.go"},
	}
}

func TestMCPFileRejectedInOutputSchema(t *testing.T) {
	file := parseSchema(t, `{"type": "object", "x-mcp-file": {}}`)

	for name, output := range map[string]string{
		"inline": `{"type": "object", "properties": {"f": {"type": "object", "x-mcp-file": {}}}}`,
		"ref":    `{"type": "object", "properties": {"f": {"type": "array", "items": {"$ref": "#/components/schemas/File"}}}}`,
		"root":   `{"$ref": "#/components/schemas/File"}`,
	} {
		t.Run(name, func(t *testing.T) {
			gen := New(&config.Config{}, &config.MCPSpec{
				Components: config.Components{Schemas: map[string]*config.Schema{"File": file}},
				Tools:      []config.Tool{{Name: "export", InputSchema: parseSchema(t, `{"type": "object"}`), OutputSchema: parseSchema(t, output)}},
			})
			require.EqualError(t, gen.loadSchemas(), "output schema for tool export: x-mcp-file is only supported in input schemas")
		})
	}
}

func TestNullableObjectTypeArray(t *testing.T) {
	for name, types := range map[string]string{
		"object first": `["object", "null"]`,
		"null first":   `["null", "object"]`,
	} {
		t.Run(name, func(t *testing.T) {
			gen := NewTypeGenerator()
			gen.AddSchema("Task", parseSchema(t, `{
				"type": "object",
				"required": ["owner", "labels", "team"],
				"properties": {
					"owner": {"type": `+types+`, "required": ["id"], "properties": {"id": {"type": "string"}}},
					"labels": {"type": `+types+`},
					"team": {"type": `+types+`, "title": "Team", "properties": {"id": {"type": "string"}}}
				}
			}`))
			gen.AddSchema("Root", parseSchema(t, `{"type": `+types+`, "properties": {"id": {"type": "string"}}}`))

			code, err := gen.Generate("test")
			require.NoError(t, err)
			assert.Regexp(t, `Owner\s+\*TaskOwner\s`, string(code))
			assert.Regexp(t, `type TaskOwner struct \{\s+ID string `, string(code))
			assert.Regexp(t, `Labels\s+\*map\[string\]any\s`, string(code))
			assert.Regexp(t, `Team\s+\*Team\s`, string(code))
			assert.Contains(t, string(code), "type Root struct")
		})
	}
}

func TestIsNullableTypeDoesNotModifySchema(t *testing.T) {
	s := parseSchema(t, `{"type": ["object", "null"], "properties": {"id": {"type": "string"}}}`)
	nullable, base := isNullableType(s)
	require.True(t, nullable)
	assert.Equal(t, "object", base.Type)
	assert.Equal(t, []string{"object", "null"}, s.Types)
	assert.Empty(t, s.Type)
}

func TestLoadSchemasFromFiles(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.json")
	mapped := filepath.Join(dir, "mapped.json")

	require.NoError(t, os.WriteFile(plain, []byte(`{"type": "object", "properties": {"id": {"type": "string"}}}`), 0o644))
	require.NoError(t, os.WriteFile(mapped, []byte(`{"type": "string", "go.probo.inc/mcpgen/type": "time.Time"}`), 0o644))

	ref := &config.Schema{Ref: plain}

	gen := New(&config.Config{}, &config.MCPSpec{
		Components: config.Components{Schemas: map[string]*config.Schema{"Plain": ref, "Mapped": {Ref: mapped}}},
		Tools:      []config.Tool{{Name: "run", InputSchema: ref, OutputSchema: ref}},
		Resources:  []config.Resource{{Name: "item", URI: "a://b", Schema: ref}},
	})
	require.NoError(t, gen.loadSchemas())

	assert.JSONEq(t, `{"type": "object", "properties": {"id": {"type": "string"}}}`, gen.typeGen.schemaVars["RunToolInputSchema"])
	assert.JSONEq(t, `{"type": "object", "properties": {"id": {"type": "string"}}}`, gen.typeGen.schemaVars["RunToolOutputSchema"])
	assert.Equal(t, "time.Time", gen.typeGen.customMappings["Mapped"].GoType)

	code, err := gen.typeGen.Generate("test")
	require.NoError(t, err)

	for _, name := range []string{"Plain", "RunInput", "RunOutput", "ItemContent"} {
		assert.Contains(t, string(code), "type "+name+" struct")
	}

	assert.NotContains(t, string(code), "type Mapped")
}

func TestLoadSchemasResourcesAndPrompts(t *testing.T) {
	gen := New(&config.Config{}, &config.MCPSpec{
		Components: config.Components{Schemas: map[string]*config.Schema{"User": parseSchema(t, `{"type": "object", "properties": {"id": {"type": "string"}}}`)}},
		Resources: []config.Resource{
			{Name: "by_ref", URI: "a://b", Schema: &config.Schema{Ref: "#/components/schemas/User"}},
			{Name: "inline", URI: "a://c", Schema: parseSchema(t, `{"type": "object"}`)},
			{Name: "untyped", URI: "a://d"},
		},
		Prompts: []config.Prompt{
			{Name: "help", Arguments: []config.PromptArgument{{Name: "topic", Description: "The topic", Required: true}, {Name: "tone"}}},
			{Name: "bare"},
		},
	})
	require.NoError(t, gen.loadSchemas())

	code, err := gen.typeGen.Generate("test")
	require.NoError(t, err)
	assert.Contains(t, string(code), "type ByRefContent struct")
	assert.Contains(t, string(code), "type InlineContent struct")
	assert.NotContains(t, string(code), "UntypedContent")
	assert.NotContains(t, string(code), "BareArgs")
	assert.Regexp(t, "Topic\\s+string\\s+`json:\"topic\"`", string(code))
	assert.Regexp(t, "Tone\\s+\\*string\\s+`json:\"tone,omitempty\"`", string(code))
}

func TestLoadSchemasErrors(t *testing.T) {
	object := &config.Schema{Type: "object"}
	missingRef := &config.Schema{Ref: "#/components/schemas/Missing"}
	missingFile := &config.Schema{Ref: "missing.json"}
	nestedMissing := &config.Schema{Type: "object", Properties: map[string]*config.Schema{"a": missingRef}}

	tests := []struct {
		name    string
		spec    config.MCPSpec
		wantErr string
	}{
		{"component file", config.MCPSpec{Components: config.Components{Schemas: map[string]*config.Schema{"A": missingFile}}}, "failed to load schema A"},
		{"input ref", config.MCPSpec{Tools: []config.Tool{{Name: "t", InputSchema: missingRef}}}, "failed to resolve input schema ref for tool t"},
		{"input file", config.MCPSpec{Tools: []config.Tool{{Name: "t", InputSchema: missingFile}}}, "failed to load input schema for tool t"},
		{"input nested ref", config.MCPSpec{Tools: []config.Tool{{Name: "t", InputSchema: nestedMissing}}}, "failed to fully resolve schema for tool t"},
		{"output ref", config.MCPSpec{Tools: []config.Tool{{Name: "t", InputSchema: object, OutputSchema: missingRef}}}, "failed to resolve output schema ref for tool t"},
		{"output file", config.MCPSpec{Tools: []config.Tool{{Name: "t", InputSchema: object, OutputSchema: missingFile}}}, "failed to load output schema for tool t"},
		{"output nested ref", config.MCPSpec{Tools: []config.Tool{{Name: "t", InputSchema: object, OutputSchema: nestedMissing}}}, "failed to fully resolve schema for tool t"},
		{"resource ref", config.MCPSpec{Resources: []config.Resource{{Name: "r", Schema: missingRef}}}, "failed to resolve schema ref for resource r"},
		{"resource file", config.MCPSpec{Resources: []config.Resource{{Name: "r", Schema: missingFile}}}, "failed to load schema for resource r"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.ErrorContains(t, New(&config.Config{}, &tt.spec).loadSchemas(), tt.wantErr)
		})
	}
}

func TestResolveAllRefsReportsLocation(t *testing.T) {
	const missing = `{"$ref": "#/components/schemas/Missing"}`

	gen := New(&config.Config{}, &config.MCPSpec{})

	for wantErr, schemaJSON := range map[string]string{
		"failed to resolve property a":              `{"properties": {"a": ` + missing + `}}`,
		"failed to resolve items":                   `{"items": ` + missing + `}`,
		"failed to resolve anyOf[1]":                `{"anyOf": [{"type": "string"}, ` + missing + `]}`,
		"failed to resolve allOf[0]":                `{"allOf": [` + missing + `]}`,
		"failed to resolve oneOf[0]":                `{"oneOf": [` + missing + `]}`,
		"failed to resolve not":                     `{"not": ` + missing + `}`,
		"failed to resolve additionalProperties":    `{"additionalProperties": ` + missing + `}`,
		"failed to resolve patternProperties[^a.*]": `{"patternProperties": {"^a.*": ` + missing + `}}`,
	} {
		t.Run(wantErr, func(t *testing.T) {
			_, err := gen.resolveAllRefs(parseSchema(t, schemaJSON))
			require.ErrorContains(t, err, wantErr)
			require.ErrorContains(t, err, "schema not found: Missing")
		})
	}
}

// Every keyword listed here must survive ref resolution, otherwise clients and
// the runtime validator see a weaker schema than the one in the spec.
func TestResolveAllRefsPreservesKeywords(t *testing.T) {
	const schemaJSON = `{
		"type": "object", "title": "T", "description": "D", "default": {"a": 1},
		"readOnly": true, "writeOnly": true, "deprecated": true,
		"required": ["str"], "minProperties": 1, "maxProperties": 9,
		"properties": {
			"str": {"type": "string", "format": "email", "pattern": "^a", "minLength": 1, "maxLength": 5, "enum": ["a", "b"]},
			"num": {"type": "number", "minimum": 1, "maximum": 9, "exclusiveMinimum": 0, "exclusiveMaximum": 10, "multipleOf": 2},
			"arr": {"type": "array", "items": {"type": "string"}, "minItems": 1, "maxItems": 3, "uniqueItems": true, "prefixItems": [{"type": "string"}], "contains": {"const": "a"}, "minContains": 1, "maxContains": 2, "unevaluatedItems": {"type": "string"}},
			"const": {"const": "x"},
			"nullable": {"type": ["string", "null"]},
			"not": {"not": {"type": "null"}}
		},
		"patternProperties": {"^x": {"type": "string"}},
		"additionalProperties": {"type": "integer"},
		"examples": [{"str": "a"}],
		"if": {"required": ["num"]}, "then": {"required": ["arr"]}, "else": {"required": ["const"]},
		"dependentRequired": {"num": ["arr"]},
		"dependentSchemas": {"num": {"minProperties": 2}},
		"propertyNames": {"maxLength": 9},
		"unevaluatedProperties": {"type": "string"}
	}`

	resolved, err := New(&config.Config{}, &config.MCPSpec{}).resolveAllRefs(parseSchema(t, schemaJSON))
	require.NoError(t, err)
	got, err := json.Marshal(resolved)
	require.NoError(t, err)
	assert.JSONEq(t, schemaJSON, string(got))
}

func TestGenerateReportsFailingStep(t *testing.T) {
	object := &config.Schema{Type: "object"}
	spec := &config.MCPSpec{Tools: []config.Tool{{Name: "run", InputSchema: object}}}

	// A directory where a file is expected makes the write fail.
	for path, wantErr := range map[string]string{
		"types/types.go":   "failed to generate models: failed to write models file",
		"server/server.go": "failed to generate server: failed to write server file",
	} {
		t.Run(path, func(t *testing.T) {
			output := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(output, path), 0o755))
			require.ErrorContains(t, New(newTestConfig(output), spec).Generate(), wantErr)
		})
	}

	// A file where a directory is expected makes the directory creation fail.
	for path, wantErr := range map[string]string{
		"types":  "failed to generate models: failed to create directory",
		"server": "failed to generate server: failed to create directory",
	} {
		t.Run(path, func(t *testing.T) {
			output := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(output, path), nil, 0o644))
			require.ErrorContains(t, New(newTestConfig(output), spec).Generate(), wantErr)
		})
	}

	t.Run("schemas", func(t *testing.T) {
		bad := &config.MCPSpec{Tools: []config.Tool{{Name: "run", InputSchema: &config.Schema{Ref: "#/nope"}}}}
		require.ErrorContains(t, New(newTestConfig(t.TempDir()), bad).Generate(), "failed to load schemas")
	})

	t.Run("types", func(t *testing.T) {
		bad := &config.MCPSpec{Components: config.Components{Schemas: map[string]*config.Schema{"Bad": {}}}}
		require.ErrorContains(t, New(newTestConfig(t.TempDir()), bad).Generate(), "failed to generate models")
	})

	t.Run("existing resolver does not parse", func(t *testing.T) {
		output := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(output, "schema.resolvers.go"), []byte("not go"), 0o644))
		require.ErrorContains(t, New(newTestConfig(output), spec).Generate(), "failed to parse existing resolver")
	})

	t.Run("invalid resolver package", func(t *testing.T) {
		cfg := newTestConfig(t.TempDir())
		cfg.Resolver.Package = "not valid"
		require.ErrorContains(t, New(cfg, spec).Generate(), "failed to format resolver struct code")
	})

	t.Run("invalid exec package", func(t *testing.T) {
		cfg := newTestConfig(t.TempDir())
		cfg.Exec.Package = "not valid"
		require.ErrorContains(t, New(cfg, spec).Generate(), "failed to format server code")
	})
}

func TestGeneratePreservesUserCode(t *testing.T) {
	output := t.TempDir()
	cfg := newTestConfig(output)
	object := &config.Schema{Type: "object"}
	resolvers := filepath.Join(output, "schema.resolvers.go")
	read := func(path string) string {
		content, err := os.ReadFile(path)
		require.NoError(t, err)

		return string(content)
	}

	require.NoError(t, New(cfg, &config.MCPSpec{Tools: []config.Tool{{Name: "one", InputSchema: object}, {Name: "two", InputSchema: object}}}).Generate())

	// The user edits both files.
	const userStruct = "package generated\n\ntype Resolver struct{ DB string }\n"
	require.NoError(t, os.WriteFile(filepath.Join(output, "resolver.go"), []byte(userStruct), 0o644))

	edited := read(resolvers) + "\nfunc helper() string { return \"mine\" }\n"
	require.NoError(t, os.WriteFile(resolvers, []byte(edited), 0o644))

	// "two" goes away; a tool, a resource and prompts are added.
	next := &config.MCPSpec{
		Tools:     []config.Tool{{Name: "one", InputSchema: object}, {Name: "three", InputSchema: object, OutputSchema: object}, {Name: "untyped"}},
		Resources: []config.Resource{{Name: "readme", URI: "a://b"}},
		Prompts:   []config.Prompt{{Name: "help", Arguments: []config.PromptArgument{{Name: "topic"}}}, {Name: "about"}},
	}
	require.NoError(t, New(cfg, next).Generate())

	assert.Equal(t, userStruct, read(filepath.Join(output, "resolver.go")))
	updated := read(resolvers)
	assert.Contains(t, updated, `func helper() string { return "mine" }`)
	assert.Contains(t, updated, ") OneTool(")
	assert.Regexp(t, `ThreeTool\(.*input \*types\.ThreeInput\) \(\*mcp\.CallToolResult, types\.ThreeOutput, error\)`, updated)
	assert.Regexp(t, `UntypedTool\(.*args map\[string\]any\)`, updated)
	assert.Contains(t, updated, ") ReadmeResource(")
	assert.Regexp(t, `HelpPrompt\(.*args types\.HelpArgs\)`, updated)
	assert.Regexp(t, `AboutPrompt\(.*args map\[string\]string\)`, updated)
	assert.Contains(t, updated, "// Orphaned: TwoTool")

	// Nothing changed: the file is left as is.
	require.NoError(t, New(cfg, next).Generate())
	assert.Equal(t, updated, read(resolvers))

	// Without preserve, the file is regenerated from scratch.
	cfg.Resolver.Preserve = false
	require.NoError(t, New(cfg, next).Generate())
	assert.NotContains(t, read(resolvers), "helper")
	assert.NotContains(t, read(resolvers), "Orphaned")
}

func TestComputeImportPath(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/app\n"), 0o644))
	gen := New(newTestConfig(filepath.Join(root, "gen")), &config.MCPSpec{})

	assert.Equal(t, "example.com/app/gen/types", gen.computeModelImportPath())
	assert.Equal(t, "example.com/app/gen", gen.computeResolverImportPath())
	assert.Equal(t, "example.com/other/types", gen.computeImportPath("example.com/other/types", "types.go"))
}

func TestFindClosestGoMod(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b")
	require.NoError(t, os.MkdirAll(nested, 0o755))

	goMod := filepath.Join(root, "go.mod")

	require.NoError(t, os.WriteFile(goMod, []byte("module example.com/app\n"), 0o644))

	modulePath, moduleRoot, err := findClosestGoMod(nested)
	require.NoError(t, err)
	assert.Equal(t, "example.com/app", modulePath)
	assert.Equal(t, root, moduleRoot)

	require.NoError(t, os.WriteFile(goMod, []byte("go 1.26\n"), 0o644))

	_, _, err = findClosestGoMod(nested)
	require.ErrorContains(t, err, "no module directive found")

	require.NoError(t, os.WriteFile(goMod, []byte("???"), 0o644))

	_, _, err = findClosestGoMod(nested)
	require.ErrorContains(t, err, "failed to parse")

	gen := New(newTestConfig(nested), &config.MCPSpec{})
	assert.Equal(t, "types", gen.computeModelImportPath(), "falls back to the package name")
}

func TestGenerateTypeKinds(t *testing.T) {
	tests := []struct {
		name    string
		schema  string
		depth   int
		want    string
		wantErr string
	}{
		{name: "properties without type", schema: `{"properties": {"id": {"type": "string"}}}`, want: "type T struct"},
		{name: "array", schema: `{"type": "array", "items": {"type": "integer"}}`, want: "type T []int"},
		{name: "nested string", schema: `{"type": "string"}`, depth: 1},
		{name: "nested number", schema: `{"type": "number"}`, depth: 1},
		{name: "nested integer", schema: `{"type": "integer"}`, depth: 1},
		{name: "nested boolean", schema: `{"type": "boolean"}`, depth: 1},
		{name: "unknown type with properties", schema: `{"type": "weird", "properties": {"id": {"type": "string"}}}`, want: "type T struct"},
		{name: "unknown type", schema: `{"type": "weird"}`, wantErr: "unsupported schema type: weird"},
		{name: "empty", schema: `{}`, wantErr: "no type and no properties"},
		{name: "bad array items", schema: `{"type": "array", "items": {"type": "object", "x-mcp-file": true}}`, wantErr: "x-mcp-file must be an object"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewTypeGenerator().generateType("T", parseSchema(t, tt.schema), tt.depth)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}

			require.NoError(t, err)

			if tt.want == "" {
				assert.Empty(t, got)
				return
			}

			assert.Contains(t, got, tt.want)
		})
	}
}

func TestGoTypePropagatesNestedErrors(t *testing.T) {
	const bad = `{"type": "object", "x-mcp-file": true}`
	for name, schemaJSON := range map[string]string{
		"nullable":                `{"anyOf": [{"type": "null"}, ` + bad + `]}`,
		"array":                   `{"type": "array", "items": ` + bad + `}`,
		"titled object":           `{"type": "object", "title": "A", "properties": {"f": ` + bad + `}}`,
		"object":                  `{"type": "object", "properties": {"f": ` + bad + `}}`,
		"untyped with properties": `{"properties": {"f": ` + bad + `}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewTypeGenerator().goType(parseSchema(t, schemaJSON), "Hint")
			require.ErrorContains(t, err, "x-mcp-file must be an object")
		})
	}
}

func TestOmittableRequiresNullable(t *testing.T) {
	gen := NewTypeGenerator()
	gen.AddSchema("T", parseSchema(t, `{"type": "object", "properties": {"a": {"type": "string", "go.probo.inc/mcpgen/omittable": true}}}`))
	_, err := gen.Generate("test")
	require.ErrorContains(t, err, "field T.a has omittable annotation but is not nullable")
}

func TestGenerateEnumWithoutValues(t *testing.T) {
	_, err := NewTypeGenerator().generateEnum("T", &schema.Schema{Type: "string"})
	require.EqualError(t, err, "schema has no enum values")
}

func TestResolveAllRefsRecursive(t *testing.T) {
	gen := New(&config.Config{}, &config.MCPSpec{Components: config.Components{Schemas: map[string]*config.Schema{
		"Node":  parseSchema(t, `{"type": "object", "properties": {"next": {"$ref": "#/components/schemas/Node"}}}`),
		"A":     parseSchema(t, `{"type": "object", "properties": {"b": {"$ref": "#/components/schemas/B"}}}`),
		"B":     parseSchema(t, `{"type": "object", "properties": {"as": {"type": "array", "items": {"$ref": "#/components/schemas/A"}}}}`),
		"Plain": parseSchema(t, `{"type": "object", "properties": {"node": {"$ref": "#/components/schemas/Node"}}}`),
		"File":  parseSchema(t, `{"type": "object", "x-mcp-file": {}, "properties": {"next": {"$ref": "#/components/schemas/File"}}}`),
		"Bad":   parseSchema(t, `{"type": "object", "properties": {"self": {"$ref": "#/components/schemas/Bad"}, "x": {"$ref": "#/components/schemas/Missing"}}}`),
	}}})

	const node = `{"type": "object", "properties": {"next": {"$ref": "#/$defs/Node"}}}`

	tests := []struct {
		name, schema, want string
	}{
		{"root", `{"$ref": "#/components/schemas/Node"}`,
			`{"type": "object", "properties": {"next": {"$ref": "#/$defs/Node"}}, "$defs": {"Node": ` + node + `}}`},
		{"only recursive components are kept as refs", `{"type": "object", "properties": {"p": {"$ref": "#/components/schemas/Plain"}}}`,
			`{"type": "object", "properties": {"p": {"type": "object", "properties": {"node": {"$ref": "#/$defs/Node"}}}}, "$defs": {"Node": ` + node + `}}`},
		{"mutual", `{"type": "object", "properties": {"a": {"$ref": "#/components/schemas/A"}}}`,
			`{"type": "object", "properties": {"a": {"$ref": "#/$defs/A"}}, "$defs": {
				"A": {"type": "object", "properties": {"b": {"$ref": "#/$defs/B"}}},
				"B": {"type": "object", "properties": {"as": {"type": "array", "items": {"$ref": "#/$defs/A"}}}}}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolved, err := gen.resolveAllRefs(parseSchema(t, tt.schema))
			require.NoError(t, err)
			got, err := json.Marshal(resolved)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(got))
		})
	}

	t.Run("file marker is found in definitions", func(t *testing.T) {
		resolved, err := gen.resolveAllRefs(parseSchema(t, `{"type": "object", "properties": {"f": {"$ref": "#/components/schemas/File"}}}`))
		require.NoError(t, err)
		assert.True(t, schema.ContainsMCPFile(resolved))
	})

	t.Run("broken ref in a recursive component", func(t *testing.T) {
		_, err := gen.resolveAllRefs(parseSchema(t, `{"type": "object", "properties": {"b": {"$ref": "#/components/schemas/Bad"}}}`))
		require.ErrorContains(t, err, "schema not found: Missing")
	})
}

func TestEnumConstantsAreUnique(t *testing.T) {
	code, err := NewTypeGenerator().generateEnum("Mode", parseSchema(t, `{"type": "string", "enum": ["a-b", "a_b", "a b", "a-b"]}`))
	require.NoError(t, err)
	assert.Contains(t, code, `ModeAB Mode = "a-b"`)
	assert.Contains(t, code, `ModeAB_2 Mode = "a_b"`)
	assert.Contains(t, code, `ModeAB_3 Mode = "a b"`)
	assert.NotContains(t, code, "ModeAB_4", "duplicate values are emitted once")
	assert.Contains(t, code, "case ModeAB_3:")
}

func TestNullableTypeArrayKeepsKeywords(t *testing.T) {
	gen := NewTypeGenerator()
	gen.AddSchema("T", parseSchema(t, `{"type": "object", "properties": {
		"tags": {"type": ["array", "null"], "items": {"type": "integer"}},
		"mode": {"type": ["null", "string"], "enum": ["on", null]},
		"at": {"type": ["string", "null"], "format": "date-time"},
		"nothing": {"type": ["string", "null"], "enum": [null]}
	}}`))
	gen.AddSchema("Level", parseSchema(t, `{"type": ["null", "string"], "enum": ["low", null]}`))

	code, err := gen.Generate("test")
	require.NoError(t, err)
	assert.Regexp(t, `Tags\s+\*\[\]int\s`, string(code))
	assert.Regexp(t, `Mode\s+\*TMode\s`, string(code))
	assert.Regexp(t, `At\s+\*time\.Time\s`, string(code))
	assert.Regexp(t, `Nothing\s+\*string\s`, string(code))
	assert.Contains(t, string(code), "type Level string")
	assert.NotContains(t, string(code), "<nil>")
}

func TestResolveAllRefsSiblings(t *testing.T) {
	gen := New(&config.Config{}, &config.MCPSpec{Components: config.Components{Schemas: map[string]*config.Schema{
		"Name":  parseSchema(t, `{"type": "string", "description": "A name", "minLength": 1}`),
		"Node":  parseSchema(t, `{"type": "object", "if": {"properties": {"next": {"$ref": "#/components/schemas/Node"}}}}`),
		"Input": parseSchema(t, `{"type": "object", "minProperties": 1}`),
		"Old":   parseSchema(t, `{"$schema": "http://json-schema.org/draft-07/schema#", "type": "object", "dependencies": {"a": ["b"]}}`),
	}}})

	for name, tt := range map[string]struct{ schema, want string }{
		"annotations override": {
			`{"properties": {"n": {"$ref": "#/components/schemas/Name", "description": "Yours"}}}`,
			`{"properties": {"n": {"type": "string", "description": "Yours", "minLength": 1}}}`,
		},
		"constraints add up": {
			`{"properties": {"n": {"$ref": "#/components/schemas/Name", "minLength": 0, "maxLength": 5}}}`,
			`{"properties": {"n": {"type": "string", "minLength": 0, "maxLength": 5, "allOf": [{"type": "string", "description": "A name", "minLength": 1}]}}}`,
		},
		"root keeps a type": {
			`{"$ref": "#/components/schemas/Input", "maxProperties": 2}`,
			`{"type": "object", "maxProperties": 2, "allOf": [{"type": "object", "minProperties": 1}]}`,
		},
		"recursive through a conditional": {
			`{"properties": {"n": {"$ref": "#/components/schemas/Node", "description": "First"}}}`,
			`{"properties": {"n": {"$ref": "#/$defs/Node", "description": "First"}},
			  "$defs": {"Node": {"type": "object", "if": {"properties": {"next": {"$ref": "#/$defs/Node"}}}}}}`,
		},
		"identifiers are removed": {
			`{"$id": "https://example.com/a", "$anchor": "x", "$comment": "internal", "type": "object"}`,
			`{"type": "object"}`,
		},
		"draft-07 is kept": {
			`{"$ref": "#/components/schemas/Old"}`,
			`{"$schema": "http://json-schema.org/draft-07/schema#", "type": "object", "dependencies": {"a": ["b"]}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			resolved, err := gen.resolveAllRefs(parseSchema(t, tt.schema))
			require.NoError(t, err)
			got, err := json.Marshal(resolved)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(got))
		})
	}

	_, err := gen.resolveAllRefs(parseSchema(t, `{"items": {"$dynamicRef": "#x"}}`))
	require.ErrorContains(t, err, "$dynamicRef is not supported")
}

func TestUpdateResolverNeverLosesUserCode(t *testing.T) {
	output := t.TempDir()
	path := filepath.Join(output, "schema.resolvers.go")
	read := func() string {
		content, err := os.ReadFile(path)
		require.NoError(t, err)

		return string(content)
	}
	generate := func(tools ...string) {
		t.Helper()

		spec := &config.MCPSpec{}
		for _, name := range tools {
			spec.Tools = append(spec.Tools, config.Tool{Name: name, InputSchema: &config.Schema{Type: "object"}})
		}

		require.NoError(t, New(newTestConfig(output), spec).Generate())
	}

	require.NoError(t, os.WriteFile(path, []byte(`package generated

func (r *Resolver) ATool(ctx context.Context, req *mcp.CallToolRequest, input *types.AInput) (*mcp.CallToolResult, map[string]any, error) {
	return nil, nil, nil
}

// BTool has a doc comment.
func (r *Resolver) BTool(ctx context.Context, req *mcp.CallToolRequest, input *types.BInput) (*mcp.CallToolResult, map[string]any, error) {
	// An important comment.

	return nil, nil, nil
} // The end.

// helper is documented.
func (r *Resolver) helper(req *mcp.CallToolRequest) string { return "h" }

func (r *Resolver) ParseTool(name string) (string, error) { return name, nil }
`), 0o644))

	generate("a")

	updated := read()
	assert.NotContains(t, updated, "\nfunc (r *Resolver) BTool", "the handler refers to a type that is gone")

	for _, want := range []string{
		"// Orphaned: BTool\n", "// // BTool has a doc comment.\n", "// func (r *Resolver) BTool(",
		"An important comment.", "// } // The end.\n", "\n// helper is documented.\nfunc (r *Resolver) helper(", "\nfunc (r *Resolver) ParseTool(",
	} {
		assert.Contains(t, updated, want)
	}

	assert.NotContains(t, updated, "Orphaned: helper")
	assert.NotContains(t, updated, "Orphaned: ParseTool")

	generate("a")
	assert.Equal(t, updated, read(), "a second run must not change anything")

	// The user appends code after the orphaned section, then changes the spec.
	require.NoError(t, os.WriteFile(path, []byte(updated+"\nfunc appended() string { return \"mine\" }\n"), 0o644))
	generate("c")

	updated = read()
	for _, want := range []string{
		"\nfunc appended() string { return \"mine\" }", "// Orphaned: ATool\n", "// Orphaned: BTool\n", "An important comment.",
		"\nfunc (r *Resolver) CTool(", "\nfunc (r *Resolver) helper(",
	} {
		assert.Contains(t, updated, want)
	}

	assert.Equal(t, 1, strings.Count(updated, "// Orphaned Handlers\n"))
	assert.Less(t, strings.Index(updated, ") CTool("), strings.Index(updated, "// Orphaned Handlers\n"))

	// A tool that comes back gets a stub; its old code stays in the comments.
	generate("b", "c")

	updated = read()
	assert.Contains(t, updated, "\nfunc (r *Resolver) BTool(")
	assert.Contains(t, updated, "An important comment.")
	assert.Contains(t, updated, "\nfunc appended()")
}
