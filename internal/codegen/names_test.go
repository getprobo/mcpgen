package codegen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.probo.inc/mcpgen/internal/config"
)

func generateSpec(t *testing.T, spec, cfg string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "schema.yaml"), []byte("info: {title: t, version: '1'}\n"+spec), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "mcpgen.yaml"), []byte(cfg), 0o644))
	loadedConfig, loadedSpec, err := config.Load(filepath.Join(dir, "mcpgen.yaml"))
	require.NoError(t, err)

	return filepath.Join(dir, "generated"), New(loadedConfig, loadedSpec).Generate()
}

func TestGenerateRejectsConflicts(t *testing.T) {
	const object = "{type: object, properties: {id: {type: string}}}"

	tests := []struct {
		name   string
		spec   string
		config string
		want   []string
	}{
		{
			name: "handler names",
			spec: `
tools: [{name: get_user, inputSchema: {type: object}}, {name: get-user, inputSchema: {type: object}}, {name: "...", inputSchema: {type: object}}]
resources: [{name: a b, uri: "a://1"}, {name: a_b, uri: "a://2"}]
prompts: [{name: a b}, {name: a_b}]`,
			want: []string{
				`tools "get_user" and "get-user" have the same handler name GetUserTool`,
				`tool "...": name must contain a letter or a digit`,
				`resources "a b" and "a_b" have the same handler name ABResource`,
				`prompts "a b" and "a_b" have the same handler name ABPrompt`,
			},
		},
		{
			name: "components with the same type name",
			spec: "components: {schemas: {user: {type: string}, User: " + object + ", '-': {type: string}}}",
			want: []string{
				"schema User and schema user need different definitions of the Go name User",
				`schema "-": name must contain a letter or a digit`,
			},
		},
		{
			name: "component and tool input",
			spec: "components: {schemas: {GetUserInput: {type: object}}}\ntools: [{name: get_user, inputSchema: " + object + "}]",
			want: []string{"schema GetUserInput and input schema of tool get_user need different definitions of the Go name GetUserInput"},
		},
		{
			name: "titles",
			spec: `
components:
  schemas:
    A: {type: object, properties: {x: {type: object, title: Address, properties: {city: {type: string}}}}}
    B: {type: object, properties: {x: {type: object, title: Address, properties: {zip: {type: string}}}}}`,
			want: []string{"schema A.x and schema B.x need different definitions of the Go name Address"},
		},
		{
			name: "inline enum and component",
			spec: `
components:
  schemas:
    User: {type: object, properties: {status: {type: string, enum: [a]}}}
    UserStatus: {type: string, enum: [b]}`,
			want: []string{"schema User.status and schema UserStatus need different definitions of the Go name UserStatus"},
		},
		{
			name: "enum constants",
			spec: "components: {schemas: {Status: {type: string, enum: [a]}, StatusType: {type: string, enum: [a]}, StatusA: {type: string}}}",
			want: []string{
				"schema Status and schema StatusA need different definitions of the Go name StatusA",
				"schema Status and schema StatusType need different definitions of the Go name StatusA",
			},
		},
		{
			name: "properties",
			spec: `
components: {schemas: {User: {type: object, properties: {user_name: {type: string}, user-name: {type: string}, "$": {type: string}, "it's": {type: string}}}}}
prompts: [{name: p, arguments: [{name: a_b}, {name: a-b}]}]`,
			want: []string{
				`schema User: properties "user-name" and "user_name" have the same Go field name UserName`,
				`schema User: property "$" cannot be a Go struct field`,
				`schema User: property "it's" cannot be a Go struct field`,
				`arguments of prompt p: properties "a-b" and "a_b" have the same Go field name AB`,
			},
		},
		{
			name: "names declared by the resolver",
			spec: "components: {schemas: {Resolver: " + object + "}}",
			want: []string{"the resolver and schema Resolver need different definitions of the Go name Resolver"},
		},
		{
			name:   "names declared by the server",
			spec:   "components: {schemas: {New: " + object + "}}",
			config: "model: {package: server}",
			want:   []string{"the server and schema New need different definitions of the Go name New"},
		},
		{
			name: "custom type with the name of a tool input",
			spec: `
components: {schemas: {RunInput: {type: object, go.probo.inc/mcpgen/type: time.Time}}}
tools: [{name: run, inputSchema: {$ref: "#/components/schemas/RunInput"}}]`,
			want: []string{"schema RunInput has a custom Go type, but input schema of tool run needs a generated type with that name"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output, err := generateSpec(t, tt.spec, tt.config)
			for _, want := range tt.want {
				assert.ErrorContains(t, err, want)
			}

			assert.NoDirExists(t, output, "nothing is written")
		})
	}
}

func TestGenerateSharesIdenticalDeclarations(t *testing.T) {
	output, err := generateSpec(t, `
components:
  schemas:
    RunInput: {type: object, properties: {id: {type: string}}}
    A: {type: object, properties: {x: {type: object, title: Address, description: Home, properties: {city: {type: string}}}}}
    B: {type: object, properties: {x: {type: object, title: Address, description: Work, properties: {city: {type: string}}}}}
    User: {type: object, properties: {status: {type: string, enum: [a, b]}}}
    UserStatus: {type: string, enum: [a, b]}
tools: [{name: run, inputSchema: {$ref: "#/components/schemas/RunInput"}}]`, "")
	require.NoError(t, err)

	models, err := os.ReadFile(filepath.Join(output, "models.go"))
	require.NoError(t, err)

	for _, declaration := range []string{"type RunInput struct", "type Address struct", "type UserStatus string"} {
		assert.Equal(t, 1, strings.Count(string(models), declaration), declaration)
	}
}

func TestGenerateAllowsCustomTypeForResource(t *testing.T) {
	_, err := generateSpec(t, `
components: {schemas: {UserContent: {type: object, go.probo.inc/mcpgen/type: time.Time}}}
resources: [{name: user, uri: "a://b", schema: {$ref: "#/components/schemas/UserContent"}}]`, "")
	require.NoError(t, err)
}

func TestGoNames(t *testing.T) {
	for name, want := range map[string]string{
		"get_user":     "GetUser",
		"admin.tools":  "AdminTools",
		"text/plain":   "TextPlain",
		"2fa enable":   "X2faEnable",
		"élan":         "Élan",
		"日本":           "X日本",
		"...":          "",
		"User's home!": "UserSHome",
	} {
		assert.Equal(t, want, toHandlerName(name), name)
	}

	assert.Equal(t, "StatusEmpty", toEnumConstName("Status", ""))
	assert.Equal(t, "StatusValue", toEnumConstName("Status", ">="))
	assert.Equal(t, "MIMETextPlain", toEnumConstName("MIMEType", "text/plain"))
	assert.Equal(t, `"100%% \"done\" not implemented"`, notImplemented(`100% "done"`))
}
