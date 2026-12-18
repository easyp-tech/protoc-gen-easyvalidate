package harness

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/golang"
)

const goConformanceModule = "github.com/easyp-tech/protoc-gen-easyvalidate/conformancegen"

// ErrMissingProtocGenGo indicates the Go conformance runner was invoked without a protoc-gen-go binary path.
var ErrMissingProtocGenGo = errors.New("missing protoc-gen-go path")

//go:embed executor_runtime_go.go.tmpl
var goExecutorRuntimeCode string

type goMsgEntry struct {
	FullName  string
	PkgAlias  string
	GoType    string
	ImportPkg string
}

// GoRunner builds the Go protovalidate conformance executor binary.
type GoRunner struct{}

// NewGoRunner constructs a new Go conformance runner.
func NewGoRunner() *GoRunner {
	return &GoRunner{}
}

// Language implements Runner.
func (*GoRunner) Language() string {
	return DefaultLang
}

// Build compiles conformance protos with protoc-gen-go and protoc-gen-easyvalidate's Go renderer,
// generates the standalone executor main package, and compiles the conformance-executor binary.
func (*GoRunner) Build(ctx context.Context, cfg Config) (string, error) {
	if strings.TrimSpace(cfg.ProtocGenGo) == "" {
		return "", ErrMissingProtocGenGo
	}

	mOpts := buildGoModuleMappings(cfg.AllProtos)
	fds, err := CompileDescriptors(ctx, DescriptorOptions{
		TestingRoot:  cfg.TestingRoot,
		ValProtoRoot: ValProtoRoot(cfg.RepoRoot),
		OutDir:       cfg.OutDir,
		WorkDir:      cfg.RepoRoot,
		AllProtos:    cfg.AllProtos,
		ExtraProtocArgs: []string{
			"--plugin=protoc-gen-go=" + cfg.ProtocGenGo,
			"--go_out=" + strings.Join(mOpts, ",") + ":" + cfg.OutDir,
		},
	})
	if err != nil {
		return "", err
	}

	compiled, err := ExtractAndCompileIR(cfg.CaseProtos, fds)
	if err != nil {
		return "", err
	}

	plugin, err := renderGoConformanceValidators(cfg, fds, mOpts, compiled)
	if err != nil {
		return "", err
	}

	entries, importsSorted, importAliases := collectGoMessageEntries(plugin)
	err = writeGoExecutorMain(cfg.OutDir, entries, importsSorted, importAliases, compiled.CompileErrors)
	if err != nil {
		return "", err
	}

	execBin, err := compileGoExecutor(ctx, cfg)
	if err != nil {
		return "", err
	}

	fmt.Fprintf(os.Stderr, "genconformance: registered %d messages (%d compile-time error messages), built %s\n",
		len(entries), len(compiled.CompileErrors), execBin)

	return execBin, nil
}

func renderGoConformanceValidators(
	cfg Config,
	fds *descriptorpb.FileDescriptorSet,
	mOpts []string,
	compiled *CompiledIR,
) (*protogen.Plugin, error) {
	plugin, parsedOpts, err := NewProtogenPlugin(cfg.CaseProtos, fds, mOpts)
	if err != nil {
		return nil, err
	}

	err = golang.NewRenderer().Render(codegen.RenderContext{
		Plugin:  plugin,
		Options: parsedOpts,
	}, compiled.Files)
	if err != nil {
		return nil, fmt.Errorf("render go conformance validators: %w", err)
	}

	err = WriteGeneratedFiles(cfg.OutDir, plugin.Response())
	if err != nil {
		return nil, err
	}

	err = writeGoConformanceMod(cfg.OutDir, cfg.RepoRoot)
	if err != nil {
		return nil, err
	}

	return plugin, nil
}

func compileGoExecutor(ctx context.Context, cfg Config) (string, error) {
	execBin := ExecutorBinPath(cfg.RepoRoot, DefaultLang)
	err := RunCmd(ctx, "go", []string{"mod", "tidy"}, cfg.OutDir)
	if err != nil {
		return "", err
	}
	err = RunCmd(ctx, "go", []string{"build", "-o", execBin, "./cmd/executor"}, cfg.OutDir)
	if err != nil {
		return "", err
	}

	return execBin, nil
}

func buildGoModuleMappings(allProtos []string) []string {
	baseOpts := []string{
		"paths=source_relative",
		"Mbuf/validate/validate.proto=github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate",
	}
	mOpts := make([]string, 0, len(baseOpts)+len(allProtos))
	mOpts = append(mOpts, baseOpts...)
	for _, rel := range allProtos {
		dir := filepath.ToSlash(filepath.Dir(rel))
		goPkg := goConformanceModule + "/" + dir
		mOpts = append(mOpts, "M"+rel+"="+goPkg)
	}

	return mOpts
}

func writeGoConformanceMod(outDir, repoRoot string) error {
	goMod := fmt.Sprintf(`module %s

go 1.26.6

require (
	github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime v0.0.0
	github.com/easyp-tech/protoc-gen-easyvalidate/valir v0.0.0
	google.golang.org/protobuf v1.36.12
)

replace (
	github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime => %s
	github.com/easyp-tech/protoc-gen-easyvalidate/valir => %s
)
`, goConformanceModule, filepath.Join(repoRoot, "validateruntime"), filepath.Join(repoRoot, "valir"))

	modPath := filepath.Join(outDir, "go.mod")
	err := os.WriteFile(modPath, []byte(goMod), FilePerm)
	if err != nil {
		return fmt.Errorf("write conformance go.mod %q: %w", modPath, err)
	}

	return nil
}

func collectGoMessageEntries(plugin *protogen.Plugin) ([]goMsgEntry, []string, map[string]string) {
	importAliases := make(map[string]string)
	var importsSorted []string
	var entries []goMsgEntry

	var collectEntries func(pf *protogen.File, msgs []*protogen.Message)
	collectEntries = func(pf *protogen.File, msgs []*protogen.Message) {
		imp := string(pf.GoImportPath)
		for _, pm := range msgs {
			if pm.Desc.IsMapEntry() {
				continue
			}
			alias, ok := importAliases[imp]
			if !ok {
				alias = fmt.Sprintf("casespkg%d", len(importAliases)+1)
				importAliases[imp] = alias
				importsSorted = append(importsSorted, imp)
			}
			entries = append(entries, goMsgEntry{
				FullName:  string(pm.Desc.FullName()),
				PkgAlias:  alias,
				GoType:    pm.GoIdent.GoName,
				ImportPkg: imp,
			})
			collectEntries(pf, pm.Messages)
		}
	}
	for _, pf := range plugin.Files {
		if pf.Generate {
			collectEntries(pf, pf.Messages)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].FullName < entries[j].FullName })
	sort.Strings(importsSorted)

	return entries, importsSorted, importAliases
}

func writeGoExecutorMain(
	outDir string,
	entries []goMsgEntry,
	importsSorted []string,
	importAliases map[string]string,
	compileErrors map[string]string,
) error {
	errKeys := make([]string, 0, len(compileErrors))
	for key := range compileErrors {
		errKeys = append(errKeys, key)
	}
	sort.Strings(errKeys)

	var buf bytes.Buffer
	buf.WriteString("// Code generated by genconformance. DO NOT EDIT.\n")
	buf.WriteString("package main\n\nimport (\n")
	buf.WriteString("\t\"errors\"\n\t\"fmt\"\n\t\"io\"\n\t\"os\"\n\t\"strconv\"\n\t\"strings\"\n\n")
	buf.WriteString("\t\"google.golang.org/protobuf/proto\"\n")
	buf.WriteString("\t\"google.golang.org/protobuf/reflect/protodesc\"\n")
	buf.WriteString("\t\"google.golang.org/protobuf/reflect/protoreflect\"\n")
	buf.WriteString("\t\"google.golang.org/protobuf/reflect/protoregistry\"\n")
	buf.WriteString("\t\"google.golang.org/protobuf/types/descriptorpb\"\n")
	buf.WriteString("\t\"google.golang.org/protobuf/types/dynamicpb\"\n\n")
	buf.WriteString("\t\"github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime\"\n")
	buf.WriteString("\t\"github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate\"\n")
	fmt.Fprintf(&buf, "\tharness %q\n", goConformanceModule+"/buf/validate/conformance/harness")
	for _, imp := range importsSorted {
		fmt.Fprintf(&buf, "\t%s %q\n", importAliases[imp], imp)
	}
	buf.WriteString(")\n\n")

	buf.WriteString("var msgConstructors = map[string]func() proto.Message{\n")
	for _, ent := range entries {
		fmt.Fprintf(&buf, "\t%q: func() proto.Message { return &%s.%s{} },\n", ent.FullName, ent.PkgAlias, ent.GoType)
	}
	buf.WriteString("}\n\n")

	buf.WriteString("var compileErrors = map[string]string{\n")
	for _, key := range errKeys {
		fmt.Fprintf(&buf, "\t%q: %s,\n", key, strconv.Quote(compileErrors[key]))
	}
	buf.WriteString("}\n\n")
	buf.WriteString(goExecutorRuntimeCode)

	execDir := filepath.Join(outDir, "cmd", "executor")
	err := os.MkdirAll(execDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create executor dir %q: %w", execDir, err)
	}
	mainPath := filepath.Join(execDir, "main.go")
	err = os.WriteFile(mainPath, buf.Bytes(), FilePerm)
	if err != nil {
		return fmt.Errorf("write executor main %q: %w", mainPath, err)
	}

	return nil
}
