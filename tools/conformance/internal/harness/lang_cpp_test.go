package harness

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCPPRunnerRegistrationAndLanguage(t *testing.T) {
	t.Parallel()

	runner := NewCPPRunner()
	if runner.Language() != "cpp" {
		t.Fatalf("cpp runner language = %q, want %q", runner.Language(), "cpp")
	}

	reg := NewRegistry(runner)
	if !reg.Has("cpp") {
		t.Fatalf("expected cpp to be registered in harness registry: %v", reg.Languages())
	}
}

func TestParseVersionMajor(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"33.5.0", 33, true},
		{"37.0", 37, true},
		{"3.21.12", 3, true},
		{"", 0, false},
		{"abc", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseVersionMajor(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("parseVersionMajor(%q) = (%d, %t), want (%d, %t)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestWriteCPPExecutorWrapper(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	outDir := filepath.Join(repoRoot, ".tmp", "conformance-cpp")
	if err := os.MkdirAll(filepath.Join(repoRoot, ".tmp", "bin"), DirPerm); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}

	nativeBin, err := writeCPPExecutorWrapper(repoRoot, outDir, true)
	if err != nil {
		t.Fatalf("writeCPPExecutorWrapper(native): %v", err)
	}
	rawNative, err := os.ReadFile(nativeBin)
	if err != nil {
		t.Fatalf("read native wrapper: %v", err)
	}
	if !strings.Contains(string(rawNative), "conformance_executor_cpp") || strings.Contains(string(rawNative), "docker run") {
		t.Fatalf("unexpected native wrapper:\n%s", string(rawNative))
	}

	dockerBin, err := writeCPPExecutorWrapper(repoRoot, outDir, false)
	if err != nil {
		t.Fatalf("writeCPPExecutorWrapper(docker): %v", err)
	}
	rawDocker, err := os.ReadFile(dockerBin)
	if err != nil {
		t.Fatalf("read docker wrapper: %v", err)
	}
	if !strings.Contains(string(rawDocker), "docker run --rm -i") || !strings.Contains(string(rawDocker), cppDockerImage) {
		t.Fatalf("unexpected docker wrapper:\n%s", string(rawDocker))
	}
}

func TestCPPDockerUserArgsFor(t *testing.T) {
	t.Parallel()

	if got := cppDockerUserArgsFor("linux", 1001, 1001); !slices.Equal(got, []string{"-u", "1001:1001", "-e", "HOME=/tmp"}) {
		t.Fatalf("linux non-root user args = %v", got)
	}
	if got := cppDockerUserArgsFor("linux", 0, 0); got != nil {
		t.Fatalf("linux root user args = %v, want nil", got)
	}
	if got := cppDockerUserArgsFor("darwin", 501, 20); got != nil {
		t.Fatalf("darwin user args = %v, want nil", got)
	}
}

// TestRunCPPConformance builds and executes the official bufbuild/protovalidate
// conformance suite for C++20 when RUN_CPP_CONFORMANCE=1 is set.
func TestRunCPPConformance(t *testing.T) {
	t.Parallel()

	if strings.TrimSpace(os.Getenv("RUN_CPP_CONFORMANCE")) == "" {
		t.Skip("set RUN_CPP_CONFORMANCE=1 to execute full C++20 conformance suite")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	pvDir := filepath.Join(repoRoot, ".tmp", "protovalidate")
	conformanceBin := filepath.Join(repoRoot, ".tmp", "bin", "protovalidate-conformance")
	expectedFailures := filepath.Join(repoRoot, "tools", "conformance", "expected_failures.yaml")
	outDir := filepath.Join(repoRoot, ".tmp", "conformance-cpp")

	reg := NewRegistry(NewCPPRunner())
	execBin, buildErr := reg.Build(context.Background(), Config{
		Lang:     "cpp",
		PVDir:    pvDir,
		OutDir:   outDir,
		RepoRoot: repoRoot,
	})
	if buildErr != nil {
		t.Fatalf("build cpp conformance executor: %v", buildErr)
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
	t.Logf("cpp conformance output:\n%s", string(out))
	if runErr != nil {
		t.Fatalf("cpp conformance failed: %v", runErr)
	}
}
