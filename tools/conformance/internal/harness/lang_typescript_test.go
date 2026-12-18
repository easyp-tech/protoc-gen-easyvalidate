package harness_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/easyp-tech/protoc-gen-easyvalidate/tools/conformance/internal/harness"
)

func TestTypeScriptRunnerMetadata(t *testing.T) {
	t.Parallel()

	runner := harness.NewTypeScriptRunner()
	if runner == nil {
		t.Fatal("NewTypeScriptRunner() returned nil")
	}
	if got := runner.Language(); got != "typescript" {
		t.Fatalf("Language() = %q, want %q", got, "typescript")
	}
	if got := harness.NormalizeLang("ts"); got != "typescript" {
		t.Fatalf("NormalizeLang(\"ts\") = %q, want %q", got, "typescript")
	}
	binPath := harness.ExecutorBinPath("/repo", "ts")
	wantBin := filepath.Join("/repo", ".tmp", "bin", "conformance-executor-typescript")
	if binPath != wantBin {
		t.Fatalf("ExecutorBinPath = %q, want %q", binPath, wantBin)
	}
}

func TestTypeScriptRunnerBuildConformance(t *testing.T) {
	t.Parallel()

	if os.Getenv("EASYVALIDATE_RUN_TS_CONFORMANCE") != "1" {
		t.Skip("set EASYVALIDATE_RUN_TS_CONFORMANCE=1 to build TypeScript conformance executor")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	pvDir := filepath.Join(repoRoot, ".tmp", "protovalidate")
	testingRoot := filepath.Join(pvDir, "proto", "protovalidate-testing")
	outDir := filepath.Join(repoRoot, ".tmp", "conformance-typescript")

	err = harness.PrepareOutDir(outDir)
	if err != nil {
		t.Fatalf("PrepareOutDir: %v", err)
	}

	caseProtos, allProtos, err := harness.DiscoverConformanceProtos(testingRoot)
	if err != nil {
		t.Fatalf("DiscoverConformanceProtos: %v", err)
	}

	runner := harness.NewTypeScriptRunner()
	execBin, err := runner.Build(context.Background(), harness.Config{
		Lang:        "typescript",
		PVDir:       pvDir,
		OutDir:      outDir,
		RepoRoot:    repoRoot,
		TestingRoot: testingRoot,
		CaseProtos:  caseProtos,
		AllProtos:   allProtos,
	})
	if err != nil {
		t.Fatalf("TypeScriptRunner.Build: %v", err)
	}
	if _, statErr := os.Stat(execBin); statErr != nil {
		t.Fatalf("executor binary %q not found: %v", execBin, statErr)
	}
}
