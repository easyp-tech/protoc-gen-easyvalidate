package harness

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestJVMRunnersRegistrationAndLanguage(t *testing.T) {
	t.Parallel()

	javaRunner := NewJavaRunner()
	kotlinRunner := NewKotlinRunner()
	if javaRunner.Language() != "java" {
		t.Fatalf("java runner language = %q, want %q", javaRunner.Language(), "java")
	}
	if kotlinRunner.Language() != "kotlin" {
		t.Fatalf("kotlin runner language = %q, want %q", kotlinRunner.Language(), "kotlin")
	}

	reg := NewRegistry(javaRunner, kotlinRunner)
	if !reg.Has("java") || !reg.Has("kotlin") || !reg.Has("kt") {
		t.Fatalf("expected java, kotlin, kt to be registered in harness registry: %v", reg.Languages())
	}
}

func TestWriteJVMExecutorWrapper(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	outDir := filepath.Join(repoRoot, ".tmp", "conformance-java")
	if err := os.MkdirAll(filepath.Join(repoRoot, ".tmp", "bin"), DirPerm); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}

	execPath, err := writeJVMExecutorWrapper(repoRoot, outDir, "java")
	if err != nil {
		t.Fatalf("writeJVMExecutorWrapper: %v", err)
	}
	raw, err := os.ReadFile(execPath)
	if err != nil {
		t.Fatalf("read wrapper: %v", err)
	}
	content := string(raw)
	if !strings.Contains(content, "java -version") || !strings.Contains(content, "docker run --rm -i") {
		t.Fatalf("wrapper should support native java with docker fallback, got:\n%s", content)
	}
}

// TestRunJVMConformance builds and executes the official bufbuild/protovalidate conformance suite
// for Java and/or Kotlin when RUN_JVM_CONFORMANCE is set (e.g. "java", "kotlin", or "all").
func TestRunJVMConformance(t *testing.T) {
	t.Parallel()

	mode := strings.ToLower(strings.TrimSpace(os.Getenv("RUN_JVM_CONFORMANCE")))
	if mode == "" {
		t.Skip("set RUN_JVM_CONFORMANCE=java|kotlin|all to execute full JVM conformance suite")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	pvDir := filepath.Join(repoRoot, ".tmp", "protovalidate")
	conformanceBin := filepath.Join(repoRoot, ".tmp", "bin", "protovalidate-conformance")
	expectedFailures := filepath.Join(repoRoot, "tools", "conformance", "expected_failures.yaml")

	reg := NewRegistry(NewJavaRunner(), NewKotlinRunner())
	langs := []string{"java", "kotlin"}
	if mode == "java" || mode == "kotlin" {
		langs = []string{mode}
	}

	for _, lang := range langs {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()

			outDir := filepath.Join(repoRoot, ".tmp", "conformance-"+lang)
			execBin, buildErr := reg.Build(context.Background(), Config{
				Lang:     lang,
				PVDir:    pvDir,
				OutDir:   outDir,
				RepoRoot: repoRoot,
			})
			if buildErr != nil {
				t.Fatalf("build %s conformance executor: %v", lang, buildErr)
			}

			reportPath := filepath.Join(repoRoot, ".tmp", "conformance-"+lang, "report.json")
			cmd := exec.CommandContext(
				context.Background(),
				conformanceBin,
				"--strict_error",
				"--expected_failures="+expectedFailures,
				"--report_json="+reportPath,
				execBin,
			)
			out, runErr := cmd.CombinedOutput()
			t.Logf("%s conformance output:\n%s", lang, string(out))
			if runErr != nil {
				t.Fatalf("%s conformance failed: %v", lang, runErr)
			}
		})
	}
}
