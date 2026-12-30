package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func execute(t *testing.T, args ...string) error {
	t.Helper()
	// Flag values survive between executions of the shared command.
	require.NoError(t, generateCmd.Flags().Set("config", "mcpgen.yaml"))
	rootCmd.SetArgs(args)
	rootCmd.SilenceUsage = true
	rootCmd.SilenceErrors = true

	return rootCmd.Execute()
}

func TestInitThenGenerate(t *testing.T) {
	t.Chdir(t.TempDir())

	require.NoError(t, execute(t, "init", "demo"))
	assert.FileExists(t, "demo/mcpgen.yaml")
	assert.FileExists(t, "demo/schema.yaml")

	require.NoError(t, execute(t, "generate", "--config", "demo/mcpgen.yaml"))

	for _, file := range []string{"models.go", "resolver.go", "schema.resolvers.go", "server/server.go"} {
		assert.FileExists(t, filepath.Join("demo/generated", file))
	}
}

func TestInitDefaultName(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, execute(t, "init"))
	assert.FileExists(t, "my-mcp-server/mcpgen.yaml")
}

func TestInitErrors(t *testing.T) {
	t.Run("too many arguments", func(t *testing.T) {
		require.Error(t, execute(t, "init", "a", "b"))
	})

	t.Run("name is a file", func(t *testing.T) {
		t.Chdir(t.TempDir())
		require.NoError(t, os.WriteFile("demo", nil, 0o644))
		require.ErrorContains(t, execute(t, "init", "demo"), "failed to create project directory")
	})

	for _, file := range []string{"mcpgen.yaml", "schema.yaml"} {
		t.Run(file+" is a directory", func(t *testing.T) {
			t.Chdir(t.TempDir())
			require.NoError(t, os.MkdirAll(filepath.Join("demo", file), 0o755))
			require.ErrorContains(t, execute(t, "init", "demo"), "failed to write")
		})
	}
}

func TestGenerateFallsBackToYML(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, execute(t, "init", "."))
	require.NoError(t, os.Rename("mcpgen.yaml", "mcpgen.yml"))

	require.NoError(t, execute(t, "generate"))
	assert.FileExists(t, "generated/models.go")
}

func TestGenerateErrors(t *testing.T) {
	t.Run("missing config", func(t *testing.T) {
		t.Chdir(t.TempDir())
		require.ErrorContains(t, execute(t, "generate"), "failed to load configuration")
	})

	t.Run("generation failure", func(t *testing.T) {
		t.Chdir(t.TempDir())
		require.NoError(t, execute(t, "init", "."))
		require.NoError(t, os.WriteFile("generated", nil, 0o644))
		require.ErrorContains(t, execute(t, "generate"), "code generation failed")
	})
}

func TestVersion(t *testing.T) {
	require.NoError(t, execute(t, "version"))
}

func TestCurrentVersion(t *testing.T) {
	assert.NotEmpty(t, currentVersion())

	version = "1.2.3"

	t.Cleanup(func() { version = "" })
	assert.Equal(t, "1.2.3", currentVersion())
}
