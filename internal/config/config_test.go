package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const minimalSpecYAML = "info: {title: test, version: 1.0.0}\n"

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}

	return dir
}

func TestLoadDefaults(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"mcpgen.yaml": "{}",
		"schema.yaml": minimalSpecYAML,
	})

	cfg, spec, err := Load(filepath.Join(dir, "mcpgen.yaml"))
	require.NoError(t, err)

	assert.Equal(t, &Config{
		Spec:     "schema.yaml",
		Output:   filepath.Join(dir, "generated"),
		Exec:     ExecConfig{Package: "server", Filename: "server/server.go"},
		Resolver: ResolverConfig{Package: "generated", Filename: "resolver.go", Type: "Resolver", Preserve: true},
		Model:    ModelConfig{Package: "generated", Filename: "models.go"},
	}, cfg)
	assert.Equal(t, "test", spec.Info.Title)
}

func TestLoadOverrides(t *testing.T) {
	configs := map[string]string{
		"mcpgen.yaml": `
spec: api/spec.yaml
output: out
exec: {package: srv, filename: srv/srv.go}
resolver: {package: res, filename: res.go, type: Root, preserve: false}
model: {package: types, filename: types/types.go}
models:
  UUID: {model: github.com/google/uuid.UUID}
`,
		"mcpgen.yml": `
spec: api/spec.yaml
output: out
exec: {package: srv, filename: srv/srv.go}
resolver: {package: res, filename: res.go, type: Root, preserve: false}
model: {package: types, filename: types/types.go}
models:
  UUID: {model: github.com/google/uuid.UUID}
`,
	}

	for name, content := range configs {
		t.Run(name, func(t *testing.T) {
			dir := writeFiles(t, map[string]string{name: content, "api/spec.yaml": minimalSpecYAML + "\ncomponents: {schemas: {UUID: {type: string}}}\n"})

			cfg, _, err := Load(filepath.Join(dir, name))
			require.NoError(t, err)

			assert.Equal(t, &Config{
				Spec:     "api/spec.yaml",
				Output:   filepath.Join(dir, "out"),
				Exec:     ExecConfig{Package: "srv", Filename: "srv/srv.go"},
				Resolver: ResolverConfig{Package: "res", Filename: "res.go", Type: "Root", Preserve: false},
				Model:    ModelConfig{Package: "types", Filename: "types/types.go"},
				Models:   ModelsConfig{Models: map[string]TypeMapping{"UUID": {Model: "github.com/google/uuid.UUID"}}},
			}, cfg)
		})
	}
}

func TestLoadJSON(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"mcpgen.json": `{"spec": "spec.json", "output": "out", "model": {"package": "types"}}`,
		"spec.json":   `{"info": {"title": "json", "version": "1"}}`,
	})

	cfg, spec, err := Load(filepath.Join(dir, "mcpgen.json"))
	require.NoError(t, err)
	assert.Equal(t, "types", cfg.Model.Package)
	assert.Equal(t, "models.go", cfg.Model.Filename, "unset fields keep their default")
	assert.Equal(t, "json", spec.Info.Title)
}

func TestLoadAbsolutePaths(t *testing.T) {
	specDir := writeFiles(t, map[string]string{"spec.yaml": minimalSpecYAML})
	output := filepath.Join(t.TempDir(), "out")
	dir := writeFiles(t, map[string]string{
		"mcpgen.yaml": "spec: " + filepath.Join(specDir, "spec.yaml") + "\noutput: " + output + "\n",
	})

	cfg, _, err := Load(filepath.Join(dir, "mcpgen.yaml"))
	require.NoError(t, err)
	assert.Equal(t, output, cfg.Output)
}

func TestLoadSpecExtensionFallback(t *testing.T) {
	tests := []struct {
		name string
		spec string
		file string
		body string
	}{
		{"yaml to yml", "schema.yaml", "schema.yml", minimalSpecYAML},
		{"yaml to json", "schema.yaml", "schema.json", `{"info": {"title": "test", "version": "1"}}`},
		{"no extension", "schema", "schema.yaml", minimalSpecYAML},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeFiles(t, map[string]string{"mcpgen.yaml": "spec: " + tt.spec, tt.file: tt.body})
			_, spec, err := Load(filepath.Join(dir, "mcpgen.yaml"))
			require.NoError(t, err)
			assert.Equal(t, "test", spec.Info.Title)
		})
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		content string
		wantErr string
	}{
		{"invalid YAML", "mcpgen.yaml", "spec: [", "failed to parse YAML config"},
		{"invalid JSON", "mcpgen.json", "{", "failed to parse JSON config"},
		{"unsupported extension", "mcpgen.toml", "", "unsupported config file format: .toml"},
		{"invalid config", "mcpgen.yaml", `output: ""`, "output is required"},
		{"missing spec", "mcpgen.yaml", "spec: missing.yaml", "failed to load MCP spec"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeFiles(t, map[string]string{tt.file: tt.content})
			_, _, err := Load(filepath.Join(dir, tt.file))
			require.ErrorContains(t, err, tt.wantErr)
		})
	}

	t.Run("missing config", func(t *testing.T) {
		_, _, err := Load(filepath.Join(t.TempDir(), "mcpgen.yaml"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func TestConfigValidate(t *testing.T) {
	valid := func() *Config {
		return &Config{
			Spec:     "schema.yaml",
			Output:   "generated",
			Exec:     ExecConfig{Package: "server"},
			Resolver: ResolverConfig{Package: "generated", Type: "Resolver"},
			Model:    ModelConfig{Package: "generated"},
		}
	}
	require.NoError(t, valid().Validate())

	tests := []struct {
		wantErr string
		mutate  func(*Config)
	}{
		{"spec path is required", func(c *Config) { c.Spec = "" }},
		{"output is required", func(c *Config) { c.Output = "" }},
		{"exec.package is required", func(c *Config) { c.Exec.Package = "" }},
		{"resolver.package is required", func(c *Config) { c.Resolver.Package = "" }},
		{"model.package is required", func(c *Config) { c.Model.Package = "" }},
		{"resolver.type is required", func(c *Config) { c.Resolver.Type = "" }},
		{`model.package "my/types" is not a valid Go identifier`, func(c *Config) { c.Model.Package = "my/types" }},
	}

	for _, tt := range tests {
		t.Run(tt.wantErr, func(t *testing.T) {
			cfg := valid()
			tt.mutate(cfg)
			require.EqualError(t, cfg.Validate(), tt.wantErr)
		})
	}
}

func TestLoadMCPSpecErrors(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		content string
		wantErr string
	}{
		{"invalid YAML", "spec.yaml", "info: [", "failed to parse YAML spec"},
		{"YAML that is not JSON compatible", "spec.yaml", "info: {title: t, version: .nan}", "failed to convert YAML to JSON"},
		{"wrong YAML shape", "spec.yaml", "tools: 1", "failed to unmarshal spec"},
		{"invalid JSON", "spec.json", "{", "failed to parse JSON spec"},
		{"unsupported extension", "spec.txt", "", "unsupported spec file format: .txt"},
		{"invalid spec", "spec.yaml", "info: {version: 1.0.0}", "invalid MCP specification: info.title is required"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeFiles(t, map[string]string{tt.file: tt.content})
			_, err := LoadMCPSpec(filepath.Join(dir, tt.file))
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestMCPSpecValidate(t *testing.T) {
	info := ServerInfo{Title: "t", Version: "1"}
	object := &Schema{Type: "object"}

	tests := []struct {
		name    string
		spec    MCPSpec
		wantErr string
	}{
		{
			name: "valid",
			spec: MCPSpec{
				Info:      info,
				Tools:     []Tool{{Name: "t", InputSchema: object}},
				Resources: []Resource{{Name: "static", URI: "a://b"}, {Name: "template", URITemplate: "a://{id}"}},
				Prompts:   []Prompt{{Name: "p"}},
			},
		},
		{"no title", MCPSpec{Info: ServerInfo{Version: "1"}}, "info.title is required"},
		{"no version", MCPSpec{Info: ServerInfo{Title: "t"}}, "info.version is required"},
		{"tool without name", MCPSpec{Info: info, Tools: []Tool{{Name: "ok", InputSchema: object}, {InputSchema: object}}}, "tools[1].name is required"},
		{"tool without input", MCPSpec{Info: info, Tools: []Tool{{Name: "t"}}}, "tools[0].inputSchema is required"},
		{"resource without name", MCPSpec{Info: info, Resources: []Resource{{URI: "a://b"}}}, "resources[0].name is required"},
		{"resource without uri", MCPSpec{Info: info, Resources: []Resource{{Name: "r"}}}, "resources[0] must have either uri or uriTemplate"},
		{"resource with both uris", MCPSpec{Info: info, Resources: []Resource{{Name: "r", URI: "a://b", URITemplate: "a://{id}"}}}, "resources[0] cannot have both uri and uriTemplate"},
		{"prompt without name", MCPSpec{Info: info, Prompts: []Prompt{{}}}, "prompts[0].name is required"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.spec.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}

			require.EqualError(t, err, tt.wantErr)
		})
	}
}

func TestResolveSchemaRef(t *testing.T) {
	user := &Schema{Type: "object"}
	spec := &MCPSpec{Components: Components{Schemas: map[string]*Schema{"User": user}}}

	got, err := spec.ResolveSchemaRef("#/components/schemas/User")
	require.NoError(t, err)
	assert.Same(t, user, got)

	for _, ref := range []string{"", "user.json"} {
		got, err = spec.ResolveSchemaRef(ref)
		require.NoError(t, err)
		assert.Nil(t, got, "non-local refs are left to the caller")
	}

	for ref, wantErr := range map[string]string{
		"#/components/schemas":         "incomplete schema reference",
		"#/components/schemas/":        "unsupported reference format",
		"#/$defs/User":                 "unsupported reference format",
		"#/components/schemas/Missing": "schema not found: Missing",
	} {
		_, err := spec.ResolveSchemaRef(ref)
		require.ErrorContains(t, err, wantErr, ref)
	}
}

func TestIsSchemaRef(t *testing.T) {
	assert.False(t, IsSchemaRef(nil))
	assert.False(t, IsSchemaRef(&Schema{Type: "object"}))
	assert.True(t, IsSchemaRef(&Schema{Ref: "user.json"}))
}
