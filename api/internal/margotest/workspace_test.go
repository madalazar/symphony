package margotest

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubTB struct {
	testing.TB
	skipped bool
	failed  bool
	msg     string
}

func (s *stubTB) Helper() {}

func (s *stubTB) Skipf(format string, args ...any) {
	s.skipped = true
	s.msg = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func (s *stubTB) Fatalf(format string, args ...any) {
	s.failed = true
	s.msg = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func runWithStubTB(fn func(tb testing.TB)) *stubTB {
	stub := &stubTB{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(stub)
	}()
	<-done
	return stub
}

func TestIntraSymphonyTestdataPaths(t *testing.T) {
	gotAPIRoot := apiRoot(t)
	assert.FileExists(t, filepath.Join(gotAPIRoot, "go.mod"))

	gotRepoRoot := repoRoot(t)
	assert.Equal(t, filepath.Dir(gotAPIRoot), gotRepoRoot)

	mgrFixture := ManagersTestdataPath(t, "rt-benchmark-experiment-margo.yaml")
	assert.FileExists(t, mgrFixture)

	vendorFixture := VendorsTestdataPath(t, "canonical-device-capabilities.json")
	assert.FileExists(t, vendorFixture)
}

func TestRequireSiblingPath_PresentPathReturnsPath(t *testing.T) {
	wsRoot := t.TempDir()
	target := filepath.Join(wsRoot, "sandbox", "scripts", "easy-cli", "cli-yaml-gen.sh")
	require.NoError(t, os.MkdirAll(filepath.Dir(target), 0755))
	require.NoError(t, os.WriteFile(target, []byte("#!/bin/bash\n"), 0644))

	t.Setenv(WorkspaceRootEnv, wsRoot)
	t.Setenv(StrictWorkspaceChecksEnv, "")

	var got string
	stub := runWithStubTB(func(tb testing.TB) {
		got = RequireSiblingPath(tb, "sandbox", "scripts", "easy-cli", "cli-yaml-gen.sh")
	})

	assert.False(t, stub.skipped, "present sibling path must not skip")
	assert.False(t, stub.failed, "present sibling path must not fail")
	assert.Equal(t, target, got)
}

func TestRequireSiblingPath_AbsentPathDefaultSkips(t *testing.T) {
	wsRoot := t.TempDir()
	t.Setenv(WorkspaceRootEnv, wsRoot)
	t.Setenv(StrictWorkspaceChecksEnv, "")

	continued := false
	stub := runWithStubTB(func(tb testing.TB) {
		RequireSiblingPath(tb, "specification", "missing-spec.yaml")
		continued = true
	})

	assert.True(t, stub.skipped, "absent sibling path must skip by default")
	assert.False(t, stub.failed, "absent sibling path must not fail by default")
	assert.False(t, continued, "execution must stop after Skipf")
	assert.Contains(t, stub.msg, StrictWorkspaceChecksEnv)
	assert.Contains(t, stub.msg, "missing-spec.yaml")
}

func TestRequireSiblingPath_AbsentPathStrictFails(t *testing.T) {
	wsRoot := t.TempDir()
	t.Setenv(WorkspaceRootEnv, wsRoot)
	t.Setenv(StrictWorkspaceChecksEnv, "1")

	continued := false
	stub := runWithStubTB(func(tb testing.TB) {
		RequireSiblingPath(tb, "sandbox", "standard", "snapshot.spec.yaml")
		continued = true
	})

	assert.True(t, stub.failed, "absent sibling path must fail loudly when strict mode is enabled")
	assert.False(t, stub.skipped, "absent sibling path must not skip when strict mode is enabled")
	assert.False(t, continued, "execution must stop after Fatalf")
	assert.Contains(t, stub.msg, "snapshot.spec.yaml")
}

func TestRequireCommand_PresentReturnsPath(t *testing.T) {
	binDir := t.TempDir()
	toolPath := filepath.Join(binDir, "fake-margo-tool")
	require.NoError(t, os.WriteFile(toolPath, []byte("#!/bin/sh\nexit 0\n"), 0755))

	t.Setenv("PATH", binDir)
	t.Setenv(StrictWorkspaceChecksEnv, "")

	var got string
	stub := runWithStubTB(func(tb testing.TB) {
		got = RequireCommand(tb, "fake-margo-tool")
	})

	assert.False(t, stub.skipped, "present command must not skip")
	assert.False(t, stub.failed, "present command must not fail")
	assert.Equal(t, toolPath, got)
}

func TestRequireCommand_MissingDefaultSkips(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(StrictWorkspaceChecksEnv, "")

	continued := false
	stub := runWithStubTB(func(tb testing.TB) {
		RequireCommand(tb, "nonexistent-margo-cli-tool")
		continued = true
	})

	assert.True(t, stub.skipped, "missing command must skip by default")
	assert.False(t, stub.failed, "missing command must not fail by default")
	assert.False(t, continued, "execution must stop after Skipf")
	assert.Contains(t, stub.msg, StrictWorkspaceChecksEnv)
	assert.Contains(t, stub.msg, "nonexistent-margo-cli-tool")
}

func TestRequireCommand_MissingStrictFails(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(StrictWorkspaceChecksEnv, "1")

	continued := false
	stub := runWithStubTB(func(tb testing.TB) {
		RequireCommand(tb, "nonexistent-margo-cli-tool")
		continued = true
	})

	assert.True(t, stub.failed, "missing command must fail loudly when strict mode is enabled")
	assert.False(t, stub.skipped, "missing command must not skip when strict mode is enabled")
	assert.False(t, continued, "execution must stop after Fatalf")
	assert.Contains(t, stub.msg, "nonexistent-margo-cli-tool")
}
