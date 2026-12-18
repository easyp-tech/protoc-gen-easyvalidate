// Command genconformance compiles the official bufbuild/protovalidate conformance
// proto suites using protoc-gen-easyvalidate's real valir + celcompiler + Go renderer
// pipeline and produces a standalone conformance-executor binary.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/celcompiler"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/golang"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	genModule = "github.com/easyp-tech/protoc-gen-easyvalidate/conformancegen"
	dirPerm   = 0o750
	filePerm  = 0o600
)

type msgEntry struct {
	FullName  string
	PkgAlias  string
	GoType    string
	ImportPkg string
}

func main() {
	var (
		pvDir       = flag.String("pv-dir", ".tmp/protovalidate", "path to cloned bufbuild/protovalidate repo")
		outDir      = flag.String("out-dir", ".tmp/conformance-gen", "output directory for generated conformance module")
		protocGenGo = flag.String("protoc-gen-go", ".tmp/bin/protoc-gen-go", "path to protoc-gen-go binary")
		repoRoot    = flag.String("repo-root", ".", "path to protoc-gen-easyvalidate repository root")
	)
	flag.Parse()

	absRoot, err := filepath.Abs(*repoRoot)
	must(err)
	absOut, err := filepath.Abs(*outDir)
	must(err)
	absPV, err := filepath.Abs(*pvDir)
	must(err)
	absGenGo, err := filepath.Abs(*protocGenGo)
	must(err)

	testingRoot := filepath.Join(absPV, "proto", "protovalidate-testing")
	caseProtos, allProtos := discoverConformanceProtos(testingRoot)

	must(os.RemoveAll(absOut))
	must(os.MkdirAll(absOut, dirPerm))

	mOpts := buildModuleMappings(allProtos)
	fds := compileDescriptors(testingRoot, filepath.Join(absRoot, "proto"), absOut, absGenGo, absRoot, mOpts, allProtos)

	plugin, parsedOpts := newProtogenPlugin(caseProtos, fds, mOpts)
	irFiles, diags := extractAndCompileIR(plugin)
	compileErrors := collectAndPropagateCompileErrors(irFiles, diags)
	sanitizeBrokenMessages(irFiles, compileErrors)

	renderConformanceValidators(plugin, parsedOpts, irFiles, absOut)
	writeConformanceGoMod(absOut, absRoot)

	entries, importsSorted, importAliases := collectMessageEntries(plugin)
	writeExecutorMain(absOut, entries, importsSorted, importAliases, compileErrors)

	execBin := filepath.Join(absRoot, ".tmp", "bin", "conformance-executor")
	runCmd("go", []string{"mod", "tidy"}, absOut)
	runCmd("go", []string{"build", "-o", execBin, "./cmd/executor"}, absOut)

	fmt.Fprintf(os.Stderr, "genconformance: registered %d messages (%d compile-time error messages), built %s\n",
		len(entries), len(compileErrors), execBin)
}

func discoverConformanceProtos(testingRoot string) ([]string, []string) {
	casesDir := filepath.Join(testingRoot, "buf", "validate", "conformance", "cases")
	harnessProto := filepath.Join(testingRoot, "buf", "validate", "conformance", "harness", "harness.proto")

	var caseProtos []string
	must(filepath.WalkDir(casesDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".proto") {
			rel, rerr := filepath.Rel(testingRoot, path)
			if rerr != nil {
				return fmt.Errorf("relative case proto path: %w", rerr)
			}
			caseProtos = append(caseProtos, filepath.ToSlash(rel))
		}

		return nil
	}))
	sort.Strings(caseProtos)
	if len(caseProtos) == 0 {
		fatalf("no conformance case protos found under %s", casesDir)
	}

	harnessRel, err := filepath.Rel(testingRoot, harnessProto)
	must(err)
	allProtos := append(append([]string(nil), caseProtos...), filepath.ToSlash(harnessRel))

	return caseProtos, allProtos
}

func buildModuleMappings(allProtos []string) []string {
	baseOpts := []string{
		"paths=source_relative",
		"Mbuf/validate/validate.proto=github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate",
	}
	mOpts := make([]string, 0, len(baseOpts)+len(allProtos))
	mOpts = append(mOpts, baseOpts...)
	for _, rel := range allProtos {
		dir := filepath.ToSlash(filepath.Dir(rel))
		goPkg := genModule + "/" + dir
		mOpts = append(mOpts, fmt.Sprintf("M%s=%s", rel, goPkg))
	}

	return mOpts
}

func compileDescriptors(
	testingRoot, valProtoRoot, absOut, absGenGo, absRoot string,
	mOpts, allProtos []string,
) *descriptorpb.FileDescriptorSet {
	fdsPath := filepath.Join(absOut, "fds.binpb")
	baseArgs := []string{
		"-I", testingRoot,
		"-I", valProtoRoot,
		"--include_imports",
		"--descriptor_set_out=" + fdsPath,
		"--plugin=protoc-gen-go=" + absGenGo,
		"--go_out=" + strings.Join(mOpts, ",") + ":" + absOut,
	}
	protocArgs := make([]string, 0, len(baseArgs)+len(allProtos))
	protocArgs = append(protocArgs, baseArgs...)
	protocArgs = append(protocArgs, allProtos...)
	runCmd("protoc", protocArgs, absRoot)

	fdsBytes, err := os.ReadFile(fdsPath)
	must(err)
	var fds descriptorpb.FileDescriptorSet
	must(proto.Unmarshal(fdsBytes, &fds))

	return &fds
}

func newProtogenPlugin(caseProtos []string, fds *descriptorpb.FileDescriptorSet, mOpts []string) (*protogen.Plugin, codegen.Options) {
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: caseProtos,
		ProtoFile:      fds.GetFile(),
		Parameter:      new(strings.Join(mOpts, ",")),
	}
	opts, err := codegen.ParseOptions(req.GetParameter())
	must(err)
	codegen.PrepareRequestForProtogen(req, opts)

	optParser := codegen.NewOptionsParser()
	plugin, err := (protogen.Options{ParamFunc: optParser.Set}).New(req)
	must(err)
	parsedOpts, err := optParser.Options()
	must(err)

	return plugin, parsedOpts
}

func extractAndCompileIR(plugin *protogen.Plugin) ([]*valir.File, []valir.Diagnostic) {
	allFDs := make([]protoreflect.FileDescriptor, 0, len(plugin.Files))
	targetFDs := make([]protoreflect.FileDescriptor, 0, len(plugin.Files))
	for _, pf := range plugin.Files {
		allFDs = append(allFDs, pf.Desc)
		if pf.Generate {
			targetFDs = append(targetFDs, pf.Desc)
		}
	}

	// Run real valir extraction + semantic analysis (unique_codes=off since buf conformance cases have no val.v1 custom codes).
	irFiles, diags := valir.ExtractFiles(targetFDs, valir.ExtractOptions{
		UniqueCodes: valir.UniqueCodesOff,
	}, allFDs...)

	// Run real AOT CEL compiler.
	celComp, err := celcompiler.NewFromDescriptors(allFDs)
	must(err)
	for _, fileIR := range irFiles {
		diags = append(diags, celComp.CompileFile(fileIR)...)
	}

	return irFiles, diags
}

func collectAndPropagateCompileErrors(irFiles []*valir.File, diags []valir.Diagnostic) map[string]string {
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

func sanitizeBrokenMessages(irFiles []*valir.File, compileErrors map[string]string) {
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

func renderConformanceValidators(plugin *protogen.Plugin, parsedOpts codegen.Options, irFiles []*valir.File, absOut string) {
	must(golang.NewRenderer().Render(codegen.RenderContext{
		Plugin:  plugin,
		Options: parsedOpts,
	}, irFiles))

	resp := plugin.Response()
	if resp.Error != nil {
		fatalf("protogen renderer error: %s", resp.GetError())
	}
	for _, gf := range resp.GetFile() {
		dst := filepath.Join(absOut, gf.GetName())
		must(os.MkdirAll(filepath.Dir(dst), dirPerm))
		must(os.WriteFile(dst, []byte(gf.GetContent()), filePerm))
	}
}

func writeConformanceGoMod(absOut, absRoot string) {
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
`, genModule, filepath.Join(absRoot, "validateruntime"), filepath.Join(absRoot, "valir"))
	must(os.WriteFile(filepath.Join(absOut, "go.mod"), []byte(goMod), filePerm))
}

func collectMessageEntries(plugin *protogen.Plugin) ([]msgEntry, []string, map[string]string) {
	importAliases := make(map[string]string)
	var importsSorted []string
	var entries []msgEntry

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
			entries = append(entries, msgEntry{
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

func writeExecutorMain(
	absOut string,
	entries []msgEntry,
	importsSorted []string,
	importAliases map[string]string,
	compileErrors map[string]string,
) {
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
	fmt.Fprintf(&buf, "\tharness %q\n", genModule+"/buf/validate/conformance/harness")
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
	buf.WriteString(executorRuntimeCode)

	execDir := filepath.Join(absOut, "cmd", "executor")
	must(os.MkdirAll(execDir, dirPerm))
	must(os.WriteFile(filepath.Join(execDir, "main.go"), buf.Bytes(), filePerm))
}

func runCmd(name string, args []string, dir string) {
	cmd := exec.CommandContext(context.Background(), name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err != nil {
		fatalf("%s %v failed: %v", name, args, err)
	}
}

func must(err error) {
	if err != nil {
		fatalf("%v", err)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "genconformance: "+format+"\n", args...)
	os.Exit(1)
}

//go:embed executor_runtime.go.tmpl
var executorRuntimeCode string
