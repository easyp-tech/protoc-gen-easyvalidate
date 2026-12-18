package rust

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/celcompiler"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	runtimeembed "github.com/easyp-tech/protoc-gen-easyvalidate/runtime"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func TestProstNamingParity(t *testing.T) {
	t.Parallel()

	snakeCases := []struct {
		in   string
		want string
	}{
		{"field_name2", "field_name2"},
		{"_field_name3", "field_name3"},
		{"field__name4_", "field_name4"},
		{"field0name5", "field0name5"},
		{"field_0_name6", "field_0_name6"},
		{"fieldName7", "field_name7"},
		{"FieldName8", "field_name8"},
		{"FIELD_NAME11", "field_name11"},
		{"FIELD_name12", "field_name12"},
		{"MessageWith3dInside", "message_with3d_inside"},
		{"StringIPv4", "string_i_pv4"},
		{"UTF8String", "utf8_string"},
		{"type", "r#type"},
		{"match", "r#match"},
		{"in", "r#in"},
		{"ref", "r#ref"},
		{"async", "r#async"},
		{"box", "r#box"},
		{"gen", "r#gen"},
		{"self", "self_"},
		{"super", "super_"},
		{"extern", "extern_"},
		{"crate", "crate_"},
		{"1foo", "_1foo"},
	}
	for _, tc := range snakeCases {
		if got := ToProstSnake(tc.in); got != tc.want {
			t.Errorf("ToProstSnake(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	camelCases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"F", "F"},
		{"FOO", "Foo"},
		{"FOO_BAR", "FooBar"},
		{"_FOO_BAR", "FooBar"},
		{"fuzzBuster", "FuzzBuster"},
		{"self", "Self_"},
		{"DurationLT", "DurationLt"},
		{"DurationGTLT", "DurationGtlt"},
		{"MessageWith3dInside", "MessageWith3dInside"},
		{"under_and_1_number", "UnderAnd1Number"},
		{"StringIPv4", "StringIPv4"},
	}
	for _, tc := range camelCases {
		if got := ToProstUpperCamel(tc.in); got != tc.want {
			t.Errorf("ToProstUpperCamel(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if got := SanitizeRustIdent("_"); got != "__" {
		t.Errorf("SanitizeRustIdent(_) = %q, want __", got)
	}
	if got := PackageValidateFileName("orders.v1"); got != "orders.v1.validate.rs" {
		t.Errorf("PackageValidateFileName(orders.v1) = %q", got)
	}
	if got := PackageValidateFileName(""); got != "_.validate.rs" {
		t.Errorf("PackageValidateFileName(\"\") = %q", got)
	}
	if got := rustCodeConstName("ORD_USER-EMAIL"); got != "CODE_ORD_USER_EMAIL" {
		t.Errorf("rustCodeConstName = %q", got)
	}
	if got := rustCodeConstName(""); got != "CODE_UNKNOWN" {
		t.Errorf("rustCodeConstName(\"\") = %q", got)
	}
}

func compileTestProto(t *testing.T, files map[string]string, targetPaths []string) *descriptorpb.FileDescriptorSet {
	t.Helper()

	protocBin, err := exec.LookPath("protoc")
	if err != nil {
		t.Skipf("protoc not found in PATH: %v", err)
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	tmpDir := t.TempDir()
	for rel, content := range files {
		dst := filepath.Join(tmpDir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			t.Fatalf("mkdir %q: %v", dst, err)
		}
		if err := os.WriteFile(dst, []byte(content), 0o600); err != nil {
			t.Fatalf("write %q: %v", dst, err)
		}
	}

	fdsPath := filepath.Join(tmpDir, "fds.binpb")
	baseArgs := []string{
		"-I", tmpDir,
		"-I", filepath.Join(repoRoot, "proto"),
		"--include_imports",
		"--descriptor_set_out=" + fdsPath,
	}
	args := make([]string, 0, len(baseArgs)+len(targetPaths))
	args = append(args, baseArgs...)
	args = append(args, targetPaths...)
	cmd := exec.CommandContext(context.Background(), protocBin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("protoc failed: %v\n%s", err, string(out))
	}

	raw, err := os.ReadFile(fdsPath)
	if err != nil {
		t.Fatalf("read fds: %v", err)
	}
	var fds descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(raw, &fds); err != nil {
		t.Fatalf("unmarshal fds: %v", err)
	}

	return &fds
}

func renderTestProto(
	t *testing.T,
	files map[string]string,
	targetPaths []string,
	param string,
) map[string]string {
	t.Helper()

	fds := compileTestProto(t, files, targetPaths)
	regFiles, err := protodesc.NewFiles(fds)
	if err != nil {
		t.Fatalf("protodesc.NewFiles: %v", err)
	}

	allFDs := make([]protoreflect.FileDescriptor, 0, len(fds.GetFile()))
	filesByPath := make(map[string]protoreflect.FileDescriptor, len(fds.GetFile()))
	targetSet := make(map[string]bool, len(targetPaths))
	for _, p := range targetPaths {
		targetSet[p] = true
	}
	var targetFDs []protoreflect.FileDescriptor
	for _, fdp := range fds.GetFile() {
		fd, err := regFiles.FindFileByPath(fdp.GetName())
		if err != nil {
			t.Fatalf("FindFileByPath(%q): %v", fdp.GetName(), err)
		}
		allFDs = append(allFDs, fd)
		filesByPath[fdp.GetName()] = fd
		if targetSet[fdp.GetName()] {
			targetFDs = append(targetFDs, fd)
		}
	}

	opts, err := codegen.ParseOptions(param)
	if err != nil {
		t.Fatalf("ParseOptions(%q): %v", param, err)
	}
	irFiles, diags := valir.ExtractFiles(targetFDs, valir.ExtractOptions{
		CompatPGV:   opts.CompatPGV,
		UniqueCodes: opts.UniqueCodes,
		CodePrefix:  opts.CodePrefix,
	}, allFDs...)
	for _, d := range diags {
		if d.Severity == valir.SeverityError {
			t.Fatalf("valir diagnostic: %v", d)
		}
	}

	celComp, err := celcompiler.NewFromDescriptors(allFDs)
	if err != nil {
		t.Fatalf("celcompiler.NewFromDescriptors: %v", err)
	}
	for _, irFile := range irFiles {
		for _, d := range celComp.CompileFile(irFile) {
			if d.Severity == valir.SeverityError {
				t.Fatalf("cel diagnostic: %v", d)
			}
		}
	}

	cloned := proto.CloneOf(fds)
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: targetPaths,
		ProtoFile:      cloned.GetFile(),
		Parameter:      new(param),
	}
	codegen.PrepareRequestForProtogen(req, opts)
	optParser := codegen.NewOptionsParser()
	plugin, err := (protogen.Options{ParamFunc: optParser.Set}).New(req)
	if err != nil {
		t.Fatalf("protogen.New: %v", err)
	}
	parsedOpts, err := optParser.Options()
	if err != nil {
		t.Fatalf("optParser.Options: %v", err)
	}

	err = NewRenderer().Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: filesByPath,
	}, irFiles)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	resp := plugin.Response()
	if resp.GetError() != "" {
		t.Fatalf("response error: %s", resp.GetError())
	}
	out := make(map[string]string, len(resp.GetFile()))
	for _, gf := range resp.GetFile() {
		out[gf.GetName()] = gf.GetContent()
	}

	return out
}

func TestRenderRustPackageAndInlineModes(t *testing.T) {
	t.Parallel()

	protoSrc := `syntax = "proto3";
package demo.v1;
import "val/v1/val.proto";
import "google/protobuf/field_mask.proto";

option (val.v1.file).code_prefix = "DEMO_";

message User {
  option (val.v1.message) = {
    field_mask_field: "mask"
    default_contexts: ["create"]
    cel: {
      id: "user.name_not_email"
      code: "NAME_EQ_EMAIL"
      message: "name must differ from email"
      expression: "this.name != this.email"
    }
  };
  string type = 1 [(val.v1.field) = {
    required: true
    code: "TYPE_BAD"
    string: {pattern: "^[a-z]+$"}
  }];
  string email = 2 [(val.v1.field).string.email = true];
  string name = 3 [(val.v1.field) = {
    contexts: ["create"]
    string: {min_len: 2}
  }];
  User parent = 4;
  google.protobuf.FieldMask mask = 5;
  oneof contact {
    option (val.v1.oneof).required = true;
    string phone = 6 [(val.v1.field).string.min_len = 3];
    string match = 7 [(val.v1.field).string.min_len = 2];
  }
}

message EmptyMsg {
  string trace_id = 1;
}
`
	files := map[string]string{"demo/v1/user.proto": protoSrc}

	pkgOut := renderTestProto(t, files, []string{"demo/v1/user.proto"}, "lang=rust,runtime=package")
	if len(pkgOut) != 1 {
		t.Fatalf("package mode emitted %d files, want 1", len(pkgOut))
	}
	code, ok := pkgOut["demo.v1.validate.rs"]
	if !ok {
		t.Fatalf("missing demo.v1.validate.rs; got keys: %v", pkgOut)
	}
	for _, want := range []string{
		"::easyvalidate_runtime::enforce_gencode_version(1);",
		"pub const CODE_DEMO_TYPE_BAD: &str = \"DEMO_TYPE_BAD\";",
		"pub const CODE_DEMO_NAME_EQ_EMAIL: &str = \"DEMO_NAME_EQ_EMAIL\";",
		"impl User {",
		"impl ::easyvalidate_runtime::Validatable for User {",
		"self.r#type",
		"user::Contact::Match",
		"impl EmptyMsg {",
		"::std::sync::OnceLock<::regex::Regex>",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("package output missing %q", want)
		}
	}

	inlOut := renderTestProto(t, files, []string{"demo/v1/user.proto"}, "lang=rs,runtime=inline,emit_empty=false")
	if len(inlOut) != 2 {
		t.Fatalf("inline mode emitted %d files, want 2", len(inlOut))
	}
	if _, ok := inlOut[runtimeembed.RustInlineFileName]; !ok {
		t.Fatalf("inline mode missing %s", runtimeembed.RustInlineFileName)
	}
	inlCode := inlOut["demo.v1.validate.rs"]
	if !strings.Contains(inlCode, "crate::easyvalidate_runtime::Validatable") {
		t.Error("inline mode should reference crate::easyvalidate_runtime")
	}
	if strings.Contains(strings.ReplaceAll(inlCode, "crate::easyvalidate_runtime::", ""), "easyvalidate_runtime") {
		t.Error("inline mode should not reference external ::easyvalidate_runtime crate")
	}
	if strings.Contains(inlCode, "impl EmptyMsg") {
		t.Error("emit_empty=false should omit EmptyMsg")
	}
}

func TestRenderRustMultiFileSamePackageGrouping(t *testing.T) {
	t.Parallel()

	files := map[string]string{
		"pkg/a.proto": `syntax = "proto3";
package shared.v1;
import "buf/validate/validate.proto";
message Alpha {
  string name = 1 [(buf.validate.field).string.pattern = "^[a-z]+$"];
}
`,
		"pkg/b.proto": `syntax = "proto3";
package shared.v1;
import "buf/validate/validate.proto";
message Beta {
  string code = 1 [(buf.validate.field).string.pattern = "^[a-z]+$"];
}
`,
	}
	out := renderTestProto(t, files, []string{"pkg/a.proto", "pkg/b.proto"}, "lang=rust")
	if len(out) != 1 {
		t.Fatalf("expected 1 merged package file, got %d", len(out))
	}
	code := out["shared.v1.validate.rs"]
	if !strings.Contains(code, "impl Alpha {") || !strings.Contains(code, "impl Beta {") {
		t.Fatalf("merged package file missing Alpha or Beta:\n%s", code)
	}
	if strings.Count(code, "OnceLock<::regex::Regex>") != 1 {
		t.Errorf("expected deduplicated regex asset across files in same package")
	}
}
