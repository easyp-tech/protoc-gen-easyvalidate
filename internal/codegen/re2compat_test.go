package codegen_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
)

func TestDialectForLangAndString(t *testing.T) {
	t.Parallel()

	cases := []struct {
		lang string
		want codegen.RegexDialect
		name string
	}{
		{"go", codegen.DialectRE2, "re2"},
		{"rust", codegen.DialectRE2, "re2"},
		{"rs", codegen.DialectRE2, "re2"},
		{"cpp", codegen.DialectRE2, "re2"},
		{"python", codegen.DialectPython, "python"},
		{"py", codegen.DialectPython, "python"},
		{"typescript", codegen.DialectECMA, "ecma"},
		{"ts", codegen.DialectECMA, "ecma"},
		{"dart", codegen.DialectECMA, "ecma"},
		{"java", codegen.DialectJava, "java"},
		{"kotlin", codegen.DialectJava, "java"},
		{"kt", codegen.DialectJava, "java"},
		{"swift", codegen.DialectICU, "icu"},
		{"csharp", codegen.DialectDotNet, "dotnet"},
		{"cs", codegen.DialectDotNet, "dotnet"},
	}

	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			t.Parallel()
			got, err := codegen.DialectForLang(tc.lang)
			if err != nil {
				t.Fatalf("DialectForLang(%q) error: %v", tc.lang, err)
			}
			if got != tc.want || got.String() != tc.name {
				t.Fatalf("DialectForLang(%q) = %v (%q), want %v (%q)", tc.lang, got, got.String(), tc.want, tc.name)
			}
		})
	}

	if _, err := codegen.DialectForLang("cobol"); !errors.Is(err, codegen.ErrUnsupportedLang) {
		t.Fatalf("expected ErrUnsupportedLang, got %v", err)
	}
	if got := codegen.RegexDialect(99).String(); got != "unknown" {
		t.Fatalf("RegexDialect(99).String() = %q, want unknown", got)
	}
}

func TestTranslateRE2Errors(t *testing.T) {
	t.Parallel()

	if _, err := codegen.TranslateRE2("[unclosed", codegen.DialectECMA); !errors.Is(err, codegen.ErrInvalidRE2) {
		t.Fatalf("expected ErrInvalidRE2, got %v", err)
	}
	if _, err := codegen.TranslateRE2("(?=lookahead)", codegen.DialectRE2); !errors.Is(err, codegen.ErrInvalidRE2) {
		t.Fatalf("RE2 must reject lookahead, got %v", err)
	}
	if _, err := codegen.TranslateRE2("^abc$", codegen.RegexDialect(99)); !errors.Is(err, codegen.ErrUnsupportedRegexDialect) {
		t.Fatalf("expected ErrUnsupportedRegexDialect, got %v", err)
	}
}

func TestTranslateRE2AnchorsAndInlineFlags(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		pattern string
		dialect codegen.RegexDialect
		want    codegen.TranslatedRegex
	}{
		{
			name:    "re2_verbatim",
			pattern: `(?i)\A[[:alpha:]]+\z`,
			dialect: codegen.DialectRE2,
			want:    codegen.TranslatedRegex{Pattern: `(?i)\A[[:alpha:]]+\z`},
		},
		{
			name:    "anchors_python",
			pattern: `^abc$`,
			dialect: codegen.DialectPython,
			want:    codegen.TranslatedRegex{Pattern: `\Aabc\Z`},
		},
		{
			name:    "explicit_Az_python",
			pattern: `\Aabc\z`,
			dialect: codegen.DialectPython,
			want:    codegen.TranslatedRegex{Pattern: `\Aabc\Z`},
		},
		{
			name:    "explicit_Az_ecma",
			pattern: `\Aabc\z`,
			dialect: codegen.DialectECMA,
			want:    codegen.TranslatedRegex{Pattern: `^abc$`, Flags: "u"},
		},
		{
			name:    "explicit_Az_java",
			pattern: `\Aabc\z`,
			dialect: codegen.DialectJava,
			want:    codegen.TranslatedRegex{Pattern: `\Aabc\z`},
		},
		{
			name:    "explicit_Az_icu",
			pattern: `\Aabc\z`,
			dialect: codegen.DialectICU,
			want:    codegen.TranslatedRegex{Pattern: `\Aabc\z`},
		},
		{
			name:    "explicit_Az_dotnet",
			pattern: `\Aabc\z`,
			dialect: codegen.DialectDotNet,
			want:    codegen.TranslatedRegex{Pattern: `\Aabc\z`},
		},
		{
			name:    "leading_ignore_case_ecma",
			pattern: `(?i)^[a-z0-9]+$`,
			dialect: codegen.DialectECMA,
			want:    codegen.TranslatedRegex{Pattern: `^[0-9a-z]+$`, Flags: "iu", IgnoreCase: true},
		},
		{
			name:    "leading_ignore_case_python",
			pattern: `(?i)^[a-z0-9]+$`,
			dialect: codegen.DialectPython,
			want:    codegen.TranslatedRegex{Pattern: `\A[0-9a-z]+\Z`, Flags: "i", IgnoreCase: true},
		},
		{
			name:    "leading_dotall_and_multiline_java",
			pattern: `(?sm)^a.b$`,
			dialect: codegen.DialectJava,
			want:    codegen.TranslatedRegex{Pattern: `^a.b$`, Flags: "ms", DotAll: true, Multiline: true},
		},
		{
			name:    "leading_multiline_ecma",
			pattern: `(?m)^foo$`,
			dialect: codegen.DialectECMA,
			want:    codegen.TranslatedRegex{Pattern: `^foo$`, Flags: "mu", Multiline: true},
		},
		{
			name:    "multiline_mixed_with_Az_ecma",
			pattern: `(?m)\A^foo$\z`,
			dialect: codegen.DialectECMA,
			want:    codegen.TranslatedRegex{Pattern: `^(?:^|(?<=\n))foo(?:$|(?=\n))$`, Flags: "u"},
		},
		{
			name:    "multiline_mixed_with_Az_python",
			pattern: `(?m)\A^foo$\z`,
			dialect: codegen.DialectPython,
			want:    codegen.TranslatedRegex{Pattern: `\A^foo$\Z`, Flags: "m", Multiline: true},
		},
		{
			name:    "scoped_flags_ecma_folds_case",
			pattern: `(?i:abc)(?-i:def)`,
			dialect: codegen.DialectECMA,
			want:    codegen.TranslatedRegex{Pattern: `(?:[Aa][Bb][Cc])(?:def)`, Flags: "u"},
		},
		{
			name:    "scoped_flags_nested_python",
			pattern: `(?i:abc(?-i:def)ghi)`,
			dialect: codegen.DialectPython,
			want:    codegen.TranslatedRegex{Pattern: `(?i:abc(?-i:def)ghi)`},
		},
		{
			name:    "mid_pattern_bare_flags_python",
			pattern: `(?i)a(?-i)b`,
			dialect: codegen.DialectPython,
			want:    codegen.TranslatedRegex{Pattern: `(?i:a)b`},
		},
		{
			name:    "mid_pattern_bare_flags_with_alt_python",
			pattern: `a(?i)b|c`,
			dialect: codegen.DialectPython,
			want:    codegen.TranslatedRegex{Pattern: `a(?i:b)|(?i:c)`},
		},
		{
			name:    "mid_pattern_bare_flags_ecma",
			pattern: `(?i)a(?-i)b`,
			dialect: codegen.DialectECMA,
			want:    codegen.TranslatedRegex{Pattern: `[Aa]b`, Flags: "u"},
		},
		{
			name:    "scoped_dotall_ecma",
			pattern: `(?s:a.b).`,
			dialect: codegen.DialectECMA,
			want:    codegen.TranslatedRegex{Pattern: `(?:a[\s\S]b)[^\n]`, Flags: "u"},
		},
		{
			name:    "ungreedy_flag_swaps_quantifiers",
			pattern: `(?U)a+b+?c{1,3}d{1,3}?`,
			dialect: codegen.DialectJava,
			want:    codegen.TranslatedRegex{Pattern: `a+?b+c{1,3}?d{1,3}`},
		},
		{
			name:    "named_capture_python_vs_ecma",
			pattern: `(?P<num>\d+)`,
			dialect: codegen.DialectPython,
			want:    codegen.TranslatedRegex{Pattern: `(?P<num>[0-9]+)`},
		},
		{
			name:    "named_capture_ecma",
			pattern: `(?P<num>\d+)`,
			dialect: codegen.DialectECMA,
			want:    codegen.TranslatedRegex{Pattern: `(?<num>[0-9]+)`, Flags: "u"},
		},
		{
			name:    "quoted_literal_and_escapes_ecma",
			pattern: `\Q[a+b]\E\-/_\{1}\a\v\101`,
			dialect: codegen.DialectECMA,
			want:    codegen.TranslatedRegex{Pattern: `\[a\+b\]-\/_\{1\}\x07\x0bA`, Flags: "u"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := codegen.TranslateRE2(tc.pattern, tc.dialect)
			if err != nil {
				t.Fatalf("TranslateRE2(%q, %v) error: %v", tc.pattern, tc.dialect, err)
			}
			if got != tc.want {
				t.Fatalf("TranslateRE2(%q, %v) =\n  %+v\nwant:\n  %+v", tc.pattern, tc.dialect, got, tc.want)
			}
		})
	}
}

func TestTranslateRE2AllPOSIXClasses(t *testing.T) {
	t.Parallel()

	posixCases := []struct {
		class    string
		wantECMA string
	}{
		{"[[:ascii:]]", `[\x00-\x7f]`},
		{"[[:alnum:]]", `[0-9A-Za-z]`},
		{"[[:alpha:]]", `[A-Za-z]`},
		{"[[:blank:]]", `[\t ]`},
		{"[[:cntrl:]]", `[\x00-\x1f\x7f]`},
		{"[[:digit:]]", `[0-9]`},
		{"[[:graph:]]", `[!-~]`},
		{"[[:lower:]]", `[a-z]`},
		{"[[:print:]]", `[ -~]`},
		{"[[:punct:]]", "[!-\\/:-@\\[-`{-~]"},
		{"[[:space:]]", `[\t-\r ]`},
		{"[[:upper:]]", `[A-Z]`},
		{"[[:xdigit:]]", `[0-9A-Fa-f]`},
		{"[^[:digit:]]", `[^0-9]`},
		{"[[:^alpha:]]", `[^A-Za-z]`},
		{"[[:alpha:]0-9_]", `[0-9A-Z_a-z]`},
	}

	nonRE2Dialects := []codegen.RegexDialect{
		codegen.DialectPython,
		codegen.DialectECMA,
		codegen.DialectJava,
		codegen.DialectICU,
		codegen.DialectDotNet,
	}

	for _, tc := range posixCases {
		t.Run(tc.class, func(t *testing.T) {
			t.Parallel()
			for _, dialect := range nonRE2Dialects {
				got, err := codegen.TranslateRE2(tc.class, dialect)
				if err != nil {
					t.Fatalf("TranslateRE2(%q, %v) error: %v", tc.class, dialect, err)
				}
				if strings.Contains(got.Pattern, "[:") {
					t.Errorf("dialect %v left unexpanded POSIX class in %q", dialect, got.Pattern)
				}
			}
			gotECMA, err := codegen.TranslateRE2(tc.class, codegen.DialectECMA)
			if err != nil {
				t.Fatal(err)
			}
			if gotECMA.Pattern != tc.wantECMA {
				t.Errorf("ECMA(%q) = %q, want %q", tc.class, gotECMA.Pattern, tc.wantECMA)
			}
		})
	}
}

func TestTranslateRE2UnicodeProperties(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		pattern string
		dialect codegen.RegexDialect
		want    string
	}{
		{"cat_ecma", `\p{Lu}+`, codegen.DialectECMA, `\p{Lu}+`},
		{"cat_short_ecma", `\pL+`, codegen.DialectECMA, `\p{L}+`},
		{"cat_neg_ecma", `\P{Nd}+`, codegen.DialectECMA, `\P{Nd}+`},
		{"cat_inner_neg_ecma", `\p{^L}+`, codegen.DialectECMA, `\P{L}+`},
		{"script_ecma", `\p{Greek}+`, codegen.DialectECMA, `\p{Script=Greek}+`},
		{"script_neg_ecma", `\P{Greek}+`, codegen.DialectECMA, `\P{Script=Greek}+`},
		{"script_java", `\p{Greek}+`, codegen.DialectJava, `\p{IsGreek}+`},
		{"cat_java", `\p{L}+`, codegen.DialectJava, `\p{L}+`},
		{"script_icu", `\p{Greek}+`, codegen.DialectICU, `\p{Greek}+`},
		{"cat_dotnet", `\p{Lu}+`, codegen.DialectDotNet, `\p{Lu}+`},
		{"mixed_class_ecma", `[\p{L}\d_[:blank:]]+`, codegen.DialectECMA, `[\p{L}0-9_\t ]+`},
		{"mixed_class_java", `[\p{Greek}\w]+`, codegen.DialectJava, `[\p{IsGreek}0-9A-Za-z_]+`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := codegen.TranslateRE2(tc.pattern, tc.dialect)
			if err != nil {
				t.Fatalf("TranslateRE2(%q, %v) error: %v", tc.pattern, tc.dialect, err)
			}
			if got.Pattern != tc.want {
				t.Fatalf("TranslateRE2(%q, %v) = %q, want %q", tc.pattern, tc.dialect, got.Pattern, tc.want)
			}
		})
	}

	// Python must expand \p{...} / \P{...} completely (stdlib re lacks \p).
	for _, pat := range []string{`\p{Nd}+`, `\P{Nd}+`, `\p{Greek}+`, `[\p{Lu}_]+`} {
		t.Run("python_expand_"+pat, func(t *testing.T) {
			t.Parallel()
			got, err := codegen.TranslateRE2(pat, codegen.DialectPython)
			if err != nil {
				t.Fatalf("TranslateRE2(%q, Python) error: %v", pat, err)
			}
			if strings.Contains(got.Pattern, `\p`) || strings.Contains(got.Pattern, `\P`) {
				t.Fatalf("Python pattern still contains \\p/\\P: %q", got.Pattern)
			}
		})
	}

	// .NET lacks Unicode scripts (\p{Greek}) and must expand using UTF-16 BMP/surrogates (no \U or \u{...}).
	t.Run("dotnet_script_utf16", func(t *testing.T) {
		t.Parallel()
		got, err := codegen.TranslateRE2(`\p{Greek}+`, codegen.DialectDotNet)
		if err != nil {
			t.Fatalf("TranslateRE2(\\p{Greek}+, DotNet) error: %v", err)
		}
		if strings.Contains(got.Pattern, `\p{Greek}`) || strings.Contains(got.Pattern, `\U`) || strings.Contains(got.Pattern, `\u{`) {
			t.Fatalf("invalid .NET pattern: %q", got.Pattern)
		}
		if !strings.Contains(got.Pattern, `\ud800`) {
			t.Fatalf("expected UTF-16 surrogate pair for astral Greek runes in .NET: %q", got.Pattern)
		}
	})

	// ECMA scoped inline case-folding must expand \p{...} with syntax.FoldCase
	// because the outer RegExp has no "i" flag.
	t.Run("ecma_scoped_fold_unicode_prop", func(t *testing.T) {
		t.Parallel()
		got, err := codegen.TranslateRE2(`(?i:\p{Lu})(?-i:a)`, codegen.DialectECMA)
		if err != nil {
			t.Fatalf("TranslateRE2 error: %v", err)
		}
		if got.IgnoreCase || got.Flags != "u" {
			t.Fatalf("unexpected flags: %+v", got)
		}
		if strings.Contains(got.Pattern, `\p{Lu}`) {
			t.Fatalf("ECMA scoped case-fold left raw \\p{Lu}: %q", got.Pattern)
		}
		if !strings.Contains(got.Pattern, `a-z`) || !strings.HasSuffix(got.Pattern, `(?:a)`) {
			t.Fatalf("expected case-folded lowercase range + case-sensitive tail, got: %q", got.Pattern)
		}
	})
}

func TestTranslateRE2AstralAndConformancePatterns(t *testing.T) {
	t.Parallel()

	astral := `^[\x{1F600}-\x{1F602}]+$`
	expectByDialect := map[codegen.RegexDialect]string{
		codegen.DialectRE2:    `^[\x{1F600}-\x{1F602}]+$`,
		codegen.DialectPython: `\A[\U0001f600-\U0001f602]+\Z`,
		codegen.DialectECMA:   `^[\u{1f600}-\u{1f602}]+$`,
		codegen.DialectJava:   `\A[\x{1f600}-\x{1f602}]+\z`,
		codegen.DialectICU:    `\A[\U0001f600-\U0001f602]+\z`,
		codegen.DialectDotNet: `\A(?:\ud83d[\ude00-\ude02])+\z`,
	}
	for dialect, want := range expectByDialect {
		t.Run("astral_"+dialect.String(), func(t *testing.T) {
			t.Parallel()
			got, err := codegen.TranslateRE2(astral, dialect)
			if err != nil {
				t.Fatalf("TranslateRE2(%q, %v) error: %v", astral, dialect, err)
			}
			if got.Pattern != want {
				t.Fatalf("dialect %v got %q, want %q", dialect, got.Pattern, want)
			}
		})
	}

	// .NET surrogate pairs must be wrapped in (?:...) so trailing quantifiers apply
	// to the full UTF-16 surrogate pair rather than only the low surrogate.
	dotnetQuantCases := []struct {
		name    string
		pattern string
		want    string
	}{
		{"bare_astral_literal_quant", "^😀+$", `\A(?:\ud83d\ude00)+\z`},
		{"single_astral_class_quant", "^[😀]+$", `\A(?:\ud83d\ude00)+\z`},
		{"hex_astral_literal_quant", `^\x{1F600}{2}$`, `\A(?:\ud83d\ude00){2}\z`},
		{"astral_range_quant", `^[\x{1F600}-\x{1F602}]+$`, `\A(?:\ud83d[\ude00-\ude02])+\z`},
	}
	for _, tc := range dotnetQuantCases {
		t.Run("dotnet_"+tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := codegen.TranslateRE2(tc.pattern, codegen.DialectDotNet)
			if err != nil {
				t.Fatalf("TranslateRE2(%q, DotNet) error: %v", tc.pattern, err)
			}
			if got.Pattern != tc.want {
				t.Fatalf("TranslateRE2(%q, DotNet) = %q, want %q", tc.pattern, got.Pattern, tc.want)
			}
		})
	}

	// Real patterns from bufbuild/protovalidate conformance suite.
	conformancePatterns := []string{
		`^[[:alpha:]]+( [[:alpha:]]+)*$`,
		`(?i)^[a-z0-9]+$`,
		`^[\x00-\x7F]+$`,
		`\* \\ \w`,
		`\S`,
		`^([^/.][^/]?|[^/][^/.]|[^/]{3,})(/([^/.][^/]?|[^/][^/.]|[^/]{3,}))*$`,
	}
	allDialects := []codegen.RegexDialect{
		codegen.DialectRE2,
		codegen.DialectPython,
		codegen.DialectECMA,
		codegen.DialectJava,
		codegen.DialectICU,
		codegen.DialectDotNet,
	}
	for _, pat := range conformancePatterns {
		t.Run("conformance_"+pat, func(t *testing.T) {
			t.Parallel()
			for _, dialect := range allDialects {
				got, err := codegen.TranslateRE2(pat, dialect)
				if err != nil {
					t.Fatalf("TranslateRE2(%q, %v) error: %v", pat, dialect, err)
				}
				if got.Pattern == "" {
					t.Fatalf("TranslateRE2(%q, %v) returned empty pattern", pat, dialect)
				}
			}
		})
	}
}

func TestEscapeRegexLiteral(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		pattern string
		dialect codegen.RegexDialect
		want    string
	}{
		{"empty_ecma", "", codegen.DialectECMA, "(?:)"},
		{"empty_python", "", codegen.DialectPython, ""},
		{"slashes_ecma", `a/b\/c`, codegen.DialectECMA, `a\/b\/c`},
		{"slashes_python", `a/b`, codegen.DialectPython, `a/b`},
		{"line_terminators_ecma", "a\nb\rc\u2028d\u2029", codegen.DialectECMA, `a\nb\rc\u2028d\u2029`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := codegen.EscapeRegexLiteral(tc.pattern, tc.dialect); got != tc.want {
				t.Errorf("EscapeRegexLiteral(%q, %v) = %q, want %q", tc.pattern, tc.dialect, got, tc.want)
			}
		})
	}
}
