package harness

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/csharp"
)

const (
	csharpDockerImage = "mcr.microsoft.com/dotnet/sdk:8.0"
	csharpRegChunk    = 50
)

//go:embed executor_runtime_csharp.cs.tmpl
var csharpExecutorMainSrc string

type csharpMsgEntry struct {
	FullName      string
	CSharpTypeFQN string
}

// CSharpRunner builds the C# (.NET 8+) protovalidate conformance executor.
type CSharpRunner struct{}

// NewCSharpRunner constructs a new C# conformance runner.
func NewCSharpRunner() *CSharpRunner {
	return &CSharpRunner{}
}

// Language implements Runner.
func (*CSharpRunner) Language() string {
	return codegen.LangCSharp
}

// Build compiles conformance protos with protoc (--csharp_out) plus easyvalidate's C#
// renderer, publishes the .NET 8 executor project (using native dotnet when available
// and seamlessly falling back to Docker), and writes the executable wrapper.
func (r *CSharpRunner) Build(ctx context.Context, cfg Config) (string, error) {
	protoDir := filepath.Join(cfg.OutDir, "Proto")
	validatorDir := filepath.Join(cfg.OutDir, "Validators")

	err := createCSharpConformanceDirs(protoDir, validatorDir)
	if err != nil {
		return "", err
	}

	fds, err := compileCSharpConformanceProtos(ctx, cfg, protoDir)
	if err != nil {
		return "", err
	}

	compiled, err := ExtractAndCompileIR(cfg.CaseProtos, fds)
	if err != nil {
		return "", err
	}

	err = renderCSharpValidators(cfg.CaseProtos, fds, compiled, validatorDir)
	if err != nil {
		return "", err
	}

	entries := collectCSharpMessageEntries(cfg.CaseProtos, compiled.FilesByPath)
	err = writeCSharpExecutorProject(cfg.RepoRoot, cfg.OutDir, entries, compiled.CompileErrors)
	if err != nil {
		return "", err
	}

	err = buildCSharpConformanceProject(ctx, cfg.RepoRoot, cfg.OutDir)
	if err != nil {
		return "", err
	}

	execBin, err := writeCSharpExecutorWrapper(cfg.RepoRoot, cfg.OutDir)
	if err != nil {
		return "", err
	}

	fmt.Fprintf(os.Stderr, "genconformance (csharp): registered %d messages (%d compile-time error messages), built %s\n",
		len(entries), len(compiled.CompileErrors), execBin)

	return execBin, nil
}

func createCSharpConformanceDirs(protoDir, validatorDir string) error {
	err := os.MkdirAll(protoDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create csharp proto dir %q: %w", protoDir, err)
	}
	err = os.MkdirAll(validatorDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create csharp validator dir %q: %w", validatorDir, err)
	}

	return nil
}

func compileCSharpConformanceProtos(
	ctx context.Context,
	cfg Config,
	protoDir string,
) (*descriptorpb.FileDescriptorSet, error) {
	allWithValidate := make([]string, 0, len(cfg.AllProtos)+1)
	allWithValidate = append(allWithValidate, cfg.AllProtos...)
	allWithValidate = append(allWithValidate, "buf/validate/validate.proto")

	return CompileDescriptors(ctx, DescriptorOptions{
		TestingRoot:  cfg.TestingRoot,
		ValProtoRoot: ValProtoRoot(cfg.RepoRoot),
		OutDir:       cfg.OutDir,
		WorkDir:      cfg.RepoRoot,
		AllProtos:    allWithValidate,
		ExtraProtocArgs: []string{
			"--csharp_out=" + protoDir,
			"--csharp_opt=base_namespace=",
		},
	})
}

func renderCSharpValidators(
	caseProtos []string,
	fds *descriptorpb.FileDescriptorSet,
	compiled *CompiledIR,
	outDir string,
) error {
	plugin, parsedOpts, err := NewProtogenPlugin(caseProtos, fds, []string{
		"lang=csharp",
		"runtime=" + codegen.RuntimePackage.String(),
	})
	if err != nil {
		return err
	}

	renderer := csharp.NewRenderer()
	err = renderer.Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: compiled.FilesByPath,
	}, compiled.Files)
	if err != nil {
		return fmt.Errorf("render csharp conformance validators: %w", err)
	}

	return WriteGeneratedFiles(outDir, plugin.Response())
}

func writeCSharpExecutorProject(
	repoRoot, outDir string,
	entries []csharpMsgEntry,
	compileErrors map[string]string,
) error {
	err := os.WriteFile(filepath.Join(outDir, "ExecutorMain.cs"), []byte(csharpExecutorMainSrc), FilePerm)
	if err != nil {
		return fmt.Errorf("write ExecutorMain.cs: %w", err)
	}

	regSrc := buildCSharpRegistrySource(entries, compileErrors)
	err = os.WriteFile(filepath.Join(outDir, "ExecutorRegistry.cs"), []byte(regSrc), FilePerm)
	if err != nil {
		return fmt.Errorf("write ExecutorRegistry.cs: %w", err)
	}

	runtimeProj := filepath.ToSlash(filepath.Join(repoRoot, "runtime", "csharp", "EasyP.Validate.Runtime.csproj"))
	csproj := fmt.Sprintf(`<Project Sdk="Microsoft.NET.Sdk">

  <PropertyGroup>
    <OutputType>Exe</OutputType>
    <TargetFramework>net8.0</TargetFramework>
    <LangVersion>12.0</LangVersion>
    <Nullable>enable</Nullable>
    <ImplicitUsings>disable</ImplicitUsings>
    <AssemblyName>ConformanceExecutor</AssemblyName>
  </PropertyGroup>

  <ItemGroup>
    <ProjectReference Include="%s" />
    <PackageReference Include="Google.Protobuf" Version="3.37.1" />
  </ItemGroup>

</Project>
`, runtimeProj)

	err = os.WriteFile(filepath.Join(outDir, "ConformanceExecutor.csproj"), []byte(csproj), FilePerm)
	if err != nil {
		return fmt.Errorf("write ConformanceExecutor.csproj: %w", err)
	}

	return nil
}

func buildCSharpRegistrySource(entries []csharpMsgEntry, compileErrors map[string]string) string {
	var buf bytes.Buffer
	buf.WriteString("#nullable enable\n")
	buf.WriteString("using System.Collections.Generic;\n\n")
	buf.WriteString("namespace EasyP.Validate.Conformance\n")
	buf.WriteString("{\n")
	buf.WriteString("    public static class ExecutorRegistry\n")
	buf.WriteString("    {\n")
	buf.WriteString("        public static void RegisterAll(Dictionary<string, Entry> reg, Dictionary<string, string> errs)\n")
	buf.WriteString("        {\n")

	chunkCount := (len(entries) + csharpRegChunk - 1) / csharpRegChunk
	for chunk := range chunkCount {
		fmt.Fprintf(&buf, "            RegisterChunk%d(reg);\n", chunk)
	}
	buf.WriteString("            RegisterErrors(errs);\n")
	buf.WriteString("        }\n\n")

	for chunk := range chunkCount {
		start := chunk * csharpRegChunk
		end := min(start+csharpRegChunk, len(entries))
		fmt.Fprintf(&buf, "        private static void RegisterChunk%d(Dictionary<string, Entry> reg)\n", chunk)
		buf.WriteString("        {\n")
		for _, ent := range entries[start:end] {
			fmt.Fprintf(
				&buf,
				"            reg[%s] = new Entry(%s.Parser, m => ((%s)m).ValidateAll());\n",
				codegen.FormatStringLiteral(ent.FullName, codegen.LangCSharp),
				ent.CSharpTypeFQN,
				ent.CSharpTypeFQN,
			)
		}
		buf.WriteString("        }\n\n")
	}

	errKeys := sortedMapKeys(compileErrors)
	buf.WriteString("        private static void RegisterErrors(Dictionary<string, string> errs)\n")
	buf.WriteString("        {\n")
	for _, key := range errKeys {
		fmt.Fprintf(
			&buf,
			"            errs[%s] = %s;\n",
			codegen.FormatStringLiteral(key, codegen.LangCSharp),
			codegen.FormatStringLiteral(compileErrors[key], codegen.LangCSharp),
		)
	}
	buf.WriteString("        }\n")
	buf.WriteString("    }\n")
	buf.WriteString("}\n")

	return buf.String()
}

func hasNativeDotnetToolchain(ctx context.Context) bool {
	_, err := exec.LookPath("dotnet")
	if err != nil {
		return false
	}

	return exec.CommandContext(ctx, "dotnet", "--version").Run() == nil
}

func buildCSharpConformanceProject(ctx context.Context, repoRoot, outDir string) error {
	pubArgs := []string{"publish", "ConformanceExecutor.csproj", "-c", "Release", "-o", "out", "--nologo"}
	if hasNativeDotnetToolchain(ctx) {
		return RunCmd(ctx, "dotnet", pubArgs, outDir)
	}

	cacheDir := filepath.Join(repoRoot, ".tmp", "csharp-cache", "nuget")
	err := os.MkdirAll(cacheDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create csharp nuget cache dir %q: %w", cacheDir, err)
	}

	dockerArgs := append([]string{
		"run", "--rm",
		"-v", repoRoot + ":" + repoRoot,
		"-v", cacheDir + ":/root/.nuget/packages",
		"-w", outDir,
		csharpDockerImage,
		"dotnet",
	}, pubArgs...)

	return RunCmd(ctx, "docker", dockerArgs, repoRoot)
}

func writeCSharpExecutorWrapper(repoRoot, outDir string) (string, error) {
	execBin := ExecutorBinPath(repoRoot, codegen.LangCSharp)
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return "", fmt.Errorf("resolve absolute out dir %q: %w", outDir, err)
	}

	script := fmt.Sprintf(`#!/usr/bin/env sh
set -eu
OUT_DIR=%q
if command -v dotnet >/dev/null 2>&1 && dotnet --version >/dev/null 2>&1; then
    exec dotnet "$OUT_DIR/out/ConformanceExecutor.dll"
fi
exec docker run --rm -i \
    -e DOTNET_gcServer=0 \
    -e DOTNET_CLI_TELEMETRY_OPTOUT=1 \
    -e DOTNET_NOLOGO=1 \
    -v "$OUT_DIR/out:/work:ro" %s \
    dotnet /work/ConformanceExecutor.dll
`, absOut, csharpDockerImage)

	err = os.WriteFile(execBin, []byte(script), FilePerm)
	if err != nil {
		return "", fmt.Errorf("write C# executor wrapper %q: %w", execBin, err)
	}
	//nolint:gosec // Conformance executor wrapper must be executable by the owner.
	err = os.Chmod(execBin, execScriptPerm)
	if err != nil {
		return "", fmt.Errorf("chmod C# executor wrapper %q: %w", execBin, err)
	}

	return execBin, nil
}

func collectCSharpMessageEntries(
	caseProtos []string,
	filesByPath map[string]protoreflect.FileDescriptor,
) []csharpMsgEntry {
	var entries []csharpMsgEntry
	var walk func(msgs protoreflect.MessageDescriptors)
	walk = func(msgs protoreflect.MessageDescriptors) {
		for idx := range msgs.Len() {
			md := msgs.Get(idx)
			if md.IsMapEntry() {
				continue
			}
			entries = append(entries, csharpMsgEntry{
				FullName:      string(md.FullName()),
				CSharpTypeFQN: csharp.MessageTypeFQN(md),
			})
			walk(md.Messages())
		}
	}
	for _, protoPath := range caseProtos {
		fd := filesByPath[protoPath]
		if fd == nil {
			continue
		}
		walk(fd.Messages())
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].FullName < entries[j].FullName })

	return entries
}
