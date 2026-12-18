package codegen_test

import (
	"errors"
	"testing"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func TestDefaultOptions(t *testing.T) {
	t.Parallel()

	opts := codegen.DefaultOptions()
	if opts.Lang != codegen.LangGo {
		t.Fatalf("Lang = %q, want %q", opts.Lang, codegen.LangGo)
	}
	if opts.APILevel != codegen.APILevelAuto {
		t.Fatalf("APILevel = %v, want APILevelAuto", opts.APILevel)
	}
	if !opts.EmitEmpty {
		t.Fatal("EmitEmpty = false, want true")
	}
	if opts.CompatPGV {
		t.Fatal("CompatPGV = true, want false")
	}
	if opts.UniqueCodes != valir.UniqueCodesError {
		t.Fatalf("UniqueCodes = %v, want UniqueCodesError", opts.UniqueCodes)
	}
	if opts.Runtime != codegen.RuntimePackage {
		t.Fatalf("Runtime = %v, want RuntimePackage", opts.Runtime)
	}
	if opts.TSTarget != codegen.DefaultTSTarget {
		t.Fatalf("TSTarget = %q, want %q", opts.TSTarget, codegen.DefaultTSTarget)
	}
	if opts.TSImportExt != codegen.DefaultTSImportExt {
		t.Fatalf("TSImportExt = %q, want %q", opts.TSImportExt, codegen.DefaultTSImportExt)
	}
	if opts.SwiftVisibility != codegen.DefaultSwiftVisibility {
		t.Fatalf("SwiftVisibility = %q, want %q", opts.SwiftVisibility, codegen.DefaultSwiftVisibility)
	}
	if opts.CPPHeaderExt != codegen.DefaultCPPHeaderExt {
		t.Fatalf("CPPHeaderExt = %q, want %q", opts.CPPHeaderExt, codegen.DefaultCPPHeaderExt)
	}
	if opts.CSharpFileExt != codegen.DefaultCSharpFileExt {
		t.Fatalf("CSharpFileExt = %q, want %q", opts.CSharpFileExt, codegen.DefaultCSharpFileExt)
	}
}

func TestNormalizeLang(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input string
		want  string
	}{
		{"go", codegen.LangGo},
		{" GO ", codegen.LangGo},
		{"python", codegen.LangPython},
		{"py", codegen.LangPython},
		{"PY", codegen.LangPython},
		{"typescript", codegen.LangTypeScript},
		{"ts", codegen.LangTypeScript},
		{"java", codegen.LangJava},
		{"kotlin", codegen.LangKotlin},
		{"kt", codegen.LangKotlin},
		{"swift", codegen.LangSwift},
		{"dart", codegen.LangDart},
		{"rust", codegen.LangRust},
		{"rs", codegen.LangRust},
		{"csharp", codegen.LangCSharp},
		{"cs", codegen.LangCSharp},
		{"cpp", codegen.LangCPP},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			got, err := codegen.NormalizeLang(tc.input)
			if err != nil {
				t.Fatalf("NormalizeLang(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeLang(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}

	for _, bad := range []string{"", "   ", "cobol", "ruby", "c++", "golang"} {
		t.Run("invalid_"+bad, func(t *testing.T) {
			t.Parallel()
			_, err := codegen.NormalizeLang(bad)
			if !errors.Is(err, codegen.ErrUnsupportedLang) {
				t.Fatalf("NormalizeLang(%q) err = %v, want ErrUnsupportedLang", bad, err)
			}
		})
	}
}

func TestParseOptionsValid(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		raw   string
		check func(t *testing.T, opts codegen.Options)
	}{
		{
			name: "empty_uses_defaults",
			raw:  "   ",
			check: func(t *testing.T, opts codegen.Options) {
				t.Helper()
				if opts != codegen.DefaultOptions() {
					t.Fatalf("got %+v, want %+v", opts, codegen.DefaultOptions())
				}
			},
		},
		{
			name: "python_inline_runtime",
			raw:  "lang=py,runtime=inline,emit_empty=false,compat_pgv,unique_codes=warn,code_prefix=APP_",
			check: func(t *testing.T, opts codegen.Options) {
				t.Helper()
				if opts.Lang != codegen.LangPython || opts.Runtime != codegen.RuntimeInline {
					t.Fatalf("got lang=%q runtime=%v", opts.Lang, opts.Runtime)
				}
				if opts.EmitEmpty || !opts.CompatPGV || opts.UniqueCodes != valir.UniqueCodesWarn || opts.CodePrefix != "APP_" {
					t.Fatalf("unexpected opts: %+v", opts)
				}
			},
		},
		{
			name: "ts_options_none_ext",
			raw:  "lang=ts,runtime=package,ts_target=protobuf-es,ts_import_ext=none",
			check: func(t *testing.T, opts codegen.Options) {
				t.Helper()
				if opts.Lang != codegen.LangTypeScript || opts.TSTarget != "protobuf-es" || opts.TSImportExt != "" {
					t.Fatalf("unexpected ts opts: %+v", opts)
				}
			},
		},
		{
			name: "ts_import_ext_empty_and_ts",
			raw:  "lang=typescript,ts_import_ext=.ts",
			check: func(t *testing.T, opts codegen.Options) {
				t.Helper()
				if opts.TSImportExt != ".ts" {
					t.Fatalf("TSImportExt = %q, want .ts", opts.TSImportExt)
				}
			},
		},
		{
			name: "ts_import_ext_blank",
			raw:  "lang=ts,ts_import_ext=",
			check: func(t *testing.T, opts codegen.Options) {
				t.Helper()
				if opts.TSImportExt != "" {
					t.Fatalf("TSImportExt = %q, want empty", opts.TSImportExt)
				}
			},
		},
		{
			name: "swift_cpp_csharp_options",
			raw:  "lang=cs,swift_visibility=internal,cpp_header_ext=.hpp,csharp_file_ext=.Val.cs",
			check: func(t *testing.T, opts codegen.Options) {
				t.Helper()
				if opts.Lang != codegen.LangCSharp || opts.SwiftVisibility != "internal" ||
					opts.CPPHeaderExt != ".hpp" || opts.CSharpFileExt != ".Val.cs" {
					t.Fatalf("unexpected target opts: %+v", opts)
				}
			},
		},
		{
			name: "protogen_passthrough_and_api_levels",
			raw:  "paths=source_relative,module=example.com/mod,annotate_code,Mfoo.proto=bar,apilevelMfoo.proto=API_OPAQUE,default_api_level=API_HYBRID,api_level=opaque",
			check: func(t *testing.T, opts codegen.Options) {
				t.Helper()
				if opts.APILevel != codegen.APILevelOpaque {
					t.Fatalf("APILevel = %v, want APILevelOpaque", opts.APILevel)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, err := codegen.ParseOptions(tc.raw)
			if err != nil {
				t.Fatalf("ParseOptions(%q) unexpected error: %v", tc.raw, err)
			}
			tc.check(t, opts)
		})
	}
}

func TestParseOptionsErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		raw     string
		wantErr error
	}{
		{"lang=cobol", codegen.ErrUnsupportedLang},
		{"lang=", codegen.ErrUnsupportedLang},
		{"runtime=bundled", codegen.ErrInvalidRuntime},
		{"ts_target=ts-proto", codegen.ErrInvalidTSTarget},
		{"ts_import_ext=.mjs", codegen.ErrInvalidTSImportExt},
		{"swift_visibility=private", codegen.ErrInvalidSwiftVisibility},
		{"cpp_header_ext=.hxx", codegen.ErrInvalidCPPHeaderExt},
		{"csharp_file_ext=Validate.cs", codegen.ErrInvalidCSharpFileExt},
		{"csharp_file_ext=.txt", codegen.ErrInvalidCSharpFileExt},
		{"csharp_file_ext=../bad.cs", codegen.ErrInvalidCSharpFileExt},
		{"csharp_file_ext=", codegen.ErrInvalidCSharpFileExt},
		{"unique_codes=maybe", codegen.ErrInvalidUniqueCodes},
		{"api_level=invalid", codegen.ErrInvalidAPILevel},
		{"default_api_level=invalid", codegen.ErrInvalidAPILevel},
		{"emit_empty=notabool", codegen.ErrInvalidBool},
		{"unknown_opt=1", codegen.ErrUnknownOption},
	}

	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()
			_, err := codegen.ParseOptions(tc.raw)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ParseOptions(%q) err = %v, want %v", tc.raw, err, tc.wantErr)
			}
		})
	}
}

func TestRuntimeModeString(t *testing.T) {
	t.Parallel()

	if got := codegen.RuntimePackage.String(); got != "package" {
		t.Fatalf("RuntimePackage.String() = %q, want package", got)
	}
	if got := codegen.RuntimeInline.String(); got != "inline" {
		t.Fatalf("RuntimeInline.String() = %q, want inline", got)
	}
	if got := codegen.RuntimeMode(99).String(); got != "unknown" {
		t.Fatalf("RuntimeMode(99).String() = %q, want unknown", got)
	}
}

func TestRenderContextEmitFile(t *testing.T) {
	t.Parallel()

	// Nil plugin must be a safe no-op.
	var emptyCtx codegen.RenderContext
	emptyCtx.EmitFile("ignored.txt", "content")

	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"demo/v1/demo.proto"},
		ProtoFile: []*descriptorpb.FileDescriptorProto{
			{
				Name:    new("demo/v1/demo.proto"),
				Package: new("demo.v1"),
				Syntax:  new("proto3"),
			},
		},
	}
	opts := codegen.DefaultOptions()
	opts.Lang = codegen.LangPython
	codegen.PrepareRequestForProtogen(req, opts)

	plugin, err := (protogen.Options{}).New(req)
	if err != nil {
		t.Fatalf("protogen.New: %v", err)
	}

	ctx := codegen.RenderContext{
		Plugin:  plugin,
		Options: opts,
	}
	wantContent := "# generated\nprint('ok')\n"
	ctx.EmitFile("demo/v1/demo_validate.py", wantContent)

	resp := plugin.Response()
	if resp.GetError() != "" {
		t.Fatalf("unexpected plugin error: %s", resp.GetError())
	}
	if len(resp.GetFile()) != 1 {
		t.Fatalf("got %d files, want 1", len(resp.GetFile()))
	}
	gotFile := resp.GetFile()[0]
	if gotFile.GetName() != "demo/v1/demo_validate.py" {
		t.Fatalf("file name = %q, want demo/v1/demo_validate.py", gotFile.GetName())
	}
	if gotFile.GetContent() != wantContent {
		t.Fatalf("file content = %q, want exact verbatim %q", gotFile.GetContent(), wantContent)
	}
}
