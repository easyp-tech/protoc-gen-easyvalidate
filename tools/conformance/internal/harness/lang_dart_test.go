package harness_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/easyp-tech/protoc-gen-easyvalidate/tools/conformance/internal/harness"
)

func TestDartRunnerMetadata(t *testing.T) {
	t.Parallel()

	runner := harness.NewDartRunner()
	if runner == nil {
		t.Fatal("NewDartRunner() returned nil")
	}
	if got := runner.Language(); got != "dart" {
		t.Fatalf("Language() = %q, want %q", got, "dart")
	}
	if got := harness.NormalizeLang("dart"); got != "dart" {
		t.Fatalf("NormalizeLang(\"dart\") = %q, want %q", got, "dart")
	}
	binPath := harness.ExecutorBinPath("/repo", "dart")
	wantBin := filepath.Join("/repo", ".tmp", "bin", "conformance-executor-dart")
	if binPath != wantBin {
		t.Fatalf("ExecutorBinPath = %q, want %q", binPath, wantBin)
	}
}

func TestDartRunnerBuildConformance(t *testing.T) {
	t.Parallel()

	if os.Getenv("EASYVALIDATE_RUN_DART_CONFORMANCE") != "1" {
		t.Skip("set EASYVALIDATE_RUN_DART_CONFORMANCE=1 to build Dart conformance executor")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	pvDir := filepath.Join(repoRoot, ".tmp", "protovalidate")
	testingRoot := filepath.Join(pvDir, "proto", "protovalidate-testing")
	outDir := filepath.Join(repoRoot, ".tmp", "conformance-dart")

	err = harness.PrepareOutDir(outDir)
	if err != nil {
		t.Fatalf("PrepareOutDir: %v", err)
	}

	caseProtos, allProtos, err := harness.DiscoverConformanceProtos(testingRoot)
	if err != nil {
		t.Fatalf("DiscoverConformanceProtos: %v", err)
	}

	runner := harness.NewDartRunner()
	execBin, err := runner.Build(context.Background(), harness.Config{
		Lang:        "dart",
		PVDir:       pvDir,
		OutDir:      outDir,
		RepoRoot:    repoRoot,
		TestingRoot: testingRoot,
		CaseProtos:  caseProtos,
		AllProtos:   allProtos,
	})
	if err != nil {
		t.Fatalf("DartRunner.Build: %v", err)
	}
	if _, statErr := os.Stat(execBin); statErr != nil {
		t.Fatalf("executor binary %q not found: %v", execBin, statErr)
	}
}
