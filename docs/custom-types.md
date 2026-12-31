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

### Benefits
- Type mapping lives with the schema definition
- More explicit and self-documenting
- Works with both inline and referenced schemas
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
  # Map schema names to custom Go types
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
    ID        uuid.UUID     `json:"id,omitempty"`
    Title     string        `json:"title,omitempty"`
    Assignee  models.User   `json:"assignee,omitempty"`
    CreatedAt time.Time     `json:"createdAt,omitempty"`
    UpdatedAt *time.Time    `json:"updatedAt,omitempty"`
}
```

Notice:
- `UUID`, `DateTime`, and `User` schemas are **not generated**
- Custom types are used in `Task`
- Nullable fields use pointer types (`*time.Time`)
- Required fields use value types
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
    ID        uuid.UUID    `json:"id,omitempty"`
    Title     string       `json:"title"`
    Assignee  models.User  `json:"assignee,omitempty"`
    CreatedAt time.Time    `json:"createdAt,omitempty"`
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
2. **Standard library**: `time.Time`, `json.RawMessage`
3. **Full import paths**: `github.com/google/uuid.UUID`

The format is: `[import/path.]TypeName`

## Omittable Fields

Similar to gqlgen's `@goField(omittable: true)`, mcpgen supports marking fields as omittable using the `go.probo.inc/mcpgen/omittable` annotation. This allows you to distinguish between three states:

1. **Not set** - Field was not provided in the JSON input
2. **Explicitly null** - Field was provided with a `null` value
3. **Set to value** - Field was provided with an actual value

This is particularly useful for update operations where you want to differentiate between "don't change this field" (not provided) and "set this field to null" (explicitly null).

### Usage

Add `go.probo.inc/mcpgen/omittable: true` to a property in your schema:

```yaml
components:
  schemas:
    UpdateUserInput:
      type: object
      properties:
        name:
          type: string
          go.probo.inc/mcpgen/omittable: true
        email:
          type: string
          go.probo.inc/mcpgen/omittable: true
        age:
          type: integer
          go.probo.inc/mcpgen/omittable: true
```

### Generated Code

mcpgen will wrap the field type in `mcp.Omittable[T]`:

```go
package generated

import "go.probo.inc/mcpgen/mcp"

type UpdateUserInput struct {
    Name  mcp.Omittable[string] `json:"name,omitempty"`
    Email mcp.Omittable[string] `json:"email,omitempty"`
    Age   mcp.Omittable[int64]  `json:"age,omitempty"`
}
```

### Working with Omittable Fields

The `Omittable[T]` type provides several methods:

```go
func (r *Resolver) UpdateUser(ctx context.Context, input UpdateUserInput) error {
    updates := map[string]interface{}{}

    // Check if name was provided
    if input.Name.IsSet() {
        if input.Name.IsNull() {
            // User explicitly wants to set name to null
            updates["name"] = nil
        } else {
            // User wants to update name to a new value
            name, _ := input.Name.Value()
            updates["name"] = name
        }
    }
    // If !IsSet(), the name field wasn't provided - don't touch it

    // Check if email was provided
    if input.Email.IsSet() {
        if input.Email.IsNull() {
            updates["email"] = nil
        } else {
            email := input.Email.ValueOrZero()
            updates["email"] = email
        }
    }

    // Apply updates...
    return applyUpdates(ctx, updates)
}
```

### API Reference

`Omittable[T]` provides these methods:

- **`IsSet() bool`** - Returns `true` if the field was provided (either null or a value)
- **`IsNull() bool`** - Returns `true` if the field was explicitly set to null
- **`Value() (T, bool)`** - Returns the value and `true` if non-null, or zero value and `false` if null/not set
- **`ValueOrZero() T`** - Returns the value if set and non-null, otherwise returns the zero value
- **`Ptr() *T`** - Returns a pointer to the value if non-null, otherwise `nil`

### Example: Partial Update

Here's a complete example of using omittable fields for partial updates:

```yaml
# mcp.yaml
tools:
  - name: update_user
    description: Update user fields (partial update)
    inputSchema:
      type: object
      properties:
        userId:
          type: string
        name:
          type: string
          go.probo.inc/mcpgen/omittable: true
        email:
          type: string
          go.probo.inc/mcpgen/omittable: true
        bio:
          type: string
          go.probo.inc/mcpgen/omittable: true
      required: [userId]
```

Generated handler:

```go
func (r *Resolver) UpdateUser(ctx context.Context, args UpdateUserArgs) error {
    user, err := r.db.GetUser(args.UserId)
    if err != nil {
        return err
    }

    // Only update fields that were explicitly provided
    if args.Name.IsSet() {
        if args.Name.IsNull() {
            user.Name = nil  // Clear the name
        } else {
            name, _ := args.Name.Value()
            user.Name = &name
        }
    }

    if args.Email.IsSet() {
        if args.Email.IsNull() {
            user.Email = nil  // Clear the email
        } else {
            email, _ := args.Email.Value()
            user.Email = &email
        }
    }

    if args.Bio.IsSet() {
        if args.Bio.IsNull() {
            user.Bio = nil  // Clear the bio
        } else {
            bio, _ := args.Bio.Value()
            user.Bio = &bio
        }
    }

    return r.db.SaveUser(user)
}
```

### JSON Behavior

When unmarshaling JSON:

```json
// Field not provided - IsSet() = false
{}

// Field explicitly null - IsSet() = true, IsNull() = true
{"name": null}

// Field with value - IsSet() = true, Value() returns the value
{"name": "John"}
```

### Combining with Nullable Types

You can combine `go.probo.inc/mcpgen/omittable` with nullable types:

```yaml
properties:
  middleName:
    go.probo.inc/mcpgen/omittable: true
    anyOf:
      - type: string
      - type: "null"
```

This generates:

```go
MiddleName mcp.Omittable[*string] `json:"middleName,omitempty"`
```

This allows four states:
1. Not provided: `IsSet() = false`
2. Explicitly null: `IsSet() = true, IsNull() = true`
3. Empty string: `IsSet() = true, Value() = ("", true)`
4. Actual value: `IsSet() = true, Value() = ("John", true)`

### Best Practices

1. **Use for Update Operations**: Omittable fields are most useful for partial update operations where you need to distinguish between "don't change" and "set to null"

2. **Don't Overuse**: Not every field needs to be omittable. Use it only when you need the three-state logic

3. **Document Behavior**: Make it clear in your API documentation how omittable fields behave

4. **Combine with Validation**: You can still use JSON Schema validation with omittable fields:

```yaml
properties:
  email:
    type: string
    format: email
    go.probo.inc/mcpgen/omittable: true
```

## Limitations

- Custom types must be compatible with JSON marshaling/unmarshaling
- The schema validation still uses the JSON Schema definition
- Currently does not support field-level overrides (only schema-level)
- The `go.probo.inc/mcpgen/type` annotation is a custom extension (not part of standard JSON Schema)
- `go.probo.inc/mcpgen/omittable` only works at the field level, not for entire schemas
