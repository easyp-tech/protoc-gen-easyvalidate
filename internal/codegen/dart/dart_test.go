package dart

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

func TestDartNameHelpers(t *testing.T) {
	t.Parallel()

	camelCases := []struct {
		in   string
		want string
	}{
		{"user_id", "UserId"},
		{"ipv4_address", "Ipv4Address"},
		{"foo_bar_baz", "FooBarBaz"},
		{"alreadyCamel", "AlreadyCamel"},
		{"leading_", "Leading"},
	}
	for _, tc := range camelCases {
		if got := underscoresToCamelCase(tc.in); got != tc.want {
			t.Errorf("underscoresToCamelCase(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if got := avoidInitialUnderscore("_foo"); got != "foo_" {
		t.Errorf("avoidInitialUnderscore(_foo) = %q, want foo_", got)
	}
	if got := avoidInitialUnderscore("123bar"); got != "x123bar" {
		t.Errorf("avoidInitialUnderscore(123bar) = %q, want x123bar", got)
	}

	if got := dartTopCodeConstName("ERR_BAD-EMAIL"); got != "codeErrBadEmail" {
		t.Errorf("dartTopCodeConstName(ERR_BAD-EMAIL) = %q, want codeErrBadEmail", got)
	}
	if got := dartTopCodeConstName(""); got != "codeUnknown" {
		t.Errorf("dartTopCodeConstName(\"\") = %q, want codeUnknown", got)
	}
	if got := dartCodeMemberName("ERR_BAD-EMAIL"); got != "errBadEmail" {
		t.Errorf("dartCodeMemberName(ERR_BAD-EMAIL) = %q, want errBadEmail", got)
	}
	if got := codesClassName("acme/v1/user-profile.proto"); got != "UserProfileValidationCodes" {
		t.Errorf("codesClassName = %q, want UserProfileValidationCodes", got)
	}
}

func TestRelativeImportPath(t *testing.T) {
	t.Parallel()

	cases := []struct {
		from   string
		target string
		want   string
	}{
		{"a/b/foo.proto", "a/b/foo.pb.dart", "foo.pb.dart"},
		{"a/b/foo.proto", "_easyvalidate_runtime.dart", "../../_easyvalidate_runtime.dart"},
		{"foo.proto", "_easyvalidate_runtime.dart", "_easyvalidate_runtime.dart"},
		{"pkg/v1/order.proto", "common/v1/money.validate.dart", "../../common/v1/money.validate.dart"},
	}
	for _, tc := range cases {
		if got := relativeImportPath(tc.from, tc.target); got != tc.want {
			t.Errorf("relativeImportPath(%q, %q) = %q, want %q", tc.from, tc.target, got, tc.want)
		}
	}
}

func TestBuildFileMetadataCollisionsAndReserved(t *testing.T) {
	t.Parallel()

	fdp := &descriptorpb.FileDescriptorProto{
		Name:    new("test/collision.proto"),
		Package: new("test"),
		Syntax:  new("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: new("A"),
				NestedType: []*descriptorpb.DescriptorProto{
					{Name: new("B")},
				},
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     new("field"),
						Number:   proto.Int32(5),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: new("field"),
					},
					{
						Name:     new("class"),
						Number:   proto.Int32(2),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: new("class"),
					},
				},
			},
			{Name: new("A_B")},
			{Name: new("List")},
		},
	}
	fd, err := protodesc.NewFile(fdp, nil)
	if err != nil {
		t.Fatalf("protodesc.NewFile: %v", err)
	}

	meta := BuildFileMetadata(fd)
	if got := meta.ClassNames["test.A"]; got != "A" {
		t.Errorf("test.A = %q, want A", got)
	}
	if got := meta.ClassNames["test.A.B"]; got != "A_B" {
		t.Errorf("test.A.B = %q, want A_B", got)
	}
	if got := meta.ClassNames["test.A_B"]; got != "A_B_" {
		t.Errorf("test.A_B = %q, want A_B_", got)
	}
	if got := meta.ClassNames["test.List"]; got != "List_" {
		t.Errorf("test.List = %q, want List_", got)
	}

	fieldNames := meta.Fields["test.A"]["field"]
	if fieldNames.FieldName != "field_5" || fieldNames.HasMethodName != "hasField_5" {
		t.Errorf("reserved member 'field' = %+v, want field_5 / hasField_5", fieldNames)
	}
	classNames := meta.Fields["test.A"]["class"]
	if classNames.FieldName != "class_2" {
		t.Errorf("reserved keyword 'class' = %+v, want class_2", classNames)
	}
}

func TestRendererPackageAndInlineModes(t *testing.T) {
	t.Parallel()

	fds := compileTestProtoFixture(t)

	t.Run("package_mode", func(t *testing.T) {
		t.Parallel()

		files := renderFixture(t, fds, "lang=dart,runtime=package,code_prefix=APP_")
		if _, hasInline := files["_easyvalidate_runtime.dart"]; hasInline {
			t.Fatal("runtime=package unexpectedly emitted _easyvalidate_runtime.dart")
		}
		code := mustFileContent(t, files, "acme/v1/user.validate.dart")
		assertContainsAll(t, code, []string{
			`import 'package:easyvalidate_runtime/easyvalidate_runtime.dart' as _ev;`,
			`import 'user.pb.dart' as _pb;`,
			`abstract final class UserValidationCodes {`,
			`static const String appUserEmail = "APP_USER_EMAIL";`,
			`const String codeAppUserEmail = UserValidationCodes.appUserEmail;`,
			`extension UserValidation on _pb.User {`,
			`void validate() {`,
			`void validateAll() {`,
			`void validateWithOptions(_ev.ValidateOptions options) {`,
			`_ev.enforceGencodeVersion(1);`,
			`caseSensitive: false, unicode: true`,
			`_ev.utf8Len(`,
			`_ev.uint64Gte(`,
			`_ev.uint64Lte(`,
			`_fixnum.Int64.fromInts(`,
		})
	})

	t.Run("inline_mode_single_runtime_file", func(t *testing.T) {
		t.Parallel()

		files := renderFixture(t, fds, "lang=dart,runtime=inline")
		rt := mustFileContent(t, files, "_easyvalidate_runtime.dart")
		assertContainsAll(t, rt, []string{
			"const int gencodeVersion = 1;",
			"class ValidationError implements Exception",
			"bool isEmail(",
			"int compareUint64(",
		})
		if strings.Contains(rt, "dart:io") || strings.Contains(rt, "dart:ffi") {
			t.Fatal("inline Dart runtime must not import dart:io or dart:ffi")
		}
		code := mustFileContent(t, files, "acme/v1/user.validate.dart")
		assertContainsAll(t, code, []string{
			`import '../../_easyvalidate_runtime.dart' as _ev;`,
			`import 'user.pb.dart' as _pb;`,
		})
		if strings.Contains(code, "package:easyvalidate_runtime/") {
			t.Fatal("runtime=inline must not reference package:easyvalidate_runtime")
		}
	})

	t.Run("emit_empty_false", func(t *testing.T) {
		t.Parallel()

		files := renderFixture(t, fds, "lang=dart,runtime=package,emit_empty=false")
		code := mustFileContent(t, files, "acme/v1/user.validate.dart")
		if strings.Contains(code, "extension EmptyNoteValidation") {
			t.Error("emit_empty=false unexpectedly emitted validator for EmptyNote")
		}
	})
}

const testFixtureProto = `syntax = "proto3";
package acme.v1;

import "google/protobuf/field_mask.proto";
import "google/protobuf/timestamp.proto";
import "val/v1/val.proto";

message User {
  option (val.v1.message) = {
    field_mask_field: "update_mask"
    default_contexts: ["create"]
    cel: {
      id: "user.age_gt_zero"
      message: "age must be positive"
      expression: "this.age > 0"
    }
  };

  string email = 1 [(val.v1.field) = {
    code: "USER_EMAIL"
    string: { email: true, min_len: 5 }
  }];
  uint64 quota = 2 [(val.v1.field) = {
    uint64: { gte: 100, lte: 18446744073709551610 }
  }];
  int32 age = 3 [(val.v1.field) = {
    int32: { gte: 18, lte: 120 }
  }];
  string tag = 4 [(val.v1.field) = {
    contexts: ["create", "update"]
    shadow: true
    string: { pattern: "(?i)^[a-z0-9_-]+$" }
  }];
  google.protobuf.Timestamp created_at = 5 [(val.v1.field) = {
    timestamp: { lt_now: true }
  }];
  google.protobuf.FieldMask update_mask = 6;
  User manager = 7;
}

message EmptyNote {
  string text = 1;
}
`

func compileTestProtoFixture(t *testing.T) *descriptorpb.FileDescriptorSet {
	t.Helper()

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	tmpDir := t.TempDir()
	protoPath := filepath.Join(tmpDir, "acme", "v1", "user.proto")
	err = os.MkdirAll(filepath.Dir(protoPath), 0o750)
	if err != nil {
		t.Fatalf("mkdir fixture dir: %v", err)
	}
	err = os.WriteFile(protoPath, []byte(testFixtureProto), 0o600)
	if err != nil {
		t.Fatalf("write fixture proto: %v", err)
	}

	fdsPath := filepath.Join(tmpDir, "fds.binpb")
	cmd := exec.CommandContext(context.Background(), "protoc",
		"-I", tmpDir,
		"-I", filepath.Join(repoRoot, "proto"),
		"--include_imports",
		"--descriptor_set_out="+fdsPath,
		"acme/v1/user.proto",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("protoc fixture: %v\n%s", err, string(out))
	}

	raw, err := os.ReadFile(fdsPath)
	if err != nil {
		t.Fatalf("read fds: %v", err)
	}
	var fds descriptorpb.FileDescriptorSet
	err = proto.Unmarshal(raw, &fds)
	if err != nil {
		t.Fatalf("unmarshal fds: %v", err)
	}

	return &fds
}

func renderFixture(t *testing.T, fds *descriptorpb.FileDescriptorSet, param string) map[string]string {
	t.Helper()

	cloned := proto.CloneOf(fds)
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"acme/v1/user.proto"},
		ProtoFile:      cloned.GetFile(),
		Parameter:      new(param),
	}
	opts, err := codegen.ParseOptions(param)
	if err != nil {
		t.Fatalf("ParseOptions(%q): %v", param, err)
	}
	codegen.PrepareRequestForProtogen(req, opts)

	parser := codegen.NewOptionsParser()
	plugin, err := (protogen.Options{ParamFunc: parser.Set}).New(req)
	if err != nil {
		t.Fatalf("protogen.New: %v", err)
	}
	parsedOpts, err := parser.Options()
	if err != nil {
		t.Fatalf("parser.Options: %v", err)
	}

	regFiles, err := protodesc.NewFiles(fds)
	if err != nil {
		t.Fatalf("protodesc.NewFiles: %v", err)
	}
	allFDs := make([]protoreflect.FileDescriptor, 0, len(fds.GetFile()))
	filesByPath := make(map[string]protoreflect.FileDescriptor, len(fds.GetFile()))
	for _, fdp := range fds.GetFile() {
		fd, findErr := regFiles.FindFileByPath(fdp.GetName())
		if findErr != nil {
			t.Fatalf("FindFileByPath(%q): %v", fdp.GetName(), findErr)
		}
		allFDs = append(allFDs, fd)
		filesByPath[fdp.GetName()] = fd
	}
	targetFD := filesByPath["acme/v1/user.proto"]

	irFiles, diags := valir.ExtractFiles([]protoreflect.FileDescriptor{targetFD}, valir.ExtractOptions{
		CodePrefix: parsedOpts.CodePrefix,
		CompatPGV:  parsedOpts.CompatPGV,
	}, allFDs...)
	celComp, err := celcompiler.NewFromDescriptors(allFDs)
	if err != nil {
		t.Fatalf("celcompiler.NewFromDescriptors: %v", err)
	}
	for _, irFile := range irFiles {
		diags = append(diags, celComp.CompileFile(irFile)...)
	}
	for _, diag := range diags {
		if diag.Severity == valir.SeverityError {
			t.Fatalf("unexpected error diagnostic: %s", diag.Error())
		}
	}

	err = NewRenderer().Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: filesByPath,
	}, irFiles)
	if err != nil {
		t.Fatalf("Renderer.Render: %v", err)
	}
	resp := plugin.Response()
	if resp.Error != nil {
		t.Fatalf("CodeGeneratorResponse error: %s", resp.GetError())
	}

	out := make(map[string]string, len(resp.GetFile()))
	for _, file := range resp.GetFile() {
		out[file.GetName()] = file.GetContent()
	}

	return out
}

func mustFileContent(t *testing.T, files map[string]string, name string) string {
	t.Helper()

	content, ok := files[name]
	if !ok {
		t.Fatalf("expected generated file %q not found", name)
	}

	return content
}

func assertContainsAll(t *testing.T, text string, needles []string) {
	t.Helper()

	for _, needle := range needles {
		if !strings.Contains(text, needle) {
			t.Errorf("generated output missing expected substring:\n  %s", needle)
		}
	}
}
