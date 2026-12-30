package schema

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetMCPFile(t *testing.T) {
	t.Run("nil schema", func(t *testing.T) {
		file, err := GetMCPFile(nil)
		require.NoError(t, err)
		assert.Nil(t, file)
	})

	tests := []struct {
		name    string
		extra   map[string]any
		want    *MCPFile
		wantErr string
	}{
		{name: "no extra"},
		{name: "keyword absent", extra: map[string]any{"other": true}},
		{
			name:  "empty descriptor",
			extra: map[string]any{MCPFileKeyword: map[string]any{}},
			want:  &MCPFile{},
		},
		{
			name:  "accept as []string",
			extra: map[string]any{MCPFileKeyword: map[string]any{"accept": []string{"image/*", ".pdf"}}},
			want:  &MCPFile{Accept: []string{"image/*", ".pdf"}},
		},
		{
			name:  "accept as []any",
			extra: map[string]any{MCPFileKeyword: map[string]any{"accept": []any{"image/*", ".pdf"}}},
			want:  &MCPFile{Accept: []string{"image/*", ".pdf"}},
		},
		{
			name:  "maxSize as int",
			extra: map[string]any{MCPFileKeyword: map[string]any{"maxSize": 1024}},
			want:  &MCPFile{MaxSize: 1024},
		},
		{
			name:  "maxSize as int64",
			extra: map[string]any{MCPFileKeyword: map[string]any{"maxSize": int64(1024)}},
			want:  &MCPFile{MaxSize: 1024},
		},
		{
			name:  "maxSize as float64",
			extra: map[string]any{MCPFileKeyword: map[string]any{"maxSize": float64(1024)}},
			want:  &MCPFile{MaxSize: 1024},
		},
		{
			name:  "maxSize as json.Number",
			extra: map[string]any{MCPFileKeyword: map[string]any{"maxSize": json.Number("1024")}},
			want:  &MCPFile{MaxSize: 1024},
		},
		{
			name:    "descriptor is not an object",
			extra:   map[string]any{MCPFileKeyword: true},
			wantErr: "x-mcp-file must be an object",
		},
		{
			name:    "null descriptor",
			extra:   map[string]any{MCPFileKeyword: nil},
			wantErr: "x-mcp-file must be an object",
		},
		{
			name:    "unknown key",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"maxsize": 1024}},
			wantErr: `x-mcp-file has unknown key "maxsize"`,
		},
		{
			name:    "accept is not an array",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"accept": "image/*"}},
			wantErr: "accept must be an array of strings",
		},
		{
			name:    "accept []string with empty entry",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"accept": []string{""}}},
			wantErr: "accept entries must not be empty",
		},
		{
			name:    "accept []any with empty entry",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"accept": []any{""}}},
			wantErr: "accept entries must be non-empty strings",
		},
		{
			name:    "accept with non-string entry",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"accept": []any{"image/*", 1}}},
			wantErr: "accept entries must be non-empty strings",
		},
		{
			name:    "maxSize is not a number",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"maxSize": "1024"}},
			wantErr: "maxSize must be an integer",
		},
		{
			name:    "fractional float64 maxSize",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"maxSize": 1.5}},
			wantErr: "maxSize must be an integer",
		},
		{
			name:    "fractional json.Number maxSize",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"maxSize": json.Number("1.5")}},
			wantErr: "maxSize must be an integer",
		},
		{
			name:    "zero maxSize",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"maxSize": 0}},
			wantErr: "maxSize must be greater than zero",
		},
		{
			name:    "negative maxSize",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"maxSize": -1}},
			wantErr: "maxSize must be greater than zero",
		},
		{
			name:    "maxSize overflows int64",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"maxSize": 1e30}},
			wantErr: "maxSize is out of range",
		},
		{
			name:    "maxSize just above int64",
			extra:   map[string]any{MCPFileKeyword: map[string]any{"maxSize": float64(1 << 63)}},
			wantErr: "maxSize is out of range",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file, err := GetMCPFile(&Schema{Extra: tt.extra})
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.Nil(t, file)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, file)
		})
	}
}

func TestGetMCPFileSchemaType(t *testing.T) {
	tests := []struct {
		name    string
		schema  Schema
		wantErr string
	}{
		{name: "no type", schema: Schema{}},
		{name: "object", schema: Schema{Type: "object"}},
		{name: "object or null", schema: Schema{Types: []string{"object", "null"}}},
		{name: "null or object", schema: Schema{Types: []string{"null", "object"}}},
		{name: "string", schema: Schema{Type: "string"}, wantErr: "only supported on object schemas"},
		{name: "object or string", schema: Schema{Types: []string{"object", "string"}}, wantErr: "only supported on object schemas"},
		{name: "null only", schema: Schema{Types: []string{"null"}}, wantErr: "only supported on object schemas"},
		{name: "next to ref", schema: Schema{Ref: "#/components/schemas/File"}, wantErr: "not supported next to $ref"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.schema.Extra = map[string]any{MCPFileKeyword: map[string]any{}}

			file, err := GetMCPFile(&tt.schema)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, &MCPFile{}, file)
		})
	}
}

func TestContainsMCPFile(t *testing.T) {
	file := &Schema{Type: "object", Extra: map[string]any{MCPFileKeyword: map[string]any{}}}
	other := &Schema{Type: "string"}

	tests := []struct {
		name   string
		schema *Schema
		want   bool
	}{
		{"nil", nil, false},
		{"none", &Schema{Properties: map[string]*Schema{"a": other}, AnyOf: []*Schema{other}}, false},
		{"root", file, true},
		{"items", &Schema{Items: file}, true},
		{"not", &Schema{Not: file}, true},
		{"additionalProperties", &Schema{AdditionalProperties: file}, true},
		{"anyOf", &Schema{AnyOf: []*Schema{other, file}}, true},
		{"allOf", &Schema{AllOf: []*Schema{other, file}}, true},
		{"oneOf", &Schema{OneOf: []*Schema{other, file}}, true},
		{"properties", &Schema{Properties: map[string]*Schema{"a": other, "f": file}}, true},
		{"patternProperties", &Schema{PatternProperties: map[string]*Schema{"^f": file}}, true},
		{"nested", &Schema{Properties: map[string]*Schema{"a": {Items: &Schema{OneOf: []*Schema{file}}}}}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ContainsMCPFile(tt.schema))
		})
	}
}

func TestLoader(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "user.json")
	invalid := filepath.Join(dir, "invalid.json")

	require.NoError(t, os.WriteFile(valid, []byte(`{"type": "object"}`), 0o644))
	require.NoError(t, os.WriteFile(invalid, []byte(`{`), 0o644))

	loader := NewLoader(dir)

	first, err := loader.Load(valid)
	require.NoError(t, err)
	assert.Equal(t, "object", first.Type)

	second, err := loader.Load(valid)
	require.NoError(t, err)
	assert.Same(t, first, second, "schemas are cached by path")

	_, err = loader.Load(invalid)
	require.ErrorContains(t, err, "failed to parse schema file")

	_, err = loader.Load(filepath.Join(dir, "missing.json"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestGetType(t *testing.T) {
	assert.Equal(t, "", GetType(&Schema{}))
	assert.Equal(t, "string", GetType(&Schema{Type: "string"}))
	assert.Equal(t, "integer", GetType(&Schema{Types: []string{"integer", "null"}}))
}

func TestIsRequired(t *testing.T) {
	s := &Schema{Required: []string{"id", "name"}}
	assert.True(t, IsRequired(s, "name"))
	assert.False(t, IsRequired(s, "email"))
}

func TestIsOmittable(t *testing.T) {
	const keyword = "go.probo.inc/mcpgen/omittable"

	assert.False(t, IsOmittable(nil))
	assert.False(t, IsOmittable(&Schema{}))
	assert.False(t, IsOmittable(&Schema{Extra: map[string]any{"other": true}}))
	assert.False(t, IsOmittable(&Schema{Extra: map[string]any{keyword: false}}))
	assert.False(t, IsOmittable(&Schema{Extra: map[string]any{keyword: "true"}}))
	assert.True(t, IsOmittable(&Schema{Extra: map[string]any{keyword: true}}))
}

// Every field of Schema that holds subschemas must be mapped: a missing one would
// be published without resolving its references.
func TestMapSubSchemasCoversAllFields(t *testing.T) {
	schemaType := reflect.TypeFor[Schema]()
	for i := range schemaType.NumField() {
		field := schemaType.Field(i)
		if !field.IsExported() {
			continue
		}

		child := &Schema{Title: "before"}

		var value any

		switch reflect.New(field.Type).Elem().Interface().(type) {
		case *Schema:
			value = child
		case []*Schema:
			value = []*Schema{child}
		case map[string]*Schema:
			value = map[string]*Schema{"a": child}
		default:
			continue
		}

		t.Run(field.Name, func(t *testing.T) {
			original := &Schema{}
			reflect.ValueOf(original).Elem().Field(i).Set(reflect.ValueOf(value))
			assert.Equal(t, []*Schema{child}, SubSchemas(original))

			mapped := *original
			require.NoError(t, MapSubSchemas(&mapped, func(string, *Schema) (*Schema, error) {
				return &Schema{Title: "after"}, nil
			}))
			assert.Equal(t, "after", SubSchemas(&mapped)[0].Title)
			assert.Same(t, child, SubSchemas(original)[0], "the original must not change")

			err := errors.New("nope")
			require.ErrorIs(t, MapSubSchemas(&mapped, func(string, *Schema) (*Schema, error) { return nil, err }), err)
		})
	}
}
