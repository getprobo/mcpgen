package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func connectTool(t *testing.T, register func(*mcp.Server)) *mcp.ClientSession {
	t.Helper()

	server := mcp.NewServer(&mcp.Implementation{Name: "s", Version: "1"}, nil)
	register(server)

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	_, err := server.Connect(t.Context(), serverTransport, nil)
	require.NoError(t, err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(t.Context(), clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })

	return session
}

func echo(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, any, error) {
	return nil, in, nil
}

const decimalSchema = `{
	"type": "object",
	"$defs": {"node": {"type": "object", "properties": {"price": {"type": "number", "multipleOf": 0.01}, "next": {"$ref": "#/$defs/node"}}}},
	"properties": {
		"price": {"type": "number", "multipleOf": 0.01, "minimum": 0},
		"half": {"type": "number", "multipleOf": 0.5},
		"nullable": {"anyOf": [{"type": "number", "multipleOf": 0.1}, {"type": "null"}]},
		"both": {"allOf": [{"multipleOf": 0.1}, {"multipleOf": 0.25}]},
		"list": {"type": "array", "prefixItems": [{"type": "string"}], "items": {"type": "number", "multipleOf": 0.01}},
		"node": {"$ref": "#/$defs/node"}
	},
	"patternProperties": {"^x_": {"multipleOf": 0.1}},
	"additionalProperties": {"multipleOf": 0.001}
}`

func TestAddToolDecimalMultipleOf(t *testing.T) {
	session := connectTool(t, func(server *mcp.Server) {
		AddTool(server, &mcp.Tool{Name: "input", InputSchema: MustUnmarshalSchema(decimalSchema)}, echo)
		AddTool(server, &mcp.Tool{Name: "output", InputSchema: MustUnmarshalSchema(`{"type": "object"}`), OutputSchema: MustUnmarshalSchema(decimalSchema)}, echo)
	})

	for args, valid := range map[string]bool{
		`{}`:                                   true,
		`{"price": 0.07}`:                      true,
		`{"price": 19.99}`:                     true,
		`{"price": 4.35}`:                      true,
		`{"price": 1e300}`:                     true,
		`{"price": 12345678.91}`:               true,
		`{"price": 0.005}`:                     false,
		`{"price": 19.999}`:                    false,
		`{"price": -0.01}`:                     false,
		`{"price": "0.01"}`:                    false,
		`{"half": 1.5}`:                        true,
		`{"half": 1.2}`:                        false,
		`{"nullable": 0.3}`:                    true,
		`{"nullable": null}`:                   true,
		`{"nullable": 0.35}`:                   false,
		`{"both": 1.5}`:                        true,
		`{"both": 0.3}`:                        false,
		`{"both": 0.25}`:                       false,
		`{"list": ["a", 0.07]}`:                true,
		`{"list": ["a", 0.075]}`:               false,
		`{"x_a": 0.3}`:                         true,
		`{"x_a": 0.35}`:                        false,
		`{"other": 0.007}`:                     true,
		`{"other": 0.0075}`:                    false,
		`{"node": {"next": {"price": 0.07}}}`:  true,
		`{"node": {"next": {"price": 0.075}}}`: false,
	} {
		for _, name := range []string{"input", "output"} {
			t.Run(name+" "+args, func(t *testing.T) {
				res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
				if valid {
					require.NoError(t, err)
					assert.False(t, res.IsError, "%v", res.Content)

					return
				}

				assert.True(t, err != nil || res.IsError)
			})
		}
	}

	list, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)

	for tool, published := range map[string]any{"input": list.Tools[0].InputSchema, "output": list.Tools[1].OutputSchema} {
		data, err := json.Marshal(published)
		require.NoError(t, err)
		assert.JSONEq(t, decimalSchema, string(data), tool)
	}
}

func TestAddToolReplacedTool(t *testing.T) {
	session := connectTool(t, func(server *mcp.Server) {
		AddTool(server, &mcp.Tool{Name: "a", InputSchema: MustUnmarshalSchema(decimalSchema)}, echo)
		AddTool(server, &mcp.Tool{Name: "a", InputSchema: MustUnmarshalSchema(`{"type": "object"}`)}, echo)
	})
	list, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"type": "object"}, list.Tools[0].InputSchema)
}

func TestAddToolHandlerErrors(t *testing.T) {
	session := connectTool(t, func(server *mcp.Server) {
		tool := func(name string) *mcp.Tool {
			return &mcp.Tool{Name: name, InputSchema: MustUnmarshalSchema(decimalSchema), OutputSchema: MustUnmarshalSchema(decimalSchema)}
		}
		AddTool(server, tool("error"), func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
			return nil, nil, errors.New("failed")
		})
		AddTool(server, tool("unmarshalable"), func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
			return nil, func() {}, nil
		})
	})
	for name, want := range map[string]string{"error": "failed", "unmarshalable": "marshaling output"} {
		res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name})
		require.NoError(t, err)
		require.True(t, res.IsError)
		assert.Contains(t, res.Content[0].(*mcp.TextContent).Text, want)
	}
}

// A condition cannot be checked separately from the rest of the schema.
func TestAddToolRejectsUnsupportedMultipleOf(t *testing.T) {
	for name, schemaJSON := range map[string]string{
		"not":       `{"type": "object", "not": {"properties": {"a": {"multipleOf": 0.01}}}}`,
		"if":        `{"type": "object", "if": {"properties": {"a": {"multipleOf": 0.01}}}}`,
		"oneOf":     `{"type": "object", "properties": {"a": {"oneOf": [{"multipleOf": 0.01}, {"type": "string"}]}}}`,
		"anyOf":     `{"type": "object", "properties": {"a": {"anyOf": [{"multipleOf": 0.01}, {"type": "string"}]}}}`,
		"recursive": `{"type": "object", "$defs": {"n": {"properties": {"a": {"multipleOf": 0.01}}}}, "not": {"$ref": "#/$defs/n"}}`,
		"zero":      `{"type": "object", "properties": {"a": {"multipleOf": 0}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			server := mcp.NewServer(&mcp.Implementation{Name: "s", Version: "1"}, nil)

			assert.Panics(t, func() {
				AddTool(server, &mcp.Tool{Name: "a", InputSchema: MustUnmarshalSchema(schemaJSON)}, echo)
			})
		})
	}
}
