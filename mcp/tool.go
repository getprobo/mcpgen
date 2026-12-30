package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"go.probo.inc/mcpgen/internal/schema"
)

// AddTool is a wrapper around mcp.AddTool that validates decimal multipleOf
// constraints, such as 0.01, exactly. The SDK divides floating-point numbers, so
// it rejects valid values such as 19.99.
//
// Clients still receive the schemas of t unchanged. Like mcp.AddTool, it panics
// if a schema is invalid.
func AddTool[In, Out any](s *mcp.Server, t *mcp.Tool, h mcp.ToolHandlerFor[In, Out]) {
	tool := *t
	input := relaxToolSchema(t.Name, &tool.InputSchema)
	output := relaxToolSchema(t.Name, &tool.OutputSchema)

	if input == nil && output == nil {
		mcp.AddTool(s, t, h)
		return
	}

	mcp.AddTool(
		s,
		&tool,
		func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			if input != nil {
				if err := checkJSON(input, req.Params.Arguments); err != nil {
					var zero Out
					return nil, zero, fmt.Errorf("validating \"arguments\": %w", err)
				}
			}

			result, out, err := h(ctx, req, in)
			if err != nil || output == nil {
				return result, out, err
			}

			data, err := json.Marshal(out)
			if err != nil {
				return nil, out, fmt.Errorf("marshaling output: %w", err)
			}

			if err := checkJSON(output, data); err != nil {
				return nil, out, fmt.Errorf("validating tool output: %w", err)
			}

			return result, out, nil
		},
	)

	s.AddReceivingMiddleware(publishSchemas(&tool, t))
}

// relaxToolSchema replaces the schema in field with one that has no decimal
// multipleOf, and returns the original. It returns nil if there is none.
func relaxToolSchema(toolName string, field *any) *jsonschema.Schema {
	original, ok := (*field).(*jsonschema.Schema)
	if !ok || original == nil {
		return nil
	}

	relaxed, changed, err := relaxMultipleOf(original)
	if err != nil {
		panic(fmt.Sprintf("AddTool %q: %v", toolName, err))
	}

	if !changed {
		return nil
	}

	*field = relaxed

	return original
}

// publishSchemas lists registered with the schemas of original.
func publishSchemas(registered, original *mcp.Tool) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)

			list, ok := result.(*mcp.ListToolsResult)
			if err != nil || !ok || list == nil {
				return result, err
			}

			published := *list

			published.Tools = slices.Clone(list.Tools)
			for i, tool := range published.Tools {
				// The tool may have been replaced by another one since.
				if tool.Name != original.Name || tool.InputSchema != registered.InputSchema {
					continue
				}

				withSchemas := *tool
				withSchemas.InputSchema = original.InputSchema
				withSchemas.OutputSchema = original.OutputSchema
				published.Tools[i] = &withSchemas
			}

			return &published, nil
		}
	}
}

// decimal returns the number that f is written as in JSON.
func decimal(f float64) *big.Rat {
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(f, 'g', -1, 64))
	return r
}

// isInexact reports whether f has no exact floating-point representation, unlike
// integers or 0.5.
func isInexact(f float64) bool {
	r := decimal(f)
	return r != nil && r.Cmp(new(big.Rat).SetFloat64(f)) != 0
}

var errUnsupportedMultipleOf = errors.New("a decimal multipleOf is not supported here: use an integer, such as an amount in cents")

// relaxMultipleOf returns a copy of s without the decimal multipleOf that
// checkMultipleOf validates, and whether there are any. It returns an error for
// those that it does not validate.
func relaxMultipleOf(s *jsonschema.Schema) (*jsonschema.Schema, bool, error) {
	changed := false

	var relax func(s *jsonschema.Schema, isChecked bool) (*jsonschema.Schema, error)

	relax = func(s *jsonschema.Schema, isChecked bool) (*jsonschema.Schema, error) {
		if s == nil {
			return nil, nil
		}

		relaxed := *s
		if s.MultipleOf != nil {
			if *s.MultipleOf <= 0 {
				return nil, fmt.Errorf("multipleOf must be greater than zero")
			}

			if isInexact(*s.MultipleOf) {
				if !isChecked {
					return nil, errUnsupportedMultipleOf
				}

				relaxed.MultipleOf = nil
				changed = true
			}
		}

		err := schema.MapSubSchemas(&relaxed, func(location string, subSchema *jsonschema.Schema) (*jsonschema.Schema, error) {
			result, err := relax(subSchema, isChecked && isCheckedLocation(s, location))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", location, err)
			}

			return result, nil
		})

		return &relaxed, err
	}

	relaxed, err := relax(s, true)
	if err != nil {
		return nil, false, err
	}

	// A definition is shared by all the references to it, so all of them must be
	// in a location that is checked.
	if changed && hasUncheckedRef(s, true) {
		return nil, false, fmt.Errorf("recursive schema: %w", errUnsupportedMultipleOf)
	}

	return relaxed, changed, nil
}

func hasUncheckedRef(s *jsonschema.Schema, isChecked bool) bool {
	if s == nil {
		return false
	}

	if s.Ref != "" && !isChecked {
		return true
	}

	found := false
	shallowCopy := *s
	_ = schema.MapSubSchemas(&shallowCopy, func(location string, subSchema *jsonschema.Schema) (*jsonschema.Schema, error) {
		found = found || hasUncheckedRef(subSchema, isChecked && isCheckedLocation(s, location))
		return subSchema, nil
	})

	return found
}

// isCheckedLocation reports whether checkMultipleOf validates the subschema of s
// at location. The others only apply under a condition.
func isCheckedLocation(s *jsonschema.Schema, location string) bool {
	if strings.HasPrefix(location, "anyOf[") {
		return isNullable(s)
	}

	for _, prefix := range []string{"property ", "patternProperties[", "additionalProperties", "items", "prefixItems[", "allOf[", "$defs["} {
		if strings.HasPrefix(location, prefix) {
			return true
		}
	}

	return false
}

// isNullable reports whether anyOf is a schema or null.
func isNullable(s *jsonschema.Schema) bool {
	return len(s.AnyOf) == 2 && slices.ContainsFunc(s.AnyOf, func(subSchema *jsonschema.Schema) bool {
		return subSchema != nil && subSchema.Type == "null"
	})
}

func checkJSON(s *jsonschema.Schema, data []byte) error {
	if len(data) == 0 {
		return nil
	}

	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}

	return checkMultipleOf(s, s, value)
}

// checkMultipleOf validates the decimal multipleOf of s, a part of root. The SDK
// validates everything else.
func checkMultipleOf(root, s *jsonschema.Schema, value any) error {
	if s == nil {
		return nil
	}

	if name, ok := strings.CutPrefix(s.Ref, "#/$defs/"); ok {
		if err := checkMultipleOf(root, root.Defs[name], value); err != nil {
			return err
		}
	}

	for _, subSchema := range s.AllOf {
		if err := checkMultipleOf(root, subSchema, value); err != nil {
			return err
		}
	}

	if isNullable(s) {
		for _, subSchema := range s.AnyOf {
			if err := checkMultipleOf(root, subSchema, value); err != nil {
				return err
			}
		}
	}

	switch value := value.(type) {
	case float64:
		if s.MultipleOf != nil && isInexact(*s.MultipleOf) && !new(big.Rat).Quo(decimal(value), decimal(*s.MultipleOf)).IsInt() {
			return fmt.Errorf("multipleOf: %v is not a multiple of %v", value, *s.MultipleOf)
		}
	case []any:
		for i, item := range value {
			itemSchema := s.Items
			if i < len(s.PrefixItems) {
				itemSchema = s.PrefixItems[i]
			} else if i < len(s.ItemsArray) {
				itemSchema = s.ItemsArray[i]
			}

			if err := checkMultipleOf(root, itemSchema, item); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
	case map[string]any:
		for name, property := range value {
			for _, subSchema := range propertySchemas(s, name) {
				if err := checkMultipleOf(root, subSchema, property); err != nil {
					return fmt.Errorf("%s: %w", name, err)
				}
			}
		}
	}

	return nil
}

// propertySchemas returns the subschemas of s that apply to a property.
func propertySchemas(s *jsonschema.Schema, name string) []*jsonschema.Schema {
	var schemas []*jsonschema.Schema
	if property, ok := s.Properties[name]; ok {
		schemas = append(schemas, property)
	}

	for pattern, property := range s.PatternProperties {
		// The SDK rejects the schema at startup if the pattern is invalid.
		if matched, err := regexp.MatchString(pattern, name); err == nil && matched {
			schemas = append(schemas, property)
		}
	}

	if len(schemas) == 0 {
		schemas = append(schemas, s.AdditionalProperties)
	}

	return schemas
}
