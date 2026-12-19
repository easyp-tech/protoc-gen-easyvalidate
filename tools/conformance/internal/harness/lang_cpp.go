package harness

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/cpp"
)

const (
	cppDockerImage          = "easyvalidate-cpp-builder:local"
	cppMinProtocMajor       = 27
	cppRegChunkSize         = 40
	cppExecScriptPerm       = 0o700
	cppVersionMinParts      = 1
	cppDockerImageBuildTag  = "easyvalidate-cpp-builder:local"
	cppDockerRMFlag         = "--rm"
	cppDockerRunSubcmd      = "run"
	cppDockerProtocBaseArgs = 15
	cppDockerBuildBaseArgs  = 11
)

const cppBuilderDockerfile = `FROM fedora:45

RUN dnf install -y --setopt=install_weak_deps=False \
    gcc-c++ \
    clang \
    compiler-rt \
    libasan \
    libubsan \
    cmake \
    ninja-build \
    pkgconf-pkg-config \
    protobuf-compiler \
    protobuf-devel \
    re2-devel \
    && dnf clean all

WORKDIR /work
`

//go:embed executor_runtime_cpp.cc.tmpl
var cppExecutorMainSrc string

type cppMsgEntry struct {
	FullName      string
	CPPTypeFQN    string
	ValidatorCall string
	ProtoHeader   string
	ValHeader     string
}

// CPPRunner builds the C++20 protovalidate conformance executor.
type CPPRunner struct{}

// NewCPPRunner constructs a new C++20 conformance runner.
func NewCPPRunner() *CPPRunner {
	return &CPPRunner{}
}

// Language implements Runner.
func (*CPPRunner) Language() string {
	return codegen.LangCPP
}

// Build compiles conformance protos with protoc (--cpp_out) plus easyvalidate's
// C++20 renderer, builds the CMake/Ninja executor binary (auto-detecting a
// compatible native CMake + protobuf + re2 toolchain first and falling back to
// a cached Docker builder image), and writes the executable wrapper.
func (r *CPPRunner) Build(ctx context.Context, cfg Config) (string, error) {
	genDir := filepath.Join(cfg.OutDir, "gen")
	err := os.MkdirAll(genDir, DirPerm)
	if err != nil {
		return "", fmt.Errorf("create cpp gen dir %q: %w", genDir, err)
	}

	useNative := hasNativeCPPToolchain(ctx)
	if !useNative {
		err = ensureCPPDockerImage(ctx, cfg.RepoRoot)
		if err != nil {
			return "", err
		}
	}

	fds, err := compileCPPConformanceProtos(ctx, cfg, genDir, useNative)
	if err != nil {
		return "", err
	}

	compiled, err := ExtractAndCompileIR(cfg.CaseProtos, fds)
	if err != nil {
		return "", err
	}

	err = renderCPPValidators(cfg.CaseProtos, fds, compiled, genDir)
	if err != nil {
		return "", err
	}

	entries := collectCPPMessageEntries(cfg.CaseProtos, compiled.FilesByPath)
	err = writeCPPExecutorProject(cfg, genDir, entries, compiled.CompileErrors, useNative)
	if err != nil {
		return "", err
	}

	err = buildCPPExecutorProject(ctx, cfg.RepoRoot, cfg.OutDir, useNative)
	if err != nil {
		return "", err
	}

	execBin, err := writeCPPExecutorWrapper(cfg.RepoRoot, cfg.OutDir, useNative)
	if err != nil {
		return "", err
	}

	fmt.Fprintf(os.Stderr, "genconformance (cpp): registered %d messages (%d compile-time error messages), built %s (native=%t)\n",
		len(entries), len(compiled.CompileErrors), execBin, useNative)

	return execBin, nil
}

// hasNativeCPPToolchain reports whether a compatible native C++20 toolchain
// (cmake, C++ compiler, protoc >= 27 matching libprotobuf, and re2) is installed.
func hasNativeCPPToolchain(ctx context.Context) bool {
	_, err := exec.LookPath("cmake")
	if err != nil {
		return false
	}
	_, err = exec.LookPath("protoc")
	if err != nil {
		return false
	}
	_, err = exec.LookPath("pkg-config")
	if err != nil {
		return false
	}
	if !hasNativeCPPCompiler() {
		return false
	}

	protocMajor, ok := readProtocMajor(ctx)
	if !ok || protocMajor < cppMinProtocMajor {
		return false
	}
	pbMajor, ok := readPkgConfigMajor(ctx, "protobuf")
	if !ok || pbMajor != protocMajor {
		return false
	}

	return exec.CommandContext(ctx, "pkg-config", "--exists", "re2").Run() == nil
}

func hasNativeCPPCompiler() bool {
	for _, bin := range []string{"g++", "clang++", "c++"} {
		_, err := exec.LookPath(bin)
		if err == nil {
			return true
		}
	}

	return false
}

func readProtocMajor(ctx context.Context) (int, bool) {
	out, err := exec.CommandContext(ctx, "protoc", "--version").Output()
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(strings.TrimSpace(string(out)))
	if len(fields) == 0 {
		return 0, false
	}

	return parseVersionMajor(fields[len(fields)-1])
}

func readPkgConfigMajor(ctx context.Context, pkg string) (int, bool) {
	out, err := exec.CommandContext(ctx, "pkg-config", "--modversion", pkg).Output()
	if err != nil {
		return 0, false
	}

	return parseVersionMajor(strings.TrimSpace(string(out)))
}

func parseVersionMajor(ver string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(ver), ".")
	if len(parts) < cppVersionMinParts {
		return 0, false
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, false
	}

	return major, true
}

func ensureCPPDockerImage(ctx context.Context, repoRoot string) error {
	if exec.CommandContext(ctx, "docker", "image", "inspect", cppDockerImage).Run() == nil {
		return nil
	}

	cacheDir := filepath.Join(repoRoot, ".tmp", "cpp-cache")
	err := os.MkdirAll(cacheDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create cpp docker cache dir %q: %w", cacheDir, err)
	}
	dockerfilePath := filepath.Join(cacheDir, "Dockerfile")
	err = os.WriteFile(dockerfilePath, []byte(cppBuilderDockerfile), FilePerm)
	if err != nil {
		return fmt.Errorf("write cpp builder Dockerfile %q: %w", dockerfilePath, err)
	}

	return RunCmd(ctx, "docker", []string{"build", "-t", cppDockerImageBuildTag, cacheDir}, repoRoot)
}

func compileCPPConformanceProtos(
	ctx context.Context,
	cfg Config,
	genDir string,
	useNative bool,
) (*descriptorpb.FileDescriptorSet, error) {
	allWithValidate := make([]string, 0, len(cfg.AllProtos)+1)
	allWithValidate = append(allWithValidate, cfg.AllProtos...)
	allWithValidate = append(allWithValidate, "buf/validate/validate.proto")

	if useNative {
		return CompileDescriptors(ctx, DescriptorOptions{
			TestingRoot:     cfg.TestingRoot,
			ValProtoRoot:    ValProtoRoot(cfg.RepoRoot),
			OutDir:          cfg.OutDir,
			WorkDir:         cfg.RepoRoot,
			AllProtos:       allWithValidate,
			ExtraProtocArgs: []string{"--cpp_out=" + genDir},
		})
	}

	return compileCPPProtosInDocker(ctx, cfg, genDir, allWithValidate)
}

func compileCPPProtosInDocker(
	ctx context.Context,
	cfg Config,
	genDir string,
	allWithValidate []string,
) (*descriptorpb.FileDescriptorSet, error) {
	absRepo, err := filepath.Abs(cfg.RepoRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve repo root: %w", err)
	}
	fdsPath := filepath.Join(cfg.OutDir, "fds.binpb")
	relTesting, err := toContainerPath(absRepo, cfg.TestingRoot)
	if err != nil {
		return nil, err
	}
	relValProto, err := toContainerPath(absRepo, ValProtoRoot(cfg.RepoRoot))
	if err != nil {
		return nil, err
	}
	relFDS, err := toContainerPath(absRepo, fdsPath)
	if err != nil {
		return nil, err
	}
	relGen, err := toContainerPath(absRepo, genDir)
	if err != nil {
		return nil, err
	}

	userArgs := cppDockerUserArgs()
	dockerArgs := make([]string, 0, cppDockerProtocBaseArgs+len(userArgs)+len(allWithValidate))
	dockerArgs = append(dockerArgs, cppDockerRunSubcmd, cppDockerRMFlag)
	dockerArgs = append(dockerArgs, userArgs...)
	dockerArgs = append(dockerArgs,
		"-v", absRepo+":/work",
		"-w", "/work",
		cppDockerImage,
		"protoc",
		"-I", relTesting,
		"-I", relValProto,
		"--include_imports",
		"--descriptor_set_out="+relFDS,
		"--cpp_out="+relGen,
	)
	dockerArgs = append(dockerArgs, allWithValidate...)

	err = RunCmd(ctx, "docker", dockerArgs, cfg.RepoRoot)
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

func toContainerPath(absRepo, hostPath string) (string, error) {
	absTarget, err := filepath.Abs(hostPath)
	if err != nil {
		return "", fmt.Errorf("resolve path %q: %w", hostPath, err)
	}
	rel, err := filepath.Rel(absRepo, absTarget)
	if err != nil {
		return "", fmt.Errorf("relative path for %q under %q: %w", absTarget, absRepo, err)
	}

	return "/work/" + filepath.ToSlash(rel), nil
}

func renderCPPValidators(
	caseProtos []string,
	fds *descriptorpb.FileDescriptorSet,
	compiled *CompiledIR,
	genDir string,
) error {
	plugin, parsedOpts, err := NewProtogenPlugin(caseProtos, fds, []string{
		"lang=" + codegen.LangCPP,
		"runtime=" + codegen.RuntimePackage.String(),
	})
	if err != nil {
		return err
	}
	renderer := cpp.NewRenderer()
	err = renderer.Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: compiled.FilesByPath,
	}, compiled.Files)
	if err != nil {
		return fmt.Errorf("render cpp conformance validators: %w", err)
	}

	return WriteGeneratedFiles(genDir, plugin.Response())
}

func collectCPPMessageEntries(
	caseProtos []string,
	filesByPath map[string]protoreflect.FileDescriptor,
) []cppMsgEntry {
	var entries []cppMsgEntry
	var walk func(fd protoreflect.FileDescriptor, msgs protoreflect.MessageDescriptors)
	walk = func(fd protoreflect.FileDescriptor, msgs protoreflect.MessageDescriptors) {
		for idx := range msgs.Len() {
			md := msgs.Get(idx)
			if md.IsMapEntry() {
				continue
			}
			pkgPrefix := cpp.QualifiedNamespacePrefix(string(fd.Package()))
			entries = append(entries, cppMsgEntry{
				FullName:      string(md.FullName()),
				CPPTypeFQN:    cpp.MessageQualifiedCPPName(md),
				ValidatorCall: pkgPrefix + "ValidateAll",
				ProtoHeader:   cpp.ProtoHeaderPath(fd.Path()),
				ValHeader:     cpp.ValidateHeaderPath(fd.Path(), codegen.DefaultCPPHeaderExt),
			})
			walk(fd, md.Messages())
		}
	}
	for _, protoPath := range caseProtos {
		fd := filesByPath[protoPath]
		if fd == nil {
			continue
		}
		walk(fd, fd.Messages())
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].FullName < entries[j].FullName })

	return entries
}

func writeCPPExecutorProject(
	cfg Config,
	genDir string,
	entries []cppMsgEntry,
	compileErrors map[string]string,
	useNative bool,
) error {
	err := os.WriteFile(filepath.Join(cfg.OutDir, "executor_main.cc"), []byte(cppExecutorMainSrc), FilePerm)
	if err != nil {
		return fmt.Errorf("write executor_main.cc: %w", err)
	}

	regSrc := buildCPPRegistrySource(entries, compileErrors)
	err = os.WriteFile(filepath.Join(cfg.OutDir, "executor_registry.cc"), []byte(regSrc), FilePerm)
	if err != nil {
		return fmt.Errorf("write executor_registry.cc: %w", err)
	}

	pbSources, valSources, err := collectGeneratedCPPSources(genDir)
	if err != nil {
		return err
	}

	cmakeSrc, err := buildCPPExecutorCMake(cfg.RepoRoot, pbSources, valSources, useNative)
	if err != nil {
		return err
	}

	err = os.WriteFile(filepath.Join(cfg.OutDir, "CMakeLists.txt"), []byte(cmakeSrc), FilePerm)
	if err != nil {
		return fmt.Errorf("write conformance CMakeLists.txt: %w", err)
	}

	return nil
}

func buildCPPRegistrySource(entries []cppMsgEntry, compileErrors map[string]string) string {
	var buf bytes.Buffer
	writeCPPRegistryHeader(&buf, entries)
	chunkCount := writeCPPRegistryChunks(&buf, entries, compileErrors)

	buf.WriteString("void RegisterAllConformanceMessages(\n")
	buf.WriteString("    std::unordered_map<std::string, ValidateFn>& reg,\n")
	buf.WriteString("    std::unordered_map<std::string, std::string>& errs) {\n")
	for chunk := range chunkCount {
		fmt.Fprintf(&buf, "  RegisterChunk%d(reg);\n", chunk)
	}
	buf.WriteString("  RegisterErrors(errs);\n")
	buf.WriteString("}\n\n")
	buf.WriteString("}  // namespace easyvalidate_conformance\n")

	return buf.String()
}

func writeCPPRegistryHeader(buf *bytes.Buffer, entries []cppMsgEntry) {
	buf.WriteString("#include <functional>\n")
	buf.WriteString("#include <string>\n")
	buf.WriteString("#include <string_view>\n")
	buf.WriteString("#include <unordered_map>\n\n")
	buf.WriteString("#include \"easyvalidate/runtime.hpp\"\n")

	hdrSet := make(map[string]struct{}, len(entries))
	for _, ent := range entries {
		hdrSet[ent.ValHeader] = struct{}{}
	}
	hdrs := make([]string, 0, len(hdrSet))
	for hdr := range hdrSet {
		hdrs = append(hdrs, hdr)
	}
	sort.Strings(hdrs)
	for _, hdr := range hdrs {
		fmt.Fprintf(buf, "#include %q\n", hdr)
	}

	buf.WriteString("\nnamespace easyvalidate_conformance {\n\n")
	buf.WriteString("using ValidateFn = std::function<bool(std::string_view raw, ::easyvalidate::ValidationResult& out)>;\n\n")
	buf.WriteString("namespace {\n\n")
	buf.WriteString("template <typename Msg, ::easyvalidate::ValidationResult (*Validate)(const Msg&)>\n")
	buf.WriteString("bool RunMsg(std::string_view raw, ::easyvalidate::ValidationResult& out) {\n")
	buf.WriteString("  Msg msg;\n")
	buf.WriteString("  if (!msg.ParseFromArray(raw.data(), static_cast<int>(raw.size()))) {\n")
	buf.WriteString("    return false;\n")
	buf.WriteString("  }\n")
	buf.WriteString("  out = Validate(msg);\n")
	buf.WriteString("  return true;\n")
	buf.WriteString("}\n\n")
}

func writeCPPRegistryChunks(
	buf *bytes.Buffer,
	entries []cppMsgEntry,
	compileErrors map[string]string,
) int {
	chunkCount := (len(entries) + cppRegChunkSize - 1) / cppRegChunkSize
	for chunk := range chunkCount {
		start := chunk * cppRegChunkSize
		end := min(start+cppRegChunkSize, len(entries))
		fmt.Fprintf(buf, "void RegisterChunk%d(std::unordered_map<std::string, ValidateFn>& reg) {\n", chunk)
		for _, ent := range entries[start:end] {
			fmt.Fprintf(buf, "  reg.emplace(%s, &RunMsg<%s, &%s>);\n",
				codegen.FormatStringLiteral(ent.FullName, codegen.LangCPP),
				ent.CPPTypeFQN, ent.ValidatorCall)
		}
		buf.WriteString("}\n\n")
	}

	errKeys := sortedMapKeys(compileErrors)
	buf.WriteString("void RegisterErrors(std::unordered_map<std::string, std::string>& errs) {\n")
	for _, key := range errKeys {
		fmt.Fprintf(buf, "  errs.emplace(%s, %s);\n",
			codegen.FormatStringLiteral(key, codegen.LangCPP),
			codegen.FormatStringLiteral(compileErrors[key], codegen.LangCPP))
	}
	buf.WriteString("}\n\n")
	buf.WriteString("}  // namespace\n\n")

	return chunkCount
}

func collectGeneratedCPPSources(genDir string) ([]string, []string, error) {
	var pbSources, valSources []string
	walkErr := filepath.WalkDir(genDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(genDir, path)
		if relErr != nil {
			return fmt.Errorf("relative generated cpp path: %w", relErr)
		}
		slash := "gen/" + filepath.ToSlash(rel)
		switch {
		case strings.HasSuffix(slash, ".validate.pb.cc"):
			valSources = append(valSources, slash)
		case strings.HasSuffix(slash, ".pb.cc"):
			pbSources = append(pbSources, slash)
		}

		return nil
	})
	if walkErr != nil {
		return nil, nil, fmt.Errorf("walk generated cpp dir %q: %w", genDir, walkErr)
	}
	sort.Strings(pbSources)
	sort.Strings(valSources)

	return pbSources, valSources, nil
}

func buildCPPExecutorCMake(repoRoot string, pbSources, valSources []string, useNative bool) (string, error) {
	runtimeDir := filepath.ToSlash(filepath.Join(repoRoot, "runtime", "cpp"))
	if !useNative {
		runtimeDir = "/work/runtime/cpp"
	} else {
		absRT, err := filepath.Abs(runtimeDir)
		if err != nil {
			return "", fmt.Errorf("resolve runtime/cpp path: %w", err)
		}
		runtimeDir = filepath.ToSlash(absRT)
	}

	var buf bytes.Buffer
	buf.WriteString("cmake_minimum_required(VERSION 3.20)\n")
	buf.WriteString("project(easyvalidate_conformance_cpp LANGUAGES CXX)\n\n")
	buf.WriteString("set(CMAKE_CXX_STANDARD 20)\n")
	buf.WriteString("set(CMAKE_CXX_STANDARD_REQUIRED ON)\n")
	buf.WriteString("set(EASYVALIDATE_BUILD_TESTS OFF CACHE BOOL \"\" FORCE)\n\n")
	buf.WriteString("find_package(PkgConfig REQUIRED)\n")
	buf.WriteString("pkg_check_modules(PROTOBUF REQUIRED IMPORTED_TARGET protobuf)\n")
	fmt.Fprintf(&buf, "add_subdirectory(%q runtime_cpp_build)\n\n", runtimeDir)

	buf.WriteString("add_library(conformance_protos STATIC\n")
	for _, src := range pbSources {
		fmt.Fprintf(&buf, "  %q\n", src)
	}
	buf.WriteString(")\n")
	buf.WriteString("target_compile_options(conformance_protos PRIVATE -O0)\n")
	buf.WriteString("target_include_directories(conformance_protos PUBLIC \"${CMAKE_CURRENT_SOURCE_DIR}/gen\")\n")
	buf.WriteString("target_link_libraries(conformance_protos PUBLIC PkgConfig::PROTOBUF)\n\n")

	buf.WriteString("add_library(conformance_validators STATIC\n")
	for _, src := range valSources {
		fmt.Fprintf(&buf, "  %q\n", src)
	}
	buf.WriteString(")\n")
	buf.WriteString("target_compile_options(conformance_validators PRIVATE -O1 -Wall -Wextra -Werror)\n")
	buf.WriteString("target_link_libraries(conformance_validators PUBLIC conformance_protos easyvalidate::runtime)\n\n")

	buf.WriteString("add_executable(conformance_executor_cpp\n")
	buf.WriteString("  executor_main.cc\n")
	buf.WriteString("  executor_registry.cc\n")
	buf.WriteString(")\n")
	buf.WriteString("target_compile_options(conformance_executor_cpp PRIVATE -O1 -Wall -Wextra -Werror)\n")
	buf.WriteString("target_link_libraries(conformance_executor_cpp PRIVATE conformance_validators)\n")

	return buf.String(), nil
}

func buildCPPExecutorProject(ctx context.Context, repoRoot, outDir string, useNative bool) error {
	if useNative {
		buildDir := filepath.Join(outDir, "build")
		genArgs := []string{"-S", outDir, "-B", buildDir, "-DCMAKE_BUILD_TYPE=RelWithDebInfo"}
		_, err := exec.LookPath("ninja")
		if err == nil {
			genArgs = append(genArgs, "-G", "Ninja")
		}
		err = RunCmd(ctx, "cmake", genArgs, repoRoot)
		if err != nil {
			return err
		}

		return RunCmd(ctx, "cmake", []string{"--build", buildDir, "--parallel"}, repoRoot)
	}

	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		return fmt.Errorf("resolve repo root: %w", err)
	}
	containerOut, err := toContainerPath(absRepo, outDir)
	if err != nil {
		return err
	}
	containerBuild := containerOut + "/build"
	cmdStr := fmt.Sprintf(
		"cmake -S %q -B %q -G Ninja -DCMAKE_CXX_COMPILER=clang++ && cmake --build %q -j 3",
		containerOut, containerBuild, containerBuild,
	)

	userArgs := cppDockerUserArgs()
	dockerArgs := make([]string, 0, cppDockerBuildBaseArgs+len(userArgs))
	dockerArgs = append(dockerArgs, cppDockerRunSubcmd, cppDockerRMFlag)
	dockerArgs = append(dockerArgs, userArgs...)
	dockerArgs = append(dockerArgs,
		"-v", absRepo+":/work",
		"-w", "/work",
		cppDockerImage,
		"sh", "-eu", "-c", cmdStr,
	)

	return RunCmd(ctx, "docker", dockerArgs, repoRoot)
}

func cppDockerUserArgs() []string {
	return cppDockerUserArgsFor(runtime.GOOS, os.Getuid(), os.Getgid())
}

func cppDockerUserArgsFor(goos string, uid, gid int) []string {
	if goos != "linux" || uid <= 0 || gid < 0 {
		return nil
	}

	return []string{"-u", fmt.Sprintf("%d:%d", uid, gid), "-e", "HOME=/tmp"}
}

func writeCPPExecutorWrapper(repoRoot, outDir string, useNative bool) (string, error) {
	execBin := ExecutorBinPath(repoRoot, codegen.LangCPP)
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return "", fmt.Errorf("resolve absolute out dir %q: %w", outDir, err)
	}

	var script string
	if useNative {
		script = fmt.Sprintf(`#!/usr/bin/env sh
set -eu
OUT_DIR=%q
exec "$OUT_DIR/build/conformance_executor_cpp" "$OUT_DIR/fds.binpb"
`, absOut)
	} else {
		script = fmt.Sprintf(`#!/usr/bin/env sh
set -eu
OUT_DIR=%q
exec docker run --rm -i -v "$OUT_DIR:/out:ro" %s \
    /out/build/conformance_executor_cpp /out/fds.binpb
`, absOut, cppDockerImage)
	}

	err = os.WriteFile(execBin, []byte(script), FilePerm)
	if err != nil {
		return "", fmt.Errorf("write C++ executor wrapper %q: %w", execBin, err)
	}
	//nolint:gosec // Conformance executor wrapper must be executable by the owner.
	err = os.Chmod(execBin, cppExecScriptPerm)
	if err != nil {
		return "", fmt.Errorf("chmod C++ executor wrapper %q: %w", execBin, err)
	}

	return execBin, nil
}
