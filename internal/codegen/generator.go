package codegen

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"text/template"

	"go.probo.inc/mcpgen/internal/config"
	"go.probo.inc/mcpgen/internal/schema"
	"golang.org/x/mod/modfile"
)

//go:embed templates/*.gotpl
var templates embed.FS

type Generator struct {
	config       *config.Config
	spec         *config.MCPSpec
	schemaLoader *schema.Loader
	typeGen      *TypeGenerator
}

func New(cfg *config.Config, spec *config.MCPSpec) *Generator {
	typeGen := NewTypeGenerator()

	// Sort schema names for deterministic output
	schemaNames := make([]string, 0, len(cfg.Models.Models))
	for schemaName := range cfg.Models.Models {
		schemaNames = append(schemaNames, schemaName)
	}
	sort.Strings(schemaNames)

	for _, schemaName := range schemaNames {
		typeMapping := cfg.Models.Models[schemaName]
		customMapping := parseTypeMapping(typeMapping.Model)
		typeGen.AddCustomMapping(schemaName, customMapping)
	}

	if cfg.Model.Package == cfg.Resolver.Package {
		typeGen.Reserve(cfg.Resolver.Type, "the resolver")
		typeGen.Reserve("New"+cfg.Resolver.Type, "the resolver")
	}
	if cfg.Model.Package == cfg.Exec.Package {
		typeGen.Reserve("New", "the server")
		typeGen.Reserve("ResolverInterface", "the server")
	}

	return &Generator{
		config:       cfg,
		spec:         spec,
		schemaLoader: schema.NewLoader("."),
		typeGen:      typeGen,
	}
}

func (g *Generator) Generate() error {
	// Nothing is written until the whole spec is known to be usable.
	if err := g.checkNames(); err != nil {
		return fmt.Errorf("invalid MCP specification: %w", err)
	}

	if err := g.loadSchemas(); err != nil {
		return fmt.Errorf("failed to load schemas: %w", err)
	}

	if err := g.checkRegistration(); err != nil {
		return fmt.Errorf("invalid MCP specification: %w", err)
	}

	if err := g.generateModels(); err != nil {
		return fmt.Errorf("failed to generate models: %w", err)
	}

	if err := g.generateServer(); err != nil {
		return fmt.Errorf("failed to generate server: %w", err)
	}

	if err := g.generateResolverStruct(); err != nil {
		return fmt.Errorf("failed to generate resolver struct: %w", err)
	}

	if err := g.generateResolverImplementations(); err != nil {
		return fmt.Errorf("failed to generate resolver implementations: %w", err)
	}

	return nil
}

func (g *Generator) loadSchemas() error {
	// Sort schema names for deterministic output
	schemaNames := make([]string, 0, len(g.spec.Components.Schemas))
	for name := range g.spec.Components.Schemas {
		schemaNames = append(schemaNames, name)
	}
	sort.Strings(schemaNames)

	for _, name := range schemaNames {
		schema := g.spec.Components.Schemas[name]
		if config.IsSchemaRef(schema) {
			s, err := g.schemaLoader.Load(schema.Ref)
			if err != nil {
				return fmt.Errorf("failed to load schema %s: %w", name, err)
			}
			if goType := extractGoTypeAnnotation(s); goType != "" {
				customMapping := parseTypeMapping(goType)
				g.typeGen.AddCustomMapping(name, customMapping)
			}
			g.typeGen.AddSchema(name, s)
		} else {
			if goType := extractGoTypeAnnotation(schema); goType != "" {
				customMapping := parseTypeMapping(goType)
				g.typeGen.AddCustomMapping(name, customMapping)
			}
			g.typeGen.AddSchema(name, schema)
		}
	}

	for _, tool := range g.spec.Tools {
		if tool.InputSchema != nil {
			typeName := toPascalCase(tool.Name) + "Input"
			handlerName := toHandlerName(tool.Name)
			schemaVarName := handlerName + "ToolInputSchema"

			var resolvedSchema *config.Schema
			if config.IsSchemaRef(tool.InputSchema) {
				if len(tool.InputSchema.Ref) > 0 && tool.InputSchema.Ref[0] == '#' {
					resolved, err := g.spec.ResolveSchemaRef(tool.InputSchema.Ref)
					if err != nil {
						return fmt.Errorf("failed to resolve input schema ref for tool %s: %w", tool.Name, err)
					}
					// Keywords set next to the reference are kept.
					resolvedSchema = tool.InputSchema
					g.typeGen.addSchema(typeName, "input schema of tool "+tool.Name, resolved, true)
				} else {
					s, err := g.schemaLoader.Load(tool.InputSchema.Ref)
					if err != nil {
						return fmt.Errorf("failed to load input schema for tool %s: %w", tool.Name, err)
					}
					resolvedSchema = s
					g.typeGen.addSchema(typeName, "input schema of tool "+tool.Name, s, true)
				}
			} else {
				resolvedSchema = tool.InputSchema
				g.typeGen.addSchema(typeName, "input schema of tool "+tool.Name, tool.InputSchema, true)
			}

			if resolvedSchema != nil {
				fullyResolvedSchema, err := g.resolveAllRefs(resolvedSchema)
				if err != nil {
					return fmt.Errorf("failed to fully resolve schema for tool %s: %w", tool.Name, err)
				}
				schemaJSON, err := json.Marshal(fullyResolvedSchema)
				if err != nil {
					return fmt.Errorf("failed to marshal schema for tool %s: %w", tool.Name, err)
				}
				g.typeGen.AddSchemaVar(schemaVarName, string(schemaJSON))
			}
		}

		// Process output schema if present
		if tool.OutputSchema != nil {
			typeName := toPascalCase(tool.Name) + "Output"
			handlerName := toHandlerName(tool.Name)
			schemaVarName := handlerName + "ToolOutputSchema"

			var resolvedSchema *config.Schema
			if config.IsSchemaRef(tool.OutputSchema) {
				if len(tool.OutputSchema.Ref) > 0 && tool.OutputSchema.Ref[0] == '#' {
					resolved, err := g.spec.ResolveSchemaRef(tool.OutputSchema.Ref)
					if err != nil {
						return fmt.Errorf("failed to resolve output schema ref for tool %s: %w", tool.Name, err)
					}
					// Keywords set next to the reference are kept.
					resolvedSchema = tool.OutputSchema
					g.typeGen.addSchema(typeName, "output schema of tool "+tool.Name, resolved, true)
				} else {
					s, err := g.schemaLoader.Load(tool.OutputSchema.Ref)
					if err != nil {
						return fmt.Errorf("failed to load output schema for tool %s: %w", tool.Name, err)
					}
					resolvedSchema = s
					g.typeGen.addSchema(typeName, "output schema of tool "+tool.Name, s, true)
				}
			} else {
				resolvedSchema = tool.OutputSchema
				g.typeGen.addSchema(typeName, "output schema of tool "+tool.Name, tool.OutputSchema, true)
			}

			if resolvedSchema != nil {
				fullyResolvedSchema, err := g.resolveAllRefs(resolvedSchema)
				if err != nil {
					return fmt.Errorf("failed to fully resolve schema for tool %s: %w", tool.Name, err)
				}
				if schema.ContainsMCPFile(fullyResolvedSchema) {
					return fmt.Errorf("output schema for tool %s: %s is only supported in input schemas", tool.Name, schema.MCPFileKeyword)
				}
				schemaJSON, err := json.Marshal(fullyResolvedSchema)
				if err != nil {
					return fmt.Errorf("failed to marshal schema for tool %s: %w", tool.Name, err)
				}
				g.typeGen.AddSchemaVar(schemaVarName, string(schemaJSON))
			}
		}
	}

	for _, resource := range g.spec.Resources {
		if resource.Schema != nil {
			typeName := toPascalCase(resource.Name) + "Content"
			if config.IsSchemaRef(resource.Schema) {
				if len(resource.Schema.Ref) > 0 && resource.Schema.Ref[0] == '#' {
					resolvedSchema, err := g.spec.ResolveSchemaRef(resource.Schema.Ref)
					if err != nil {
						return fmt.Errorf("failed to resolve schema ref for resource %s: %w", resource.Name, err)
					}
					g.typeGen.addSchema(typeName, "schema of resource "+resource.Name, resolvedSchema, false)
					continue
				}
				s, err := g.schemaLoader.Load(resource.Schema.Ref)
				if err != nil {
					return fmt.Errorf("failed to load schema for resource %s: %w", resource.Name, err)
				}
				g.typeGen.addSchema(typeName, "schema of resource "+resource.Name, s, false)
			} else {
				g.typeGen.addSchema(typeName, "schema of resource "+resource.Name, resource.Schema, false)
			}
		}
	}

	// Generate typed argument structs for prompts
	for _, prompt := range g.spec.Prompts {
		if len(prompt.Arguments) > 0 {
			typeName := toPascalCase(prompt.Name) + "Args"

			// Create a schema from the prompt arguments
			argSchema := &config.Schema{
				Type:       "object",
				Properties: make(map[string]*config.Schema),
				Required:   []string{},
			}

			for _, arg := range prompt.Arguments {
				argSchema.Properties[arg.Name] = &config.Schema{
					Type:        "string",
					Description: arg.Description,
				}
				if arg.Required {
					argSchema.Required = append(argSchema.Required, arg.Name)
				}
			}

			g.typeGen.addSchema(typeName, "arguments of prompt "+prompt.Name, argSchema, true)
		}
	}

	return nil
}

const componentRefPrefix = "#/components/schemas/"

// resolveAllRefs returns a self-contained copy of s: component references are
// inlined, except those to recursive components, which point to $defs.
func (g *Generator) resolveAllRefs(s *config.Schema) (*config.Schema, error) {
	if s == nil {
		return nil, nil
	}

	defs := make(map[string]*config.Schema)
	// The root is always inlined because MCP requires it to have a type.
	result, err := g.inlineRefs(s, defs, true)
	if err != nil {
		return nil, err
	}

	draft := s.Schema
	if config.IsSchemaRef(s) && s.Ref[0] == '#' {
		if component, err := g.spec.ResolveSchemaRef(s.Ref); err == nil {
			draft = component.Schema
		}
	}
	if strings.Contains(draft, "draft-07") {
		// The validator interprets some keywords differently in this draft.
		result.Schema = draft
	}
	if len(defs) > 0 {
		result.Defs = defs
	}

	return result, nil
}

// isRecursiveRef reports whether the component that ref points to can reach
// itself through references.
func (g *Generator) isRecursiveRef(ref string) bool {
	visited := make(map[string]bool)

	var reaches func(s *config.Schema) bool
	reaches = func(s *config.Schema) bool {
		if s == nil {
			return false
		}
		if s.Ref == ref {
			return true
		}
		if s.Ref != "" && !visited[s.Ref] {
			visited[s.Ref] = true
			// Broken references are reported when they are inlined.
			resolved, err := g.spec.ResolveSchemaRef(s.Ref)
			if err == nil && reaches(resolved) {
				return true
			}
		}
		return slices.ContainsFunc(schema.SubSchemas(s), reaches)
	}

	resolved, err := g.spec.ResolveSchemaRef(ref)
	return err == nil && reaches(resolved)
}

// inlineRefs returns a copy of s without component references. Recursive
// components are added to defs and referenced from there, unless s is the root.
func (g *Generator) inlineRefs(s *config.Schema, defs map[string]*config.Schema, isRoot bool) (*config.Schema, error) {
	if s == nil {
		return nil, nil
	}

	if _, err := schema.GetMCPFile(s); err != nil {
		return nil, err
	}

	if s.Ref != "" && s.Ref[0] != '#' {
		return s, nil
	}
	if s.DynamicRef != "" {
		return nil, fmt.Errorf("$dynamicRef is not supported")
	}

	// Start from a full copy, so that a keyword is only dropped on purpose:
	// the published schema is also what the server validates against.
	result := *s
	result.Ref = ""
	// Nothing refers to these once references are inlined, and duplicating an
	// identifier makes the schema invalid.
	result.ID = ""
	result.Schema = ""
	result.Anchor = ""
	result.DynamicAnchor = ""
	result.Vocabulary = nil
	result.Defs = nil
	result.Definitions = nil
	// Comments are for the authors of the spec, not for clients.
	result.Comment = ""
	result.Extra = nil
	if descriptor, ok := s.Extra[schema.MCPFileKeyword]; ok {
		result.Extra = map[string]any{schema.MCPFileKeyword: descriptor}
	}

	err := schema.MapSubSchemas(&result, func(location string, subSchema *config.Schema) (*config.Schema, error) {
		resolved, err := g.inlineRefs(subSchema, defs, false)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve %s: %w", location, err)
		}
		return resolved, nil
	})
	if err != nil {
		return nil, err
	}

	if s.Ref == "" {
		return &result, nil
	}

	component, err := g.spec.ResolveSchemaRef(s.Ref)
	if err != nil {
		return nil, err
	}

	if !isRoot && g.isRecursiveRef(s.Ref) {
		name := strings.TrimPrefix(s.Ref, componentRefPrefix)
		if _, ok := defs[name]; !ok {
			defs[name] = nil // Stops the recursion while the definition is built.
			definition, err := g.inlineRefs(component, defs, false)
			if err != nil {
				return nil, err
			}
			defs[name] = definition
		}
		result.Ref = "#/$defs/" + name
		return &result, nil
	}

	target, err := g.inlineRefs(component, defs, false)
	if err != nil {
		return nil, err
	}
	return mergeRefSiblings(target, &result), nil
}

// mergeRefSiblings combines an inlined component with the keywords that were set
// next to the reference to it. Annotations override those of the component,
// while constraints apply in addition to its own.
func mergeRefSiblings(target, siblings *config.Schema) *config.Schema {
	constraints := *siblings
	constraints.Title = ""
	constraints.Description = ""
	constraints.Default = nil
	constraints.Deprecated = false
	constraints.ReadOnly = false
	constraints.WriteOnly = false
	constraints.Examples = nil

	if !reflect.ValueOf(constraints).IsZero() {
		merged := *siblings
		merged.AllOf = append(merged.AllOf, target)
		if merged.Type == "" && merged.Types == nil {
			merged.Type = target.Type
			merged.Types = target.Types
		}
		return &merged
	}

	merged := *target
	if siblings.Title != "" {
		merged.Title = siblings.Title
	}
	if siblings.Description != "" {
		merged.Description = siblings.Description
	}
	if siblings.Default != nil {
		merged.Default = siblings.Default
	}
	if siblings.Examples != nil {
		merged.Examples = siblings.Examples
	}
	merged.Deprecated = merged.Deprecated || siblings.Deprecated
	merged.ReadOnly = merged.ReadOnly || siblings.ReadOnly
	merged.WriteOnly = merged.WriteOnly || siblings.WriteOnly
	return &merged
}

func (g *Generator) generateModels() error {
	code, err := g.typeGen.Generate(g.config.Model.Package)
	if err != nil {
		return err
	}

	modelsFile := "models.go"
	if g.config.Model.Filename != "" {
		modelsFile = g.config.Model.Filename
	}
	modelsPath := filepath.Join(g.config.Output, modelsFile)

	dir := filepath.Dir(modelsPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	if err := os.WriteFile(modelsPath, code, 0644); err != nil {
		return fmt.Errorf("failed to write models file: %w", err)
	}

	fmt.Printf("Generated models: %s\n", modelsPath)
	return nil
}

func (g *Generator) generateServer() error {
	tmpl, err := template.ParseFS(templates, "templates/server.gotpl")
	if err != nil {
		return fmt.Errorf("failed to parse server template: %w", err)
	}

	data := g.buildServerTemplateData()

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("failed to execute server template: %w", err)
	}

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return fmt.Errorf("failed to format server code: %w\n%s", err, buf.String())
	}

	serverFile := "server.go"
	if g.config.Exec.Filename != "" {
		serverFile = g.config.Exec.Filename
	}
	serverPath := filepath.Join(g.config.Output, serverFile)

	dir := filepath.Dir(serverPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	if err := os.WriteFile(serverPath, formatted, 0644); err != nil {
		return fmt.Errorf("failed to write server file: %w", err)
	}

	fmt.Printf("Generated server: %s\n", serverPath)
	return nil
}

// generateResolverStruct creates the main resolver.go file with the Resolver struct
// This file is only generated once and users can edit it freely
func (g *Generator) generateResolverStruct() error {
	resolverFile := filepath.Join(g.config.Output, "resolver.go")

	// Only generate if file doesn't exist
	if _, err := os.Stat(resolverFile); err == nil {
		fmt.Printf("Resolver struct already exists, skipping: %s\n", resolverFile)
		return nil
	}

	tmpl, err := template.ParseFS(templates, "templates/resolver_struct.gotpl")
	if err != nil {
		return fmt.Errorf("failed to parse resolver_struct template: %w", err)
	}

	data := map[string]interface{}{
		"Package":      g.config.Resolver.Package,
		"ResolverType": g.config.Resolver.Type,
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("failed to execute resolver_struct template: %w", err)
	}

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return fmt.Errorf("failed to format resolver struct code: %w\n%s", err, buf.String())
	}

	if err := os.WriteFile(resolverFile, formatted, 0644); err != nil {
		return fmt.Errorf("failed to write resolver struct file: %w", err)
	}

	fmt.Printf("Generated resolver struct: %s\n", resolverFile)
	return nil
}

// generateResolverImplementations creates/updates schema.resolvers.go with tool/prompt/resource implementations
func (g *Generator) generateResolverImplementations() error {
	resolverFile := filepath.Join(g.config.Output, "schema.resolvers.go")

	fileExists := false
	if _, err := os.Stat(resolverFile); err == nil {
		fileExists = true
	}

	// If file doesn't exist, generate from template (initial generation)
	if !fileExists {
		return g.generateResolverFromTemplate(resolverFile)
	}

	// File exists and preserve is enabled - do incremental update (gqlgen-style)
	if g.config.Resolver.Preserve {
		return g.updateResolverIncremental(resolverFile)
	}

	// File exists but preserve is disabled - regenerate completely
	return g.generateResolverFromTemplate(resolverFile)
}

func (g *Generator) generateResolverFromTemplate(resolverFile string) error {
	tmpl, err := template.ParseFS(templates, "templates/resolver.gotpl")
	if err != nil {
		return fmt.Errorf("failed to parse resolver template: %w", err)
	}

	data := g.buildResolverTemplateData()

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("failed to execute resolver template: %w", err)
	}

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return fmt.Errorf("failed to format resolver code: %w\n%s", err, buf.String())
	}

	if err := os.WriteFile(resolverFile, formatted, 0644); err != nil {
		return fmt.Errorf("failed to write resolver file: %w", err)
	}

	fmt.Printf("Generated resolver implementations: %s\n", resolverFile)
	return nil
}

func (g *Generator) updateResolverIncremental(resolverFile string) error {
	parser, err := NewResolverParser(resolverFile)
	if err != nil {
		return fmt.Errorf("failed to parse existing resolver: %w", err)
	}

	existingHandlers, err := parser.ExtractHandlers(g.config.Resolver.Type)
	if err != nil {
		return fmt.Errorf("failed to extract handlers: %w", err)
	}

	requiredHandlers := g.getRequiredHandlerNames()

	// Identify which handlers are new
	newHandlers := []string{}
	for _, required := range requiredHandlers {
		if _, exists := existingHandlers[required]; !exists {
			newHandlers = append(newHandlers, required)
		}
	}

	// Handlers that are no longer in the spec refer to types that are not
	// generated anymore: they are moved to comments. Other methods of the
	// resolver belong to the user and are left alone.
	orphanedHandlers := make(map[string]*HandlerInfo)
	for name, handler := range existingHandlers {
		if handler.isGenerated && !contains(requiredHandlers, name) {
			handler.IsOrphaned = true
			orphanedHandlers[name] = handler
		}
	}

	// If nothing changed, skip update
	if len(newHandlers) == 0 && len(orphanedHandlers) == 0 {
		fmt.Printf("Resolver is up to date, skipping: %s\n", resolverFile)
		return nil
	}

	// Generate code for new handlers only
	newHandlersCode, err := g.generateNewHandlersCode(newHandlers)
	if err != nil {
		return fmt.Errorf("failed to generate new handlers: %w", err)
	}

	previouslyOrphanedHandlers := extractOrphanedHandlerNames(resolverFile)

	// Everything but the orphaned handlers is kept, including what follows the
	// orphaned section: users append their own code there.
	contentStr := parser.removeHandlers(orphanedHandlers)

	if newHandlersCode != "" {
		idx := strings.Index(contentStr, orphanedSectionMarker)
		if idx == -1 {
			idx = len(contentStr)
		}
		contentStr = contentStr[:idx] + "\n" + newHandlersCode + "\n" + contentStr[idx:]
	}

	if len(orphanedHandlers) > 0 {
		if strings.Contains(contentStr, orphanedSectionMarker) {
			contentStr += "\n\n" + formatOrphanedHandlerList(orphanedHandlers)
		} else {
			contentStr += FormatOrphanedHandlers(orphanedHandlers)
		}
	}

	// Format the final code
	formatted, err := format.Source([]byte(contentStr))
	if err != nil {
		return fmt.Errorf("failed to format resolver code: %w\n%s", err, contentStr)
	}

	if err := os.WriteFile(resolverFile, formatted, 0644); err != nil {
		return fmt.Errorf("failed to write resolver file: %w", err)
	}

	// Build status message
	var updates []string
	if len(newHandlers) > 0 {
		updates = append(updates, fmt.Sprintf("added %d new", len(newHandlers)))
	}
	if len(orphanedHandlers) > 0 {
		updates = append(updates, fmt.Sprintf("orphaned %d", len(orphanedHandlers)))
	}

	fmt.Printf("Updated resolver: %s: %s\n", strings.Join(updates, ", "), resolverFile)

	for _, name := range newHandlers {
		if contains(previouslyOrphanedHandlers, name) {
			fmt.Printf("A previous implementation of %s is in the orphaned handlers section\n", name)
		}
	}

	return nil
}

func countOrphanedHandlers(orphanedCode string) int {
	return strings.Count(orphanedCode, "// Orphaned:")
}

// extractOrphanedHandlerNames reads the orphaned section and returns list of handler names
func extractOrphanedHandlerNames(resolverFile string) []string {
	content, err := os.ReadFile(resolverFile)
	if err != nil {
		return nil
	}

	contentStr := string(content)
	orphanedSectionStart := strings.Index(contentStr, orphanedSectionMarker)
	if orphanedSectionStart == -1 {
		return nil
	}

	orphanedSection := contentStr[orphanedSectionStart:]
	var names []string

	// Find all "// Orphaned: <HandlerName>" lines
	lines := strings.Split(orphanedSection, "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "// Orphaned: ") {
			name := strings.TrimPrefix(line, "// Orphaned: ")
			names = append(names, name)
		}
	}

	return names
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

func (g *Generator) generateNewHandlersCode(handlerNames []string) (string, error) {
	if len(handlerNames) == 0 {
		return "", nil
	}

	// Parse the resolver template to extract individual handler templates
	tmpl, err := template.ParseFS(templates, "templates/resolver.gotpl")
	if err != nil {
		return "", fmt.Errorf("failed to parse resolver template: %w", err)
	}

	// Build template data with only the new handlers
	data := g.buildResolverTemplateData()

	// Filter to only include new handlers
	handlerSet := make(map[string]bool)
	for _, name := range handlerNames {
		handlerSet[name] = true
	}

	// Filter tools (HandlerName in data + "Tool" suffix should match required names)
	if tools, ok := data["Tools"].([]map[string]interface{}); ok {
		filteredTools := []map[string]interface{}{}
		for _, tool := range tools {
			if handlerName, ok := tool["HandlerName"].(string); ok {
				if handlerSet[handlerName+"Tool"] {
					filteredTools = append(filteredTools, tool)
				}
			}
		}
		data["Tools"] = filteredTools
	}

	// Filter resources (HandlerName in data + "Resource" suffix should match required names)
	if resources, ok := data["Resources"].([]map[string]interface{}); ok {
		filteredResources := []map[string]interface{}{}
		for _, resource := range resources {
			if handlerName, ok := resource["HandlerName"].(string); ok {
				if handlerSet[handlerName+"Resource"] {
					filteredResources = append(filteredResources, resource)
				}
			}
		}
		data["Resources"] = filteredResources
		data["HasResources"] = len(filteredResources) > 0
	}

	// Filter prompts (HandlerName in data + "Prompt" suffix should match required names)
	if prompts, ok := data["Prompts"].([]map[string]interface{}); ok {
		filteredPrompts := []map[string]interface{}{}
		for _, prompt := range prompts {
			if handlerName, ok := prompt["HandlerName"].(string); ok {
				if handlerSet[handlerName+"Prompt"] {
					filteredPrompts = append(filteredPrompts, prompt)
				}
			}
		}
		data["Prompts"] = filteredPrompts
		data["HasPrompts"] = len(filteredPrompts) > 0
	}

	// Generate only handler methods (not the full file structure)
	// NOTE: Must match the naming in resolver.gotpl template
	handlersOnlyTmpl, err := template.New("handlers").Parse(`
{{- range .Tools }}

{{- if .HasInputType }}
func (r *{{ $.ResolverType }}) {{ .HandlerName }}Tool(ctx context.Context, req *mcp.CallToolRequest, input *{{ .InputType }}) (*mcp.CallToolResult, {{ if .HasOutputType }}{{ .OutputType }}{{ else }}map[string]any{{ end }}, error) {
	return nil, {{ if .HasOutputType }}{{ .OutputType }}{}{{ else }}nil{{ end }}, fmt.Errorf({{ .NotImplemented }})
}
{{- else }}
func (r *{{ $.ResolverType }}) {{ .HandlerName }}Tool(ctx context.Context, req *mcp.CallToolRequest, args map[string]any) (*mcp.CallToolResult, {{ if .HasOutputType }}{{ .OutputType }}{{ else }}map[string]any{{ end }}, error) {
	return nil, {{ if .HasOutputType }}{{ .OutputType }}{}{{ else }}nil{{ end }}, fmt.Errorf({{ .NotImplemented }})
}
{{- end }}
{{- end }}

{{- range .Resources }}

func (r *{{ $.ResolverType }}) {{ .HandlerName }}Resource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	return nil, fmt.Errorf({{ .NotImplemented }})
}
{{- end }}

{{- range .Prompts }}

{{- if .HasArgsType }}
func (r *{{ $.ResolverType }}) {{ .HandlerName }}Prompt(ctx context.Context, req *mcp.GetPromptRequest, args {{ .ArgsType }}) (*mcp.GetPromptResult, error) {
	return nil, fmt.Errorf({{ .NotImplemented }})
}
{{- else }}
func (r *{{ $.ResolverType }}) {{ .HandlerName }}Prompt(ctx context.Context, req *mcp.GetPromptRequest, args map[string]string) (*mcp.GetPromptResult, error) {
	return nil, fmt.Errorf({{ .NotImplemented }})
}
{{- end }}
{{- end }}
`)
	if err != nil {
		return "", fmt.Errorf("failed to create handlers template: %w", err)
	}

	var buf bytes.Buffer
	if err := handlersOnlyTmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("failed to execute handlers template: %w", err)
	}

	_ = tmpl // Keep using template for future enhancements
	return buf.String(), nil
}

func (g *Generator) getRequiredHandlerNames() []string {
	var names []string

	for _, tool := range g.spec.Tools {
		names = append(names, toHandlerName(tool.Name)+"Tool")
	}

	for _, resource := range g.spec.Resources {
		names = append(names, toHandlerName(resource.Name)+"Resource")
	}

	for _, prompt := range g.spec.Prompts {
		names = append(names, toHandlerName(prompt.Name)+"Prompt")
	}

	return names
}

func (g *Generator) buildServerTemplateData() map[string]interface{} {
	// Compute type prefix if model package is different from exec package
	modelPackage := g.config.Model.Package
	execPackage := g.config.Exec.Package
	typePrefix := ""
	modelImportPath := ""

	// Server needs to import models if they're in a different package
	if modelPackage != execPackage {
		parts := strings.Split(modelPackage, "/")
		typePrefix = parts[len(parts)-1] + "."

		// Compute the full import path for the model package
		modelImportPath = g.computeModelImportPath()
	}

	tools := make([]map[string]interface{}, 0, len(g.spec.Tools))
	hasTypedTools := false
	for _, tool := range g.spec.Tools {
		toolData := map[string]interface{}{
			"Name":           tool.Name,
			"Title":          tool.Title,
			"Description":    tool.Description,
			"HandlerName":    toHandlerName(tool.Name),
			"NotImplemented": notImplemented(tool.Name),
		}

		// Add hints if present
		if tool.Hints != nil {
			toolData["HasHints"] = true
			toolData["Readonly"] = tool.Hints.Readonly
			toolData["Destructive"] = tool.Hints.Destructive
			toolData["Idempotent"] = tool.Hints.Idempotent
			toolData["OpenWorld"] = tool.Hints.OpenWorld
		}

		// Add input type information and schema code
		if tool.InputSchema != nil {
			inputTypeName := typePrefix + toPascalCase(tool.Name) + "Input"
			toolData["InputType"] = inputTypeName
			toolData["HasInputType"] = true

			// Add schema variable name with proper prefix
			schemaVarName := typePrefix + toHandlerName(tool.Name) + "ToolInputSchema"
			toolData["InputSchemaVar"] = schemaVarName

			resolvedSchema := tool.InputSchema
			if config.IsSchemaRef(tool.InputSchema) && len(tool.InputSchema.Ref) > 0 && tool.InputSchema.Ref[0] == '#' {
				resolved, err := g.spec.ResolveSchemaRef(tool.InputSchema.Ref)
				if err == nil {
					resolvedSchema = resolved
				}
			}

			schemaCode := g.generateSchemaCode(resolvedSchema)
			toolData["InputSchemaCode"] = schemaCode

			hasTypedTools = true
		}

		// Add output type information and schema code
		if tool.OutputSchema != nil {
			outputTypeName := typePrefix + toPascalCase(tool.Name) + "Output"
			toolData["OutputType"] = outputTypeName
			toolData["HasOutputType"] = true

			// Add schema variable name with proper prefix
			schemaVarName := typePrefix + toHandlerName(tool.Name) + "ToolOutputSchema"
			toolData["OutputSchemaVar"] = schemaVarName

			resolvedSchema := tool.OutputSchema
			if config.IsSchemaRef(tool.OutputSchema) && len(tool.OutputSchema.Ref) > 0 && tool.OutputSchema.Ref[0] == '#' {
				resolved, err := g.spec.ResolveSchemaRef(tool.OutputSchema.Ref)
				if err == nil {
					resolvedSchema = resolved
				}
			}

			schemaCode := g.generateSchemaCode(resolvedSchema)
			toolData["OutputSchemaCode"] = schemaCode
		}

		tools = append(tools, toolData)
	}

	resources := make([]map[string]interface{}, 0, len(g.spec.Resources))
	for _, resource := range g.spec.Resources {
		resData := map[string]interface{}{
			"Name":           resource.Name,
			"Description":    resource.Description,
			"HandlerName":    toHandlerName(resource.Name),
			"NotImplemented": notImplemented(resource.Name),
			"MimeType":       resource.MimeType,
			"Readonly":       resource.Readonly,
		}

		if resource.URI != "" {
			resData["URI"] = resource.URI
		} else if resource.URITemplate != "" {
			resData["URITemplate"] = resource.URITemplate
			params := extractURIParams(resource.URITemplate)
			resData["URIParams"] = params
		}

		resources = append(resources, resData)
	}

	prompts := make([]map[string]interface{}, 0, len(g.spec.Prompts))
	for _, prompt := range g.spec.Prompts {
		args := make([]map[string]interface{}, 0, len(prompt.Arguments))
		for _, arg := range prompt.Arguments {
			args = append(args, map[string]interface{}{
				"Name":        arg.Name,
				"Description": arg.Description,
				"Required":    arg.Required,
			})
		}

		promptData := map[string]interface{}{
			"Name":           prompt.Name,
			"Description":    prompt.Description,
			"HandlerName":    toHandlerName(prompt.Name),
			"NotImplemented": notImplemented(prompt.Name),
			"Arguments":      args,
		}

		// Add args type if there are arguments
		if len(prompt.Arguments) > 0 {
			argsTypeName := typePrefix + toPascalCase(prompt.Name) + "Args"
			promptData["ArgsType"] = argsTypeName
			promptData["HasArgsType"] = true
		}

		prompts = append(prompts, promptData)
	}

	data := map[string]interface{}{
		"Package":       g.config.Exec.Package,
		"ServerName":    g.spec.Info.Title,
		"ServerVersion": g.spec.Info.Version,
		"ResolverType":  g.config.Resolver.Type,
		"Tools":         tools,
		"Resources":     resources,
		"Prompts":       prompts,
		"HasResources":  len(resources) > 0,
		"HasPrompts":    len(prompts) > 0,
		"HasTypedTools": hasTypedTools,
	}

	// Add imports if packages are different from exec package
	var imports []map[string]string
	if modelPackage != execPackage && modelImportPath != "" {
		imports = append(imports, map[string]string{
			"Path":  modelImportPath,
			"Alias": "",
		})
	}
	// Never import resolver package - use interfaces to avoid circular imports
	if len(imports) > 0 {
		data["Imports"] = imports
	}

	return data
}

func (g *Generator) buildResolverTemplateData() map[string]interface{} {
	// Resolver template data is similar to server template data, but uses resolver package
	modelPackage := g.config.Model.Package
	resolverPackage := g.config.Resolver.Package
	typePrefix := ""
	modelImportPath := ""

	// Resolver needs to import models if they're in a different package
	if modelPackage != resolverPackage {
		parts := strings.Split(modelPackage, "/")
		typePrefix = parts[len(parts)-1] + "."

		// Compute the full import path for the model package
		modelImportPath = g.computeModelImportPath()
	}

	tools := make([]map[string]interface{}, 0, len(g.spec.Tools))
	hasTypedTools := false
	for _, tool := range g.spec.Tools {
		toolData := map[string]interface{}{
			"Name":           tool.Name,
			"Title":          tool.Title,
			"Description":    tool.Description,
			"HandlerName":    toHandlerName(tool.Name),
			"NotImplemented": notImplemented(tool.Name),
		}

		// Add hints if present
		if tool.Hints != nil {
			toolData["HasHints"] = true
			toolData["Readonly"] = tool.Hints.Readonly
			toolData["Destructive"] = tool.Hints.Destructive
			toolData["Idempotent"] = tool.Hints.Idempotent
			toolData["OpenWorld"] = tool.Hints.OpenWorld
		}

		// Add input type information
		if tool.InputSchema != nil {
			inputTypeName := typePrefix + toPascalCase(tool.Name) + "Input"
			toolData["InputType"] = inputTypeName
			toolData["HasInputType"] = true
			hasTypedTools = true
		}

		// Add output type information
		if tool.OutputSchema != nil {
			outputTypeName := typePrefix + toPascalCase(tool.Name) + "Output"
			toolData["OutputType"] = outputTypeName
			toolData["HasOutputType"] = true
		}

		tools = append(tools, toolData)
	}

	resources := make([]map[string]interface{}, 0, len(g.spec.Resources))
	for _, resource := range g.spec.Resources {
		resData := map[string]interface{}{
			"Name":           resource.Name,
			"Description":    resource.Description,
			"HandlerName":    toHandlerName(resource.Name),
			"NotImplemented": notImplemented(resource.Name),
			"MimeType":       resource.MimeType,
			"Readonly":       resource.Readonly,
		}

		if resource.URI != "" {
			resData["URI"] = resource.URI
		} else if resource.URITemplate != "" {
			resData["URITemplate"] = resource.URITemplate
			params := extractURIParams(resource.URITemplate)
			resData["URIParams"] = params
		}

		resources = append(resources, resData)
	}

	prompts := make([]map[string]interface{}, 0, len(g.spec.Prompts))
	for _, prompt := range g.spec.Prompts {
		args := make([]map[string]interface{}, 0, len(prompt.Arguments))
		for _, arg := range prompt.Arguments {
			args = append(args, map[string]interface{}{
				"Name":        arg.Name,
				"Description": arg.Description,
				"Required":    arg.Required,
			})
		}

		promptData := map[string]interface{}{
			"Name":           prompt.Name,
			"Description":    prompt.Description,
			"HandlerName":    toHandlerName(prompt.Name),
			"NotImplemented": notImplemented(prompt.Name),
			"Arguments":      args,
		}

		// Add args type if there are arguments
		if len(prompt.Arguments) > 0 {
			argsTypeName := typePrefix + toPascalCase(prompt.Name) + "Args"
			promptData["ArgsType"] = argsTypeName
			promptData["HasArgsType"] = true
		}

		prompts = append(prompts, promptData)
	}

	data := map[string]interface{}{
		"Package":       g.config.Resolver.Package,
		"ServerName":    g.spec.Info.Title,
		"ServerVersion": g.spec.Info.Version,
		"ResolverType":  g.config.Resolver.Type,
		"Tools":         tools,
		"Resources":     resources,
		"Prompts":       prompts,
		"HasResources":  len(resources) > 0,
		"HasPrompts":    len(prompts) > 0,
		"HasTypedTools": hasTypedTools,
	}

	// Add model package import if different from resolver package
	if modelPackage != resolverPackage && modelImportPath != "" {
		var imports []map[string]string
		imports = append(imports, map[string]string{
			"Path":  modelImportPath,
			"Alias": "",
		})
		data["Imports"] = imports
	}

	return data
}

// computeModelImportPath computes the full import path for the model package
func (g *Generator) computeModelImportPath() string {
	return g.computeImportPath(g.config.Model.Package, g.config.Model.Filename)
}

// computeResolverImportPath computes the full import path for the resolver package
func (g *Generator) computeResolverImportPath() string {
	return g.computeImportPath(g.config.Resolver.Package, g.config.Resolver.Filename)
}

// computeImportPath computes the full import path for a package
func (g *Generator) computeImportPath(pkgName, filename string) string {
	// If the package is already a full path (contains slashes), use it as-is
	if strings.Contains(pkgName, "/") {
		return pkgName
	}

	// Make output path absolute
	absOutput, err := filepath.Abs(g.config.Output)
	if err != nil {
		return pkgName
	}

	// Find the closest go.mod to the output directory
	modulePath, moduleRoot, err := findClosestGoMod(absOutput)
	if err != nil {
		// If we can't read go.mod, fall back to using the package name directly
		return pkgName
	}

	// Compute the relative path from module root to output directory
	relPath, err := filepath.Rel(moduleRoot, absOutput)
	if err != nil {
		// If we can't compute relative path, fall back to package name
		return pkgName
	}

	// Compute the import path based on module + relative path + filename dir
	// Example: demo + generated + types = demo/generated/types
	fileDir := filepath.Dir(filename)
	if fileDir == "." {
		// If filename has no directory component, the files are in the output root
		// Import path should be module + output relative path
		return filepath.ToSlash(filepath.Join(modulePath, relPath))
	}

	// Otherwise, use the directory from the filename
	return filepath.ToSlash(filepath.Join(modulePath, relPath, fileDir))
}

// findClosestGoMod finds the closest go.mod file by walking up from the given directory
// Returns the module path and the directory containing go.mod
func findClosestGoMod(startDir string) (modulePath string, moduleRoot string, err error) {
	// Make startDir absolute
	absDir, err := filepath.Abs(startDir)
	if err != nil {
		return "", "", err
	}

	// Walk up the directory tree looking for go.mod
	currentDir := absDir
	for {
		goModPath := filepath.Join(currentDir, "go.mod")
		if _, err := os.Stat(goModPath); err == nil {
			// Found go.mod, parse it using the official modfile package
			data, err := os.ReadFile(goModPath)
			if err != nil {
				return "", "", err
			}

			parsed, err := modfile.Parse(goModPath, data, nil)
			if err != nil {
				return "", "", fmt.Errorf("failed to parse %s: %w", goModPath, err)
			}

			if parsed.Module == nil || parsed.Module.Mod.Path == "" {
				return "", "", fmt.Errorf("no module directive found in %s", goModPath)
			}

			return parsed.Module.Mod.Path, currentDir, nil
		}

		// Move up one directory
		parent := filepath.Dir(currentDir)
		if parent == currentDir {
			// Reached the root directory
			return "", "", fmt.Errorf("no go.mod found in any parent directory of %s", absDir)
		}
		currentDir = parent
	}
}

func (g *Generator) generateSchemaCode(s *config.Schema) string {
	schemaJSON, err := json.Marshal(s)
	if err != nil {
		return "nil"
	}

	return fmt.Sprintf("mustUnmarshalSchema(`%s`)", string(schemaJSON))
}

func extractURIParams(uriTemplate string) []map[string]interface{} {
	var params []map[string]interface{}
	start := -1
	for i, ch := range uriTemplate {
		if ch == '{' {
			start = i + 1
		} else if ch == '}' && start >= 0 {
			paramName := uriTemplate[start:i]
			params = append(params, map[string]interface{}{
				"Name":        paramName,
				"Description": fmt.Sprintf("Parameter from URI template: %s", paramName),
			})
			start = -1
		}
	}

	return params
}

func extractGoTypeAnnotation(s *config.Schema) string {
	if s == nil || s.Extra == nil {
		return ""
	}

	if goType, ok := s.Extra["go.probo.inc/mcpgen/type"]; ok {
		if goTypeStr, ok := goType.(string); ok {
			return goTypeStr
		}
	}

	return ""
}

// stdPackages maps the package names accepted without their full import path,
// such as json.RawMessage, to that path.
var stdPackages = map[string]string{
	"big":   "math/big",
	"json":  "encoding/json",
	"netip": "net/netip",
	"sql":   "database/sql",
	"url":   "net/url",
}

func parseTypeMapping(modelStr string) *CustomTypeMapping {
	mapping := &CustomTypeMapping{
		GoType: modelStr,
	}

	if strings.Contains(modelStr, "/") {
		parts := strings.Split(modelStr, ".")
		if len(parts) >= 2 {
			typeName := parts[len(parts)-1]
			importPath := strings.TrimSuffix(modelStr, "."+typeName)
			mapping.GoType = typeName
			mapping.ImportPath = importPath

			if strings.Contains(importPath, "/") {
				pkgParts := strings.Split(importPath, "/")
				pkgAlias := pkgParts[len(pkgParts)-1]
				mapping.GoType = pkgAlias + "." + typeName
			}
		}
	} else if strings.Contains(modelStr, ".") {
		parts := strings.Split(modelStr, ".")
		if len(parts) == 2 {
			mapping.ImportPath = parts[0]
			if importPath, ok := stdPackages[parts[0]]; ok {
				mapping.ImportPath = importPath
			}
			mapping.GoType = modelStr
		}
	}

	return mapping
}
