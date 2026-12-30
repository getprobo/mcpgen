package codegen

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	mcputil "go.probo.inc/mcpgen/mcp"
)

// checkRegistration registers everything in the spec on a throwaway server, as
// the generated code does. The SDK panics on what it does not accept, such as a
// tool input that is not an object, which would crash the server at startup.
func (g *Generator) checkRegistration() error {
	server := mcp.NewServer(&mcp.Implementation{Name: g.spec.Info.Title, Version: g.spec.Info.Version}, nil)

	var errs []error

	check := func(kind, name string, register func()) {
		defer func() {
			if r := recover(); r != nil {
				errs = append(errs, fmt.Errorf("%s %s: %v", kind, name, r))
			}
		}()

		register()
	}

	for _, tool := range g.spec.Tools {
		check("tool", tool.Name, func() {
			registered := &mcp.Tool{Name: tool.Name}

			handler := toHandlerName(tool.Name)
			if schemaJSON, ok := g.typeGen.schemaVars[handler+"ToolInputSchema"]; ok {
				registered.InputSchema = mcputil.MustUnmarshalSchema(schemaJSON)
			}

			if schemaJSON, ok := g.typeGen.schemaVars[handler+"ToolOutputSchema"]; ok {
				registered.OutputSchema = mcputil.MustUnmarshalSchema(schemaJSON)
			}

			mcputil.AddTool(server, registered, func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
				return nil, nil, nil
			})
		})
	}

	for _, resource := range g.spec.Resources {
		check("resource", resource.Name, func() {
			if resource.URI != "" {
				server.AddResource(&mcp.Resource{Name: resource.Name, URI: resource.URI}, nil)
			} else {
				server.AddResourceTemplate(&mcp.ResourceTemplate{Name: resource.Name, URITemplate: resource.URITemplate}, nil)
			}
		})
	}

	return errors.Join(errs...)
}
