package codegen_test

import (
	"testing"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
)

func TestCaseConversions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input     string
		snake     string
		screaming string
		pascal    string
		camel     string
	}{
		{"", "", "", "", ""},
		{"___", "", "", "", ""},
		{"user_id", "user_id", "USER_ID", "UserId", "userId"},
		{"userID", "user_id", "USER_ID", "UserId", "userId"},
		{"HTTPHeaderName", "http_header_name", "HTTP_HEADER_NAME", "HttpHeaderName", "httpHeaderName"},
		{"getHTTPResponseCode", "get_http_response_code", "GET_HTTP_RESPONSE_CODE", "GetHttpResponseCode", "getHttpResponseCode"},
		{"ipv4_address", "ipv4_address", "IPV4_ADDRESS", "Ipv4Address", "ipv4Address"},
		{"ipv4Address", "ipv4_address", "IPV4_ADDRESS", "Ipv4Address", "ipv4Address"},
		{"field1Name", "field1_name", "FIELD1_NAME", "Field1Name", "field1Name"},
		{"XML2JSON", "xml2_json", "XML2_JSON", "Xml2Json", "xml2Json"},
		{"kebab-case.dotted/path", "kebab_case_dotted_path", "KEBAB_CASE_DOTTED_PATH", "KebabCaseDottedPath", "kebabCaseDottedPath"},
		{"FOO_BAR", "foo_bar", "FOO_BAR", "FooBar", "fooBar"},
		{"_leading_trailing_", "leading_trailing", "LEADING_TRAILING", "LeadingTrailing", "leadingTrailing"},
		{"a", "a", "A", "A", "a"},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			if got := codegen.ToSnake(tc.input); got != tc.snake {
				t.Errorf("ToSnake(%q) = %q, want %q", tc.input, got, tc.snake)
			}
			if got := codegen.ToScreamingSnake(tc.input); got != tc.screaming {
				t.Errorf("ToScreamingSnake(%q) = %q, want %q", tc.input, got, tc.screaming)
			}
			if got := codegen.ToPascal(tc.input); got != tc.pascal {
				t.Errorf("ToPascal(%q) = %q, want %q", tc.input, got, tc.pascal)
			}
			if got := codegen.ToCamel(tc.input); got != tc.camel {
				t.Errorf("ToCamel(%q) = %q, want %q", tc.input, got, tc.camel)
			}
		})
	}
}

func TestEscapeKeywordAllLanguages(t *testing.T) {
	t.Parallel()

	cases := []struct {
		lang string
		name string
		want string
		isKW bool
	}{
		// Go
		{"go", "type", "type_", true},
		{"go", "func", "func_", true},
		{"go", "user", "user", false},
		// Python (+ alias)
		{"python", "class", "class_", true},
		{"py", "from", "from_", true},
		{"py", "None", "None_", true},
		{"python", "value", "value", false},
		// TypeScript (+ alias)
		{"typescript", "default", "default_", true},
		{"ts", "implements", "implements_", true},
		{"ts", "message", "message", false},
		// Java
		{"java", "synchronized", "synchronized_", true},
		{"java", "_", "__", true},
		{"java", "record", "record", false},
		// Kotlin (+ alias)
		{"kotlin", "in", "`in`", true},
		{"kt", "object", "`object`", true},
		{"kt", "when", "`when`", true},
		{"kotlin", "inline", "inline", false},
		// Swift
		{"swift", "class", "`class`", true},
		{"swift", "default", "`default`", true},
		{"swift", "Self", "`Self`", true},
		{"swift", "email", "email", false},
		// Dart
		{"dart", "rethrow", "rethrow_", true},
		{"dart", "in", "in_", true},
		{"dart", "field", "field", false},
		// Rust (+ alias, special non-raw keywords vs r# keywords)
		{"rust", "type", "r#type", true},
		{"rs", "match", "r#match", true},
		{"rs", "gen", "r#gen", true},
		{"rust", "crate", "crate_", true},
		{"rust", "self", "self_", true},
		{"rust", "super", "super_", true},
		{"rust", "Self", "Self_", true},
		{"rust", "order", "order", false},
		// C# (+ alias)
		{"csharp", "event", "@event", true},
		{"cs", "namespace", "@namespace", true},
		{"cs", "order", "order", false},
		// C++
		{"cpp", "template", "template_", true},
		{"cpp", "co_await", "co_await_", true},
		{"cpp", "and", "and_", true},
		{"cpp", "field", "field", false},
		// Edge cases
		{"go", "", "", false},
		{"unknown", "class", "class", false},
		{"python", "for in", "for in", false},
	}

	for _, tc := range cases {
		t.Run(tc.lang+"_"+tc.name, func(t *testing.T) {
			t.Parallel()
			if got := codegen.IsKeyword(tc.name, tc.lang); got != tc.isKW {
				t.Errorf("IsKeyword(%q, %q) = %v, want %v", tc.name, tc.lang, got, tc.isKW)
			}
			if got := codegen.EscapeKeyword(tc.name, tc.lang); got != tc.want {
				t.Errorf("EscapeKeyword(%q, %q) = %q, want %q", tc.name, tc.lang, got, tc.want)
			}
		})
	}
}
