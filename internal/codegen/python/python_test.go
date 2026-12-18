package python_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/python"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func buildTestPluginAndFD(t *testing.T, fdp *descriptorpb.FileDescriptorProto, param string) (*protogen.Plugin, protoreflect.FileDescriptor) {
	t.Helper()

	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{fdp.GetName()},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{fdp},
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

	reg, err := protodesc.NewFiles(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{fdp}})
	if err != nil {
		t.Fatalf("protodesc.NewFiles: %v", err)
	}
	fd, err := reg.FindFileByPath(fdp.GetName())
	if err != nil {
		t.Fatalf("FindFileByPath: %v", err)
	}

	return plugin, fd
}

func makeSampleProtoFile(name string) *descriptorpb.FileDescriptorProto {
	return &descriptorpb.FileDescriptorProto{
		Name:    new(name),
		Package: new("acme.v1"),
		Syntax:  new("proto3"),
		EnumType: []*descriptorpb.EnumDescriptorProto{
			{
				Name: new("Status"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: new("STATUS_UNSPECIFIED"), Number: new(int32(0))},
					{Name: new("STATUS_ACTIVE"), Number: new(int32(1))},
				},
			},
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: new("User"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     new("email"),
						Number:   new(int32(1)),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: new("email"),
					},
					{
						Name:     new("from"),
						Number:   new(int32(2)),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: new("from"),
					},
					{
						Name:     new("score"),
						Number:   new(int32(3)),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_FLOAT.Enum(),
						JsonName: new("score"),
					},
					{
						Name:     new("status"),
						Number:   new(int32(4)),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(),
						TypeName: new(".acme.v1.Status"),
						JsonName: new("status"),
					},
					{
						Name:     new("payload"),
						Number:   new(int32(5)),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_BYTES.Enum(),
						JsonName: new("payload"),
					},
				},
			},
			{
				Name: new("Empty"),
			},
		},
	}
}

func makeSampleIRFile(fd protoreflect.FileDescriptor) *valir.File {
	userMD := fd.Messages().ByName("User")
	emptyMD := fd.Messages().ByName("Empty")
	emailFD := userMD.Fields().ByName("email")
	fromFD := userMD.Fields().ByName("from")
	scoreFD := userMD.Fields().ByName("score")
	statusFD := userMD.Fields().ByName("status")
	payloadFD := userMD.Fields().ByName("payload")

	minLen := uint64(3)
	scoreMin := float32(0.1)
	finiteTrue := true
	pat := `^[a-z]+$`

	userMsg := &valir.Message{
		Name:          "User",
		FullName:      "acme.v1.User",
		ProtoName:     "User",
		HasOwnRules:   true,
		HasValidation: true,
		ContextNames:  []string{"create", "patch"},
		Descriptor:    userMD,
		Fields: []*valir.Field{
			{
				Name:        "email",
				Number:      1,
				Kind:        protoreflect.StringKind,
				Cardinality: protoreflect.Optional,
				Descriptor:  emailFD,
				Rules: &valir.FieldRules{
					Required: true,
					Code:     "ACME_USER_EMAIL_INVALID",
					Contexts: []string{"create"},
					String:   &valir.StringRules{Email: true, MinLen: &minLen},
				},
			},
			{
				Name:        "from",
				Number:      2,
				Kind:        protoreflect.StringKind,
				Cardinality: protoreflect.Optional,
				Descriptor:  fromFD,
				Rules: &valir.FieldRules{
					Shadow: true,
					String: &valir.StringRules{Pattern: &pat, PatternAssetID: "_evRe_abc"},
				},
			},
			{
				Name:        "score",
				Number:      3,
				Kind:        protoreflect.FloatKind,
				Cardinality: protoreflect.Optional,
				Descriptor:  scoreFD,
				Rules: &valir.FieldRules{
					Float: &valir.NumericRules[float32]{
						RulePrefix: "float",
						Finite:     &finiteTrue,
						Gte:        &scoreMin,
					},
				},
			},
			{
				Name:        "status",
				Number:      4,
				Kind:        protoreflect.EnumKind,
				Cardinality: protoreflect.Optional,
				Descriptor:  statusFD,
				Rules: &valir.FieldRules{
					Enum: &valir.EnumRules{DefinedOnly: true, NotIn: []int32{0}},
				},
			},
			{
				Name:        "payload",
				Number:      5,
				Kind:        protoreflect.BytesKind,
				Cardinality: protoreflect.Optional,
				Descriptor:  payloadFD,
				Rules: &valir.FieldRules{
					Bytes: &valir.BytesRules{Pattern: &pat, PatternAssetID: "_evRe_abc"},
				},
			},
		},
		CEL: []*valir.CELRule{
			{
				ID:         "user.timestamp_extreme",
				Code:       "ACME_TS_EXTREME",
				Message:    "extreme timestamp check",
				Expression: "now > timestamp('0001-01-01T00:00:00Z')",
				Compiled: &valir.BinaryExpr{
					ValType: valir.ExprType{Kind: valir.ExprKindBool},
					Op:      valir.BinaryGt,
					Left:    &valir.IdentExpr{ValType: valir.ExprType{Kind: valir.ExprKindTimestamp}, Name: "now"},
					Right: &valir.LiteralExpr{
						ValType:      valir.ExprType{Kind: valir.ExprKindTimestamp},
						TimestampVal: time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC),
					},
				},
			},
		},
	}

	emptyMsg := &valir.Message{
		Name:       "Empty",
		FullName:   "acme.v1.Empty",
		ProtoName:  "Empty",
		Descriptor: emptyMD,
	}

	return &valir.File{
		Path:       fd.Path(),
		Package:    "acme.v1",
		CodePrefix: "ACME_",
		Messages:   []*valir.Message{userMsg, emptyMsg},
		Assets: valir.FileAssets{
			Regexes: []valir.RegexAsset{{ID: "_evRe_abc", Pattern: pat}},
		},
		ExportedCodes: []valir.CodeDef{
			{ConstName: "CodeAcmeUserEmailInvalid", Code: "ACME_USER_EMAIL_INVALID"},
			{ConstName: "CodeAcmeTsExtreme", Code: "ACME_TS_EXTREME"},
		},
		Descriptor: fd,
	}
}

func TestRendererPackageModeAndKeywordFields(t *testing.T) {
	t.Parallel()

	renderer := python.NewRenderer()
	if got := renderer.Language(); got != codegen.LangPython {
		t.Fatalf("Language() = %q, want %q", got, codegen.LangPython)
	}

	fdp := makeSampleProtoFile("acme/v1/user-profile.proto")
	plugin, fd := buildTestPluginAndFD(t, fdp, "lang=python,runtime=package")
	irFile := makeSampleIRFile(fd)

	err := renderer.Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     codegen.Options{Lang: codegen.LangPython, EmitEmpty: true, Runtime: codegen.RuntimePackage},
		FilesByPath: map[string]protoreflect.FileDescriptor{fd.Path(): fd},
	}, []*valir.File{irFile})
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	files := make(map[string]string)
	for _, gf := range plugin.Response().GetFile() {
		files[gf.GetName()] = gf.GetContent()
	}

	pySrc, ok := files["acme/v1/user_profile_validate.py"]
	if !ok {
		t.Fatalf("expected acme/v1/user_profile_validate.py in response, got keys: %v", keysOf(files))
	}
	pyiSrc, ok := files["acme/v1/user_profile_validate.pyi"]
	if !ok {
		t.Fatalf("expected acme/v1/user_profile_validate.pyi in response")
	}
	if _, hasInline := files["_easyvalidate_runtime/__init__.py"]; hasInline {
		t.Fatal("runtime=package must not emit inline runtime files")
	}

	mustContain := []string{
		"import easyp_validate_runtime as _ev_rt",
		"from acme.v1 import user_profile_pb2 as _pb2",
		"_ev_rt.enforce_version(1)",
		`CODE_ACME_USER_EMAIL_INVALID: str = "ACME_USER_EMAIL_INVALID"`,
		`getattr(msg, "from")`,
		"st.include_shadow",
		"_ev_rt.bytes_regex_match(",
		"_ev_rt.is_finite(",
		"0.10000000149011612",   // Exact float64 representation of float32(0.1)
		"-62135596800000000000", // Year 0001-01-01T00:00:00Z in exact nanoseconds (no int64 overflow)
		"def validate_user(",
		"def validate_empty(",
		"def validate(msg: Any) -> None:",
		"def validate_all(msg: Any) -> None:",
		"def validate_with_options(msg: Any, options: _ev_rt.ValidateOptions | None = None) -> None:",
	}
	for _, needle := range mustContain {
		if !strings.Contains(pySrc, needle) {
			t.Errorf("generated .py missing %q", needle)
		}
	}

	for _, needle := range []string{
		"CODE_ACME_USER_EMAIL_INVALID: Final[str]",
		"ValidatableMessage: TypeAlias",
		"def validate(msg: ValidatableMessage) -> None: ...",
		"def validate_user(msg: _pb2.User) -> None: ...",
	} {
		if !strings.Contains(pyiSrc, needle) {
			t.Errorf("generated .pyi missing %q", needle)
		}
	}
}

func TestRendererInlineModeAndEmitEmptyFalse(t *testing.T) {
	t.Parallel()

	renderer := python.NewRenderer()
	fdp := makeSampleProtoFile("simple.proto")
	plugin, fd := buildTestPluginAndFD(t, fdp, "lang=python,runtime=inline,emit_empty=false")
	irFile := makeSampleIRFile(fd)

	err := renderer.Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     codegen.Options{Lang: codegen.LangPython, EmitEmpty: false, Runtime: codegen.RuntimeInline},
		FilesByPath: map[string]protoreflect.FileDescriptor{fd.Path(): fd},
	}, []*valir.File{irFile})
	if err != nil {
		t.Fatalf("Render inline failed: %v", err)
	}

	files := make(map[string]string)
	for _, gf := range plugin.Response().GetFile() {
		files[gf.GetName()] = gf.GetContent()
	}

	for _, rtFile := range []string{
		"_easyvalidate_runtime/__init__.py",
		"_easyvalidate_runtime/errors.py",
		"_easyvalidate_runtime/formats.py",
		"_easyvalidate_runtime/options.py",
		"_easyvalidate_runtime/state.py",
		"_easyvalidate_runtime/version.py",
		"_easyvalidate_runtime/grpc.py",
		"_easyvalidate_runtime/py.typed",
	} {
		if _, ok := files[rtFile]; !ok {
			t.Errorf("runtime=inline missing embedded file %q", rtFile)
		}
	}

	pySrc := files["simple_validate.py"]
	if !strings.Contains(pySrc, "import _easyvalidate_runtime as _ev_rt") {
		t.Errorf("runtime=inline validator must import _easyvalidate_runtime")
	}
	if !strings.Contains(pySrc, "import simple_pb2 as _pb2") {
		t.Errorf("top-level proto must use bare import simple_pb2 as _pb2")
	}
	if strings.Contains(pySrc, "def validate_empty(") {
		t.Errorf("emit_empty=false must omit Empty message validator")
	}
}

func TestRendererFloatSpecialLiterals(t *testing.T) {
	t.Parallel()

	renderer := python.NewRenderer()
	fdp := makeSampleProtoFile("floats.proto")
	plugin, fd := buildTestPluginAndFD(t, fdp, "lang=python")
	userMD := fd.Messages().ByName("User")
	scoreFD := userMD.Fields().ByName("score")

	posInf := float32(math.Inf(1))
	negInf := float32(math.Inf(-1))
	irFile := &valir.File{
		Path:    fd.Path(),
		Package: "acme.v1",
		Messages: []*valir.Message{
			{
				Name:          "User",
				FullName:      "acme.v1.User",
				ProtoName:     "User",
				HasOwnRules:   true,
				HasValidation: true,
				Descriptor:    userMD,
				Fields: []*valir.Field{
					{
						Name:        "score",
						Number:      3,
						Kind:        protoreflect.FloatKind,
						Cardinality: protoreflect.Optional,
						Descriptor:  scoreFD,
						Rules: &valir.FieldRules{
							Float: &valir.NumericRules[float32]{
								RulePrefix: "float",
								Gt:         &negInf,
								Lt:         &posInf,
							},
						},
					},
				},
			},
		},
		Descriptor: fd,
	}

	err := renderer.Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     codegen.Options{Lang: codegen.LangPython, EmitEmpty: true, Runtime: codegen.RuntimePackage},
		FilesByPath: map[string]protoreflect.FileDescriptor{fd.Path(): fd},
	}, []*valir.File{irFile})
	if err != nil {
		t.Fatalf("Render floats failed: %v", err)
	}

	pySrc := plugin.Response().GetFile()[0].GetContent()
	if !strings.Contains(pySrc, `float("inf")`) || !strings.Contains(pySrc, `float("-inf")`) {
		t.Errorf("expected float inf/-inf literals in generated python:\n%s", pySrc)
	}
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}

	return out
}
