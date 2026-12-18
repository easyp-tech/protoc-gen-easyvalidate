package cpp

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
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func TestCPPNamingAndPaths(t *testing.T) {
	t.Parallel()

	kwCases := []struct {
		in   string
		want string
	}{
		{"const", "const_"},
		{"default", "default_"},
		{"namespace", "namespace_"},
		{"class", "class_"},
		{"switch", "switch_"},
		{"operator", "operator_"},
		{"requires", "requires_"},
		{"concept", "concept_"},
		{"descriptor", "descriptor_"},
		{"default_instance", "default_instance_"},
		{"NULL", "NULL_"},
		{"email", "email"},
		{"user_id", "user_id"},
		{"", ""},
	}
	for _, tc := range kwCases {
		if got := ResolveCPPKeyword(tc.in); got != tc.want {
			t.Errorf("ResolveCPPKeyword(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if got := PackageNamespace("orders.v1"); got != "orders::v1" {
		t.Errorf("PackageNamespace(orders.v1) = %q, want orders::v1", got)
	}
	if got := PackageNamespace("test.default.class.v1"); got != "test::default_::class_::v1" {
		t.Errorf("PackageNamespace(test.default.class.v1) = %q", got)
	}
	if got := PackageNamespace(""); got != "" {
		t.Errorf("PackageNamespace(\"\") = %q, want empty", got)
	}
	if got := QualifiedNamespacePrefix(""); got != "::" {
		t.Errorf("QualifiedNamespacePrefix(\"\") = %q, want ::", got)
	}
	if got := QualifiedNamespacePrefix("foo.bar"); got != "::foo::bar::" {
		t.Errorf("QualifiedNamespacePrefix(foo.bar) = %q", got)
	}

	if got := ValidateHeaderPath("orders/v1/orders.proto", ".h"); got != "orders/v1/orders.validate.pb.h" {
		t.Errorf("ValidateHeaderPath(.h) = %q", got)
	}
	if got := ValidateHeaderPath("orders/v1/orders.proto", ".hpp"); got != "orders/v1/orders.validate.pb.hpp" {
		t.Errorf("ValidateHeaderPath(.hpp) = %q", got)
	}
	if got := ValidateSourcePath("orders/v1/orders.proto"); got != "orders/v1/orders.validate.pb.cc" {
		t.Errorf("ValidateSourcePath = %q", got)
	}
	if got := InlineRuntimeHeaderPath(".h"); got != "easyvalidate_runtime.h" {
		t.Errorf("InlineRuntimeHeaderPath(.h) = %q", got)
	}
	if got := InlineRuntimeHeaderPath(".hpp"); got != "easyvalidate_runtime.hpp" {
		t.Errorf("InlineRuntimeHeaderPath(.hpp) = %q", got)
	}
	if got := CodeConstName("ORD_CUSTOMER_EMAIL_INVALID"); got != "kCodeOrdCustomerEmailInvalid" {
		t.Errorf("CodeConstName = %q", got)
	}
	if got := HeaderIncludeGuard("foo/bar-baz.validate.pb.h"); got != "EASYVALIDATE_GEN_FOO_BAR_BAZ_VALIDATE_PB_H_" {
		t.Errorf("HeaderIncludeGuard = %q", got)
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
	args := make([]string, 0, 6+len(targetPaths))
	args = append(args,
		"-I", tmpDir,
		"-I", filepath.Join(repoRoot, "proto"),
		"--include_imports",
		"--descriptor_set_out="+fdsPath,
	)
	args = append(args, targetPaths...)
	cmd := exec.CommandContext(context.Background(), protocBin, args...)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		t.Fatalf("protoc failed: %v\n%s", runErr, string(out))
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

func renderForTest(t *testing.T, fds *descriptorpb.FileDescriptorSet, targetPaths []string, param string) map[string]string {
	t.Helper()

	regFiles, err := protodesc.NewFiles(fds)
	if err != nil {
		t.Fatalf("protodesc.NewFiles: %v", err)
	}
	allFDs := make([]protoreflect.FileDescriptor, 0, len(fds.GetFile()))
	targetFDs := make([]protoreflect.FileDescriptor, 0, len(targetPaths))
	filesByPath := make(map[string]protoreflect.FileDescriptor)
	targetSet := make(map[string]bool, len(targetPaths))
	for _, p := range targetPaths {
		targetSet[p] = true
	}
	for _, fdp := range fds.GetFile() {
		fd, findErr := regFiles.FindFileByPath(fdp.GetName())
		if findErr != nil {
			t.Fatalf("find file %q: %v", fdp.GetName(), findErr)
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
	celComp, err := celcompiler.NewFromDescriptors(allFDs)
	if err != nil {
		t.Fatalf("celcompiler.NewFromDescriptors: %v", err)
	}
	for _, fileIR := range irFiles {
		diags = append(diags, celComp.CompileFile(fileIR)...)
	}
	for _, d := range diags {
		if d.Severity == valir.SeverityError {
			t.Fatalf("unexpected compile diagnostic: %v", d)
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

	renderer := NewRenderer()
	if renderer.Language() != codegen.LangCPP {
		t.Fatalf("Language() = %q, want %q", renderer.Language(), codegen.LangCPP)
	}
	if err := renderer.Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     opts,
		FilesByPath: filesByPath,
	}, irFiles); err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	resp := plugin.Response()
	if resp.Error != nil {
		t.Fatalf("plugin response error: %s", resp.GetError())
	}
	out := make(map[string]string, len(resp.GetFile()))
	for _, gf := range resp.GetFile() {
		out[gf.GetName()] = gf.GetContent()
	}

	return out
}

func TestRenderCPPPackageAndInlineAndHeaderExt(t *testing.T) {
	t.Parallel()

	protoSrc := `syntax = "proto3";
package orders.v1;

import "val/v1/val.proto";
import "google/protobuf/field_mask.proto";
import "google/protobuf/timestamp.proto";

option (val.v1.file).code_prefix = "ORD_";

message Child {
  string city = 1 [(val.v1.field) = {
    required: true
    code: "CITY_REQUIRED"
    string: {min_len: 2}
  }];
}

message Order {
  option (val.v1.message) = {
    field_mask_field: "update_mask"
    default_contexts: ["create"]
    cel: {
      id: "order.window"
      code: "WINDOW_BAD"
      message: "end must exceed start"
      expression: "!has(this.end_at) || !has(this.start_at) || this.end_at > this.start_at"
    }
  };

  string email = 1 [(val.v1.field) = {
    required: true
    code: "EMAIL_INVALID"
    contexts: ["create"]
    string: {email: true}
  }];
  optional string const = 2 [(val.v1.field).string.pattern = "^[A-Z]{3}$"];
  Child shipping = 3 [(val.v1.field).skipped_fields = "city"];
  google.protobuf.Timestamp start_at = 4;
  google.protobuf.Timestamp end_at = 5;
  google.protobuf.FieldMask update_mask = 6;
  oneof contact {
    option (val.v1.oneof).required = true;
    string phone = 7;
    string default = 8;
  }
}

message EmptyMsg {
  string note = 1;
}
`
	fds := compileTestProto(t, map[string]string{"orders/v1/order.proto": protoSrc}, []string{"orders/v1/order.proto"})

	// 1. Package mode with default .h extension.
	pkgFiles := renderForTest(t, fds, []string{"orders/v1/order.proto"}, "lang=cpp,runtime=package")
	if len(pkgFiles) != 2 {
		t.Fatalf("package mode emitted %d files, want 2", len(pkgFiles))
	}
	hdr := pkgFiles["orders/v1/order.validate.pb.h"]
	cc := pkgFiles["orders/v1/order.validate.pb.cc"]
	for _, want := range []string{
		`#include "orders/v1/order.pb.h"`,
		`#include "easyvalidate/runtime.hpp"`,
		`namespace orders::v1 {`,
		`inline constexpr std::string_view kCodeOrdEmailInvalid = std::string_view("ORD_EMAIL_INVALID", 17);`,
		`inline ::easyvalidate::ValidationResult Validate(const Order& msg)`,
		`inline ::easyvalidate::ValidationResult ValidateAll(const Order& msg)`,
		`inline ::easyvalidate::ValidationResult Validate(const Order& msg, const ::easyvalidate::ValidateOptions& opts)`,
		`inline ::easyvalidate::ValidationResult Validate(const EmptyMsg&) noexcept`,
	} {
		if !strings.Contains(hdr, want) {
			t.Errorf("header missing %q:\n%s", want, hdr)
		}
	}
	for _, want := range []string{
		`#include "orders/v1/order.validate.pb.h"`,
		`msg.has_const_()`,
		`msg.const_()`,
		`msg.contact_case() == 0`,
		`::easyvalidate::IsEmail(`,
		`::easyvalidate::CompiledRegex`,
		`::easyvalidate::ValidationState::FieldMaskScope`,
		`::easyvalidate::ValidationState::SkipsScope`,
		`::orders::v1::ValidateWithState(`,
	} {
		if !strings.Contains(cc, want) {
			t.Errorf("cc missing %q:\n%s", want, cc)
		}
	}

	// 2. Inline mode with .hpp extension and emit_empty=false.
	inlFiles := renderForTest(t, fds, []string{"orders/v1/order.proto"}, "lang=cpp,runtime=inline,cpp_header_ext=.hpp,emit_empty=false")
	if len(inlFiles) != 3 {
		t.Fatalf("inline mode emitted %d files, want 3", len(inlFiles))
	}
	inlHdr := inlFiles["orders/v1/order.validate.pb.hpp"]
	if !strings.Contains(inlHdr, `#include "easyvalidate_runtime.hpp"`) {
		t.Errorf("inline header missing easyvalidate_runtime.hpp include:\n%s", inlHdr)
	}
	if strings.Contains(inlHdr, "EmptyMsg") {
		t.Errorf("emit_empty=false should omit EmptyMsg from header")
	}
	if !strings.Contains(inlFiles["easyvalidate_runtime.hpp"], "class ValidationResult") {
		t.Errorf("inline runtime header missing ValidationResult")
	}
}
