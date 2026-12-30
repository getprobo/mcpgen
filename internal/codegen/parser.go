package codegen

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"slices"
	"strings"
)

type HandlerInfo struct {
	Name       string
	RecvType   string
	SourceCode string
	IsOrphaned bool

	// isGenerated reports whether the method has the shape of a generated
	// handler, as opposed to a helper written by the user.
	isGenerated bool
	// start and end are the byte offsets of the method in the resolver file,
	// including its doc comment.
	start, end int
}

const orphanedSectionMarker = "\n// ==============================================================================\n// Orphaned Handlers\n"

type ResolverParser struct {
	filePath string
	src      []byte
	fset     *token.FileSet
	file     *ast.File
}

func NewResolverParser(filePath string) (*ResolverParser, error) {
	fset := token.NewFileSet()

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		return nil, fmt.Errorf("resolver file not found: %s", filePath)
	}

	src, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read resolver file: %w", err)
	}

	file, err := parser.ParseFile(fset, filePath, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("failed to parse resolver file: %w", err)
	}

	return &ResolverParser{
		filePath: filePath,
		src:      src,
		fset:     fset,
		file:     file,
	}, nil
}

func (p *ResolverParser) ExtractHandlers(resolverType string) (map[string]*HandlerInfo, error) {
	handlers := make(map[string]*HandlerInfo)

	// Extract from both old wrapper types and new direct Resolver type
	allowedTypes := map[string]bool{
		// Old wrapper types (for backward compatibility during migration)
		"toolResolver":      true,
		"*toolResolver":     true,
		"promptResolver":    true,
		"*promptResolver":   true,
		"resourceResolver":  true,
		"*resourceResolver": true,
		// New direct Resolver type
		resolverType:       true,
		"*" + resolverType: true,
	}

	for _, decl := range p.file.Decls {
		funcDecl, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}

		if funcDecl.Recv == nil {
			continue
		}

		recvType := p.getReceiverType(funcDecl.Recv)
		if !allowedTypes[recvType] {
			continue
		}

		methodName := funcDecl.Name.Name
		start, end := p.functionRange(funcDecl)
		sourceCode := string(p.src[start:end])

		// Transform receiver type from old wrapper types to main Resolver type
		sourceCode = TransformReceiverType(sourceCode, resolverType)

		handlers[methodName] = &HandlerInfo{
			Name:        methodName,
			RecvType:    "*" + resolverType, // Always use main Resolver type
			SourceCode:  sourceCode,
			IsOrphaned:  false,
			isGenerated: isGeneratedHandler(funcDecl, recvType, resolverType),
			start:       start,
			end:         end,
		}
	}

	return handlers, nil
}

func (p *ResolverParser) getReceiverType(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}

	field := recv.List[0]
	switch typ := field.Type.(type) {
	case *ast.Ident:
		return typ.Name
	case *ast.StarExpr:
		if ident, ok := typ.X.(*ast.Ident); ok {
			return "*" + ident.Name
		}
	}

	return ""
}

// functionRange returns the byte offsets of a function, including its doc
// comment and the comment that ends its last line.
func (p *ResolverParser) functionRange(funcDecl *ast.FuncDecl) (start, end int) {
	pos := funcDecl.Pos()
	if funcDecl.Doc != nil {
		pos = funcDecl.Doc.Pos()
	}
	start = p.fset.Position(pos).Offset
	end = p.fset.Position(funcDecl.End()).Offset

	restOfLine, _, _ := strings.Cut(string(p.src[end:]), "\n")
	if strings.HasPrefix(strings.TrimSpace(restOfLine), "//") {
		end += len(restOfLine)
	}

	return start, end
}

// removeHandlers returns the source of the file without the given handlers.
func (p *ResolverParser) removeHandlers(handlers map[string]*HandlerInfo) string {
	sorted := slices.SortedFunc(maps.Values(handlers), func(a, b *HandlerInfo) int {
		return a.start - b.start
	})

	var buf strings.Builder
	offset := 0
	for _, handler := range sorted {
		buf.Write(p.src[offset:handler.start])
		offset = handler.end
	}
	buf.Write(p.src[offset:])

	return buf.String()
}

// handlerTypes maps the request type of each kind of handler to its result type
// and to the suffix of its name.
var handlerTypes = map[string]struct{ result, suffix string }{
	"CallToolRequest":     {"CallToolResult", "Tool"},
	"ReadResourceRequest": {"ReadResourceResult", "Resource"},
	"GetPromptRequest":    {"GetPromptResult", "Prompt"},
}

func isGeneratedHandler(funcDecl *ast.FuncDecl, recvType, resolverType string) bool {
	params, results := funcDecl.Type.Params, funcDecl.Type.Results
	if !funcDecl.Name.IsExported() || params.NumFields() < 2 || results.NumFields() < 2 {
		return false
	}

	// The old wrapper types only ever held handlers, whatever their name.
	isWrapper := strings.TrimPrefix(recvType, "*") != resolverType

	for _, param := range params.List {
		handlerType, ok := handlerTypes[pointedTypeName(param.Type)]
		if ok && pointedTypeName(results.List[0].Type) == handlerType.result {
			return isWrapper || strings.HasSuffix(funcDecl.Name.Name, handlerType.suffix)
		}
	}

	return false
}

// pointedTypeName returns "T" for the expression *pkg.T, and "" for others.
func pointedTypeName(expr ast.Expr) string {
	if star, ok := expr.(*ast.StarExpr); ok {
		if selector, ok := star.X.(*ast.SelectorExpr); ok {
			return selector.Sel.Name
		}
	}
	return ""
}

// TransformReceiverType rewrites the receiver type in handler source code from old wrapper types
// (toolResolver, promptResolver, resourceResolver) to the main Resolver type
func TransformReceiverType(sourceCode, resolverType string) string {
	// Replace old wrapper types with main Resolver type
	sourceCode = strings.ReplaceAll(sourceCode, "*toolResolver)", "*"+resolverType+")")
	sourceCode = strings.ReplaceAll(sourceCode, "*promptResolver)", "*"+resolverType+")")
	sourceCode = strings.ReplaceAll(sourceCode, "*resourceResolver)", "*"+resolverType+")")
	return sourceCode
}

func FormatOrphanedHandlers(handlers map[string]*HandlerInfo) string {
	orphaned := formatOrphanedHandlerList(handlers)
	if orphaned == "" {
		return ""
	}

	var buf strings.Builder
	buf.WriteString("\n" + orphanedSectionMarker)
	buf.WriteString("// ==============================================================================\n")
	buf.WriteString("// The following handlers were found in the resolver file but are no longer\n")
	buf.WriteString("// defined in the MCP specification. They have been preserved here as comments\n")
	buf.WriteString("// in case you need to reference or restore them.\n")
	buf.WriteString("// ==============================================================================\n\n")

	buf.WriteString(orphaned)

	return buf.String()
}

// formatOrphanedHandlerList formats the orphaned handlers, sorted by name,
// without the header of the section.
func formatOrphanedHandlerList(handlers map[string]*HandlerInfo) string {
	var buf strings.Builder

	for _, name := range slices.Sorted(maps.Keys(handlers)) {
		handler := handlers[name]
		if !handler.IsOrphaned {
			continue
		}

		buf.WriteString(fmt.Sprintf("// Orphaned: %s\n", handler.Name))
		buf.WriteString("// Uncomment and update signature if you want to restore this handler.\n")

		lines := strings.Split(handler.SourceCode, "\n")
		for _, line := range lines {
			// Blank lines are commented too, to keep the handler in one block.
			buf.WriteString(strings.TrimRight("// "+line, " \t\r") + "\n")
		}
		buf.WriteString("\n")
	}

	return buf.String()
}
