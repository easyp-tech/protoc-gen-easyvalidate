package swift_test

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/swift"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/pipeline"
	runtimeembed "github.com/easyp-tech/protoc-gen-easyvalidate/runtime"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func buildTestFileDescriptor(t *testing.T, fdp *descriptorpb.FileDescriptorProto) protoreflect.FileDescriptor {
	t.Helper()

	fds := &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{fdp}}
	reg, err := protodesc.NewFiles(fds)
	if err != nil {
		t.Fatalf("protodesc.NewFiles: %v", err)
	}
	fd, err := reg.FindFileByPath(fdp.GetName())
	if err != nil {
		t.Fatalf("FindFileByPath(%q): %v", fdp.GetName(), err)
	}

	return fd
}

func TestSwiftNamingConventions(t *testing.T) {
	t.Parallel()

	fdp := &descriptorpb.FileDescriptorProto{
		Name:    new("orders/v1/order.proto"),
		Package: new("orders.v1_alpha"),
		Syntax:  new("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: new("Order"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: new("user_id"), Number: new(int32(1)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: new("http_url"), Number: new(int32(2)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: new("in"), Number: new(int32(3)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), OneofIndex: new(int32(0))},
					{Name: new("has_foo"), Number: new(int32(4)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_BOOL.Enum(), Proto3Optional: new(true), OneofIndex: new(int32(1))},
					{Name: new("description"), Number: new(int32(5)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: new("clear_item"), Number: new(int32(6)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
				},
				OneofDecl: []*descriptorpb.OneofDescriptorProto{
					{Name: new("default")},
					{Name: new("_has_foo")},
				},
				NestedType: []*descriptorpb.DescriptorProto{
					{Name: new("Type")},
					{Name: new("TypeMessage")},
				},
			},
		},
	}

	fd := buildTestFileDescriptor(t, fdp)
	if got := swift.TypePrefix(fd); got != "Orders_V1Alpha_" {
		t.Fatalf("TypePrefix = %q, want %q", got, "Orders_V1Alpha_")
	}

	orderMD := fd.Messages().ByName("Order")
	if got := swift.MessageTypeName(orderMD); got != "Orders_V1Alpha_Order" {
		t.Fatalf("MessageTypeName(Order) = %q, want %q", got, "Orders_V1Alpha_Order")
	}
	if got := swift.MessageTypeName(orderMD.Messages().ByName("Type")); got != "Orders_V1Alpha_Order.TypeMessage" {
		t.Fatalf("MessageTypeName(Order.Type) = %q, want %q", got, "Orders_V1Alpha_Order.TypeMessage")
	}
	if got := swift.MessageTypeName(orderMD.Messages().ByName("TypeMessage")); got != "Orders_V1Alpha_Order.TypeMessageMessage" {
		t.Fatalf("MessageTypeName(Order.TypeMessage) = %q, want %q", got, "Orders_V1Alpha_Order.TypeMessageMessage")
	}

	cases := []struct {
		field      string
		wantProp   string
		wantHas    string
		wantDotted string
	}{
		{"user_id", "userID", "hasUserID", ".userID"},
		{"http_url", "httpURL", "hasHTTPURL", ".httpURL"},
		{"in", "`in`", "hasIn", ".in"},
		{"has_foo", "hasFoo_p", "hasHasFoo_p", ".hasFoo_p"},
		{"description", "description_p", "hasDescription_p", ".description_p"},
		{"clear_item", "clearItem_p", "hasClearItem_p", ".clearItem_p"},
	}
	for _, tc := range cases {
		fld := orderMD.Fields().ByName(protoreflect.Name(tc.field))
		if got := swift.FieldPropertyName(fld); got != tc.wantProp {
			t.Errorf("FieldPropertyName(%q) = %q, want %q", tc.field, got, tc.wantProp)
		}
		if got := swift.FieldHasName(fld); got != tc.wantHas {
			t.Errorf("FieldHasName(%q) = %q, want %q", tc.field, got, tc.wantHas)
		}
		if got := swift.OneofDottedCaseName(fld); got != tc.wantDotted {
			t.Errorf("OneofDottedCaseName(%q) = %q, want %q", tc.field, got, tc.wantDotted)
		}
	}

	od := orderMD.Oneofs().ByName("default")
	if got := swift.OneofPropertyName(od); got != "`default`" {
		t.Errorf("OneofPropertyName(default) = %q, want %q", got, "`default`")
	}
}

func TestSwiftPrefixOption(t *testing.T) {
	t.Parallel()

	explicit := buildTestFileDescriptor(t, &descriptorpb.FileDescriptorProto{
		Name:    new("acme/v1/user.proto"),
		Package: new("acme.v1"),
		Syntax:  new("proto3"),
		Options: &descriptorpb.FileOptions{SwiftPrefix: new("AC")},
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: new("User")},
		},
	})
	if got := swift.MessageTypeName(explicit.Messages().ByName("User")); got != "ACUser" {
		t.Fatalf("explicit swift_prefix: got %q, want %q", got, "ACUser")
	}

	emptyPrefix := buildTestFileDescriptor(t, &descriptorpb.FileDescriptorProto{
		Name:    new("acme/v1/empty.proto"),
		Package: new("acme.v1"),
		Syntax:  new("proto3"),
		Options: &descriptorpb.FileOptions{SwiftPrefix: new("")},
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: new("User")},
		},
	})
	if got := swift.MessageTypeName(emptyPrefix.Messages().ByName("User")); got != "User" {
		t.Fatalf("empty swift_prefix: got %q, want %q", got, "User")
	}
}

func TestSwiftRendererPackageAndInlineModes(t *testing.T) {
	t.Parallel()

	if !slices.Contains(pipeline.RegisteredLanguages(), codegen.LangSwift) {
		t.Fatalf("pipeline.RegisteredLanguages() missing %q: %v", codegen.LangSwift, pipeline.RegisteredLanguages())
	}

	fdp := &descriptorpb.FileDescriptorProto{
		Name:    new("demo/v1/user.proto"),
		Package: new("demo.v1"),
		Syntax:  new("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: new("User"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: new("email"), Number: new(int32(1)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
				},
			},
		},
	}
	fd := buildTestFileDescriptor(t, fdp)
	msgMD := fd.Messages().ByName("User")
	emailFD := msgMD.Fields().ByName("email")

	irFile := &valir.File{
		Path:       fd.Path(),
		Package:    string(fd.Package()),
		Descriptor: fd,
		ExportedCodes: []valir.CodeDef{
			{ConstName: "CodeUserEmailInvalid", Code: "USER_EMAIL_INVALID", Location: "demo/v1/user.proto:User.email"},
		},
		Messages: []*valir.Message{
			{
				Name:          "User",
				FullName:      string(msgMD.FullName()),
				ProtoName:     "User",
				HasOwnRules:   true,
				HasValidation: true,
				Descriptor:    msgMD,
				Fields: []*valir.Field{
					{
						Name:        "email",
						Number:      1,
						Kind:        protoreflect.StringKind,
						Cardinality: protoreflect.Optional,
						Descriptor:  emailFD,
						Rules: &valir.FieldRules{
							Code: "USER_EMAIL_INVALID",
							String: &valir.StringRules{
								Email: true,
							},
						},
					},
				},
			},
		},
	}

	renderWithParams := func(params string) *pluginpb.CodeGeneratorResponse {
		req := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{fdp.GetName()},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{proto.CloneOf(fdp)},
			Parameter:      new(params),
		}
		opts, err := codegen.ParseOptions(params)
		if err != nil {
			t.Fatalf("ParseOptions(%q): %v", params, err)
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
		err = swift.NewRenderer().Render(codegen.RenderContext{
			Plugin:      plugin,
			Options:     parsedOpts,
			FilesByPath: map[string]protoreflect.FileDescriptor{fd.Path(): fd},
		}, []*valir.File{irFile})
		if err != nil {
			t.Fatalf("Render(%q): %v", params, err)
		}

		return plugin.Response()
	}

	// Package mode + public visibility
	pkgResp := renderWithParams("lang=swift,runtime=package,swift_visibility=public")
	if len(pkgResp.GetFile()) != 1 {
		t.Fatalf("package mode file count = %d, want 1", len(pkgResp.GetFile()))
	}
	pkgFile := pkgResp.GetFile()[0]
	if pkgFile.GetName() != "demo/v1/user.validate.swift" {
		t.Fatalf("output path = %q, want %q", pkgFile.GetName(), "demo/v1/user.validate.swift")
	}
	pkgSrc := pkgFile.GetContent()
	for _, want := range []string{
		"import EasyValidateRuntime",
		"public enum Demo_V1_UserValidationCodes",
		`public static let userEmailInvalid: String = "USER_EMAIL_INVALID"`,
		"extension Demo_V1_User: EasyValidateRuntime.Validatable",
		"public func validate() throws",
		"EasyValidateRuntime.EVFormats.isEmail",
	} {
		if !strings.Contains(pkgSrc, want) {
			t.Errorf("package mode missing %q in:\n%s", want, pkgSrc)
		}
	}

	// Inline mode + internal visibility
	inlineResp := renderWithParams("lang=swift,runtime=inline,swift_visibility=internal")
	if len(inlineResp.GetFile()) != 2 {
		t.Fatalf("inline mode file count = %d, want 2", len(inlineResp.GetFile()))
	}
	valSrc := inlineResp.GetFile()[0].GetContent()
	rtFile := inlineResp.GetFile()[1]
	if rtFile.GetName() != runtimeembed.SwiftInlineFileName {
		t.Fatalf("inline runtime file = %q, want %q", rtFile.GetName(), runtimeembed.SwiftInlineFileName)
	}
	if strings.Contains(valSrc, "import EasyValidateRuntime") {
		t.Errorf("inline mode must not import EasyValidateRuntime")
	}
	for _, want := range []string{
		"internal enum Demo_V1_UserValidationCodes",
		"extension Demo_V1_User: Validatable",
		"internal func validate() throws",
		"EVFormats.isEmail",
	} {
		if !strings.Contains(valSrc, want) {
			t.Errorf("inline mode missing %q in:\n%s", want, valSrc)
		}
	}
}
