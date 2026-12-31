# Custom Type Mapping

mcpgen supports custom type mapping similar to gqlgen, allowing you to use your own Go types instead of generating new ones from JSON schemas.

## Two Approaches

You can specify custom type mappings in two ways:

1. **Schema Annotations** (Recommended) - Using `go.probo.inc/mcpgen/type` in your JSON Schema
2. **Configuration File** - Using the `models` section in `mcpgen.yaml`

## Schema Annotations (Recommended)

The cleanest approach is to add `go.probo.inc/mcpgen/type` annotations directly in your JSON Schema:

```yaml
components:
  schemas:
    Timestamp:
      type: string
      format: date-time
      go.probo.inc/mcpgen/type: time.Time

    UUID:
      type: string
      format: uuid
      go.probo.inc/mcpgen/type: github.com/google/uuid.UUID

    User:
      type: object
      properties:
        id:
          $ref: "#/components/schemas/UUID"
        name:
          type: string
```

The annotation works on schemas in `components.schemas`, and on inline properties
and array items:

```yaml
components:
  schemas:
    Event:
      type: object
      properties:
        id:
          type: string
          format: uuid
          go.probo.inc/mcpgen/type: github.com/google/uuid.UUID
      required: [id]
```

It is an error where mcpgen does not generate a Go type, such as in `oneOf`, or
directly on the input or output schema of a tool.

### Benefits
- Type mapping lives with the schema definition
- More explicit and self-documenting
- No separate configuration needed

## Configuration File

Alternatively, add a `models` section to your `mcpgen.yaml` configuration:

```yaml
spec: mcp.yaml
output: generated

resolver:
  package: generated
  filename: resolver.go
  type: Resolver
  preserve: true

model:
  package: generated
  filename: models.go

# Custom type mappings
models:
  # Map the names of schemas in components.schemas to custom Go types.
  # A name that does not match any schema is an error.
  User:
    model: github.com/myorg/models.User
  UUID:
    model: github.com/google/uuid.UUID
  Timestamp:
    model: time.Time
```

## How It Works

When you define a custom type mapping:

1. mcpgen **skips generating** a type for that schema
2. References to that schema use your custom type instead
3. The necessary import is automatically added to generated files

## Examples

### Standard Library Types

Map to standard library types like `time.Time`:

```yaml
models:
  Timestamp:
    model: time.Time
```

If your schema references `Timestamp`:

```yaml
components:
  schemas:
    Timestamp:
      type: string
      format: date-time

    Event:
      type: object
      properties:
        createdAt:
          $ref: "#/components/schemas/Timestamp"
```

Generated code will use `time.Time`:

```go
import "time"

type Event struct {
    CreatedAt *time.Time `json:"createdAt,omitempty"`
}
```

### External Package Types

Map to types from external packages:

```yaml
models:
  UUID:
    model: github.com/google/uuid.UUID
  User:
    model: github.com/myorg/models.User
```

Schema:

```yaml
components:
  schemas:
    UUID:
      type: string
      format: uuid

    User:
      type: object

    Task:
      type: object
      properties:
        id:
          $ref: "#/components/schemas/UUID"
        assignee:
          $ref: "#/components/schemas/User"
```

Generated code:

```go
import (
    "github.com/google/uuid"
    "github.com/myorg/models"
)

type Task struct {
    ID       *uuid.UUID   `json:"id,omitempty"`
    Assignee *models.User `json:"assignee,omitempty"`
}
```

## Type Mapping Format

The `model` field supports three formats:

### 1. Built-in Types
```yaml
MyString:
  model: string
```

### 2. Standard Library Types
```yaml
Timestamp:
  model: time.Time  # Import path: "time"
```

### 3. Full Import Paths
```yaml
UUID:
  model: github.com/google/uuid.UUID
  # Import path: "github.com/google/uuid"
  # Type reference: uuid.UUID
```

## Best Practices

### 1. Reuse Existing Types

Instead of duplicating type definitions, map to types you already have:

```yaml
models:
  User:
    model: github.com/myorg/models.User
  Organization:
    model: github.com/myorg/models.Organization
```

### 2. Use Standard Types for Common Formats

For common formats like UUIDs and timestamps:

```yaml
models:
  UUID:
    model: github.com/google/uuid.UUID
  DateTime:
    model: time.Time
```

### 3. Keep Schema Definitions

Even when using custom types, keep your schema definitions in the MCP spec. They're used for validation:

```yaml
components:
  schemas:
    # Keep this even though you're mapping to a custom type
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
      required: [id, name]
```

## Complete Examples

### Example 1: Using Schema Annotations

#### MCP Specification (`mcp.yaml`)

```yaml
info:
  title: my-server
  version: 1.0.0

components:
  schemas:
    # Custom types with go.probo.inc/mcpgen/type annotations
    UUID:
      type: string
      format: uuid
      go.probo.inc/mcpgen/type: github.com/google/uuid.UUID

    DateTime:
      type: string
      format: date-time
      go.probo.inc/mcpgen/type: time.Time

    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
      go.probo.inc/mcpgen/type: github.com/myapp/models.User

    Task:
      type: object
      properties:
        id:
          $ref: "#/components/schemas/UUID"
        title:
          type: string
        assignee:
          $ref: "#/components/schemas/User"
        createdAt:
          $ref: "#/components/schemas/DateTime"
        updatedAt:
          anyOf:
            - $ref: "#/components/schemas/DateTime"
            - type: "null"

tools:
  - name: create_task
    description: Create a task
    inputSchema:
      $ref: "#/components/schemas/Task"
```

#### Generated Code

```go
package types

import (
    "time"
    "github.com/google/uuid"
    "github.com/myapp/models"
)

// Task represents the schema
type Task struct {
    Assignee  *models.User `json:"assignee,omitempty"`
    CreatedAt *time.Time   `json:"createdAt,omitempty"`
    ID        *uuid.UUID   `json:"id,omitempty"`
    Title     *string      `json:"title,omitempty"`
    UpdatedAt *time.Time   `json:"updatedAt,omitempty"`
}
```

Notice:
- `UUID`, `DateTime`, and `User` schemas are **not generated**
- Custom types are used in `Task`
- Optional and nullable fields use pointer types (`*time.Time`)
- Required fields that are not nullable use value types (`time.Time`)
- Imports are automatically added

### Example 2: Using Configuration File

#### Configuration (`mcpgen.yaml`)

```yaml
spec: mcp.yaml
output: generated

resolver:
  package: mcp_v1
  filename: resolver.go
  type: Resolver
  preserve: true

model:
  package: types
  filename: types/types.go

models:
  User:
    model: github.com/myapp/models.User
  UUID:
    model: github.com/google/uuid.UUID
  DateTime:
    model: time.Time
```

### MCP Specification (`mcp.yaml`)

```yaml
info:
  title: my-server
  version: 1.0.0

components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string

    UUID:
      type: string
      format: uuid

    DateTime:
      type: string
      format: date-time

    Task:
      type: object
      properties:
        id:
          $ref: "#/components/schemas/UUID"
        title:
          type: string
        assignee:
          $ref: "#/components/schemas/User"
        createdAt:
          $ref: "#/components/schemas/DateTime"

tools:
  - name: create_task
    description: Create a task
    inputSchema:
      $ref: "#/components/schemas/Task"
```

#### Generated Code

The generator will create:

```go
package types

import (
    "time"
    "github.com/google/uuid"
    "github.com/myapp/models"
)

// Task represents the schema
type Task struct {
    Assignee  *models.User `json:"assignee,omitempty"`
    CreatedAt *time.Time   `json:"createdAt,omitempty"`
    ID        *uuid.UUID   `json:"id,omitempty"`
    Title     *string      `json:"title,omitempty"`
}
```

Notice that:
- `User`, `UUID`, and `DateTime` types are **not generated**
- Custom types are used in `Task`
- Necessary imports are automatically added

## Mixing Both Approaches

You can use both approaches together. Schema annotations take precedence:

```yaml
# mcpgen.yaml
models:
  DateTime:
    model: time.Time

# mcp.yaml
components:
  schemas:
    DateTime:
      type: string
      format: date-time
      go.probo.inc/mcpgen/type: time.Time  # This takes precedence

    UUID:
      type: string
      format: uuid
      # No go.probo.inc/mcpgen/type, will use config if available
```

## Quick Reference

### Common Type Mappings

```yaml
components:
  schemas:
    # Time types
    DateTime:
      type: string
      format: date-time
      go.probo.inc/mcpgen/type: time.Time

    # UUID types
    UUID:
      type: string
      format: uuid
      go.probo.inc/mcpgen/type: github.com/google/uuid.UUID

    # Numeric types with precision
    Decimal:
      type: string
      go.probo.inc/mcpgen/type: github.com/shopspring/decimal.Decimal

    # JSON types
    JSONRaw:
      type: object
      go.probo.inc/mcpgen/type: json.RawMessage

    # Custom domain types
    User:
      type: object
      go.probo.inc/mcpgen/type: github.com/myorg/models.User

    Email:
      type: string
      format: email
      go.probo.inc/mcpgen/type: github.com/myorg/types.Email
```

### Annotation Format

The `go.probo.inc/mcpgen/type` annotation accepts:

1. **Built-in types**: `string`, `int`, `bool`, etc.
2. **Standard library**: `time.Time`, `json.RawMessage`. Use the full import path for packages that are not at the top level, such as `encoding/json.RawMessage`
3. **Full import paths**: `github.com/google/uuid.UUID`

The format is: `[import/path.]TypeName`

## Omittable Fields

Similar to gqlgen's `@goField(omittable: true)`, mcpgen supports marking fields as omittable using the `go.probo.inc/mcpgen/omittable` annotation. This allows you to distinguish between three states:

1. **Not set** - Field was not provided in the JSON input
2. **Explicitly null** - Field was provided with a `null` value
3. **Set to value** - Field was provided with an actual value

This is particularly useful for update operations where you want to differentiate between "don't change this field" (not provided) and "set this field to null" (explicitly null).

### Usage

Add `go.probo.inc/mcpgen/omittable: true` to a nullable property. It is an error on a property that does not accept `null`:

```yaml
# mcp.yaml
info:
  title: my-server
  version: 1.0.0

tools:
  - name: update_user
    description: Update the fields of a user that are provided
    inputSchema:
      type: object
      properties:
        userId:
          type: string
        name:
          anyOf:
            - type: string
            - type: "null"
          go.probo.inc/mcpgen/omittable: true
        bio:
          anyOf:
            - type: string
            - type: "null"
          go.probo.inc/mcpgen/omittable: true
      required: [userId]
```

### Generated Code

mcpgen wraps the type of the field, which is a pointer because it is nullable, in `mcp.Omittable[T]`:

```go
package types

import "go.probo.inc/mcpgen/mcp"

type UpdateUserInput struct {
    Bio    mcp.Omittable[*string] `json:"bio,omitempty"`
    Name   mcp.Omittable[*string] `json:"name,omitempty"`
    UserId string                 `json:"userId"`
}
```

### Working with Omittable Fields

`ValueOrZero()` returns `nil` when the field is null, so checking `IsSet()` is enough to update a nullable field:

```go
func (r *Resolver) UpdateUserTool(ctx context.Context, req *mcp.CallToolRequest, input *types.UpdateUserInput) (*mcp.CallToolResult, map[string]any, error) {
    user, err := r.db.GetUser(ctx, input.UserId)
    if err != nil {
        return nil, nil, err
    }

    // Fields that were not provided are not changed. A null clears the field.
    if input.Name.IsSet() {
        user.Name = input.Name.ValueOrZero()
    }

    if input.Bio.IsSet() {
        user.Bio = input.Bio.ValueOrZero()
    }

    return nil, nil, r.db.SaveUser(ctx, user)
}
```

### API Reference

`Omittable[T]` provides these methods:

- **`IsSet() bool`** - Returns `true` if the field was provided (either null or a value)
- **`IsNull() bool`** - Returns `true` if the field was explicitly set to null
- **`Value() (T, bool)`** - Returns the value and `true` if non-null, or zero value and `false` if null/not set
- **`ValueOrZero() T`** - Returns the value if set and non-null, otherwise returns the zero value
- **`Ptr() *T`** - Returns a pointer to the value if non-null, otherwise `nil`

### JSON Behavior

When unmarshaling JSON:

```json
// Field not provided - IsSet() = false
{}

// Field explicitly null - IsSet() = true, IsNull() = true
{"name": null}

// Field with value - IsSet() = true, Value() returns a pointer to the value
{"name": "John"}
```

Do not use omittable fields in outputs: a field that is not set is sent as `null`, not left out.

### Best Practices

1. **Use for Update Operations**: Omittable fields are most useful for partial update operations where you need to distinguish between "don't change" and "set to null"

2. **Don't Overuse**: Not every field needs to be omittable. Use it only when you need the three-state logic

3. **Document Behavior**: Make it clear in your API documentation how omittable fields behave

4. **Combine with Validation**: You can still use JSON Schema validation with omittable fields:

```yaml
properties:
  email:
    anyOf:
      - type: string
        maxLength: 255
      - type: "null"
    go.probo.inc/mcpgen/omittable: true
```

## Limitations

- Custom types must be compatible with JSON marshaling/unmarshaling
- The schema validation still uses the JSON Schema definition
- The `go.probo.inc/mcpgen/type` annotation is a custom extension (not part of standard JSON Schema)
- `go.probo.inc/mcpgen/omittable` only works on nullable fields, not for entire schemas
