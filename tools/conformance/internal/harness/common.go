// Package harness provides language-agnostic orchestration for building
// bufbuild/protovalidate conformance executors across target languages.
package harness

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/celcompiler"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	// DirPerm is the directory permission used for generated conformance outputs.
	DirPerm = 0o750
	// FilePerm is the file permission used for generated conformance files.
	FilePerm = 0o600
	// DefaultLang is the default target language for conformance execution.
	DefaultLang = "go"
)

var (
	// ErrNoConformanceProtos indicates no case .proto files were discovered under testingRoot.
	ErrNoConformanceProtos = errors.New("no conformance case protos found")
	// ErrUnsupportedLanguage indicates no conformance runner is registered for the target language.
	ErrUnsupportedLanguage = errors.New("unsupported conformance language")
	// ErrProtogenResponse indicates protogen returned an error in CodeGeneratorResponse.
	ErrProtogenResponse = errors.New("protogen renderer error")
	// ErrCommandFailed indicates an external build or protoc command exited with an error.
	ErrCommandFailed = errors.New("command failed")
	// ErrNilFileDescriptorSet indicates a nil FileDescriptorSet was supplied.
	ErrNilFileDescriptorSet = errors.New("nil file descriptor set")
	// ErrMissingCaseProto indicates a requested case proto was absent from the FileDescriptorSet.
	ErrMissingCaseProto = errors.New("case proto not found in file descriptor set")
	// ErrEmptyOutDir indicates an empty output directory was supplied.
	ErrEmptyOutDir = errors.New("empty output directory")
)

// Config holds the paths and discovered proto inputs for building a conformance executor.
type Config struct {
	Lang        string
	PVDir       string
	OutDir      string
	RepoRoot    string
	ProtocGenGo string
	TestingRoot string
	CaseProtos  []string
	AllProtos   []string
}

// Runner builds a language-specific protovalidate conformance executor binary or wrapper.
type Runner interface {
	Language() string
	Build(ctx context.Context, cfg Config) (executorBin string, err error)
}

// DescriptorOptions configures protoc descriptor-set compilation.
type DescriptorOptions struct {
	TestingRoot     string
	ValProtoRoot    string
	OutDir          string
	WorkDir         string
	AllProtos       []string
	ExtraProtocArgs []string
}

// CompiledIR holds the extracted, AOT-compiled, and sanitized validation IR
// together with propagated per-message compile-time errors.
type CompiledIR struct {
	Files         []*valir.File
	CompileErrors map[string]string
	Diagnostics   []valir.Diagnostic
	FilesByPath   map[string]protoreflect.FileDescriptor
}

// NormalizeLang canonicalizes target language names and short aliases.
func NormalizeLang(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "", "go", "golang":
		return DefaultLang
	case "py", "python":
		return "python"
	case "ts", "typescript":
		return "typescript"
	case "kt", "kotlin":
		return "kotlin"
	case "rs", "rust":
		return "rust"
	case "cs", "csharp":
		return "csharp"
	default:
		return strings.ToLower(strings.TrimSpace(lang))
	}
}

// ValProtoRoot returns the repository directory containing bundled validation protos.
func ValProtoRoot(repoRoot string) string {
	return filepath.Join(repoRoot, "proto")
}

// ExecutorBinPath returns the canonical conformance executor path for the given language.
// Go uses .tmp/bin/conformance-executor to preserve compatibility with make conformance;
// all other languages use .tmp/bin/conformance-executor-<lang>.
func ExecutorBinPath(repoRoot, lang string) string {
	normalized := NormalizeLang(lang)
	binName := "conformance-executor"
	if normalized != DefaultLang {
		binName = "conformance-executor-" + normalized
	}

	return filepath.Join(repoRoot, ".tmp", "bin", binName)
}

// PrepareOutDir removes any previous contents of outDir and recreates it cleanly.
func PrepareOutDir(outDir string) error {
	if strings.TrimSpace(outDir) == "" {
		return ErrEmptyOutDir
	}
	err := os.RemoveAll(outDir)
	if err != nil {
		return fmt.Errorf("clean output dir %q: %w", outDir, err)
	}
	err = os.MkdirAll(outDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create output dir %q: %w", outDir, err)
	}

	return nil
}

// DiscoverConformanceProtos walks testingRoot to collect sorted conformance case .proto paths
// along with allProtos (caseProtos plus the conformance harness proto).
func DiscoverConformanceProtos(testingRoot string) ([]string, []string, error) {
	casesDir := filepath.Join(testingRoot, "buf", "validate", "conformance", "cases")
	harnessProto := filepath.Join(testingRoot, "buf", "validate", "conformance", "harness", "harness.proto")

	var caseProtos []string
	walkErr := filepath.WalkDir(casesDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".proto") {
			rel, relErr := filepath.Rel(testingRoot, path)
			if relErr != nil {
				return fmt.Errorf("relative case proto path: %w", relErr)
			}
			caseProtos = append(caseProtos, filepath.ToSlash(rel))
		}

		return nil
	})
	if walkErr != nil {
		return nil, nil, fmt.Errorf("walk conformance cases %q: %w", casesDir, walkErr)
	}

	sort.Strings(caseProtos)
	if len(caseProtos) == 0 {
		return nil, nil, fmt.Errorf("%w under %s", ErrNoConformanceProtos, casesDir)
	}

	harnessRel, err := filepath.Rel(testingRoot, harnessProto)
	if err != nil {
		return nil, nil, fmt.Errorf("relative harness proto path: %w", err)
	}
	allProtos := make([]string, 0, len(caseProtos)+1)
	allProtos = append(allProtos, caseProtos...)
	allProtos = append(allProtos, filepath.ToSlash(harnessRel))

	return caseProtos, allProtos, nil
}

// CompileDescriptors invokes protoc to emit fds.binpb and returns the parsed FileDescriptorSet.
// Language runners can supply ExtraProtocArgs to generate native protobuf bindings in the same pass.
func CompileDescriptors(ctx context.Context, opts DescriptorOptions) (*descriptorpb.FileDescriptorSet, error) {
	fdsPath := filepath.Join(opts.OutDir, "fds.binpb")
	baseArgs := []string{
		"-I", opts.TestingRoot,
		"-I", opts.ValProtoRoot,
		"--include_imports",
		"--descriptor_set_out=" + fdsPath,
	}
	protocArgs := make([]string, 0, len(baseArgs)+len(opts.ExtraProtocArgs)+len(opts.AllProtos))
	protocArgs = append(protocArgs, baseArgs...)
	protocArgs = append(protocArgs, opts.ExtraProtocArgs...)
	protocArgs = append(protocArgs, opts.AllProtos...)

	workDir := opts.WorkDir
	if workDir == "" {
		workDir = opts.OutDir
	}
	err := RunCmd(ctx, "protoc", protocArgs, workDir)
	if err != nil {
		return nil, err
	}

	fdsBytes, err := os.ReadFile(fdsPath)
	if err != nil {
		return nil, fmt.Errorf("read file descriptor set %q: %w", fdsPath, err)
	}

	var fds descriptorpb.FileDescriptorSet
	err = proto.Unmarshal(fdsBytes, &fds)
	if err != nil {
		return nil, fmt.Errorf("unmarshal file descriptor set %q: %w", fdsPath, err)
	}

	return &fds, nil
}

// ExtractAndCompileIR builds descriptors from fds, runs valir extraction and AOT CEL compilation
// for caseProtos, propagates compile-time errors to parent messages, and sanitizes broken messages.
func ExtractAndCompileIR(caseProtos []string, fds *descriptorpb.FileDescriptorSet) (*CompiledIR, error) {
	if fds == nil {
		return nil, ErrNilFileDescriptorSet
	}

	allFDs, targetFDs, filesByPath, err := resolveFileDescriptors(caseProtos, fds)
	if err != nil {
		return nil, err
	}

	// Run real valir extraction + semantic analysis (unique_codes=off since buf conformance cases
	// do not define val.v1 custom codes).
	irFiles, diags := valir.ExtractFiles(targetFDs, valir.ExtractOptions{
		UniqueCodes: valir.UniqueCodesOff,
	}, allFDs...)

	// Run real AOT CEL compiler.
	celComp, err := celcompiler.NewFromDescriptors(allFDs)
	if err != nil {
		return nil, fmt.Errorf("init cel compiler: %w", err)
	}
	for _, fileIR := range irFiles {
		diags = append(diags, celComp.CompileFile(fileIR)...)
	}

	compileErrors := CollectAndPropagateCompileErrors(irFiles, diags)
	SanitizeBrokenMessages(irFiles, compileErrors)

	return &CompiledIR{
		Files:         irFiles,
		CompileErrors: compileErrors,
		Diagnostics:   diags,
		FilesByPath:   filesByPath,
	}, nil
}

func resolveFileDescriptors(
	caseProtos []string,
	fds *descriptorpb.FileDescriptorSet,
) ([]protoreflect.FileDescriptor, []protoreflect.FileDescriptor, map[string]protoreflect.FileDescriptor, error) {
	regFiles, err := protodesc.NewFiles(fds)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("build descriptor registry: %w", err)
	}

	protoFiles := fds.GetFile()
	allFDs := make([]protoreflect.FileDescriptor, 0, len(protoFiles))
	filesByPath := make(map[string]protoreflect.FileDescriptor, len(protoFiles))
	caseSet := make(map[string]bool, len(caseProtos))
	for _, path := range caseProtos {
		caseSet[path] = true
	}

	targetFDs := make([]protoreflect.FileDescriptor, 0, len(caseProtos))
	for _, fdp := range protoFiles {
		name := fdp.GetName()
		fd, findErr := regFiles.FindFileByPath(name)
		if findErr != nil {
			return nil, nil, nil, fmt.Errorf("find file descriptor %q: %w", name, findErr)
		}
		allFDs = append(allFDs, fd)
		filesByPath[name] = fd
		if caseSet[name] {
			targetFDs = append(targetFDs, fd)
		}
	}

	for _, path := range caseProtos {
		if _, ok := filesByPath[path]; !ok {
			return nil, nil, nil, fmt.Errorf("%w: %q", ErrMissingCaseProto, path)
		}
	}

	return allFDs, targetFDs, filesByPath, nil
}

// CollectAndPropagateCompileErrors maps error diagnostics to message full names and
// transitively propagates compile errors from child field message types to parents.
func CollectAndPropagateCompileErrors(irFiles []*valir.File, diags []valir.Diagnostic) map[string]string {
	msgByKey, msgByFull := indexIRMessages(irFiles)
	compileErrors := make(map[string]string)
	for _, diag := range diags {
		if diag.Severity != valir.SeverityError {
			continue
		}
		if msg, ok := msgByKey[diag.File+"::"+diag.Message]; ok {
			if _, exists := compileErrors[msg.FullName]; !exists {
				compileErrors[msg.FullName] = diag.Error()
			}
		}
	}
	propagateChildCompileErrors(msgByFull, compileErrors)

	return compileErrors
}

func indexIRMessages(irFiles []*valir.File) (map[string]*valir.Message, map[string]*valir.Message) {
	msgByKey := make(map[string]*valir.Message)
	msgByFull := make(map[string]*valir.Message)
	var indexMsg func(filePath string, msg *valir.Message)
	indexMsg = func(filePath string, msg *valir.Message) {
		msgByKey[filePath+"::"+msg.Name] = msg
		msgByFull[msg.FullName] = msg
		for _, nested := range msg.Nested {
			indexMsg(filePath, nested)
		}
	}
	for _, fileIR := range irFiles {
		for _, msg := range fileIR.Messages {
			indexMsg(fileIR.Path, msg)
		}
	}

	return msgByKey, msgByFull
}

func propagateChildCompileErrors(msgByFull map[string]*valir.Message, compileErrors map[string]string) {
	for changed := true; changed; {
		changed = false
		for _, msg := range msgByFull {
			if _, broken := compileErrors[msg.FullName]; broken {
				continue
			}
			if reason := findBrokenChildField(msg, compileErrors); reason != "" {
				compileErrors[msg.FullName] = reason
				changed = true
			}
		}
	}
}

func findBrokenChildField(msg *valir.Message, compileErrors map[string]string) string {
	for _, fld := range msg.Fields {
		if fld.Rules != nil && fld.Rules.Ignore == valir.IgnoreAlways {
			continue
		}
		if fld.MessageName == "" {
			continue
		}
		if childErr, bad := compileErrors[fld.MessageName]; bad {
			return fmt.Sprintf("field %s references invalid message %s: %s", fld.Name, fld.MessageName, childErr)
		}
	}

	return ""
}

// SanitizeBrokenMessages clears validation rules on messages recorded in compileErrors
// so downstream renderers emit compiling code for all remaining valid messages.
func SanitizeBrokenMessages(irFiles []*valir.File, compileErrors map[string]string) {
	var sanitizeMsg func(msg *valir.Message)
	sanitizeMsg = func(msg *valir.Message) {
		if _, bad := compileErrors[msg.FullName]; bad {
			msg.HasValidation = false
			msg.Fields = nil
			msg.Oneofs = nil
			msg.MessageOneofs = nil
			msg.CEL = nil
			msg.NestedRules = nil
		}
		for _, nested := range msg.Nested {
			sanitizeMsg(nested)
		}
	}
	for _, fileIR := range irFiles {
		for _, msg := range fileIR.Messages {
			sanitizeMsg(msg)
		}
	}
}

// NewProtogenPlugin constructs a protogen.Plugin and parsed codegen.Options from fds and params.
// It clones fds internally before synthesizing fallback go_package options so the caller's fds is untouched.
func NewProtogenPlugin(
	caseProtos []string,
	fds *descriptorpb.FileDescriptorSet,
	params []string,
) (*protogen.Plugin, codegen.Options, error) {
	if fds == nil {
		return nil, codegen.Options{}, ErrNilFileDescriptorSet
	}

	cloned := proto.CloneOf(fds)
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: caseProtos,
		ProtoFile:      cloned.GetFile(),
		Parameter:      new(strings.Join(params, ",")),
	}
	opts, err := codegen.ParseOptions(req.GetParameter())
	if err != nil {
		return nil, codegen.Options{}, fmt.Errorf("parse codegen options: %w", err)
	}
	codegen.PrepareRequestForProtogen(req, opts)

	optParser := codegen.NewOptionsParser()
	plugin, err := (protogen.Options{ParamFunc: optParser.Set}).New(req)
	if err != nil {
		return nil, codegen.Options{}, fmt.Errorf("init protogen plugin: %w", err)
	}
	parsedOpts, err := optParser.Options()
	if err != nil {
		return nil, codegen.Options{}, fmt.Errorf("finalize codegen options: %w", err)
	}

	return plugin, parsedOpts, nil
}

// WriteGeneratedFiles writes every generated file in a CodeGeneratorResponse under outDir.
func WriteGeneratedFiles(outDir string, resp *pluginpb.CodeGeneratorResponse) error {
	if resp.Error != nil {
		return fmt.Errorf("%w: %s", ErrProtogenResponse, resp.GetError())
	}
	for _, genFile := range resp.GetFile() {
		dst := filepath.Join(outDir, genFile.GetName())
		err := os.MkdirAll(filepath.Dir(dst), DirPerm)
		if err != nil {
			return fmt.Errorf("create dir for %q: %w", dst, err)
		}
		err = os.WriteFile(dst, []byte(genFile.GetContent()), FilePerm)
		if err != nil {
			return fmt.Errorf("write generated file %q: %w", dst, err)
		}
	}

	return nil
}

// RunCmd executes an external command in dir, streaming stdout and stderr to the current process.
func RunCmd(ctx context.Context, name string, args []string, dir string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("%w: %s %v: %w", ErrCommandFailed, name, args, err)
	}

	return nil
}
