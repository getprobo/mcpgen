package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"go.probo.inc/mcpgen/internal/schema"
)

// annotationPrefix is the prefix of the schema keywords that belong to mcpgen.
const annotationPrefix = "go.probo.inc/mcpgen/"

// renamedKeys maps keys that are easily mistaken for a supported one to it.
var renamedKeys = map[string]string{
	"server":            "exec",
	"preserve_resolver": "preserve",
	"input_schema":      "inputSchema",
	"output_schema":     "outputSchema",
	"mime_type":         "mimeType",
	"uri_template":      "uriTemplate",
}

// UnmarshalJSON decodes the mappings, which the YAML decoder reads inline.
func (m *ModelsConfig) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &m.Models)
}

// checkUnknownKeys returns an error for each key of value, a decoded document,
// that has no matching field in target. Such keys would be silently ignored.
func checkUnknownKeys(value any, target any) error {
	return errors.Join(unknownKeys(value, reflect.TypeOf(target), "")...)
}

func unknownKeys(value any, target reflect.Type, path string) []error {
	for target.Kind() == reflect.Pointer {
		target = target.Elem()
	}

	var errs []error

	switch {
	case target == reflect.TypeFor[Schema]():
		// Schemas accept additional keywords: see checkAnnotations.
	case target == reflect.TypeFor[ModelsConfig]():
		return unknownKeys(value, reflect.TypeFor[map[string]TypeMapping](), path)
	case target.Kind() == reflect.Slice:
		items, _ := value.([]any)
		for i, item := range items {
			errs = append(errs, unknownKeys(item, target.Elem(), fmt.Sprintf("%s[%d]", path, i))...)
		}
	case target.Kind() == reflect.Map:
		entries, _ := value.(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			errs = append(errs, unknownKeys(entries[key], target.Elem(), joinPath(path, key))...)
		}
	case target.Kind() == reflect.Struct:
		entries, _ := value.(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			field, ok := target.FieldByNameFunc(func(name string) bool {
				field, _ := target.FieldByName(name)
				tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
				// The JSON decoder ignores case.
				return strings.EqualFold(tag, key)
			})
			if ok {
				errs = append(errs, unknownKeys(entries[key], field.Type, joinPath(path, key))...)
				continue
			}

			err := fmt.Errorf("unknown key %s", joinPath(path, key))
			if name, ok := renamedKeys[key]; ok {
				err = fmt.Errorf("%w (did you mean %s?)", err, name)
			}

			errs = append(errs, err)
		}
	}

	return errs
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}

	return path + "." + key
}

// decodeJSON decodes data into value and rejects the keys value does not have.
func decodeJSON(data []byte, value any) error {
	if err := json.Unmarshal(data, value); err != nil {
		return err
	}

	var document any

	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&document); err != nil {
		return err
	}

	return checkUnknownKeys(document, value)
}

// checkAnnotations returns an error for each unsupported mcpgen keyword in s.
// Other unknown keywords are allowed, as in JSON Schema.
func checkAnnotations(s *Schema, path string) []error {
	if s == nil {
		return nil
	}

	var errs []error

	for _, keyword := range slices.Sorted(maps.Keys(s.Extra)) {
		name, ok := strings.CutPrefix(keyword, annotationPrefix)
		if !ok {
			continue
		}

		switch name {
		case "type":
			if goType, ok := s.Extra[keyword].(string); !ok || goType == "" {
				errs = append(errs, fmt.Errorf("%s in %s must be the name of a Go type", keyword, path))
			}
		case "omittable":
			if _, ok := s.Extra[keyword].(bool); !ok {
				errs = append(errs, fmt.Errorf("%s in %s must be true or false", keyword, path))
			}
		default:
			errs = append(errs, fmt.Errorf("unknown keyword %s in %s", keyword, path))
		}
	}

	shallowCopy := *s
	_ = schema.MapSubSchemas(&shallowCopy, func(location string, subSchema *Schema) (*Schema, error) {
		errs = append(errs, checkAnnotations(subSchema, path+": "+location)...)
		return subSchema, nil
	})

	return errs
}

// checkDuplicates returns an error for each value that appears more than once.
// Empty values are skipped.
func checkDuplicates(kind string, values []string) []error {
	var errs []error

	seen := make(map[string]int)
	for _, value := range values {
		if seen[value]++; value != "" && seen[value] == 2 {
			errs = append(errs, fmt.Errorf("duplicate %s %q", kind, value))
		}
	}

	return errs
}

// checkConsistency reports the mistakes of a structurally valid spec, all at
// once so that they can be fixed in one go.
func (s *MCPSpec) checkConsistency() error {
	var (
		errs                                              []error
		tools, resources, uris, uriTemplates, promptNames []string
	)

	for _, name := range slices.Sorted(maps.Keys(s.Components.Schemas)) {
		errs = append(errs, checkAnnotations(s.Components.Schemas[name], "schema "+name)...)
	}

	for _, tool := range s.Tools {
		tools = append(tools, tool.Name)
		errs = append(errs, checkAnnotations(tool.InputSchema, "input schema of tool "+tool.Name)...)
		errs = append(errs, checkAnnotations(tool.OutputSchema, "output schema of tool "+tool.Name)...)
	}

	for _, resource := range s.Resources {
		resources = append(resources, resource.Name)
		uris = append(uris, resource.URI)
		uriTemplates = append(uriTemplates, resource.URITemplate)
		errs = append(errs, checkAnnotations(resource.Schema, "schema of resource "+resource.Name)...)
	}

	for _, prompt := range s.Prompts {
		promptNames = append(promptNames, prompt.Name)

		var arguments []string

		for i, argument := range prompt.Arguments {
			if argument.Name == "" {
				errs = append(errs, fmt.Errorf("arguments[%d].name of prompt %s is required", i, prompt.Name))
			}

			arguments = append(arguments, argument.Name)
		}

		errs = append(errs, checkDuplicates("argument of prompt "+prompt.Name, arguments)...)
	}

	errs = append(errs, checkDuplicates("tool name", tools)...)
	errs = append(errs, checkDuplicates("resource name", resources)...)
	errs = append(errs, checkDuplicates("resource uri", uris)...)
	errs = append(errs, checkDuplicates("resource uriTemplate", uriTemplates)...)
	errs = append(errs, checkDuplicates("prompt name", promptNames)...)

	return errors.Join(errs...)
}
