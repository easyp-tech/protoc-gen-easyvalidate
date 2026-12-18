// Command genconformance compiles the official bufbuild/protovalidate conformance
// proto suites using protoc-gen-easyvalidate's real valir + celcompiler + Go renderer
// pipeline and produces a standalone conformance-executor binary.
package main

import (
	"bytes"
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

const genModule = "github.com/easyp-tech/protoc-gen-easyvalidate/conformancegen"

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
	casesDir := filepath.Join(testingRoot, "buf", "validate", "conformance", "cases")
	harnessProto := filepath.Join(testingRoot, "buf", "validate", "conformance", "harness", "harness.proto")
	valProtoRoot := filepath.Join(absRoot, "proto")

	var caseProtos []string
	must(filepath.WalkDir(casesDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".proto") {
			rel, rerr := filepath.Rel(testingRoot, path)
			if rerr != nil {
				return rerr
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
	harnessRel = filepath.ToSlash(harnessRel)

	allProtos := append(append([]string(nil), caseProtos...), harnessRel)

	must(os.RemoveAll(absOut))
	must(os.MkdirAll(absOut, 0o755))

	// Build M<proto>=<go_pkg> mappings for protoc-gen-go and protogen.
	mOpts := []string{
		"paths=source_relative",
		"Mbuf/validate/validate.proto=github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate",
	}
	pkgByDir := make(map[string]string)
	for _, rel := range allProtos {
		dir := filepath.ToSlash(filepath.Dir(rel))
		goPkg := genModule + "/" + dir
		pkgByDir[dir] = goPkg
		mOpts = append(mOpts, fmt.Sprintf("M%s=%s", rel, goPkg))
	}

	fdsPath := filepath.Join(absOut, "fds.binpb")
	protocArgs := []string{
		"-I", testingRoot,
		"-I", valProtoRoot,
		"--include_imports",
		"--descriptor_set_out=" + fdsPath,
		"--plugin=protoc-gen-go=" + absGenGo,
		"--go_out=" + strings.Join(mOpts, ",") + ":" + absOut,
	}
	protocArgs = append(protocArgs, allProtos...)
	runCmd("protoc", protocArgs, absRoot)

	// Load compiled FileDescriptorSet.
	fdsBytes, err := os.ReadFile(fdsPath)
	must(err)
	var fds descriptorpb.FileDescriptorSet
	must(proto.Unmarshal(fdsBytes, &fds))

	// Build CodeGeneratorRequest targeting only the conformance case protos.
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: caseProtos,
		ProtoFile:      fds.File,
		Parameter:      proto.String(strings.Join(mOpts, ",")),
	}
	opts, err := codegen.ParseOptions(req.GetParameter())
	must(err)
	codegen.PrepareRequestForProtogen(req, opts)

	optParser := codegen.NewOptionsParser()
	plugin, err := (protogen.Options{ParamFunc: optParser.Set}).New(req)
	must(err)
	parsedOpts, err := optParser.Options()
	must(err)

	allFDs := make([]protoreflect.FileDescriptor, 0, len(plugin.Files))
	targetFDs := make([]protoreflect.FileDescriptor, 0, len(plugin.Files))
	pFileByPath := make(map[string]*protogen.File, len(plugin.Files))
	for _, pf := range plugin.Files {
		allFDs = append(allFDs, pf.Desc)
		pFileByPath[pf.Desc.Path()] = pf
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
	for _, f := range irFiles {
		diags = append(diags, celComp.CompileFile(f)...)
	}

	// Map (file, msgName) -> FullName for diagnostic attribution.
	msgByKey := make(map[string]*valir.Message)
	msgByFull := make(map[string]*valir.Message)
	var indexMsg func(filePath string, m *valir.Message)
	indexMsg = func(filePath string, m *valir.Message) {
		msgByKey[filePath+"::"+m.Name] = m
		msgByFull[m.FullName] = m
		for _, nm := range m.Nested {
			indexMsg(filePath, nm)
		}
	}
	for _, f := range irFiles {
		for _, m := range f.Messages {
			indexMsg(f.Path, m)
		}
	}

	compileErrors := make(map[string]string)
	for _, d := range diags {
		if d.Severity != valir.SeverityError {
			continue
		}
		if m, ok := msgByKey[d.File+"::"+d.Message]; ok {
			if _, exists := compileErrors[m.FullName]; !exists {
				compileErrors[m.FullName] = d.Error()
			}
		}
	}

	// Propagate compile errors to parent messages whose fields reference a broken message type
	// (matching protovalidate's transitive rule compilation behavior).
	for changed := true; changed; {
		changed = false
		for _, m := range msgByFull {
			if _, broken := compileErrors[m.FullName]; broken {
				continue
			}
			for _, fld := range m.Fields {
				if fld.Rules != nil && fld.Rules.Ignore == valir.IgnoreAlways {
					continue
				}
				if fld.MessageName != "" {
					if childErr, bad := compileErrors[fld.MessageName]; bad {
						compileErrors[m.FullName] = fmt.Sprintf("field %s references invalid message %s: %s", fld.Name, fld.MessageName, childErr)
						changed = true
						break
					}
				}
			}
		}
	}

	// Clear validation rules on messages with compile errors so Go codegen succeeds cleanly
	// for all valid messages in the same file, while broken messages return CompilationError.
	var sanitizeMsg func(m *valir.Message)
	sanitizeMsg = func(m *valir.Message) {
		if _, bad := compileErrors[m.FullName]; bad {
			m.HasValidation = false
			m.Fields = nil
			m.Oneofs = nil
			m.MessageOneofs = nil
			m.CEL = nil
			m.NestedRules = nil
		}
		for _, nm := range m.Nested {
			sanitizeMsg(nm)
		}
	}
	for _, f := range irFiles {
		for _, m := range f.Messages {
			sanitizeMsg(m)
		}
	}

	// Render real *.validate.pb.go files using golang.NewRenderer().
	must(golang.NewRenderer().Render(codegen.RenderContext{
		Plugin:  plugin,
		Options: parsedOpts,
	}, irFiles))

	resp := plugin.Response()
	if resp.Error != nil {
		fatalf("protogen renderer error: %s", resp.GetError())
	}
	for _, gf := range resp.File {
		dst := filepath.Join(absOut, gf.GetName())
		must(os.MkdirAll(filepath.Dir(dst), 0o755))
		must(os.WriteFile(dst, []byte(gf.GetContent()), 0o644))
	}

	// Emit go.mod for the generated conformance module.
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
	must(os.WriteFile(filepath.Join(absOut, "go.mod"), []byte(goMod), 0o644))

	// Collect all message constructors to register in the executor.
	type msgEntry struct {
		FullName  string
		PkgAlias  string
		GoType    string
		ImportPkg string
	}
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

	errKeys := make([]string, 0, len(compileErrors))
	for k := range compileErrors {
		errKeys = append(errKeys, k)
	}
	sort.Strings(errKeys)

	// Emit executor main.go.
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
	buf.WriteString(fmt.Sprintf("\tharness %q\n", genModule+"/buf/validate/conformance/harness"))
	for _, imp := range importsSorted {
		buf.WriteString(fmt.Sprintf("\t%s %q\n", importAliases[imp], imp))
	}
	buf.WriteString(")\n\n")

	buf.WriteString("var msgConstructors = map[string]func() proto.Message{\n")
	for _, ent := range entries {
		buf.WriteString(fmt.Sprintf("\t%q: func() proto.Message { return &%s.%s{} },\n", ent.FullName, ent.PkgAlias, ent.GoType))
	}
	buf.WriteString("}\n\n")

	buf.WriteString("var compileErrors = map[string]string{\n")
	for _, k := range errKeys {
		buf.WriteString(fmt.Sprintf("\t%q: %s,\n", k, strconv.Quote(compileErrors[k])))
	}
	buf.WriteString("}\n\n")

	buf.WriteString(executorRuntimeCode)

	execDir := filepath.Join(absOut, "cmd", "executor")
	must(os.MkdirAll(execDir, 0o755))
	must(os.WriteFile(filepath.Join(execDir, "main.go"), buf.Bytes(), 0o644))

	// Run go mod tidy / build executor binary.
	execBin := filepath.Join(absRoot, ".tmp", "bin", "conformance-executor")
	runCmd("go", []string{"mod", "tidy"}, absOut)
	runCmd("go", []string{"build", "-o", execBin, "./cmd/executor"}, absOut)

	fmt.Fprintf(os.Stderr, "genconformance: registered %d messages (%d compile-time error messages), built %s\n",
		len(entries), len(compileErrors), execBin)
}

func runCmd(name string, args []string, dir string) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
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

const executorRuntimeCode = `
func main() {
	in, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read stdin: %v\n", err)
		os.Exit(1)
	}
	var req harness.TestConformanceRequest
	if err := proto.Unmarshal(in, &req); err != nil {
		fmt.Fprintf(os.Stderr, "unmarshal request: %v\n", err)
		os.Exit(1)
	}

	extTypes := buildExtResolver(req.GetFdset())
	fieldRulesDesc := (&bufvalidate.FieldRules{}).ProtoReflect().Descriptor()

	resp := &harness.TestConformanceResponse{
		Results: make(map[string]*harness.TestResult, len(req.GetCases())),
	}
	for caseName, anyMsg := range req.GetCases() {
		resp.Results[caseName] = runCase(anyMsg.GetTypeUrl(), anyMsg.GetValue(), fieldRulesDesc, extTypes)
	}

	out, err := proto.Marshal(resp)
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal response: %v\n", err)
		os.Exit(1)
	}
	if _, err := os.Stdout.Write(out); err != nil {
		fmt.Fprintf(os.Stderr, "write stdout: %v\n", err)
		os.Exit(1)
	}
}

func runCase(typeURL string, raw []byte, fieldRulesDesc protoreflect.MessageDescriptor, extTypes *protoregistry.Types) *harness.TestResult {
	fullName := typeURL
	if idx := strings.LastIndexByte(fullName, '/'); idx >= 0 {
		fullName = fullName[idx+1:]
	}
	if compErr, bad := compileErrors[fullName]; bad {
		return &harness.TestResult{
			Result: &harness.TestResult_CompilationError{CompilationError: compErr},
		}
	}
	if fullName == "google.protobuf.Any" {
		return &harness.TestResult{
			Result: &harness.TestResult_Success{Success: true},
		}
	}
	ctor, ok := msgConstructors[fullName]
	if !ok {
		return &harness.TestResult{
			Result: &harness.TestResult_UnexpectedError{UnexpectedError: "unknown message type: " + fullName},
		}
	}
	msg := ctor()
	if err := (proto.UnmarshalOptions{AllowPartial: true}).Unmarshal(raw, msg); err != nil {
		return &harness.TestResult{
			Result: &harness.TestResult_UnexpectedError{UnexpectedError: "unmarshal case: " + err.Error()},
		}
	}
	vAll, ok := msg.(validateruntime.ValidatorAll)
	if !ok {
		return &harness.TestResult{
			Result: &harness.TestResult_UnexpectedError{UnexpectedError: "message does not implement ValidateAll: " + fullName},
		}
	}
	err := vAll.ValidateAll()
	if err == nil {
		return &harness.TestResult{
			Result: &harness.TestResult_Success{Success: true},
		}
	}
	var ve *validateruntime.ValidationError
	if !errors.As(err, &ve) {
		return &harness.TestResult{
			Result: &harness.TestResult_RuntimeError{RuntimeError: err.Error()},
		}
	}
	out := &bufvalidate.Violations{
		Violations: make([]*bufvalidate.Violation, 0, len(ve.Violations)),
	}
	for _, v := range ve.Violations {
		bv := &bufvalidate.Violation{
			RuleId:  proto.String(v.RuleID),
			Message: proto.String(v.Message),
		}
		if v.ForKey {
			bv.ForKey = proto.Bool(true)
		}
		if len(v.FieldPath) > 0 {
			bv.Field = toProtoFieldPath(v.FieldPath)
		}
		if v.RulePath != "" {
			if rp, rerr := unmarshalRulePath(fieldRulesDesc, v.RulePath, extTypes); rerr == nil && rp != nil {
				bv.Rule = rp
			}
		}
		out.Violations = append(out.Violations, bv)
	}
	return &harness.TestResult{
		Result: &harness.TestResult_ValidationError{ValidationError: out},
	}
}

func toProtoFieldPath(elems []validateruntime.FieldPathElement) *bufvalidate.FieldPath {
	out := &bufvalidate.FieldPath{
		Elements: make([]*bufvalidate.FieldPathElement, 0, len(elems)),
	}
	for _, e := range elems {
		pe := &bufvalidate.FieldPathElement{
			FieldName: proto.String(e.FieldName),
		}
		if e.FieldNumber != 0 {
			pe.FieldNumber = proto.Int32(e.FieldNumber)
		}
		if e.FieldType != 0 {
			ft := descriptorpb.FieldDescriptorProto_Type(e.FieldType)
			pe.FieldType = &ft
		}
		switch e.Subscript {
		case validateruntime.SubscriptIndex:
			pe.Subscript = &bufvalidate.FieldPathElement_Index{Index: e.Index}
		case validateruntime.SubscriptBoolKey:
			pe.Subscript = &bufvalidate.FieldPathElement_BoolKey{BoolKey: e.BoolKey}
		case validateruntime.SubscriptIntKey:
			pe.Subscript = &bufvalidate.FieldPathElement_IntKey{IntKey: e.IntKey}
		case validateruntime.SubscriptUintKey:
			pe.Subscript = &bufvalidate.FieldPathElement_UintKey{UintKey: e.UintKey}
		case validateruntime.SubscriptStringKey:
			pe.Subscript = &bufvalidate.FieldPathElement_StringKey{StringKey: e.StringKey}
		}
		if e.Subscript != validateruntime.SubscriptNone {
			if e.KeyType != 0 {
				kt := descriptorpb.FieldDescriptorProto_Type(e.KeyType)
				pe.KeyType = &kt
			}
			if e.ValueType != 0 {
				vt := descriptorpb.FieldDescriptorProto_Type(e.ValueType)
				pe.ValueType = &vt
			}
		}
		out.Elements = append(out.Elements, pe)
	}
	return out
}

func buildExtResolver(fds *descriptorpb.FileDescriptorSet) *protoregistry.Types {
	types := new(protoregistry.Types)
	if fds == nil {
		return types
	}
	files, err := protodesc.NewFiles(fds)
	if err != nil {
		return types
	}
	files.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		registerExts(types, fd)
		return true
	})
	return types
}

func registerExts(types *protoregistry.Types, fd protoreflect.FileDescriptor) {
	exts := fd.Extensions()
	for i := 0; i < exts.Len(); i++ {
		_ = types.RegisterExtension(dynamicpb.NewExtensionType(exts.Get(i)))
	}
	msgs := fd.Messages()
	for i := 0; i < msgs.Len(); i++ {
		registerMsgExts(types, msgs.Get(i))
	}
}

func registerMsgExts(types *protoregistry.Types, md protoreflect.MessageDescriptor) {
	exts := md.Extensions()
	for i := 0; i < exts.Len(); i++ {
		_ = types.RegisterExtension(dynamicpb.NewExtensionType(exts.Get(i)))
	}
	nested := md.Messages()
	for i := 0; i < nested.Len(); i++ {
		registerMsgExts(types, nested.Get(i))
	}
}

func unmarshalRulePath(msg protoreflect.MessageDescriptor, path string, extTypes *protoregistry.Types) (*bufvalidate.FieldPath, error) {
	out := &bufvalidate.FieldPath{}
	cur := msg
	rem := path
	for len(rem) > 0 {
		var seg string
		isExt := false
		if rem[0] == '[' {
			end := strings.IndexByte(rem, ']')
			if end < 0 {
				return nil, fmt.Errorf("unterminated ext in %q", path)
			}
			isExt = true
			seg = rem[1:end]
			rem = rem[end+1:]
			if strings.HasPrefix(rem, ".") {
				rem = rem[1:]
			}
		} else {
			dot := strings.IndexByte(rem, '.')
			if dot >= 0 {
				seg = rem[:dot]
				rem = rem[dot+1:]
			} else {
				seg = rem
				rem = ""
			}
		}

		var idxStr string
		if !isExt {
			if lb := strings.IndexByte(seg, '['); lb >= 0 && strings.HasSuffix(seg, "]") {
				idxStr = seg[lb+1 : len(seg)-1]
				seg = seg[:lb]
			}
		}

		var fd protoreflect.FieldDescriptor
		if isExt {
			xt, err := extTypes.FindExtensionByName(protoreflect.FullName(seg))
			if err != nil {
				return nil, err
			}
			fd = xt.TypeDescriptor()
		} else {
			fd = cur.Fields().ByName(protoreflect.Name(seg))
			if fd == nil {
				return nil, fmt.Errorf("field %q not found on %s", seg, cur.FullName())
			}
		}
		ft := descriptorpb.FieldDescriptorProto_Type(fd.Kind())
		name := string(fd.Name())
		if isExt {
			name = fd.TextName()
		}
		el := &bufvalidate.FieldPathElement{
			FieldNumber: proto.Int32(int32(fd.Number())),
			FieldName:   proto.String(name),
			FieldType:   &ft,
		}
		if idxStr != "" {
			idx, err := strconv.ParseUint(idxStr, 10, 64)
			if err != nil {
				return nil, err
			}
			el.Subscript = &bufvalidate.FieldPathElement_Index{Index: idx}
		}
		out.Elements = append(out.Elements, el)
		if fd.Message() != nil {
			cur = fd.Message()
		}
	}
	return out, nil
}
`
