package harness_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/tools/conformance/internal/harness"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

type stubRunner struct {
	lang    string
	built   bool
	lastCfg harness.Config
	outBin  string
	err     error
}

func (s *stubRunner) Language() string { return s.lang }

func (s *stubRunner) Build(_ context.Context, cfg harness.Config) (string, error) {
	s.built = true
	s.lastCfg = cfg
	if s.err != nil {
		return "", s.err
	}
	if s.outBin != "" {
		return s.outBin, nil
	}

	return harness.ExecutorBinPath(cfg.RepoRoot, cfg.Lang), nil
}

func TestNormalizeLang(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want string
	}{
		{in: "", want: "go"},
		{in: "go", want: "go"},
		{in: "  GO  ", want: "go"},
		{in: "golang", want: "go"},
		{in: "py", want: "python"},
		{in: "python", want: "python"},
		{in: "ts", want: "typescript"},
		{in: "TypeScript", want: "typescript"},
		{in: "kt", want: "kotlin"},
		{in: "rs", want: "rust"},
		{in: "cs", want: "csharp"},
		{in: "swift", want: "swift"},
		{in: "cpp", want: "cpp"},
	}

	for _, tc := range cases {
		got := harness.NormalizeLang(tc.in)
		if got != tc.want {
			t.Errorf("NormalizeLang(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestExecutorBinPath(t *testing.T) {
	t.Parallel()

	root := "/repo"
	if got, want := harness.ExecutorBinPath(root, "go"), filepath.Join(root, ".tmp", "bin", "conformance-executor"); got != want {
		t.Errorf("go bin path = %q, want %q", got, want)
	}
	if got, want := harness.ExecutorBinPath(root, ""), filepath.Join(root, ".tmp", "bin", "conformance-executor"); got != want {
		t.Errorf("empty lang bin path = %q, want %q", got, want)
	}
	if got, want := harness.ExecutorBinPath(root, "python"), filepath.Join(root, ".tmp", "bin", "conformance-executor-python"); got != want {
		t.Errorf("python bin path = %q, want %q", got, want)
	}
	if got, want := harness.ExecutorBinPath(root, "ts"), filepath.Join(root, ".tmp", "bin", "conformance-executor-typescript"); got != want {
		t.Errorf("ts alias bin path = %q, want %q", got, want)
	}
}

func TestDiscoverConformanceProtos(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeFile(t, filepath.Join(root, "buf", "validate", "conformance", "cases", "numbers.proto"), "syntax = \"proto3\";\n")
	writeFile(t, filepath.Join(root, "buf", "validate", "conformance", "cases", "sub", "bool.proto"), "syntax = \"proto3\";\n")
	writeFile(t, filepath.Join(root, "buf", "validate", "conformance", "cases", "README.md"), "ignored\n")
	writeFile(t, filepath.Join(root, "buf", "validate", "conformance", "harness", "harness.proto"), "syntax = \"proto3\";\n")

	caseProtos, allProtos, err := harness.DiscoverConformanceProtos(root)
	if err != nil {
		t.Fatalf("DiscoverConformanceProtos unexpected error: %v", err)
	}

	wantCases := []string{
		"buf/validate/conformance/cases/numbers.proto",
		"buf/validate/conformance/cases/sub/bool.proto",
	}
	if !reflect.DeepEqual(caseProtos, wantCases) {
		t.Errorf("caseProtos = %v, want %v", caseProtos, wantCases)
	}

	wantAll := []string{
		"buf/validate/conformance/cases/numbers.proto",
		"buf/validate/conformance/cases/sub/bool.proto",
		"buf/validate/conformance/harness/harness.proto",
	}
	if !reflect.DeepEqual(allProtos, wantAll) {
		t.Errorf("allProtos = %v, want %v", allProtos, wantAll)
	}
}

func TestDiscoverConformanceProtosEmpty(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "buf", "validate", "conformance", "cases"), harness.DirPerm); err != nil {
		t.Fatalf("mkdir cases: %v", err)
	}

	_, _, err := harness.DiscoverConformanceProtos(root)
	if !errors.Is(err, harness.ErrNoConformanceProtos) {
		t.Fatalf("expected ErrNoConformanceProtos, got: %v", err)
	}
}

func TestCollectAndPropagateCompileErrorsAndSanitize(t *testing.T) {
	t.Parallel()

	child := &valir.Message{
		Name:          "BadChild",
		FullName:      "pkg.BadChild",
		HasValidation: true,
		Fields:        []*valir.Field{{Name: "x"}},
		CEL:           []*valir.CELRule{{ID: "r1"}},
	}
	parent := &valir.Message{
		Name:          "Parent",
		FullName:      "pkg.Parent",
		HasValidation: true,
		Fields: []*valir.Field{
			{Name: "child", MessageName: "pkg.BadChild"},
		},
	}
	ignoredParent := &valir.Message{
		Name:          "IgnoredParent",
		FullName:      "pkg.IgnoredParent",
		HasValidation: true,
		Fields: []*valir.Field{
			{
				Name:        "child",
				MessageName: "pkg.BadChild",
				Rules:       &valir.FieldRules{Ignore: valir.IgnoreAlways},
			},
		},
	}
	grandparent := &valir.Message{
		Name:          "GrandParent",
		FullName:      "pkg.GrandParent",
		HasValidation: true,
		Fields: []*valir.Field{
			{Name: "parent", MessageName: "pkg.Parent"},
		},
	}

	irFiles := []*valir.File{
		{
			Path:     "test.proto",
			Messages: []*valir.Message{child, parent, ignoredParent, grandparent},
		},
	}
	diags := []valir.Diagnostic{
		{
			Severity: valir.SeverityWarning,
			File:     "test.proto",
			Message:  "IgnoredParent",
			Detail:   "just a warning",
		},
		{
			Severity: valir.SeverityError,
			File:     "test.proto",
			Message:  "BadChild",
			Detail:   "bad cel expression",
		},
	}

	compileErrors := harness.CollectAndPropagateCompileErrors(irFiles, diags)
	for _, fullName := range []string{"pkg.BadChild", "pkg.Parent", "pkg.GrandParent"} {
		if _, ok := compileErrors[fullName]; !ok {
			t.Errorf("expected compile error for %s, got map: %v", fullName, compileErrors)
		}
	}
	if _, ok := compileErrors["pkg.IgnoredParent"]; ok {
		t.Errorf("did not expect compile error for IgnoredParent with IgnoreAlways")
	}

	harness.SanitizeBrokenMessages(irFiles, compileErrors)
	if child.HasValidation || len(child.Fields) != 0 || len(child.CEL) != 0 {
		t.Errorf("BadChild was not sanitized: %+v", child)
	}
	if parent.HasValidation || len(parent.Fields) != 0 {
		t.Errorf("Parent was not sanitized: %+v", parent)
	}
	if !ignoredParent.HasValidation || len(ignoredParent.Fields) != 1 {
		t.Errorf("IgnoredParent should remain intact: %+v", ignoredParent)
	}
}

func TestRegistryDispatchAndUnsupported(t *testing.T) {
	t.Parallel()

	defaultReg := harness.DefaultRegistry()
	wantDefaultLangs := []string{"cpp", "csharp", "dart", "go", "java", "kotlin", "python", "rust", "swift", "typescript"}
	if got := defaultReg.Languages(); !reflect.DeepEqual(got, wantDefaultLangs) {
		t.Fatalf("DefaultRegistry().Languages() = %v, want %v", got, wantDefaultLangs)
	}
	for _, lang := range []string{"", "go", "python", "py", "typescript", "ts", "java", "kotlin", "kt", "swift", "dart", "rust", "rs", "csharp", "cs", "cpp"} {
		if !defaultReg.Has(lang) {
			t.Errorf("DefaultRegistry().Has(%q) = false, want true", lang)
		}
	}
	if defaultReg.Has("cobol") {
		t.Errorf("DefaultRegistry().Has(cobol) = true, want false")
	}

	root := t.TempDir()
	testingRoot := filepath.Join(root, "pv", "proto", "protovalidate-testing")
	writeFile(t, filepath.Join(testingRoot, "buf", "validate", "conformance", "cases", "a.proto"), "syntax = \"proto3\";\n")
	writeFile(t, filepath.Join(testingRoot, "buf", "validate", "conformance", "harness", "harness.proto"), "syntax = \"proto3\";\n")

	pyRunner := &stubRunner{lang: "python"}
	reg := harness.NewRegistry(harness.NewGoRunner(), pyRunner)
	if got, want := reg.Languages(), []string{"go", "python"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Languages() = %v, want %v", got, want)
	}

	outDir := filepath.Join(root, "out")
	execBin, err := reg.Build(context.Background(), harness.Config{
		Lang:     "py",
		PVDir:    filepath.Join(root, "pv"),
		OutDir:   outDir,
		RepoRoot: root,
	})
	if err != nil {
		t.Fatalf("Build(py) unexpected error: %v", err)
	}
	if !pyRunner.built {
		t.Fatalf("expected python stub runner to be invoked")
	}
	if pyRunner.lastCfg.Lang != "python" {
		t.Errorf("runner received lang=%q, want python", pyRunner.lastCfg.Lang)
	}
	if wantBin := filepath.Join(root, ".tmp", "bin", "conformance-executor-python"); execBin != wantBin {
		t.Errorf("execBin = %q, want %q", execBin, wantBin)
	}
	if len(pyRunner.lastCfg.CaseProtos) != 1 || len(pyRunner.lastCfg.AllProtos) != 2 {
		t.Errorf("unexpected discovered protos: cases=%v all=%v", pyRunner.lastCfg.CaseProtos, pyRunner.lastCfg.AllProtos)
	}

	_, err = reg.Build(context.Background(), harness.Config{
		Lang:     "cobol",
		OutDir:   outDir,
		RepoRoot: root,
	})
	if !errors.Is(err, harness.ErrUnsupportedLanguage) {
		t.Fatalf("expected ErrUnsupportedLanguage, got: %v", err)
	}
}

func TestExtractAndCompileIRNilFDS(t *testing.T) {
	t.Parallel()

	_, err := harness.ExtractAndCompileIR(nil, nil)
	if !errors.Is(err, harness.ErrNilFileDescriptorSet) {
		t.Fatalf("expected ErrNilFileDescriptorSet, got: %v", err)
	}

	_, err = harness.ExtractAndCompileIR([]string{"missing.proto"}, &descriptorpb.FileDescriptorSet{})
	if !errors.Is(err, harness.ErrMissingCaseProto) {
		t.Fatalf("expected ErrMissingCaseProto, got: %v", err)
	}
}

func TestWriteGeneratedFiles(t *testing.T) {
	t.Parallel()

	outDir := t.TempDir()
	err := harness.WriteGeneratedFiles(outDir, &pluginpb.CodeGeneratorResponse{
		File: []*pluginpb.CodeGeneratorResponse_File{
			{
				Name:    new("nested/dir/test.validate.go"),
				Content: new("package test\n"),
			},
		},
	})
	if err != nil {
		t.Fatalf("WriteGeneratedFiles unexpected error: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(outDir, "nested", "dir", "test.validate.go"))
	if err != nil {
		t.Fatalf("read written file: %v", err)
	}
	if string(got) != "package test\n" {
		t.Errorf("written content = %q, want %q", string(got), "package test\n")
	}

	err = harness.WriteGeneratedFiles(outDir, &pluginpb.CodeGeneratorResponse{
		Error: new("boom"),
	})
	if !errors.Is(err, harness.ErrProtogenResponse) {
		t.Fatalf("expected ErrProtogenResponse, got: %v", err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), harness.DirPerm); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), harness.FilePerm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
