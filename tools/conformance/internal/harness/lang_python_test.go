package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func TestPythonRunnerMetadata(t *testing.T) {
	t.Parallel()

	runner := NewPythonRunner()
	if got := runner.Language(); got != "python" {
		t.Fatalf("Language() = %q, want %q", got, "python")
	}

	reg := NewRegistry(runner)
	if !reg.Has("python") || !reg.Has("py") {
		t.Fatal("Registry should resolve both python and py aliases")
	}
}

func TestPythonHelpersAndExecutorGeneration(t *testing.T) {
	t.Parallel()

	if got := protoPathToPyModuleBase("buf/validate/conformance/cases/filename-with-dash.proto"); got != "buf.validate.conformance.cases.filename_with_dash" {
		t.Fatalf("protoPathToPyModuleBase = %q", got)
	}

	outer := &valir.Message{Name: "Outer", ProtoName: "Outer", FullName: "pkg.Outer"}
	inner := &valir.Message{Name: "Outer_Inner", ProtoName: "Inner", FullName: "pkg.Outer.Inner", Parent: outer}
	outer.Nested = []*valir.Message{inner}
	entries := collectPythonMessageEntries([]*valir.File{{Path: "pkg/test.proto", Messages: []*valir.Message{outer}}})
	if len(entries) != 2 {
		t.Fatalf("len(entries) = %d, want 2", len(entries))
	}
	if entries[1].QualClass != "Outer.Inner" || entries[1].Pb2Module != "pkg.test_pb2" || entries[1].ValModule != "pkg.test_validate" {
		t.Fatalf("unexpected nested entry: %+v", entries[1])
	}

	tmpDir := t.TempDir()
	err := writePythonExecutorScript(tmpDir, entries, map[string]string{"pkg.Bad": "compile boom"})
	if err != nil {
		t.Fatalf("writePythonExecutorScript: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(tmpDir, "executor.py"))
	if err != nil {
		t.Fatalf("read executor.py: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, `"pkg.Outer.Inner"`) || !strings.Contains(text, `"compile boom"`) {
		t.Fatalf("executor.py missing expected registry or compile error entries")
	}
}

func TestBuildPythonConformanceExecutor(t *testing.T) {
	t.Parallel()

	if os.Getenv("EASYP_BUILD_PYTHON_CONFORMANCE") != "1" {
		t.Skip("set EASYP_BUILD_PYTHON_CONFORMANCE=1 to build Python conformance executor")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	reg := NewRegistry(NewPythonRunner())
	execBin, err := reg.Build(context.Background(), Config{
		Lang:     "python",
		PVDir:    filepath.Join(repoRoot, ".tmp", "protovalidate"),
		OutDir:   filepath.Join(repoRoot, ".tmp", "conformance-python"),
		RepoRoot: repoRoot,
	})
	if err != nil {
		t.Fatalf("Build python conformance executor: %v", err)
	}
	if _, statErr := os.Stat(execBin); statErr != nil {
		t.Fatalf("executor wrapper missing at %s: %v", execBin, statErr)
	}
}
