package codegen

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The generated server would panic at startup with these specs.
func TestGenerateRejectsWhatTheSDKPanicsOn(t *testing.T) {
	output, err := generateSpec(t, `
components: {schemas: {Name: {type: string}}}
tools:
  - {name: no_type, inputSchema: {properties: {id: {type: string}}}}
  - {name: not_object, inputSchema: {$ref: "#/components/schemas/Name"}}
  - {name: nullable, inputSchema: {type: [object, "null"]}}
  - {name: pattern, inputSchema: {type: object, properties: {id: {type: string, pattern: "("}}}}
  - {name: default, inputSchema: {type: object, properties: {id: {type: string, default: 1}}}}
  - {name: output, inputSchema: {type: object}, outputSchema: {type: object, properties: {id: {type: string, pattern: "("}}}}
  - {name: decimal, inputSchema: {type: object, not: {properties: {price: {multipleOf: 0.01}}}}}
  - {name: fine, inputSchema: {type: object}}
resources:
  - {name: bad_uri, uri: "a://%zz"}
  - {name: bad_template, uriTemplate: "a://{id"}`, "")

	for _, want := range []string{
		`tool no_type: AddTool "no_type": input schema must have type "object"`,
		`tool not_object: AddTool "not_object": input schema must have type "object"`,
		`tool nullable: AddTool "nullable": input schema must have type "object"`,
		"tool pattern: ",
		"tool default: ",
		"tool output: ",
		"tool decimal: ",
		"resource bad_uri: ",
		"resource bad_template: ",
	} {
		assert.ErrorContains(t, err, want)
	}

	assert.NotContains(t, err.Error(), "tool fine")
	assert.NoDirExists(t, output, "nothing is written")
}
