package harness

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCSharpRunnerRegistrationAndLanguage(t *testing.T) {
	t.Parallel()

	runner := NewCSharpRunner()
	if runner.Language() != "csharp" {
		t.Fatalf("csharp runner language = %q, want %q", runner.Language(), "csharp")
	}

	reg := NewRegistry(runner)
	if !reg.Has("csharp") || !reg.Has("cs") {
		t.Fatalf("expected csharp and cs to be registered in harness registry: %v", reg.Languages())
	}
}

func TestWriteCSharpExecutorWrapper(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	outDir := filepath.Join(repoRoot, ".tmp", "conformance-csharp")
	if err := os.MkdirAll(filepath.Join(repoRoot, ".tmp", "bin"), DirPerm); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}

	execPath, err := writeCSharpExecutorWrapper(repoRoot, outDir)
	if err != nil {
		t.Fatalf("writeCSharpExecutorWrapper: %v", err)
	}
	raw, err := os.ReadFile(execPath)
	if err != nil {
		t.Fatalf("read wrapper: %v", err)
	}
	content := string(raw)
	if !strings.Contains(content, "dotnet --version") || !strings.Contains(content, "docker run --rm -i") {
		t.Fatalf("wrapper should support native dotnet with docker fallback, got:\n%s", content)
	}
}

// TestRunCSharpConformance builds and executes the official bufbuild/protovalidate conformance suite
// for C# when RUN_CSHARP_CONFORMANCE=1 is set.
func TestRunCSharpConformance(t *testing.T) {
	t.Parallel()

	if strings.TrimSpace(os.Getenv("RUN_CSHARP_CONFORMANCE")) == "" {
		t.Skip("set RUN_CSHARP_CONFORMANCE=1 to execute full C# conformance suite")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	pvDir := filepath.Join(repoRoot, ".tmp", "protovalidate")
	conformanceBin := filepath.Join(repoRoot, ".tmp", "bin", "protovalidate-conformance")
	expectedFailures := filepath.Join(repoRoot, "tools", "conformance", "expected_failures.yaml")
	outDir := filepath.Join(repoRoot, ".tmp", "conformance-csharp")

	reg := NewRegistry(NewCSharpRunner())
	execBin, buildErr := reg.Build(context.Background(), Config{
		Lang:     "csharp",
		PVDir:    pvDir,
		OutDir:   outDir,
		RepoRoot: repoRoot,
	})
	if buildErr != nil {
		t.Fatalf("build csharp conformance executor: %v", buildErr)
	}

	reportPath := filepath.Join(outDir, "report.json")
	cmd := exec.CommandContext(
		context.Background(),
		conformanceBin,
		"--strict_error",
		"--expected_failures="+expectedFailures,
		"--report_json="+reportPath,
		execBin,
	)
	out, runErr := cmd.CombinedOutput()
	t.Logf("csharp conformance output:\n%s", string(out))
	if runErr != nil {
		t.Fatalf("csharp conformance failed: %v", runErr)
	}
}
