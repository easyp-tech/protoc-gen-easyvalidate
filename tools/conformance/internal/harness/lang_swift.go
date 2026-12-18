package harness

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"

	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/swift"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	swiftLangName         = "swift"
	swiftValidateProtoRel = "buf/validate/validate.proto"
	swiftExecPerm         = 0o700
	swiftToolsRelDir      = ".tmp/swift-tools"
	swiftSwitchChunkSize  = 80
	swiftBuildArg         = "build"
)

//go:embed executor_runtime_swift.swift.tmpl
var swiftExecutorRuntimeCode string

type swiftMsgEntry struct {
	FullName  string
	SwiftType string
}

// SwiftRunner builds the native Swift protovalidate conformance executor binary.
type SwiftRunner struct{}

// NewSwiftRunner constructs a new Swift conformance runner.
func NewSwiftRunner() *SwiftRunner {
	return &SwiftRunner{}
}

// Language implements Runner.
func (*SwiftRunner) Language() string {
	return swiftLangName
}

// Build compiles conformance protos with protoc-gen-swift and EasyValidate's Swift
// renderer, writes a SwiftPM executable package linked against the local
// EasyValidateRuntime package, builds the native executable, and installs it at
// .tmp/bin/conformance-executor-swift.
func (*SwiftRunner) Build(ctx context.Context, cfg Config) (string, error) {
	protocGenSwift, err := ensureProtocGenSwift(ctx, cfg.RepoRoot)
	if err != nil {
		return "", err
	}

	sourcesDir := filepath.Join(cfg.OutDir, "Sources", "ConformanceExecutor")
	pbDir := filepath.Join(sourcesDir, "GenPB")
	valDir := filepath.Join(sourcesDir, "GenVal")

	fds, compiled, err := generateSwiftConformanceSources(ctx, cfg, protocGenSwift, pbDir)
	if err != nil {
		return "", err
	}

	err = renderSwiftConformanceValidators(cfg, valDir, fds, compiled)
	if err != nil {
		return "", err
	}

	entries := collectSwiftMessageEntries(compiled.Files)
	err = writeSwiftConformanceProject(cfg, sourcesDir, entries, compiled.CompileErrors)
	if err != nil {
		return "", err
	}

	execBin, err := buildSwiftExecutor(ctx, cfg)
	if err != nil {
		return "", err
	}

	fmt.Fprintf(os.Stderr, "genconformance(swift): registered %d messages (%d compile-time error messages), built %s\n",
		len(entries), len(compiled.CompileErrors), execBin)

	return execBin, nil
}

func ensureProtocGenSwift(ctx context.Context, repoRoot string) (string, error) {
	found, lookErr := exec.LookPath("protoc-gen-swift")
	if lookErr == nil && found != "" {
		return found, nil
	}
	cachedBin := filepath.Join(repoRoot, ".tmp", "bin", "protoc-gen-swift")
	if fileExists(cachedBin) {
		return cachedBin, nil
	}

	return buildProtocGenSwift(ctx, repoRoot, cachedBin)
}

func buildProtocGenSwift(ctx context.Context, repoRoot, cachedBin string) (string, error) {
	toolsDir := filepath.Join(repoRoot, swiftToolsRelDir)
	checkoutDir := filepath.Join(toolsDir, "swift-protobuf")
	err := os.MkdirAll(toolsDir, DirPerm)
	if err != nil {
		return "", fmt.Errorf("create swift-tools dir %q: %w", toolsDir, err)
	}
	if !fileExists(filepath.Join(checkoutDir, "Package.swift")) {
		err = RunCmd(ctx, "git", []string{
			"clone", "--depth", "1", "https://github.com/apple/swift-protobuf.git", checkoutDir,
		}, toolsDir)
		if err != nil {
			return "", err
		}
	}
	err = RunCmd(ctx, "swift", []string{swiftBuildArg, "-c", "release", "--product", "protoc-gen-swift"}, checkoutDir)
	if err != nil {
		return "", err
	}

	return installExecutableFile(filepath.Join(checkoutDir, ".build", "release", "protoc-gen-swift"), cachedBin)
}

func installExecutableFile(srcPath, dstPath string) (string, error) {
	raw, err := os.ReadFile(filepath.Clean(srcPath))
	if err != nil {
		return "", fmt.Errorf("read built binary %q: %w", srcPath, err)
	}
	cleanDst := filepath.Clean(dstPath)
	err = os.MkdirAll(filepath.Dir(cleanDst), DirPerm)
	if err != nil {
		return "", fmt.Errorf("create bin dir for %q: %w", cleanDst, err)
	}
	//nolint:gosec // Conformance helper caches built protoc-gen-swift under repoRoot/.tmp/bin.
	err = os.WriteFile(cleanDst, raw, FilePerm)
	if err != nil {
		return "", fmt.Errorf("write cached binary %q: %w", cleanDst, err)
	}
	//nolint:gosec // Cached protoc plugin binary must be executable by the owner.
	err = os.Chmod(cleanDst, swiftExecPerm)
	if err != nil {
		return "", fmt.Errorf("chmod cached binary %q: %w", cleanDst, err)
	}

	return cleanDst, nil
}

func generateSwiftConformanceSources(
	ctx context.Context,
	cfg Config,
	protocGenSwift, pbDir string,
) (*descriptorpb.FileDescriptorSet, *CompiledIR, error) {
	err := os.MkdirAll(pbDir, DirPerm)
	if err != nil {
		return nil, nil, fmt.Errorf("create swift conformance pb dir %q: %w", pbDir, err)
	}

	protocInputs := appendSwiftUniqueProto(cfg.AllProtos, swiftValidateProtoRel)
	fds, err := CompileDescriptors(ctx, DescriptorOptions{
		TestingRoot:  cfg.TestingRoot,
		ValProtoRoot: ValProtoRoot(cfg.RepoRoot),
		OutDir:       cfg.OutDir,
		WorkDir:      cfg.RepoRoot,
		AllProtos:    protocInputs,
		ExtraProtocArgs: []string{
			"--plugin=protoc-gen-swift=" + protocGenSwift,
			"--swift_out=" + pbDir,
			"--swift_opt=Visibility=Public",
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

func appendSwiftUniqueProto(paths []string, extra string) []string {
	if slices.Contains(paths, extra) {
		return paths
	}
	out := make([]string, 0, len(paths)+1)
	out = append(out, paths...)
	out = append(out, extra)

	return out
}

func renderSwiftConformanceValidators(
	cfg Config,
	valDir string,
	fds *descriptorpb.FileDescriptorSet,
	compiled *CompiledIR,
) error {
	params := []string{"lang=swift", "runtime=" + codegen.RuntimePackage.String(), "swift_visibility=public"}
	plugin, parsedOpts, err := NewProtogenPlugin(cfg.CaseProtos, fds, params)
	if err != nil {
		return err
	}

	err = swift.NewRenderer().Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: compiled.FilesByPath,
	}, compiled.Files)
	if err != nil {
		return fmt.Errorf("render swift conformance validators: %w", err)
	}

	return WriteGeneratedFiles(valDir, plugin.Response())
}

func collectSwiftMessageEntries(irFiles []*valir.File) []swiftMsgEntry {
	var entries []swiftMsgEntry
	var walk func(msgs []*valir.Message)
	walk = func(msgs []*valir.Message) {
		for _, msg := range msgs {
			if msg.Descriptor != nil {
				entries = append(entries, swiftMsgEntry{
					FullName:  msg.FullName,
					SwiftType: swift.MessageTypeName(msg.Descriptor),
				})
			}
			walk(msg.Nested)
		}
	}
	for _, fileIR := range irFiles {
		walk(fileIR.Messages)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].FullName < entries[j].FullName })

	return entries
}

func writeSwiftConformanceProject(
	cfg Config,
	sourcesDir string,
	entries []swiftMsgEntry,
	compileErrors map[string]string,
) error {
	pkgSwift := fmt.Sprintf(`// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "ConformanceExecutor",
    platforms: [
        .macOS(.v13),
    ],
    dependencies: [
        .package(path: %s),
        .package(url: "https://github.com/apple/swift-protobuf.git", from: "1.28.0"),
    ],
    targets: [
        .executableTarget(
            name: "ConformanceExecutor",
            dependencies: [
                .product(name: "EasyValidateRuntime", package: "protoc-gen-easyvalidate"),
                .product(name: "SwiftProtobuf", package: "swift-protobuf"),
            ],
            path: "Sources/ConformanceExecutor"
        ),
    ]
)
`, strconv.Quote(cfg.RepoRoot))

	err := os.WriteFile(filepath.Join(cfg.OutDir, "Package.swift"), []byte(pkgSwift), FilePerm)
	if err != nil {
		return fmt.Errorf("write swift conformance Package.swift: %w", err)
	}

	// Copy root Package.resolved when present so SwiftPM resolves swift-protobuf offline from cache.
	rootResolved := filepath.Join(cfg.RepoRoot, "Package.resolved")
	raw, readErr := os.ReadFile(filepath.Clean(rootResolved))
	if readErr == nil {
		//nolint:gosec // Conformance output directory is caller-controlled scratch space.
		_ = os.WriteFile(filepath.Clean(filepath.Join(cfg.OutDir, "Package.resolved")), raw, FilePerm)
	}

	err = writeSwiftDispatchSource(sourcesDir, cfg.OutDir, entries, compileErrors)
	if err != nil {
		return err
	}

	mainPath := filepath.Join(sourcesDir, "main.swift")
	err = os.WriteFile(mainPath, []byte(swiftExecutorRuntimeCode), FilePerm)
	if err != nil {
		return fmt.Errorf("write swift conformance main.swift: %w", err)
	}

	return nil
}

func writeSwiftDispatchSource(
	sourcesDir, outDir string,
	entries []swiftMsgEntry,
	compileErrors map[string]string,
) error {
	errKeys := make([]string, 0, len(compileErrors))
	for key := range compileErrors {
		errKeys = append(errKeys, key)
	}
	sort.Strings(errKeys)

	var buf bytes.Buffer
	buf.WriteString("// Code generated by genconformance. DO NOT EDIT.\n")
	buf.WriteString("import Foundation\n")
	buf.WriteString("import SwiftProtobuf\n")
	buf.WriteString("import EasyValidateRuntime\n\n")
	fmt.Fprintf(&buf, "let baseFDSPath: String = %s\n\n",
		codegen.FormatStringLiteral(filepath.Join(outDir, "fds.binpb"), codegen.LangSwift))

	writeSwiftCompileErrorsFunc(&buf, errKeys, compileErrors)
	writeSwiftCaseDispatchFuncs(&buf, entries)

	dispatchPath := filepath.Join(sourcesDir, "CaseDispatch.swift")
	err := os.WriteFile(dispatchPath, buf.Bytes(), FilePerm)
	if err != nil {
		return fmt.Errorf("write swift conformance CaseDispatch.swift: %w", err)
	}

	return nil
}

func writeSwiftCompileErrorsFunc(buf *bytes.Buffer, errKeys []string, compileErrors map[string]string) {
	buf.WriteString("func lookupCompileError(_ fullName: String) -> String? {\n")
	buf.WriteString("    switch fullName {\n")
	for _, key := range errKeys {
		fmt.Fprintf(buf, "    case %s: return %s\n",
			codegen.FormatStringLiteral(key, codegen.LangSwift),
			codegen.FormatStringLiteral(compileErrors[key], codegen.LangSwift))
	}
	buf.WriteString("    default: return nil\n")
	buf.WriteString("    }\n}\n\n")
}

func writeSwiftCaseDispatchFuncs(buf *bytes.Buffer, entries []swiftMsgEntry) {
	numChunks := 0
	for start := 0; start < len(entries); start += swiftSwitchChunkSize {
		end := min(start+swiftSwitchChunkSize, len(entries))
		chunk := entries[start:end]
		fmt.Fprintf(buf, "private func dispatchCaseChunk%d(_ fullName: String, raw: Data) throws -> Bool {\n", numChunks)
		buf.WriteString("    switch fullName {\n")
		for _, ent := range chunk {
			fmt.Fprintf(buf, "    case %s:\n", codegen.FormatStringLiteral(ent.FullName, codegen.LangSwift))
			fmt.Fprintf(buf, "        try decodeAndValidate(%s.self, raw: raw)\n", ent.SwiftType)
			buf.WriteString("        return true\n")
		}
		buf.WriteString("    default:\n        return false\n    }\n}\n\n")
		numChunks++
	}

	buf.WriteString("func dispatchAndValidateCase(fullName: String, raw: Data) throws -> Bool {\n")
	for idx := range numChunks {
		fmt.Fprintf(buf, "    if try dispatchCaseChunk%d(fullName, raw: raw) { return true }\n", idx)
	}
	buf.WriteString("    return false\n}\n")
}

func buildSwiftExecutor(ctx context.Context, cfg Config) (string, error) {
	err := RunCmd(ctx, "swift", []string{swiftBuildArg, "-Xswiftc", "-warnings-as-errors"}, cfg.OutDir)
	if err != nil {
		return "", err
	}

	execBin := ExecutorBinPath(cfg.RepoRoot, swiftLangName)
	err = os.MkdirAll(filepath.Dir(execBin), DirPerm)
	if err != nil {
		return "", fmt.Errorf("create executor bin dir %q: %w", filepath.Dir(execBin), err)
	}

	builtBin := filepath.Join(cfg.OutDir, ".build", "debug", "ConformanceExecutor")
	script := fmt.Sprintf("#!/usr/bin/env bash\nset -euo pipefail\nexec %s \"$@\"\n", strconv.Quote(builtBin))
	err = os.WriteFile(execBin, []byte(script), FilePerm)
	if err != nil {
		return "", fmt.Errorf("write swift executor wrapper %q: %w", execBin, err)
	}
	//nolint:gosec // Conformance executor wrapper must be executable by the owner.
	err = os.Chmod(execBin, swiftExecPerm)
	if err != nil {
		return "", fmt.Errorf("chmod swift executor wrapper %q: %w", execBin, err)
	}

	return execBin, nil
}
