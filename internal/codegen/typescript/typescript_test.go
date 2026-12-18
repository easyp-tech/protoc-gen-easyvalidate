package typescript

import (
	"context"
	"errors"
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

func TestTSNameHelpers(t *testing.T) {
	t.Parallel()

	camelCases := []struct {
		in   string
		want string
	}{
		{"user_id", "userId"},
		{"ipv4_address", "ipv4Address"},
		{"foo_bar_baz", "fooBarBaz"},
		{"alreadyCamel", "alreadyCamel"},
		{"field_1_name", "field1Name"},
		{"leading_", "leading"},
	}
	for _, tc := range camelCases {
		if got := protoCamelCase(tc.in); got != tc.want {
			t.Errorf("protoCamelCase(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if got := safeObjectProperty("constructor"); got != "constructor$" {
		t.Errorf("safeObjectProperty(constructor) = %q, want constructor$", got)
	}
	if got := safeObjectProperty("toString"); got != "toString$" {
		t.Errorf("safeObjectProperty(toString) = %q, want toString$", got)
	}
	if got := safeObjectProperty("name"); got != "name" {
		t.Errorf("safeObjectProperty(name) = %q, want name", got)
	}

	if got := safeTSIdentifier("class"); got != "class$" {
		t.Errorf("safeTSIdentifier(class) = %q, want class$", got)
	}
	if got := safeTSIdentifier("Object"); got != "Object$" {
		t.Errorf("safeTSIdentifier(Object) = %q, want Object$", got)
	}
	if got := safeTSIdentifier("User"); got != "User" {
		t.Errorf("safeTSIdentifier(User) = %q, want User", got)
	}

	if got := tsCodeConstName("ERR_BAD-EMAIL"); got != "CODE_ERR_BAD_EMAIL" {
		t.Errorf("tsCodeConstName = %q, want CODE_ERR_BAD_EMAIL", got)
	}
	if got := tsCodeConstName("123"); got != "CODE_123" {
		t.Errorf("tsCodeConstName(123) = %q, want CODE_123", got)
	}
	if got := tsCodeConstName(""); got != "CODE_UNKNOWN" {
		t.Errorf("tsCodeConstName(\"\") = %q, want CODE_UNKNOWN", got)
	}
}

func TestRelativeImportPath(t *testing.T) {
	t.Parallel()

	cases := []struct {
		from   string
		target string
		ext    string
		want   string
	}{
		{"a/b/foo.proto", "a/b/foo_pb.ts", ".js", "./foo_pb.js"},
		{"a/b/foo.proto", "a/b/foo_pb.ts", ".ts", "./foo_pb.ts"},
		{"a/b/foo.proto", "a/b/foo_pb.ts", "", "./foo_pb"},
		{"a/b/foo.proto", "_easyvalidate_runtime.ts", ".js", "../../_easyvalidate_runtime.js"},
		{"foo.proto", "_easyvalidate_runtime.ts", ".js", "./_easyvalidate_runtime.js"},
		{"pkg/v1/order.proto", "common/v1/money_validate.ts", ".js", "../../common/v1/money_validate.js"},
	}
	for _, tc := range cases {
		if got := relativeImportPath(tc.from, tc.target, tc.ext); got != tc.want {
			t.Errorf("relativeImportPath(%q, %q, %q) = %q, want %q", tc.from, tc.target, tc.ext, got, tc.want)
		}
	}
}

func TestProtobufESv2SDK(t *testing.T) {
	t.Parallel()

	sdk := NewProtobufESv2SDK()
	if sdk.Name() != codegen.DefaultTSTarget {
		t.Fatalf("Name() = %q, want %q", sdk.Name(), codegen.DefaultTSTarget)
	}
	if sdk.ProtoFileSuffix() != "_pb" {
		t.Fatalf("ProtoFileSuffix() = %q, want _pb", sdk.ProtoFileSuffix())
	}
	if got := sdk.WKTExpr(wktTimestamp, "v"); got != "_ev.timestampToNanos(v)" {
		t.Errorf("WKTExpr(Timestamp) = %q", got)
	}
	if got := sdk.WKTExpr(wktDuration, "v"); got != "_ev.durationToNanos(v)" {
		t.Errorf("WKTExpr(Duration) = %q", got)
	}
	if got := sdk.WKTExpr(wktAny, "v"); got != "v.typeUrl" {
		t.Errorf("WKTExpr(Any) = %q", got)
	}
	if got := sdk.WKTExpr(wktFieldMask, "v"); got != "v.paths" {
		t.Errorf("WKTExpr(FieldMask) = %q", got)
	}
}

func TestFileShapeNamesCollisionAndReserved(t *testing.T) {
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
			},
			{Name: new("A_B")},
			{Name: new("Object")},
		},
	}
	fd, err := protodesc.NewFile(fdp, nil)
	if err != nil {
		t.Fatalf("protodesc.NewFile: %v", err)
	}
	shapes := FileShapeNames(fd)
	if shapes["test.A"] != "A" {
		t.Errorf("test.A = %q, want A", shapes["test.A"])
	}
	if shapes["test.A.B"] != "A_B" {
		t.Errorf("test.A.B = %q, want A_B", shapes["test.A.B"])
	}
	if shapes["test.A_B"] != "A_B$" {
		t.Errorf("test.A_B = %q, want A_B$", shapes["test.A_B"])
	}
	if shapes["test.Object"] != "Object$" {
		t.Errorf("test.Object = %q, want Object$", shapes["test.Object"])
	}
}

func TestRendererUnsupportedTarget(t *testing.T) {
	t.Parallel()

	err := NewRenderer().Render(codegen.RenderContext{
		Options: codegen.Options{TSTarget: "ts-proto"},
	}, nil)
	if !errors.Is(err, ErrUnsupportedTSTarget) {
		t.Fatalf("Render(ts-proto) error = %v, want ErrUnsupportedTSTarget", err)
	}
}

func TestRendererPackageAndInlineModes(t *testing.T) {
	t.Parallel()

	fds := compileTestProtoFixture(t)

	t.Run("package_mode_default_ext", func(t *testing.T) {
		t.Parallel()

		files := renderFixture(t, fds, "lang=typescript,runtime=package,code_prefix=APP_")
		if _, hasInline := files["_easyvalidate_runtime.ts"]; hasInline {
			t.Fatal("runtime=package unexpectedly emitted _easyvalidate_runtime.ts")
		}
		code := mustFileContent(t, files, "acme/v1/user_validate.ts")
		assertContainsAll(t, code, []string{
			`import * as _ev from "@easyp-tech/validate-runtime";`,
			`import type {`,
			`} from "./user_pb.js";`,
			`export const CODE_APP_USER_EMAIL = "APP_USER_EMAIL";`,
			`export function validateUser(m: User): void`,
			`export function validateAllUser(m: User): void`,
			`export function validateUserWithOptions(m: User, opts?: _ev.ValidateOptions): void`,
			`_ev.enforceGencodeVersion(1);`,
			`new RegExp(`,
		})
	})

	t.Run("inline_mode_ts_ext", func(t *testing.T) {
		t.Parallel()

		files := renderFixture(t, fds, "lang=ts,runtime=inline,ts_import_ext=.ts")
		rt := mustFileContent(t, files, "_easyvalidate_runtime.ts")
		assertContainsAll(t, rt, []string{
			"export const GENCODE_VERSION = 1 as const;",
			"export class ValidationError extends Error",
			"export function isEmail(",
		})
		code := mustFileContent(t, files, "acme/v1/user_validate.ts")
		assertContainsAll(t, code, []string{
			`import * as _ev from "../../_easyvalidate_runtime.ts";`,
			`} from "./user_pb.ts";`,
		})
	})

	t.Run("no_ext_and_emit_empty_false", func(t *testing.T) {
		t.Parallel()

		files := renderFixture(t, fds, "lang=typescript,ts_import_ext=none,emit_empty=false")
		code := mustFileContent(t, files, "acme/v1/user_validate.ts")
		assertContainsAll(t, code, []string{
			`} from "./user_pb";`,
		})
		if strings.Contains(code, "export function validateEmptyNote(") {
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
    string: { email: true }
  }];
  int32 age = 2 [(val.v1.field) = {
    int32: { gte: 18, lte: 120 }
  }];
  string tag = 3 [(val.v1.field) = {
    contexts: ["create", "update"]
    shadow: true
    string: { pattern: "(?i)^[a-z0-9_-]+$" }
  }];
  google.protobuf.Timestamp created_at = 4 [(val.v1.field) = {
    timestamp: { lt_now: true }
  }];
  google.protobuf.FieldMask update_mask = 5;
  User manager = 6;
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
