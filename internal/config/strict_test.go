package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadRejectsUnknownConfigKeys(t *testing.T) {
	for file, content := range map[string]string{
		"mcpgen.yaml": "server: {package: x}\nresolver: {preserve_resolver: true, colour: red}\nmodels: {User: {modle: a.B}}\n",
		"mcpgen.json": `{"server": {"package": "x"}, "resolver": {"preserve_resolver": true, "colour": "red"}, "models": {"User": {"modle": "a.B"}}}`,
	} {
		t.Run(file, func(t *testing.T) {
			dir := writeFiles(t, map[string]string{file: content, "schema.yaml": minimalSpecYAML})

			_, _, err := Load(filepath.Join(dir, file))
			for _, want := range []string{
				"unknown key server (did you mean exec?)",
				"unknown key resolver.preserve_resolver (did you mean preserve?)",
				"unknown key resolver.colour",
				"unknown key models.User.modle",
			} {
				assert.ErrorContains(t, err, want)
			}
		})
	}
}

func TestLoadModels(t *testing.T) {
	spec := minimalSpecYAML + "\ncomponents: {schemas: {User: {type: object}}}\n"
	load := func(t *testing.T, config string) (*Config, error) {
		dir := writeFiles(t, map[string]string{"mcpgen.json": config, "schema.yaml": spec})
		cfg, _, err := Load(filepath.Join(dir, "mcpgen.json"))

		return cfg, err
	}

	cfg, err := load(t, `{"models": {"User": {"model": "a.B"}}}`)
	require.NoError(t, err)
	assert.Equal(t, map[string]TypeMapping{"User": {Model: "a.B"}}, cfg.Models.Models)

	_, err = load(t, `{"models": {"Usr": {"model": "a.B"}}}`)
	require.ErrorContains(t, err, "models.Usr does not match any schema")

	_, err = load(t, `{"models": {"User": {}}}`)
	require.ErrorContains(t, err, "models.User.model is required")
}

func TestLoadMCPSpecReportsAllMistakes(t *testing.T) {
	load := func(t *testing.T, content string) error {
		dir := writeFiles(t, map[string]string{"spec.yaml": content})
		_, err := LoadMCPSpec(filepath.Join(dir, "spec.yaml"))

		return err
	}

	t.Run("unknown keys", func(t *testing.T) {
		err := load(t, `
info: {title: t, version: "1", licence: MIT}
tools:
  - name: a
    input_schema: {type: object}
    hints: {readOnly: true, destrutive: false}
prompts:
  - {name: p, arguments: [{name: x, requierd: true}]}
`)
		require.EqualError(t, err, `failed to unmarshal spec: unknown key info.licence
unknown key prompts[0].arguments[0].requierd
unknown key tools[0].hints.destrutive
unknown key tools[0].input_schema (did you mean inputSchema?)`)
	})

	t.Run("schemas", func(t *testing.T) {
		err := load(t, `
info: {title: t, version: "1"}
components:
  schemas:
    User:
      type: object
      x-internal: true
      example: {}
      properties:
        id: {type: string, go.probo.inc/mcpgen/ommitable: true}
`)
		require.EqualError(t, err, "invalid MCP specification: unknown keyword go.probo.inc/mcpgen/ommitable in schema User: property id")
	})

	t.Run("duplicates", func(t *testing.T) {
		err := load(t, `
info: {title: t, version: "1"}
tools:
  - {name: a, inputSchema: {type: object}}
  - {name: a, inputSchema: {type: object}}
resources:
  - {name: r, uri: "a://b"}
  - {name: r, uri: "a://b"}
  - {name: s, uriTemplate: "a://{id}"}
  - {name: u, uriTemplate: "a://{id}"}
prompts:
  - {name: p, arguments: [{name: x}, {name: x}, {description: d}]}
  - {name: p}
`)
		require.EqualError(t, err, `invalid MCP specification: arguments[2].name of prompt p is required
duplicate argument of prompt p "x"
duplicate tool name "a"
duplicate resource name "r"
duplicate resource uri "a://b"
duplicate resource uriTemplate "a://{id}"
duplicate prompt name "p"`)
	})
}

func TestCheckAnnotationValues(t *testing.T) {
	for _, test := range []struct {
		keyword string
		value   any
		want    string
	}{
		{"go.probo.inc/mcpgen/type", "time.Time", ""},
		{"go.probo.inc/mcpgen/type", "", "must be the name of a Go type"},
		{"go.probo.inc/mcpgen/type", 1, "must be the name of a Go type"},
		{"go.probo.inc/mcpgen/omittable", false, ""},
		{"go.probo.inc/mcpgen/omittable", "true", "must be true or false"},
	} {
		errs := checkAnnotations(&Schema{Extra: map[string]any{test.keyword: test.value}}, "schema A")
		if test.want == "" {
			assert.Empty(t, errs)
			continue
		}

		if assert.Len(t, errs, 1) {
			assert.ErrorContains(t, errs[0], test.want)
		}
	}
}
