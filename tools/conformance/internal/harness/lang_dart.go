package harness

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/dart"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	dartLangName            = "dart"
	dartValidateProtoRel    = "buf/validate/validate.proto"
	dartDescriptorProtoRel  = "google/protobuf/descriptor.proto"
	dartPubCacheRelDir      = ".tmp/dart-tools/pub-cache"
	dartRuntimeRelativePath = "runtime/dart"
	dartConformancePkgName  = "easyvalidate_conformance_dart"
	dartRuntimeModePackage  = "package"
	dartQuoteOverhead       = 2
)

var (
	errDartProtocIncludeNotFound = errors.New("protoc include dir containing google/protobuf/descriptor.proto not found")
	errDartValidateProtoMissing  = errors.New("buf/validate/validate.proto not found in FileDescriptorSet")
)

//go:embed executor_runtime_dart.dart.tmpl
var dartExecutorRuntimeCode string

type dartMsgEntry struct {
	FullName  string
	PbAlias   string
	ValAlias  string
	ClassName string
}

type dartFileImport struct {
	Alias      string
	ImportPath string
}

// DartRunner builds the Dart protovalidate conformance executor.
type DartRunner struct{}

// NewDartRunner constructs a new Dart conformance runner.
func NewDartRunner() *DartRunner {
	return &DartRunner{}
}

// Language implements Runner.
func (*DartRunner) Language() string {
	return dartLangName
}

// Build compiles conformance protos with protoc-gen-dart and EasyValidate's Dart
// renderer, resolves dependencies with dart pub get, and compiles a native AOT
// executor binary at .tmp/bin/conformance-executor-dart.
func (*DartRunner) Build(ctx context.Context, cfg Config) (string, error) {
	protocGenDart, pubCacheDir, err := ensureDartTools(ctx, cfg.RepoRoot)
	if err != nil {
		return "", err
	}
	protocIncludeDir, err := findDartProtocIncludeDir()
	if err != nil {
		return "", err
	}

	libDir := filepath.Join(cfg.OutDir, "lib")
	fds, compiled, err := generateDartConformanceSources(ctx, cfg, protocGenDart, protocIncludeDir, libDir)
	if err != nil {
		return "", err
	}

	err = renderDartConformanceValidators(cfg, libDir, fds, compiled)
	if err != nil {
		return "", err
	}

	validateFdpB64, err := encodeDartValidateFdp(fds)
	if err != nil {
		return "", err
	}

	entries, imports := collectDartMessageEntries(compiled.Files)
	err = writeDartConformanceProject(cfg, entries, imports, compiled.CompileErrors, validateFdpB64)
	if err != nil {
		return "", err
	}

	err = runDartWithPubCache(ctx, pubCacheDir, cfg.OutDir, "pub", "get")
	if err != nil {
		return "", err
	}

	execBin := ExecutorBinPath(cfg.RepoRoot, dartLangName)
	err = os.MkdirAll(filepath.Dir(execBin), DirPerm)
	if err != nil {
		return "", fmt.Errorf("create executor bin dir %q: %w", filepath.Dir(execBin), err)
	}
	err = runDartWithPubCache(ctx, pubCacheDir, cfg.OutDir, "compile", "exe", "bin/executor.dart", "-o", execBin)
	if err != nil {
		return "", err
	}

	fmt.Fprintf(os.Stderr, "genconformance(dart): registered %d messages (%d compile-time error messages), built %s\n",
		len(entries), len(compiled.CompileErrors), execBin)

	return execBin, nil
}

func ensureDartTools(ctx context.Context, repoRoot string) (string, string, error) {
	pubCacheDir := filepath.Join(repoRoot, dartPubCacheRelDir)
	protocGenDart := filepath.Join(pubCacheDir, "bin", "protoc-gen-dart")
	if fileExists(protocGenDart) {
		return protocGenDart, pubCacheDir, nil
	}

	err := os.MkdirAll(pubCacheDir, DirPerm)
	if err != nil {
		return "", "", fmt.Errorf("create dart pub-cache dir %q: %w", pubCacheDir, err)
	}
	err = runDartWithPubCache(ctx, pubCacheDir, repoRoot, "pub", "global", "activate", "protoc_plugin")
	if err != nil {
		return "", "", err
	}

	return protocGenDart, pubCacheDir, nil
}

func findDartProtocIncludeDir() (string, error) {
	protocPath, err := exec.LookPath("protoc")
	if err == nil {
		resolved, rErr := filepath.EvalSymlinks(protocPath)
		if rErr == nil {
			protocPath = resolved
		}
		cand := filepath.Join(filepath.Dir(protocPath), "..", "include")
		if fileExists(filepath.Join(cand, dartDescriptorProtoRel)) {
			return cand, nil
		}
	}
	for _, cand := range []string{"/opt/homebrew/include", "/usr/local/include", "/usr/include"} {
		if fileExists(filepath.Join(cand, dartDescriptorProtoRel)) {
			return cand, nil
		}
	}

	return "", errDartProtocIncludeNotFound
}

func runDartWithPubCache(ctx context.Context, pubCacheDir, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "dart", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PUB_CACHE="+pubCacheDir)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("%w: dart %v: %w", ErrCommandFailed, args, err)
	}

	return nil
}

func generateDartConformanceSources(
	ctx context.Context,
	cfg Config,
	protocGenDart, protocIncludeDir, libDir string,
) (*descriptorpb.FileDescriptorSet, *CompiledIR, error) {
	err := os.MkdirAll(libDir, DirPerm)
	if err != nil {
		return nil, nil, fmt.Errorf("create dart conformance lib dir %q: %w", libDir, err)
	}

	protocInputs := appendDartUniqueProtos(cfg.AllProtos, dartValidateProtoRel, dartDescriptorProtoRel)
	fds, err := CompileDescriptors(ctx, DescriptorOptions{
		TestingRoot:  cfg.TestingRoot,
		ValProtoRoot: ValProtoRoot(cfg.RepoRoot),
		OutDir:       cfg.OutDir,
		WorkDir:      cfg.RepoRoot,
		AllProtos:    protocInputs,
		ExtraProtocArgs: []string{
			"-I", protocIncludeDir,
			"--plugin=protoc-gen-dart=" + protocGenDart,
			"--dart_out=" + libDir,
		},
	})
	if err != nil {
		return nil, nil, err
	}

	compiled, err := ExtractAndCompileIR(cfg.CaseProtos, fds)
	if err != nil {
		return nil, nil, err
	}

	return fds, compiled, nil
}

func appendDartUniqueProtos(paths []string, extras ...string) []string {
	out := make([]string, 0, len(paths)+len(extras))
	out = append(out, paths...)
	for _, extra := range extras {
		if !slices.Contains(out, extra) {
			out = append(out, extra)
		}
	}

	return out
}

func renderDartConformanceValidators(
	cfg Config,
	libDir string,
	fds *descriptorpb.FileDescriptorSet,
	compiled *CompiledIR,
) error {
	params := []string{"lang=" + dartLangName, "runtime=" + dartRuntimeModePackage}
	plugin, parsedOpts, err := NewProtogenPlugin(cfg.CaseProtos, fds, params)
	if err != nil {
		return err
	}

	err = dart.NewRenderer().Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: compiled.FilesByPath,
	}, compiled.Files)
	if err != nil {
		return fmt.Errorf("render dart conformance validators: %w", err)
	}

	return WriteGeneratedFiles(libDir, plugin.Response())
}

func encodeDartValidateFdp(fds *descriptorpb.FileDescriptorSet) (string, error) {
	for _, fdp := range fds.GetFile() {
		if fdp.GetName() == dartValidateProtoRel {
			raw, err := proto.Marshal(fdp)
			if err != nil {
				return "", fmt.Errorf("marshal validate FileDescriptorProto: %w", err)
			}

			return base64.StdEncoding.EncodeToString(raw), nil
		}
	}

	return "", errDartValidateProtoMissing
}

func collectDartMessageEntries(irFiles []*valir.File) ([]dartMsgEntry, []dartFileImport) {
	var entries []dartMsgEntry
	importAlias := make(map[string]string)
	var imports []dartFileImport

	internImport := func(impPath, prefix string) string {
		if alias, ok := importAlias[impPath]; ok {
			return alias
		}
		alias := fmt.Sprintf("%s%d", prefix, len(imports)+1)
		importAlias[impPath] = alias
		imports = append(imports, dartFileImport{Alias: alias, ImportPath: impPath})

		return alias
	}

	for _, fileIR := range irFiles {
		if fileIR.Descriptor == nil {
			continue
		}
		classes := dart.FileClassNames(fileIR.Descriptor)
		base := strings.TrimSuffix(fileIR.Path, ".proto")
		pbImp := "package:" + dartConformancePkgName + "/" + base + ".pb.dart"
		valImp := "package:" + dartConformancePkgName + "/" + base + ".validate.dart"

		var walk func(msgs []*valir.Message)
		walk = func(msgs []*valir.Message) {
			for _, msg := range msgs {
				cls := classes[msg.FullName]
				pbAlias := internImport(pbImp, "pb")
				valAlias := internImport(valImp, "val")
				entries = append(entries, dartMsgEntry{
					FullName:  msg.FullName,
					PbAlias:   pbAlias,
					ValAlias:  valAlias,
					ClassName: cls,
				})
				walk(msg.Nested)
			}
		}
		walk(fileIR.Messages)
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].FullName < entries[j].FullName })

	return entries, imports
}

func writeDartConformanceProject(
	cfg Config,
	entries []dartMsgEntry,
	imports []dartFileImport,
	compileErrors map[string]string,
	validateFdpB64 string,
) error {
	runtimePath := filepath.Join(cfg.RepoRoot, dartRuntimeRelativePath)
	pubspec := fmt.Sprintf(`name: %s
description: EasyValidate Dart protovalidate conformance executor.
publish_to: none

environment:
  sdk: '>=3.5.0 <4.0.0'

dependencies:
  easyvalidate_runtime:
    path: %s
  fixnum: ^1.1.0
  protobuf: '>=3.1.0 <7.0.0'
`, dartConformancePkgName, runtimePath)

	err := os.WriteFile(filepath.Join(cfg.OutDir, "pubspec.yaml"), []byte(pubspec), FilePerm)
	if err != nil {
		return fmt.Errorf("write dart conformance pubspec.yaml: %w", err)
	}

	return writeDartExecutorSource(cfg.OutDir, entries, imports, compileErrors, validateFdpB64)
}

const dartExecutorHeader = `// Code generated by genconformance. DO NOT EDIT.
// ignore_for_file: unused_import, camel_case_types

import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:easyvalidate_runtime/easyvalidate_runtime.dart' as _ev;
import 'package:fixnum/fixnum.dart' as $fixnum;
import 'package:easyvalidate_conformance_dart/buf/validate/conformance/harness/harness.pb.dart'
    as _harness;
import 'package:easyvalidate_conformance_dart/buf/validate/validate.pb.dart'
    as _valpb;
import 'package:easyvalidate_conformance_dart/google/protobuf/descriptor.pb.dart'
    as _desc;
`

func writeDartExecutorSource(
	outDir string,
	entries []dartMsgEntry,
	imports []dartFileImport,
	compileErrors map[string]string,
	validateFdpB64 string,
) error {
	binDir := filepath.Join(outDir, "bin")
	err := os.MkdirAll(binDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create dart conformance bin dir %q: %w", binDir, err)
	}

	errKeys := make([]string, 0, len(compileErrors))
	for key := range compileErrors {
		errKeys = append(errKeys, key)
	}
	sort.Strings(errKeys)

	var buf bytes.Buffer
	buf.WriteString(dartExecutorHeader)
	for _, imp := range imports {
		fmt.Fprintf(&buf, "import %s as %s;\n", quoteDartLiteral(imp.ImportPath), imp.Alias)
	}
	buf.WriteString("\nclass _CaseEntry {\n")
	buf.WriteString("  const _CaseEntry({required this.create, required this.validate});\n")
	buf.WriteString("  final Object Function(List<int> bytes) create;\n")
	buf.WriteString("  final void Function(Object msg) validate;\n")
	buf.WriteString("}\n\n")

	fmt.Fprintf(&buf, "const String _validateFdpBase64 = %s;\n\n", quoteDartLiteral(validateFdpB64))

	buf.WriteString("final Map<String, _CaseEntry> _caseRegistry = <String, _CaseEntry>{\n")
	for _, ent := range entries {
		fmt.Fprintf(&buf, "  %s: _CaseEntry(\n", quoteDartLiteral(ent.FullName))
		fmt.Fprintf(&buf, "    create: (bytes) => %s.%s.fromBuffer(bytes),\n", ent.PbAlias, ent.ClassName)
		fmt.Fprintf(&buf, "    validate: (m) => %s.%sValidation(m as %s.%s).validateAll(),\n",
			ent.ValAlias, ent.ClassName, ent.PbAlias, ent.ClassName)
		buf.WriteString("  ),\n")
	}
	buf.WriteString("};\n\n")

	buf.WriteString("const Map<String, String> _compileErrors = <String, String>{\n")
	for _, key := range errKeys {
		fmt.Fprintf(&buf, "  %s: %s,\n", quoteDartLiteral(key), quoteDartLiteral(compileErrors[key]))
	}
	buf.WriteString("};\n\n")
	buf.WriteString(dartExecutorRuntimeCode)

	execPath := filepath.Join(binDir, "executor.dart")
	err = os.WriteFile(execPath, buf.Bytes(), FilePerm)
	if err != nil {
		return fmt.Errorf("write dart executor %q: %w", execPath, err)
	}

	return nil
}

func quoteDartLiteral(val string) string {
	var buf strings.Builder
	buf.Grow(len(val) + dartQuoteOverhead)
	buf.WriteByte('"')
	for _, ch := range val {
		switch ch {
		case '\\':
			buf.WriteString(`\\`)
		case '"':
			buf.WriteString(`\"`)
		case '$':
			buf.WriteString(`\$`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			buf.WriteRune(ch)
		}
	}
	buf.WriteByte('"')

	return buf.String()
}
