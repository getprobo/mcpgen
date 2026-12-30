package schema

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/google/jsonschema-go/jsonschema"
)

type Schema = jsonschema.Schema

type Loader struct {
	schemas map[string]*Schema
	baseDir string
}

func NewLoader(baseDir string) *Loader {
	return &Loader{
		schemas: make(map[string]*Schema),
		baseDir: baseDir,
	}
}

func (l *Loader) Load(path string) (*Schema, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("failed to get absolute path: %w", err)
	}

	if schema, ok := l.schemas[absPath]; ok {
		return schema, nil
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read schema file %s: %w", path, err)
	}

	var schema Schema
	if err := json.Unmarshal(data, &schema); err != nil {
		return nil, fmt.Errorf("failed to parse schema file %s: %w", path, err)
	}

	l.schemas[absPath] = &schema

	return &schema, nil
}

func GetType(s *Schema) string {
	if s.Type != "" {
		return s.Type
	}
	if len(s.Types) > 0 {
		return s.Types[0]
	}
	return ""
}

func IsRequired(s *Schema, propName string) bool {
	for _, req := range s.Required {
		if req == propName {
			return true
		}
	}
	return false
}

// MCPFileKeyword is the io.modelcontextprotocol/files JSON Schema keyword
// marking an object property as a file upload argument.
const MCPFileKeyword = "x-mcp-file"

// MCPFile describes the file constraints declared by the x-mcp-file keyword.
type MCPFile struct {
	Accept  []string
	MaxSize int64
}

// GetMCPFile parses the x-mcp-file keyword from s.Extra. It returns
// (nil, nil) when the keyword is absent, and an error when the keyword is
// malformed or set on a schema that is not an object.
func GetMCPFile(s *Schema) (*MCPFile, error) {
	if s == nil || s.Extra == nil {
		return nil, nil
	}

	raw, ok := s.Extra[MCPFileKeyword]
	if !ok {
		return nil, nil
	}

	if s.Ref != "" {
		return nil, fmt.Errorf("%s is not supported next to $ref, set it on the referenced schema", MCPFileKeyword)
	}

	if s.Type != "" && s.Type != "object" {
		return nil, fmt.Errorf("%s is only supported on object schemas, got %q", MCPFileKeyword, s.Type)
	}

	if len(s.Types) > 0 {
		hasObject := false
		for _, schemaType := range s.Types {
			switch schemaType {
			case "object":
				hasObject = true
			case "null":
			default:
				return nil, fmt.Errorf("%s is only supported on object schemas, got %q", MCPFileKeyword, s.Types)
			}
		}
		if !hasObject {
			return nil, fmt.Errorf("%s is only supported on object schemas, got %q", MCPFileKeyword, s.Types)
		}
	}

	descriptor, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an object", MCPFileKeyword)
	}

	keys := make([]string, 0, len(descriptor))
	for key := range descriptor {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if key != "accept" && key != "maxSize" {
			return nil, fmt.Errorf("%s has unknown key %q", MCPFileKeyword, key)
		}
	}

	file := &MCPFile{}

	switch accept := descriptor["accept"].(type) {
	case nil:
	case []string:
		for _, mimeType := range accept {
			if mimeType == "" {
				return nil, fmt.Errorf("%s.accept entries must not be empty", MCPFileKeyword)
			}
			file.Accept = append(file.Accept, mimeType)
		}
	case []any:
		for _, entry := range accept {
			mimeType, ok := entry.(string)
			if !ok || mimeType == "" {
				return nil, fmt.Errorf("%s.accept entries must be non-empty strings", MCPFileKeyword)
			}
			file.Accept = append(file.Accept, mimeType)
		}
	default:
		return nil, fmt.Errorf("%s.accept must be an array of strings", MCPFileKeyword)
	}

	switch maxSize := descriptor["maxSize"].(type) {
	case nil:
	case int:
		file.MaxSize = int64(maxSize)
	case int64:
		file.MaxSize = maxSize
	case float64:
		if maxSize != math.Trunc(maxSize) {
			return nil, fmt.Errorf("%s.maxSize must be an integer", MCPFileKeyword)
		}
		// float64(math.MaxInt64) rounds up to 2^63, which overflows int64.
		if math.Abs(maxSize) >= math.MaxInt64 {
			return nil, fmt.Errorf("%s.maxSize is out of range", MCPFileKeyword)
		}
		file.MaxSize = int64(maxSize)
	case json.Number:
		parsed, err := maxSize.Int64()
		if err != nil {
			return nil, fmt.Errorf("%s.maxSize must be an integer: %w", MCPFileKeyword, err)
		}
		file.MaxSize = parsed
	default:
		return nil, fmt.Errorf("%s.maxSize must be an integer", MCPFileKeyword)
	}

	if _, present := descriptor["maxSize"]; present && file.MaxSize <= 0 {
		return nil, fmt.Errorf("%s.maxSize must be greater than zero", MCPFileKeyword)
	}

	return file, nil
}

// MapSubSchemas replaces each direct subschema of s with the result of fn, which
// also receives the location of the subschema in s. Slices and maps are cloned
// first, so a shallow copy of a schema can be mapped without changing the
// original.
func MapSubSchemas(s *Schema, fn func(location string, subSchema *Schema) (*Schema, error)) error {
	for _, field := range []struct {
		location  string
		subSchema **Schema
	}{
		{"items", &s.Items},
		{"additionalItems", &s.AdditionalItems},
		{"contains", &s.Contains},
		{"unevaluatedItems", &s.UnevaluatedItems},
		{"additionalProperties", &s.AdditionalProperties},
		{"propertyNames", &s.PropertyNames},
		{"unevaluatedProperties", &s.UnevaluatedProperties},
		{"not", &s.Not},
		{"if", &s.If},
		{"then", &s.Then},
		{"else", &s.Else},
		{"contentSchema", &s.ContentSchema},
	} {
		if *field.subSchema == nil {
			continue
		}
		mapped, err := fn(field.location, *field.subSchema)
		if err != nil {
			return err
		}
		*field.subSchema = mapped
	}

	for _, field := range []struct {
		location   string
		subSchemas *[]*Schema
	}{
		{"prefixItems", &s.PrefixItems},
		{"items", &s.ItemsArray},
		{"allOf", &s.AllOf},
		{"anyOf", &s.AnyOf},
		{"oneOf", &s.OneOf},
	} {
		*field.subSchemas = slices.Clone(*field.subSchemas)
		for i, subSchema := range *field.subSchemas {
			mapped, err := fn(fmt.Sprintf("%s[%d]", field.location, i), subSchema)
			if err != nil {
				return err
			}
			(*field.subSchemas)[i] = mapped
		}
	}

	for _, field := range []struct {
		format     string
		subSchemas *map[string]*Schema
	}{
		{"property %s", &s.Properties},
		{"patternProperties[%s]", &s.PatternProperties},
		{"dependentSchemas[%s]", &s.DependentSchemas},
		{"dependencies[%s]", &s.DependencySchemas},
		{"$defs[%s]", &s.Defs},
		{"definitions[%s]", &s.Definitions},
	} {
		*field.subSchemas = maps.Clone(*field.subSchemas)
		// Sorted so that the reported error is deterministic.
		for _, name := range slices.Sorted(maps.Keys(*field.subSchemas)) {
			mapped, err := fn(fmt.Sprintf(field.format, name), (*field.subSchemas)[name])
			if err != nil {
				return err
			}
			(*field.subSchemas)[name] = mapped
		}
	}

	return nil
}

// SubSchemas returns the direct subschemas of s.
func SubSchemas(s *Schema) []*Schema {
	var subSchemas []*Schema

	shallowCopy := *s
	_ = MapSubSchemas(&shallowCopy, func(_ string, subSchema *Schema) (*Schema, error) {
		if subSchema != nil {
			subSchemas = append(subSchemas, subSchema)
		}
		return subSchema, nil
	})

	return subSchemas
}

// ContainsMCPFile reports whether s or any of its subschemas carries the
// x-mcp-file keyword. References are not followed.
func ContainsMCPFile(s *Schema) bool {
	if s == nil {
		return false
	}

	if _, ok := s.Extra[MCPFileKeyword]; ok {
		return true
	}

	return slices.ContainsFunc(SubSchemas(s), ContainsMCPFile)
}

// IsOmittable checks if a schema property has the go.probo.inc/mcpgen/omittable annotation set to true.
// This is used to wrap fields in mcp.Omittable[T] to distinguish between
// "not set", "set to null", and "set to value".
func IsOmittable(s *Schema) bool {
	if s == nil || s.Extra == nil {
		return false
	}

	if omittable, ok := s.Extra["go.probo.inc/mcpgen/omittable"]; ok {
		if omittableBool, ok := omittable.(bool); ok {
			return omittableBool
		}
	}

	return false
}
