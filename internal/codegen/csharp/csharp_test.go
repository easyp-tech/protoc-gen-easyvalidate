package csharp_test

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/csharp"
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

func TestCSharpNamingConventions(t *testing.T) {
	t.Parallel()

	fdp := &descriptorpb.FileDescriptorProto{
		Name:    new("orders/v1/filename-with-dash.proto"),
		Package: new("orders.v1_alpha"),
		Syntax:  new("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: new("Order"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: new("user_id"), Number: new(int32(1)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: new("order"), Number: new(int32(2)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: new("types"), Number: new(int32(3)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: new("descriptor"), Number: new(int32(4)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: new("parser"), Number: new(int32(5)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: new("under_1_number"), Number: new(int32(6)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum()},
					{Name: new("card_token"), Number: new(int32(7)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), OneofIndex: new(int32(0))},
				},
				OneofDecl: []*descriptorpb.OneofDescriptorProto{
					{Name: new("pay_method")},
				},
				NestedType: []*descriptorpb.DescriptorProto{
					{Name: new("LineItem")},
				},
			},
		},
	}

	fd := buildTestFileDescriptor(t, fdp)
	if got := csharp.Namespace(fd); got != "Orders.V1Alpha" {
		t.Fatalf("Namespace = %q, want %q", got, "Orders.V1Alpha")
	}
	if got := csharp.OutputPath(fd.Path(), ""); got != "orders/v1/FilenameWithDash.Validate.g.cs" {
		t.Fatalf("OutputPath default = %q", got)
	}
	if got := csharp.OutputPath(fd.Path(), ".Val.cs"); got != "orders/v1/FilenameWithDash.Val.cs" {
		t.Fatalf("OutputPath custom = %q", got)
	}

	orderMD := fd.Messages().ByName("Order")
	if got := csharp.MessageTypeFQN(orderMD); got != "global::Orders.V1Alpha.Order" {
		t.Fatalf("MessageTypeFQN(Order) = %q", got)
	}
	if got := csharp.MessageTypeFQN(orderMD.Messages().ByName("LineItem")); got != "global::Orders.V1Alpha.Order.Types.LineItem" {
		t.Fatalf("MessageTypeFQN(Order.LineItem) = %q", got)
	}

	wantProps := map[string]string{
		"user_id":        "UserId",
		"order":          "Order_",
		"types":          "Types_",
		"descriptor":     "Descriptor_",
		"parser":         "Parser_",
		"under_1_number": "Under1Number",
	}
	for fieldName, want := range wantProps {
		fld := orderMD.Fields().ByName(protoreflect.Name(fieldName))
		if got := csharp.PropertyName(fld); got != want {
			t.Errorf("PropertyName(%q) = %q, want %q", fieldName, got, want)
		}
	}
	if got := csharp.OneofPascalName(orderMD.Oneofs().ByName("pay_method")); got != "PayMethod" {
		t.Errorf("OneofPascalName = %q, want %q", got, "PayMethod")
	}
}

func TestCSharpExplicitNamespaceOption(t *testing.T) {
	t.Parallel()

	fd := buildTestFileDescriptor(t, &descriptorpb.FileDescriptorProto{
		Name:    new("acme/v1/user.proto"),
		Package: new("acme.v1"),
		Options: &descriptorpb.FileOptions{
			CsharpNamespace: new("Acme.Custom.Users"),
		},
	})
	if got := csharp.Namespace(fd); got != "Acme.Custom.Users" {
		t.Fatalf("Namespace = %q, want %q", got, "Acme.Custom.Users")
	}
}

func TestCSharpPipelineRegistration(t *testing.T) {
	t.Parallel()

	langs := pipeline.RegisteredLanguages()
	if !slices.Contains(langs, codegen.LangCSharp) {
		t.Fatalf("expected %q in pipeline.RegisteredLanguages(), got %v", codegen.LangCSharp, langs)
	}
}

func TestCSharpRenderPackageAndInline(t *testing.T) {
	t.Parallel()

	fdp := &descriptorpb.FileDescriptorProto{
		Name:    new("shop/v1/order.proto"),
		Package: new("shop.v1"),
		Syntax:  new("proto3"),
		Options: &descriptorpb.FileOptions{
			CsharpNamespace: new("Shop.V1.Orders"),
		},
		EnumType: []*descriptorpb.EnumDescriptorProto{
			{
				Name: new("Status"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: new("STATUS_UNSPECIFIED"), Number: new(int32(0))},
					{Name: new("STATUS_OPEN"), Number: new(int32(1))},
					{Name: new("STATUS_ACTIVE"), Number: new(int32(1))}, // alias number!
				},
				Options: &descriptorpb.EnumOptions{AllowAlias: new(true)},
			},
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: new("Outer"),
				NestedType: []*descriptorpb.DescriptorProto{
					{
						Name: new("Inner"),
						Field: []*descriptorpb.FieldDescriptorProto{
							{Name: new("email"), Number: new(int32(1)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
							{Name: new("status"), Number: new(int32(2)), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(), TypeName: new(".shop.v1.Status")},
						},
					},
				},
			},
		},
	}

	fd := buildTestFileDescriptor(t, fdp)
	outerMD := fd.Messages().ByName("Outer")
	innerMD := outerMD.Messages().ByName("Inner")
	emailFD := innerMD.Fields().ByName("email")
	statusFD := innerMD.Fields().ByName("status")

	minLen := uint64(3)
	pat := `^[a-z]+$`
	irFile := &valir.File{
		Path:       fd.Path(),
		Package:    string(fd.Package()),
		Syntax:     fd.Syntax(),
		Descriptor: fd,
		ExportedCodes: []valir.CodeDef{
			{ConstName: "CodeEmailInvalid", Code: "EMAIL_INVALID"},
		},
		Assets: valir.FileAssets{
			Regexes: []valir.RegexAsset{
				{ID: "_evRe_deadbeef", Pattern: pat},
			},
		},
		Messages: []*valir.Message{
			{
				Name:          "Outer",
				FullName:      string(outerMD.FullName()),
				ProtoName:     "Outer",
				HasValidation: false,
				Descriptor:    outerMD,
				Nested: []*valir.Message{
					{
						Name:          "Outer_Inner",
						FullName:      string(innerMD.FullName()),
						ProtoName:     "Inner",
						HasOwnRules:   true,
						HasValidation: true,
						Descriptor:    innerMD,
						Fields: []*valir.Field{
							{
								Name:        "email",
								Number:      1,
								Kind:        protoreflect.StringKind,
								Cardinality: protoreflect.Optional,
								Descriptor:  emailFD,
								Rules: &valir.FieldRules{
									Code: "EMAIL_INVALID",
									String: &valir.StringRules{
										MinLen:         &minLen,
										Email:          true,
										Pattern:        &pat,
										PatternAssetID: "_evRe_deadbeef",
									},
								},
							},
							{
								Name:        "status",
								Number:      2,
								Kind:        protoreflect.EnumKind,
								Cardinality: protoreflect.Optional,
								Descriptor:  statusFD,
								Rules: &valir.FieldRules{
									Enum: &valir.EnumRules{DefinedOnly: true},
								},
							},
						},
					},
				},
			},
		},
	}

	for _, mode := range []codegen.RuntimeMode{codegen.RuntimePackage, codegen.RuntimeInline} {
		req := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{fdp.GetName()},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{fdp},
			Parameter:      new("lang=csharp,emit_empty=false,runtime=" + mode.String()),
		}
		opts, err := codegen.ParseOptions(req.GetParameter())
		if err != nil {
			t.Fatalf("ParseOptions(%s): %v", mode, err)
		}
		codegen.PrepareRequestForProtogen(req, opts)
		optParser := codegen.NewOptionsParser()
		plugin, err := (protogen.Options{ParamFunc: optParser.Set}).New(req)
		if err != nil {
			t.Fatalf("protogen.New(%s): %v", mode, err)
		}
		parsedOpts, _ := optParser.Options()

		renderer := csharp.NewRenderer()
		err = renderer.Render(codegen.RenderContext{
			Plugin:      plugin,
			Options:     parsedOpts,
			FilesByPath: map[string]protoreflect.FileDescriptor{fd.Path(): fd},
		}, []*valir.File{irFile})
		if err != nil {
			t.Fatalf("Render(%s): %v", mode, err)
		}

		resp := plugin.Response()
		if resp.GetError() != "" {
			t.Fatalf("plugin response error (%s): %s", mode, resp.GetError())
		}
		wantFiles := 1
		if mode == codegen.RuntimeInline {
			wantFiles = 2
		}
		if len(resp.GetFile()) != wantFiles {
			t.Fatalf("mode %s emitted %d files, want %d", mode, len(resp.GetFile()), wantFiles)
		}

		valFile := resp.GetFile()[0]
		if valFile.GetName() != "shop/v1/Order.Validate.g.cs" {
			t.Fatalf("validator file name = %q", valFile.GetName())
		}
		src := valFile.GetContent()
		checks := []string{
			"namespace Shop.V1.Orders",
			"public static class OrderValidationCodes",
			`public const string EmailInvalid = "EMAIL_INVALID";`,
			"public sealed partial class Outer\n",
			"public static partial class Types",
			"public sealed partial class Inner : global::EasyP.Validate.Runtime.IValidatable",
			"FormatValidators.Utf8Len(",
			"FormatValidators.CompileRegex(",
			"is 0 or 1)",
		}
		for _, want := range checks {
			if !strings.Contains(src, want) {
				t.Errorf("mode %s output missing %q\n---\n%s", mode, want, src)
			}
		}
		if strings.Contains(src, "public sealed partial class Outer : global::EasyP.Validate.Runtime.IValidatable") {
			t.Errorf("emit_empty=false should not attach IValidatable to Outer")
		}

		if mode == codegen.RuntimeInline {
			inlineFile := resp.GetFile()[1]
			if inlineFile.GetName() != runtimeembed.CSharpInlineFileName {
				t.Fatalf("inline file name = %q, want %q", inlineFile.GetName(), runtimeembed.CSharpInlineFileName)
			}
			if !strings.Contains(inlineFile.GetContent(), "public interface IValidatable") {
				t.Fatal("inline file missing IValidatable")
			}
		}
	}
}
