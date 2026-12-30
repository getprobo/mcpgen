package codegen

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// nameParts splits a name from the spec on the characters that cannot be part of
// a Go identifier, and on underscores.
func nameParts(name string) []string {
	return strings.FieldsFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func upperFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

// exportedName joins parts into an exported Go identifier. It is empty when
// there is nothing to build one from.
func exportedName(parts []string) string {
	name := strings.Join(parts, "")
	if r, _ := utf8.DecodeRuneInString(name); name != "" && !unicode.IsUpper(r) {
		// Digits, and letters of scripts that have no upper case.
		return "X" + name
	}

	return name
}

func toPascalCase(name string) string {
	parts := nameParts(name)
	for i, part := range parts {
		parts[i] = upperFirst(part)
	}

	return exportedName(parts)
}

func toHandlerName(name string) string {
	return toPascalCase(name)
}

// notImplemented returns the Go literal of the error format of a handler stub.
func notImplemented(name string) string {
	return strconv.Quote(strings.ReplaceAll(name, "%", "%%") + " not implemented")
}

// isValidJSONName reports whether encoding/json accepts name in a struct tag.
// It ignores the names it does not accept, so the field would never be set.
func isValidJSONName(name string) bool {
	for _, r := range name {
		if !strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", r) && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}

	return name != ""
}

// checkNames reports the names of the spec that have no Go equivalent, or that
// have the same one.
func (g *Generator) checkNames() error {
	var errs []error

	check := func(kind, suffix string, names []string) {
		handlers := make(map[string]string)

		for _, name := range names {
			handler := toHandlerName(name)
			if handler == "" {
				errs = append(errs, fmt.Errorf("%s %q: name must contain a letter or a digit", kind, name))
				continue
			}

			if other, ok := handlers[handler]; ok {
				errs = append(errs, fmt.Errorf("%ss %q and %q have the same handler name %s%s: rename one of them", kind, other, name, handler, suffix))
				continue
			}

			handlers[handler] = name
		}
	}

	var tools, resources, prompts []string
	for _, tool := range g.spec.Tools {
		tools = append(tools, tool.Name)
	}

	for _, resource := range g.spec.Resources {
		resources = append(resources, resource.Name)
	}

	for _, prompt := range g.spec.Prompts {
		prompts = append(prompts, prompt.Name)
	}

	check("tool", "Tool", tools)
	check("resource", "Resource", resources)
	check("prompt", "Prompt", prompts)

	return errors.Join(errs...)
}

// declaration is a package-level identifier of the generated models.
type declaration struct {
	path string
	code string
}

// declare records that the current schema generates name. Schemas can share a
// declaration when it is the same for all of them; otherwise one would silently
// be used in place of the other, which is reported by Generate.
func (g *TypeGenerator) declare(name, code string) bool {
	var lines []string

	for line := range strings.Lines(code) {
		if !strings.HasPrefix(strings.TrimSpace(line), "//") {
			lines = append(lines, line)
		}
	}

	code = strings.Join(lines, "")

	previous, ok := g.declared[name]
	if !ok {
		g.declared[name] = declaration{path: g.path, code: code}
		return true
	}

	if previous.code == code {
		return true
	}

	g.addProblem("%s and %s need different definitions of the Go name %s: rename one of them, or its title", previous.path, g.path, name)

	return false
}

// Reserve prevents schemas from using a name that owner already declares in the
// package of the models.
func (g *TypeGenerator) Reserve(name, owner string) {
	g.declared[name] = declaration{path: owner, code: "reserved"}
}

func (g *TypeGenerator) addProblem(format string, args ...any) {
	g.problems = append(g.problems, fmt.Errorf(format, args...))
}
