package margotest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	// StrictWorkspaceChecksEnv forces missing sibling repositories/paths or CLI tools
	// to fail tests instead of skipping when set to "1".
	StrictWorkspaceChecksEnv = "MARGO_STRICT_WORKSPACE_CHECKS"

	// WorkspaceRootEnv optionally overrides the multi-repo workspace root used to locate
	// sibling repositories (e.g. "sandbox", "specification"). When unset, the parent
	// directory of the Symphony repository root is used.
	WorkspaceRootEnv = "MARGO_WORKSPACE_ROOT"
)

// apiRoot returns the absolute path to the symphony/api directory, resolved via runtime.Caller
// so it does not depend on the current working directory or repository folder name.
func apiRoot(t testing.TB) string {
	t.Helper()
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("margotest: runtime.Caller failed")
	}
	// internal/margotest/workspace.go -> internal -> api
	return filepath.Clean(filepath.Join(filepath.Dir(currentFile), "..", ".."))
}

// repoRoot returns the absolute path to the symphony repository root (parent of api/).
func repoRoot(t testing.TB) string {
	t.Helper()
	return filepath.Dir(apiRoot(t))
}

// ManagersTestdataPath returns an intra-symphony path under
// api/pkg/apis/v1alpha1/managers/margo/testdata.
func ManagersTestdataPath(t testing.TB, relParts ...string) string {
	t.Helper()
	parts := append([]string{apiRoot(t), "pkg", "apis", "v1alpha1", "managers", "margo", "testdata"}, relParts...)
	return filepath.Join(parts...)
}

// VendorsTestdataPath returns an intra-symphony path under
// api/pkg/apis/v1alpha1/vendors/margo/testdata.
func VendorsTestdataPath(t testing.TB, relParts ...string) string {
	t.Helper()
	parts := append([]string{apiRoot(t), "pkg", "apis", "v1alpha1", "vendors", "margo", "testdata"}, relParts...)
	return filepath.Join(parts...)
}

// workspaceRoot returns the parent multi-repo workspace directory where optional sibling
// repositories (specification, sandbox) live.
func workspaceRoot(t testing.TB) string {
	t.Helper()
	if override := strings.TrimSpace(os.Getenv(WorkspaceRootEnv)); override != "" {
		return filepath.Clean(override)
	}
	return filepath.Dir(repoRoot(t))
}

// RequireSiblingPath resolves a path relative to the parent multi-repo workspace directory.
// If the path does not exist:
//   - when MARGO_STRICT_WORKSPACE_CHECKS=1, the test fails loudly via t.Fatalf
//   - otherwise, the test skips cleanly via t.Skipf with an explanatory message
func RequireSiblingPath(t testing.TB, relParts ...string) string {
	t.Helper()
	parts := append([]string{workspaceRoot(t)}, relParts...)
	path := filepath.Join(parts...)
	if _, err := os.Stat(path); err != nil {
		if os.Getenv(StrictWorkspaceChecksEnv) == "1" {
			t.Fatalf("strict workspace check failed: required sibling path %s not accessible (%v)", path, err)
		}
		t.Skipf("skipping cross-repo check: sibling path %s not found (set %s=1 to fail instead of skipping)", path, StrictWorkspaceChecksEnv)
	}
	return path
}

// RequireCommand verifies that cmd is executable on PATH and returns its resolved path.
// If the command is not found:
//   - when MARGO_STRICT_WORKSPACE_CHECKS=1, the test fails loudly via t.Fatalf
//   - otherwise, the test skips cleanly via t.Skipf with an explanatory message
func RequireCommand(t testing.TB, cmd string) string {
	t.Helper()
	resolved, err := exec.LookPath(cmd)
	if err != nil {
		if os.Getenv(StrictWorkspaceChecksEnv) == "1" {
			t.Fatalf("strict workspace check failed: required command %q not found on PATH (%v)", cmd, err)
		}
		t.Skipf("skipping check: required command %q not found on PATH (%v) (set %s=1 to fail instead of skipping)", cmd, err, StrictWorkspaceChecksEnv)
	}
	return resolved
}
