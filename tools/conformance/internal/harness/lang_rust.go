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
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/rust"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	rustLangName          = "rust"
	rustRuntimeOpt        = "runtime=package"
	rustValidateProtoRel  = "buf/validate/validate.proto"
	rustRuntimeRelPath    = "runtime/rust"
	rustTargetRelPath     = ".tmp/rust-target"
	rustCrateBinName      = "easyvalidate-conformance-rust"
	rustExecPerm          = 0o700
	rustEditionSyntax     = "editions"
	rustProto3Syntax      = "proto3"
	rustGoogleProtobufPkg = "google.protobuf"
)

//go:embed executor_runtime_rust.rs.tmpl
var rustExecutorRuntimeCode string

type rustMsgEntry struct {
	FullName string
	RustPath string
}

type rustModNode struct {
	name        string
	pkgKey      string
	hasProst    bool
	hasValidate bool
	children    map[string]*rustModNode
}

// RustRunner builds the Rust (prost) protovalidate conformance executor.
type RustRunner struct{}

// NewRustRunner constructs a new Rust conformance runner.
func NewRustRunner() *RustRunner {
	return &RustRunner{}
}

// Language implements Runner.
func (*RustRunner) Language() string {
	return rustLangName
}

// Build compiles conformance protos via prost-build and EasyValidate's Rust renderer,
// builds the native Rust conformance executor in release mode, and installs it at
// .tmp/bin/conformance-executor-rust.
func (*RustRunner) Build(ctx context.Context, cfg Config) (string, error) {
	srcDir := filepath.Join(cfg.OutDir, "src")
	genDir := filepath.Join(srcDir, "gen")
	err := os.MkdirAll(genDir, DirPerm)
	if err != nil {
		return "", fmt.Errorf("create rust conformance gen dir %q: %w", genDir, err)
	}

	fds, compiled, err := compileRustConformanceDescriptors(ctx, cfg)
	if err != nil {
		return "", err
	}

	validatePkgs, err := renderRustConformanceValidators(cfg, genDir, fds, compiled)
	if err != nil {
		return "", err
	}

	fdsProst := LowerEditionsForProst(fds)
	err = writeRustFDS(cfg.OutDir, fdsProst)
	if err != nil {
		return "", err
	}

	entries := collectRustMessageEntries(compiled.Files)
	prostPkgs := collectProstPackages(fdsProst)
	err = writeRustConformanceProject(cfg, srcDir, prostPkgs, validatePkgs, entries, compiled.CompileErrors)
	if err != nil {
		return "", err
	}

	execBin, err := buildAndInstallRustExecutor(ctx, cfg)
	if err != nil {
		return "", err
	}

	fmt.Fprintf(os.Stderr, "genconformance(rust): registered %d messages (%d compile-time error messages), built %s\n",
		len(entries), len(compiled.CompileErrors), execBin)

	return execBin, nil
}

func compileRustConformanceDescriptors(
	ctx context.Context,
	cfg Config,
) (*descriptorpb.FileDescriptorSet, *CompiledIR, error) {
	protocInputs := appendRustUniqueProto(cfg.AllProtos, rustValidateProtoRel)
	fds, err := CompileDescriptors(ctx, DescriptorOptions{
		TestingRoot:  cfg.TestingRoot,
		ValProtoRoot: ValProtoRoot(cfg.RepoRoot),
		OutDir:       cfg.OutDir,
		WorkDir:      cfg.RepoRoot,
		AllProtos:    protocInputs,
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

func appendRustUniqueProto(paths []string, extra string) []string {
	if slices.Contains(paths, extra) {
		return paths
	}
	out := make([]string, 0, len(paths)+1)
	out = append(out, paths...)
	out = append(out, extra)

	return out
}

func renderRustConformanceValidators(
	cfg Config,
	genDir string,
	fds *descriptorpb.FileDescriptorSet,
	compiled *CompiledIR,
) (map[string]bool, error) {
	params := []string{"lang=" + rustLangName, rustRuntimeOpt}
	plugin, parsedOpts, err := NewProtogenPlugin(cfg.CaseProtos, fds, params)
	if err != nil {
		return nil, err
	}

	err = rust.NewRenderer().Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: compiled.FilesByPath,
	}, compiled.Files)
	if err != nil {
		return nil, fmt.Errorf("render rust conformance validators: %w", err)
	}

	resp := plugin.Response()
	err = WriteGeneratedFiles(genDir, resp)
	if err != nil {
		return nil, err
	}

	validatePkgs := make(map[string]bool, len(resp.GetFile()))
	for _, gf := range resp.GetFile() {
		name := gf.GetName()
		if trimmed, ok := strings.CutSuffix(name, ".validate.rs"); ok {
			validatePkgs[trimmed] = true
		}
	}

	return validatePkgs, nil
}

// LowerEditionsForProst clones fds and lowers Protobuf Edition 2023 files into
// prost-build-compatible proto3 descriptors preserving EXPLICIT/IMPLICIT/LEGACY_REQUIRED
// presence, DELIMITED group types, default values, and EXPANDED repeated encodings.
func LowerEditionsForProst(fds *descriptorpb.FileDescriptorSet) *descriptorpb.FileDescriptorSet {
	cloned := proto.CloneOf(fds)
	if cloned == nil {
		return nil
	}
	for _, fdp := range cloned.GetFile() {
		if fdp.GetSyntax() != rustEditionSyntax {
			continue
		}
		lowerEditionFile(fdp)
	}

	return cloned
}

type editionFeatures struct {
	presence    descriptorpb.FeatureSet_FieldPresence
	repeatedEnc descriptorpb.FeatureSet_RepeatedFieldEncoding
	messageEnc  descriptorpb.FeatureSet_MessageEncoding
}

func mergeEditionFeatures(base editionFeatures, fs *descriptorpb.FeatureSet) editionFeatures {
	if fs == nil {
		return base
	}
	if fs.FieldPresence != nil {
		base.presence = fs.GetFieldPresence()
	}
	if fs.RepeatedFieldEncoding != nil {
		base.repeatedEnc = fs.GetRepeatedFieldEncoding()
	}
	if fs.MessageEncoding != nil {
		base.messageEnc = fs.GetMessageEncoding()
	}

	return base
}

func lowerEditionFile(fdp *descriptorpb.FileDescriptorProto) {
	feats := editionFeatures{
		presence:    descriptorpb.FeatureSet_EXPLICIT,
		repeatedEnc: descriptorpb.FeatureSet_PACKED,
		messageEnc:  descriptorpb.FeatureSet_LENGTH_PREFIXED,
	}
	if opts := fdp.GetOptions(); opts != nil {
		feats = mergeEditionFeatures(feats, opts.GetFeatures())
		opts.Features = nil
	}

	fdp.Syntax = new(rustProto3Syntax)
	fdp.Edition = nil

	for _, msg := range fdp.GetMessageType() {
		lowerEditionMessage(msg, feats)
	}
	for _, enm := range fdp.GetEnumType() {
		clearEnumFeatures(enm)
	}
	for _, ext := range fdp.GetExtension() {
		clearFieldFeatures(ext)
	}
}

func lowerEditionMessage(msg *descriptorpb.DescriptorProto, parent editionFeatures) {
	feats := parent
	if opts := msg.GetOptions(); opts != nil {
		feats = mergeEditionFeatures(feats, opts.GetFeatures())
		opts.Features = nil
	}

	for _, fld := range msg.GetField() {
		lowerEditionField(fld, feats)
	}
	for _, oneof := range msg.GetOneofDecl() {
		if opts := oneof.GetOptions(); opts != nil {
			opts.Features = nil
		}
	}
	for _, enm := range msg.GetEnumType() {
		clearEnumFeatures(enm)
	}
	for _, ext := range msg.GetExtension() {
		clearFieldFeatures(ext)
	}
	for _, nested := range msg.GetNestedType() {
		lowerEditionMessage(nested, feats)
	}
}

func lowerEditionField(fld *descriptorpb.FieldDescriptorProto, parent editionFeatures) {
	feats := parent
	if opts := fld.GetOptions(); opts != nil {
		feats = mergeEditionFeatures(feats, opts.GetFeatures())
		opts.Features = nil
	}

	if feats.messageEnc == descriptorpb.FeatureSet_DELIMITED &&
		fld.GetType() == descriptorpb.FieldDescriptorProto_TYPE_MESSAGE {
		fld.Type = descriptorpb.FieldDescriptorProto_TYPE_GROUP.Enum()
	}

	switch {
	case fld.GetLabel() == descriptorpb.FieldDescriptorProto_LABEL_REPEATED:
		if feats.repeatedEnc == descriptorpb.FeatureSet_EXPANDED {
			opts := fld.GetOptions()
			if opts == nil {
				opts = &descriptorpb.FieldOptions{}
				fld.Options = opts
			}
			opts.Packed = new(false)
		}
	case feats.presence == descriptorpb.FeatureSet_LEGACY_REQUIRED:
		fld.Label = descriptorpb.FieldDescriptorProto_LABEL_REQUIRED.Enum()
	case feats.presence == descriptorpb.FeatureSet_EXPLICIT && fld.OneofIndex == nil:
		fld.Proto3Optional = new(true)
	}
}

func clearEnumFeatures(enm *descriptorpb.EnumDescriptorProto) {
	if opts := enm.GetOptions(); opts != nil {
		opts.Features = nil
	}
	for _, val := range enm.GetValue() {
		if opts := val.GetOptions(); opts != nil {
			opts.Features = nil
		}
	}
}

func clearFieldFeatures(fld *descriptorpb.FieldDescriptorProto) {
	if opts := fld.GetOptions(); opts != nil {
		opts.Features = nil
	}
}

func writeRustFDS(outDir string, fds *descriptorpb.FileDescriptorSet) error {
	raw, err := proto.Marshal(fds)
	if err != nil {
		return fmt.Errorf("marshal lowered prost fds: %w", err)
	}
	dst := filepath.Join(outDir, "fds_prost.binpb")
	err = os.WriteFile(dst, raw, FilePerm)
	if err != nil {
		return fmt.Errorf("write %q: %w", dst, err)
	}

	return nil
}

func collectProstPackages(fds *descriptorpb.FileDescriptorSet) map[string]bool {
	pkgs := make(map[string]bool)
	for _, fdp := range fds.GetFile() {
		pkg := fdp.GetPackage()
		if pkg == "" || pkg == rustGoogleProtobufPkg {
			continue
		}
		if len(fdp.GetMessageType()) == 0 && len(fdp.GetEnumType()) == 0 {
			continue
		}
		parts := rust.PackageModuleParts(pkg)
		if len(parts) > 0 {
			pkgs[strings.Join(parts, ".")] = true
		}
	}

	return pkgs
}

func collectRustMessageEntries(irFiles []*valir.File) []rustMsgEntry {
	var entries []rustMsgEntry
	seen := make(map[string]bool)

	for _, fileIR := range irFiles {
		pkgParts := rust.PackageModuleParts(fileIR.Package)
		pkgPrefix := strings.Join(pkgParts, "::")

		var walk func(msgs []*valir.Message)
		walk = func(msgs []*valir.Message) {
			for _, msg := range msgs {
				if msg.Descriptor != nil && !seen[msg.FullName] {
					seen[msg.FullName] = true
					localPath := rust.MessageLocalRustPath(msg.Descriptor)
					rustPath := localPath
					if pkgPrefix != "" {
						rustPath = pkgPrefix + "::" + localPath
					}
					entries = append(entries, rustMsgEntry{
						FullName: msg.FullName,
						RustPath: rustPath,
					})
				}
				walk(msg.Nested)
			}
		}
		walk(fileIR.Messages)
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].FullName < entries[j].FullName })

	return entries
}

func writeRustConformanceProject(
	cfg Config,
	srcDir string,
	prostPkgs, validatePkgs map[string]bool,
	entries []rustMsgEntry,
	compileErrors map[string]string,
) error {
	runtimePath, err := filepath.Abs(filepath.Join(cfg.RepoRoot, rustRuntimeRelPath))
	if err != nil {
		return fmt.Errorf("resolve rust runtime path: %w", err)
	}

	err = writeRustCargoToml(cfg.OutDir, runtimePath)
	if err != nil {
		return err
	}
	err = writeRustBuildRS(cfg.OutDir)
	if err != nil {
		return err
	}

	return writeRustMainRS(srcDir, prostPkgs, validatePkgs, entries, compileErrors)
}

func writeRustCargoToml(outDir, runtimePath string) error {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "[package]\n")
	fmt.Fprintf(&buf, "name = %s\n", strconv.Quote(rustCrateBinName))
	fmt.Fprintf(&buf, "version = \"0.1.0\"\n")
	fmt.Fprintf(&buf, "edition = \"2024\"\n\n")
	fmt.Fprintf(&buf, "[dependencies]\n")
	fmt.Fprintf(&buf, "easyvalidate-runtime = { path = %s }\n", strconv.Quote(runtimePath))
	fmt.Fprintf(&buf, "prost = \"0.14\"\n")
	fmt.Fprintf(&buf, "prost-types = \"0.14\"\n")
	fmt.Fprintf(&buf, "regex = \"1\"\n\n")
	fmt.Fprintf(&buf, "[build-dependencies]\n")
	fmt.Fprintf(&buf, "prost = \"0.14\"\n")
	fmt.Fprintf(&buf, "prost-build = \"0.14\"\n")
	fmt.Fprintf(&buf, "prost-types = \"0.14\"\n\n")
	fmt.Fprintf(&buf, "[profile.release]\n")
	fmt.Fprintf(&buf, "opt-level = 2\n")
	fmt.Fprintf(&buf, "lto = false\n")

	dst := filepath.Join(outDir, "Cargo.toml")
	err := os.WriteFile(dst, buf.Bytes(), FilePerm)
	if err != nil {
		return fmt.Errorf("write %q: %w", dst, err)
	}

	return nil
}

func writeRustBuildRS(outDir string) error {
	const buildRS = `use prost::Message as _;

fn main() {
    println!("cargo:rerun-if-changed=fds_prost.binpb");
    let raw = std::fs::read("fds_prost.binpb").expect("read fds_prost.binpb");
    let fds = prost_types::FileDescriptorSet::decode(raw.as_slice())
        .expect("decode fds_prost.binpb");
    let mut cfg = prost_build::Config::new();
    cfg.compile_fds(fds).expect("prost_build compile_fds");
}
`
	dst := filepath.Join(outDir, "build.rs")
	err := os.WriteFile(dst, []byte(buildRS), FilePerm)
	if err != nil {
		return fmt.Errorf("write %q: %w", dst, err)
	}

	return nil
}

func writeRustMainRS(
	srcDir string,
	prostPkgs, validatePkgs map[string]bool,
	entries []rustMsgEntry,
	compileErrors map[string]string,
) error {
	var buf bytes.Buffer
	buf.WriteString("// Code generated by genconformance (rust). DO NOT EDIT.\n")
	buf.WriteString("#![allow(clippy::all, dead_code, unused_imports, unused_variables, non_snake_case)]\n\n")

	root := buildRustModTree(prostPkgs, validatePkgs)
	renderRustModChildren(&buf, root, 0)
	buf.WriteByte('\n')

	writeRustCompileErrorsFn(&buf, compileErrors)
	buf.WriteByte('\n')
	writeRustDispatchCaseFn(&buf, entries)
	buf.WriteByte('\n')
	buf.WriteString(rustExecutorRuntimeCode)

	dst := filepath.Join(srcDir, "main.rs")
	err := os.WriteFile(dst, buf.Bytes(), FilePerm)
	if err != nil {
		return fmt.Errorf("write %q: %w", dst, err)
	}

	return nil
}

func buildRustModTree(prostPkgs, validatePkgs map[string]bool) *rustModNode {
	root := &rustModNode{children: make(map[string]*rustModNode)}
	allKeys := make(map[string]bool, len(prostPkgs)+len(validatePkgs))
	for k := range prostPkgs {
		allKeys[k] = true
	}
	for k := range validatePkgs {
		allKeys[k] = true
	}

	sortedKeys := make([]string, 0, len(allKeys))
	for k := range allKeys {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Strings(sortedKeys)

	for _, pkgKey := range sortedKeys {
		cur := root
		for seg := range strings.SplitSeq(pkgKey, ".") {
			child, ok := cur.children[seg]
			if !ok {
				child = &rustModNode{
					name:     seg,
					children: make(map[string]*rustModNode),
				}
				cur.children[seg] = child
			}
			cur = child
		}
		cur.pkgKey = pkgKey
		cur.hasProst = prostPkgs[pkgKey]
		cur.hasValidate = validatePkgs[pkgKey]
	}

	return root
}

func renderRustModChildren(buf *bytes.Buffer, node *rustModNode, depth int) {
	names := make([]string, 0, len(node.children))
	for name := range node.children {
		names = append(names, name)
	}
	sort.Strings(names)

	indent := strings.Repeat("    ", depth)
	bodyIndent := strings.Repeat("    ", depth+1)
	for _, name := range names {
		child := node.children[name]
		fmt.Fprintf(buf, "%spub mod %s {\n", indent, child.name)
		if child.hasProst {
			fmt.Fprintf(buf, "%sinclude!(concat!(env!(\"OUT_DIR\"), \"/%s.rs\"));\n", bodyIndent, child.pkgKey)
		}
		if child.hasValidate {
			fmt.Fprintf(buf, "%sinclude!(concat!(env!(\"CARGO_MANIFEST_DIR\"), \"/src/gen/%s.validate.rs\"));\n",
				bodyIndent, child.pkgKey)
		}
		renderRustModChildren(buf, child, depth+1)
		fmt.Fprintf(buf, "%s}\n", indent)
	}
}

func writeRustCompileErrorsFn(buf *bytes.Buffer, compileErrors map[string]string) {
	keys := make([]string, 0, len(compileErrors))
	for k := range compileErrors {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	buf.WriteString("fn lookup_compile_error(full_name: &str) -> Option<&'static str> {\n")
	buf.WriteString("    match full_name {\n")
	for _, fullName := range keys {
		fmt.Fprintf(buf, "        %s => Some(%s),\n",
			codegen.FormatStringLiteral(fullName, codegen.LangRust),
			codegen.FormatStringLiteral(compileErrors[fullName], codegen.LangRust))
	}
	buf.WriteString("        _ => None,\n")
	buf.WriteString("    }\n")
	buf.WriteString("}\n")
}

func writeRustDispatchCaseFn(buf *bytes.Buffer, entries []rustMsgEntry) {
	buf.WriteString("fn dispatch_case(\n")
	buf.WriteString("    full_name: &str,\n")
	buf.WriteString("    raw: &[u8],\n")
	buf.WriteString(") -> Option<Result<Result<(), ::easyvalidate_runtime::ValidationError>, ::prost::DecodeError>> {\n")
	buf.WriteString("    match full_name {\n")
	for _, ent := range entries {
		fmt.Fprintf(buf, "        %s => Some(run_msg::<%s>(raw)),\n",
			codegen.FormatStringLiteral(ent.FullName, codegen.LangRust), ent.RustPath)
	}
	buf.WriteString("        _ => None,\n")
	buf.WriteString("    }\n")
	buf.WriteString("}\n")
}

func buildAndInstallRustExecutor(ctx context.Context, cfg Config) (string, error) {
	targetDir, err := filepath.Abs(filepath.Join(cfg.RepoRoot, rustTargetRelPath))
	if err != nil {
		return "", fmt.Errorf("resolve rust target dir: %w", err)
	}
	err = os.MkdirAll(targetDir, DirPerm)
	if err != nil {
		return "", fmt.Errorf("create rust target dir %q: %w", targetDir, err)
	}

	manifestPath := filepath.Join(cfg.OutDir, "Cargo.toml")
	cmd := exec.CommandContext(ctx, "cargo", "build", "--release", "--manifest-path", manifestPath)
	cmd.Dir = cfg.OutDir
	cmd.Env = append(os.Environ(), "CARGO_TARGET_DIR="+targetDir)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err = cmd.Run()
	if err != nil {
		return "", fmt.Errorf("%w: cargo build --release %s: %w", ErrCommandFailed, manifestPath, err)
	}

	builtBin := filepath.Clean(filepath.Join(targetDir, "release", rustCrateBinName))
	binBytes, err := os.ReadFile(builtBin)
	if err != nil {
		return "", fmt.Errorf("read built rust executor %q: %w", builtBin, err)
	}

	execBin := filepath.Clean(ExecutorBinPath(cfg.RepoRoot, rustLangName))
	err = os.MkdirAll(filepath.Dir(execBin), DirPerm)
	if err != nil {
		return "", fmt.Errorf("create executor bin dir %q: %w", filepath.Dir(execBin), err)
	}
	//nolint:gosec // execBin is the canonical repo-local conformance executor path under .tmp/bin.
	err = os.WriteFile(execBin, binBytes, FilePerm)
	if err != nil {
		return "", fmt.Errorf("install rust executor %q: %w", execBin, err)
	}
	//nolint:gosec // Conformance executor binary must be executable by the owner.
	err = os.Chmod(execBin, rustExecPerm)
	if err != nil {
		return "", fmt.Errorf("chmod rust executor %q: %w", execBin, err)
	}

	return execBin, nil
}
