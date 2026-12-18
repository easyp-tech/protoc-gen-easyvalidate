package harness_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/easyp-tech/protoc-gen-easyvalidate/tools/conformance/internal/harness"
)

func TestSwiftRunnerMetadata(t *testing.T) {
	t.Parallel()

	runner := harness.NewSwiftRunner()
	if runner == nil {
		t.Fatal("NewSwiftRunner() returned nil")
	}
	if got := runner.Language(); got != "swift" {
		t.Fatalf("Language() = %q, want %q", got, "swift")
	}
	if got := harness.NormalizeLang("swift"); got != "swift" {
		t.Fatalf("NormalizeLang(\"swift\") = %q, want %q", got, "swift")
	}
	binPath := harness.ExecutorBinPath("/repo", "swift")
	wantBin := filepath.Join("/repo", ".tmp", "bin", "conformance-executor-swift")
	if binPath != wantBin {
		t.Fatalf("ExecutorBinPath = %q, want %q", binPath, wantBin)
	}
}

func TestSwiftRunnerBuildConformance(t *testing.T) {
	t.Parallel()

	if os.Getenv("EASYVALIDATE_RUN_SWIFT_CONFORMANCE") != "1" {
		t.Skip("set EASYVALIDATE_RUN_SWIFT_CONFORMANCE=1 to build Swift conformance executor")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	pvDir := filepath.Join(repoRoot, ".tmp", "protovalidate")
	testingRoot := filepath.Join(pvDir, "proto", "protovalidate-testing")
	outDir := filepath.Join(repoRoot, ".tmp", "conformance-swift")

	err = harness.PrepareOutDir(outDir)
	if err != nil {
		t.Fatalf("PrepareOutDir: %v", err)
	}

	caseProtos, allProtos, err := harness.DiscoverConformanceProtos(testingRoot)
	if err != nil {
		t.Fatalf("DiscoverConformanceProtos: %v", err)
	}

	runner := harness.NewSwiftRunner()
	execBin, err := runner.Build(context.Background(), harness.Config{
		Lang:        "swift",
		PVDir:       pvDir,
		OutDir:      outDir,
		RepoRoot:    repoRoot,
		TestingRoot: testingRoot,
		CaseProtos:  caseProtos,
		AllProtos:   allProtos,
	})
	if err != nil {
		t.Fatalf("SwiftRunner.Build: %v", err)
	}
	if _, statErr := os.Stat(execBin); statErr != nil {
		t.Fatalf("executor binary %q not found: %v", execBin, statErr)
	}
}
