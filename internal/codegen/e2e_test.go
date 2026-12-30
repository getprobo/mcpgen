package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/mod/modfile"

	"go.probo.inc/mcpgen/internal/config"
)

// TestGeneratedServer generates a server in a temporary module, then compiles
// it and runs testdata/e2e/server_test.go.txt against it.
func TestGeneratedServer(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles a generated module")
	}

	repoRoot, err := filepath.Abs("../..")
	require.NoError(t, err)
	dir := t.TempDir()

	write := func(name string, content []byte) {
		t.Helper()

		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, content, 0o644))
	}
	read := func(path string) []byte {
		t.Helper()

		content, err := os.ReadFile(path)
		require.NoError(t, err)

		return content
	}

	// Reuse this module's dependency versions so that nothing is downloaded.
	mod, err := modfile.Parse("go.mod", read(filepath.Join(repoRoot, "go.mod")), nil)
	require.NoError(t, err)
	require.NoError(t, mod.AddModuleStmt("example.com/e2e"))
	require.NoError(t, mod.AddRequire("go.probo.inc/mcpgen", "v0.0.0"))
	require.NoError(t, mod.AddReplace("go.probo.inc/mcpgen", "", repoRoot, ""))
	modContent, err := mod.Format()
	require.NoError(t, err)

	write("go.mod", modContent)
	write("go.sum", read(filepath.Join(repoRoot, "go.sum")))
	write("schema.yaml", read("testdata/e2e/schema.yaml"))
	write("generated/server_test.go", read("testdata/e2e/server_test.go.txt"))
	write("files/files.go", []byte("package files\n\ntype FileInput struct {\n\tID string `json:\"id\"`\n\tMIMEType string `json:\"mimeType\"`\n\tSize int64 `json:\"size\"`\n}\n"))
	write("mcpgen.yaml", []byte("model: {package: types, filename: types/types.go}\n"))

	// The second pass takes the incremental resolver path.
	for range 2 {
		cfg, spec, err := config.Load(filepath.Join(dir, "mcpgen.yaml"))
		require.NoError(t, err)
		require.NoError(t, New(cfg, spec).Generate())
	}

	cmd := exec.Command("go", "test", "-mod=mod", "./...")
	cmd.Dir = dir

	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
