package codegen

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.probo.inc/mcpgen/internal/schema"
)

const typeAnnotation = "go.probo.inc/mcpgen/type"

func TestInlineTypeAnnotations(t *testing.T) {
	annotated := func(goType string, s schema.Schema) *schema.Schema {
		s.Extra = map[string]any{typeAnnotation: goType}
		return &s
	}

	g := NewTypeGenerator()
	g.AddCustomMapping("ID", parseTypeMapping("github.com/google/uuid.UUID"))
	g.AddSchema("ID", annotated("github.com/google/uuid.UUID", schema.Schema{Type: "string"}))
	g.AddSchema("Event", &schema.Schema{
		Type:     "object",
		Required: []string{"required", "nullable", "enum"},
		Properties: map[string]*schema.Schema{
			"required": annotated("time.Time", schema.Schema{Type: "string"}),
			"optional": annotated("time.Time", schema.Schema{Type: "string"}),
			"nullable": annotated("time.Time", schema.Schema{Types: []string{"string", "null"}}),
			"branch": {AnyOf: []*schema.Schema{
				annotated("math/big.Int", schema.Schema{Type: "string"}),
				{Type: "null"},
			}},
			"list":     {Type: "array", Items: annotated("net/url.URL", schema.Schema{Type: "string"})},
			"enum":     annotated("github.com/acme/app.Color", schema.Schema{Type: "string", Enum: []any{"red"}}),
			"override": annotated("string", schema.Schema{Ref: "#/components/schemas/ID"}),
			"object": annotated("github.com/acme/app.User", schema.Schema{
				Type:       "object",
				Properties: map[string]*schema.Schema{"id": annotated("time.Time", schema.Schema{Type: "string"})},
			}),
		},
	})

	code, err := g.Generate("types")
	require.NoError(t, err)

	for _, field := range []string{
		`Required\s+time\.Time\s`,
		`Optional\s+\*time\.Time\s`,
		`Nullable\s+\*time\.Time\s`,
		`Branch\s+\*big\.Int\s`,
		`List\s+\[\]url\.URL\s`,
		`Enum\s+app\.Color\s`,
		`Override\s+\*string\s`,
		`Object\s+\*app\.User\s`,
	} {
		assert.Regexp(t, field, string(code))
	}

	for _, path := range []string{"time", "math/big", "net/url", "github.com/acme/app"} {
		assert.Contains(t, string(code), `"`+path+`"`)
	}

	assert.NotContains(t, string(code), "EventEnum")
	assert.NotContains(t, string(code), "google/uuid", "the overridden type is not used")
}

func TestUnusedTypeAnnotationsAreErrors(t *testing.T) {
	annotated := &schema.Schema{Type: "string", Extra: map[string]any{typeAnnotation: "time.Time"}}

	tests := map[string]struct {
		schema *schema.Schema
		path   string
	}{
		"root": {
			schema: &schema.Schema{Type: "object", Extra: map[string]any{typeAnnotation: "time.Time"}},
			path:   "input schema of tool t: ",
		},
		"oneOf": {
			schema: &schema.Schema{Type: "object", Properties: map[string]*schema.Schema{
				"a": {OneOf: []*schema.Schema{annotated, {Type: "integer"}}},
			}},
			path: "oneOf[0]: ",
		},
		"additionalProperties": {
			schema: &schema.Schema{Type: "object", AdditionalProperties: annotated},
			path:   "additionalProperties: ",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			g := NewTypeGenerator()
			g.addSchema("TInput", "input schema of tool t", test.schema, true)

			_, err := g.Generate("types")
			require.ErrorContains(t, err, test.path+typeAnnotation+" is not supported here")
		})
	}
}

func TestToolCanUseAnnotatedComponent(t *testing.T) {
	user := &schema.Schema{
		Type:       "object",
		Properties: map[string]*schema.Schema{"name": {Type: "string"}},
		Extra:      map[string]any{typeAnnotation: "github.com/acme/app.User"},
	}

	g := NewTypeGenerator()
	g.AddCustomMapping("User", parseTypeMapping("github.com/acme/app.User"))
	g.AddSchema("User", user)
	g.addSchema("AddUserInput", "input schema of tool add_user", user, true)

	code, err := g.Generate("types")
	require.NoError(t, err)
	assert.Contains(t, string(code), "type AddUserInput struct")
}
