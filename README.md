# mcpgen

## Overview

mcpgen is a code generator for Model Context Protocol (MCP) servers in Go, inspired by [gqlgen](https://github.com/99designs/gqlgen).

mcpgen takes a schema-first approach to building MCP servers. Define your tools, resources, and prompts in a YAML configuration file with JSON Schema definitions, and mcpgen generates type-safe Go code including:

- Type-safe Go structs from JSON Schemas
- MCP server boilerplate with the official [go-sdk](https://github.com/modelcontextprotocol/go-sdk)
- Handler function stubs ready for your business logic

## Features

- **Schema-First Development**: Define MCP primitives (tools, resources, prompts) in YAML with JSON Schema
- **Type-Safe Code Generation**: Generate Go structs from JSON Schema Draft 2020-12
- **Custom Type Mapping**: Use your own Go types instead of generated ones (like gqlgen)
- **Omittable Fields**: Distinguish between "not set", "null", and "value" with `go.probo.inc/mcpgen/omittable` (like gqlgen's `@goField(omittable: true)`)
- **Official SDK Integration**: Uses the official `modelcontextprotocol/go-sdk`
- **Handler Preservation**: Regeneration preserves your handler implementations
- **gqlgen-Inspired**: Familiar workflow if you've used gqlgen

## Installation

```bash
go install go.probo.inc/mcpgen@latest
```

Or build from source:

```bash
git clone https://github.com/getprobo/mcpgen
cd mcpgen
go build -o mcpgen
```

## Quick Start

### 1. Initialize a new project

```bash
mcpgen init my-mcp-server
cd my-mcp-server
```

This creates:
```
my-mcp-server/
├── mcpgen.yaml           # Code generation configuration
└── schema.yaml           # MCP API specification
```

### 2. Define your MCP primitives

Edit `schema.yaml`:

```yaml
info:
  title: my-mcp-server
  version: 1.0.0

components:
  schemas:
    CalculateInput:
      type: object
      properties:
        operation:
          type: string
          enum: [add, subtract, multiply, divide]
        a:
          type: number
          description: First operand
        b:
          type: number
          description: Second operand
      required: [operation, a, b]

tools:
  - name: calculate
    description: Perform arithmetic operations
    inputSchema:
      $ref: "#/components/schemas/CalculateInput"

resources:
  - uri: docs://readme
    name: readme
    description: The project README file
    mimeType: text/markdown

prompts:
  - name: greeting
    description: A friendly greeting
    arguments:
      - name: name
        description: Name of person to greet
```

### 3. Generate code

```bash
go mod init my-mcp-server
mcpgen generate
go mod tidy
```

This generates:
- `generated/models.go` - Type-safe Go structs
- `generated/server/server.go` - MCP server setup
- `generated/resolver.go` - Resolver struct, for your dependencies (first time only)
- `generated/schema.resolvers.go` - Handler stubs

### 4. Implement handlers

Edit `generated/schema.resolvers.go`:

```go
func (r *Resolver) CalculateTool(ctx context.Context, req *mcp.CallToolRequest, input *CalculateInput) (*mcp.CallToolResult, map[string]any, error) {
	var result float64
	switch input.Operation {
	case CalculateInputOperationAdd:
		result = input.A + input.B
	case CalculateInputOperationSubtract:
		result = input.A - input.B
	case CalculateInputOperationMultiply:
		result = input.A * input.B
	case CalculateInputOperationDivide:
		if input.B == 0 {
			return nil, nil, fmt.Errorf("division by zero")
		}
		result = input.A / input.B
	}

	return nil, map[string]any{"result": result}, nil
}
```

### 5. Build and run

Create `main.go`:

```go
package main

import (
	"context"
	"log"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"my-mcp-server/generated"
	"my-mcp-server/generated/server"
)

func main() {
	srv := server.New(generated.NewResolver())
	if err := srv.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
```

```bash
go build -o server
./server
```

## Configuration Reference

`mcpgen generate` rejects unknown keys, duplicate names, and names that would
generate conflicting Go code. It reports them before writing any file.

### `mcpgen.yaml`

The values below are the defaults.

```yaml
spec: schema.yaml             # MCP API specification, YAML or JSON
output: generated             # Output directory

exec:
  package: server
  filename: server/server.go  # Relative to output

model:
  package: generated
  filename: models.go         # Relative to output

resolver:
  package: generated
  type: Resolver              # Resolver type name
  preserve: true              # Keep handler implementations on regeneration
```

The `models` section is described in [Custom Type Mapping](#custom-type-mapping).

### Tools

The sections below belong to the specification, along with `info` and `components`.

```yaml
tools:
  - name: tool_name                  # Required: Tool identifier
    title: Tool name                 # Optional: Display name
    description: Tool description    # Optional
    inputSchema:                     # Required: JSON Schema, inline or $ref
      type: object
    outputSchema:                    # Optional: JSON Schema, inline or $ref
      type: object
    hints:                           # Optional: Behavior of the tool
      readonly: false
      destructive: false             # Clients assume true when not set
      idempotent: true
      openWorld: false               # Clients assume true when not set
```

### Resources

A resource has either a `uri` or a `uriTemplate`:

```yaml
resources:
  - name: readme                       # Required
    uri: docs://readme
    description: Project README        # Optional
    mimeType: text/markdown            # Optional

  - name: user_profile
    uriTemplate: users://{id}/profile
    description: User profile data
    mimeType: application/json
```

### Prompts

```yaml
prompts:
  - name: prompt_name           # Required: Prompt identifier
    description: Description    # Optional
    arguments:                  # Optional: Prompt arguments
      - name: arg_name
        description: Arg description
        required: true
```

## Commands

### `mcpgen init [name]`

Initialize a new MCP server project with example configuration.

```bash
mcpgen init my-server
```

### `mcpgen generate`

Generate code from `mcpgen.yaml` configuration.

```bash
mcpgen generate

# Specify custom config file
mcpgen generate --config custom-config.yaml
```

### `mcpgen version`

Print mcpgen version.

```bash
mcpgen version
```

## How It Works

1. **Configuration Loading**: mcpgen reads and checks your `mcpgen.yaml` file and specification
2. **Schema Loading**: JSON Schemas are loaded and `$ref` references resolved
3. **Type Generation**: Go structs are generated from JSON Schemas
4. **Server Generation**: MCP server boilerplate is generated with tool/resource/prompt registration
5. **Resolver Generation**: Handler stubs are generated (only if they don't exist)

## MCP Primitives

### Tools

Tools let LLMs interact with external systems. Each tool has:
- **Name**: Unique identifier (alphanumeric, underscore, dash, dot)
- **Description**: What the tool does
- **Input Schema**: JSON Schema defining parameters (required)
- **Output Schema**: JSON Schema for result validation (optional)

### Resources

Resources provide context to LLMs via URIs:
- **Static Resources**: Fixed URI (e.g., `docs://readme`)
- **Resource Templates**: Dynamic URIs (e.g., `users://{id}/profile`)

### Prompts

Prompts are reusable templates for LLM interactions with optional arguments.

## Comparison with gqlgen

| Feature | gqlgen | mcpgen |
|---------|--------|--------|
| **Schema Language** | GraphQL SDL | JSON Schema |
| **Protocol** | GraphQL | MCP (JSON-RPC 2.0) |
| **Core Primitives** | Queries, Mutations, Subscriptions | Tools, Resources, Prompts |
| **Generation** | Resolvers, models | Handlers, models |
| **Schema-first** | ✅ | ✅ |
| **Preserve implementations** | ✅ | ✅ |
| **Type safety** | ✅ | ✅ |

## Custom Type Mapping

You can use your own Go types instead of generated ones, similar to gqlgen's model binding.

### Using Schema Annotations (Recommended)

Add `go.probo.inc/mcpgen/type` annotations in your JSON Schema:

```yaml
components:
  schemas:
    # Use time.Time for timestamps
    Timestamp:
      type: string
      format: date-time
      go.probo.inc/mcpgen/type: time.Time

    # Use UUID package
    UUID:
      type: string
      format: uuid
      go.probo.inc/mcpgen/type: github.com/google/uuid.UUID

    # Use your own domain models
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
      go.probo.inc/mcpgen/type: github.com/myorg/models.User
```

When you reference these schemas, mcpgen will:
- Skip generating types for them
- Use your custom types instead
- Automatically add necessary imports

See [docs/custom-types.md](docs/custom-types.md) for full documentation.

## Examples

See the `examples/` directory for complete working examples.

## Development

```bash
make build      # Build bin/mcpgen
make test       # Run the tests
make lint       # Requires golangci-lint
make fmt        # Fix formatting and lint findings
make vulncheck  # Look for known vulnerabilities
make demo       # Regenerate and build examples/demo
```

See [contrib/RELEASE.md](contrib/RELEASE.md) to publish a release.

## Contributing

Contributions welcome. Please submit a Pull Request.

## License

MIT License - see LICENSE file for details.

## Acknowledgments

- Inspired by [gqlgen](https://github.com/99designs/gqlgen)
- Uses the official [Model Context Protocol Go SDK](https://github.com/modelcontextprotocol/go-sdk)
