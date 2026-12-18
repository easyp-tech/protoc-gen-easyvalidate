package codegen_test

import (
	"slices"
	"testing"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
)

func TestTextWriter(t *testing.T) {
	t.Parallel()

	w := codegen.NewTextWriter("")
	w.Dedent() // Must clamp at 0.
	if w.Depth() != 0 {
		t.Fatalf("Depth after clamp = %d, want 0", w.Depth())
	}

	w.Line("package demo")
	w.Blank()
	w.Block("func validate() {", "}", func() {
		w.Linef("count := %d", 3)
		w.Line("") // Blank line inside indented block must have zero trailing spaces.
		w.Block("if count > 0 {", "}", func() {
			w.Lines("ok := true", "_ = ok")
		})
	})
	w.Raw("// tail\n")

	want := "package demo\n\nfunc validate() {\n  count := 3\n\n  if count > 0 {\n    ok := true\n    _ = ok\n  }\n}\n// tail\n"
	if got := w.String(); got != want {
		t.Fatalf("TextWriter.String() =\n%q\nwant:\n%q", got, want)
	}
	if string(w.Bytes()) != want {
		t.Fatal("TextWriter.Bytes() mismatch")
	}
	if w.Len() != len(want) {
		t.Fatalf("TextWriter.Len() = %d, want %d", w.Len(), len(want))
	}

	w.Indent()
	w.Reset()
	if w.Depth() != 0 || w.Len() != 0 || w.String() != "" {
		t.Fatalf("Reset did not clear state: depth=%d len=%d", w.Depth(), w.Len())
	}
}

func TestTextWriterCustomIndentAndPythonBlock(t *testing.T) {
	t.Parallel()

	w := codegen.NewTextWriter("    ")
	w.Block("def validate(msg):", "", func() {
		w.Line("return None")
	})

	want := "def validate(msg):\n    return None\n"
	if got := w.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSortedKeys(t *testing.T) {
	t.Parallel()

	got := codegen.SortedKeys(map[string]int{"zeta": 1, "alpha": 2, "beta": 3})
	want := []string{"alpha", "beta", "zeta"}
	if !slices.Equal(got, want) {
		t.Fatalf("SortedKeys = %v, want %v", got, want)
	}
}

func TestFormatStringLiteralAllLanguages(t *testing.T) {
	t.Parallel()

	sample := "a\"b\\c\n\t$x\x00\u00e9\U0001f600"
	cases := []struct {
		lang string
		in   string
		want string
	}{
		{"go", "a\"b\n", `"a\"b\n"`},
		{"python", sample, `"a\"b\\c\n\t$x\x00\xe9\U0001f600"`},
		{"py", "hello", `"hello"`},
		{"typescript", sample, `"a\"b\\c\n\t$x\x00\xe9\u{1f600}"`},
		{"ts", "line\u2028sep\u2029", `"line\u2028sep\u2029"`},
		{"java", sample, `"a\"b\\c\n\t$x\u0000\u00e9\ud83d\ude00"`},
		{"kotlin", sample, `"a\"b\\c\n\t\$x\u0000\u00e9\ud83d\ude00"`},
		{"kt", "$price", `"\$price"`},
		{"swift", sample, `"a\"b\\c\n\t$x\u{0}\u{e9}\u{1f600}"`},
		{"dart", sample, `"a\"b\\c\n\t\$x\x00\xe9\u{1f600}"`},
		{"rust", sample, `"a\"b\\c\n\t$x\0\u{e9}\u{1f600}"`},
		{"rs", "\x01\x7f", `"\x01\x7f"`},
		{"csharp", sample, `"a\"b\\c\n\t$x\0\u00e9\U0001f600"`},
		{"cs", "\x01a", `"\u0001a"`},
		{"cpp", "\x01a\xff", `"\001a\377"`},
		{"cpp", "a\"b\\c\n\r\t", `"a\"b\\c\n\r\t"`},
		{"python", string([]byte{0xff}), `"\xff"`},
		{"java", string([]byte{0xff}), `"\u00ff"`},
		{"swift", string([]byte{0xff}), `"\u{ff}"`},
		{"unknown", "ok", `"ok"`},
	}

	for _, tc := range cases {
		t.Run(tc.lang+"_"+tc.want, func(t *testing.T) {
			t.Parallel()
			if got := codegen.FormatStringLiteral(tc.in, tc.lang); got != tc.want {
				t.Errorf("FormatStringLiteral(%q, %q) = %s, want %s", tc.in, tc.lang, got, tc.want)
			}
		})
	}
}

func TestFormatBytesLiteralAllLanguages(t *testing.T) {
	t.Parallel()

	raw := []byte{0x00, 'A', '"', '\\', '\n', 0x80, 0xff}

	emptyCases := []struct {
		lang string
		want string
	}{
		{"go", `[]byte{}`},
		{"python", `b""`},
		{"typescript", `new Uint8Array([])`},
		{"java", `new byte[]{}`},
		{"kotlin", `byteArrayOf()`},
		{"swift", `Data()`},
		{"dart", `Uint8List(0)`},
		{"rust", `b""`},
		{"csharp", `System.Array.Empty<byte>()`},
		{"cpp", `std::string_view("", 0)`},
	}
	for _, tc := range emptyCases {
		t.Run("empty_"+tc.lang, func(t *testing.T) {
			t.Parallel()
			if got := codegen.FormatBytesLiteral(nil, tc.lang); got != tc.want {
				t.Errorf("FormatBytesLiteral(nil, %q) = %s, want %s", tc.lang, got, tc.want)
			}
		})
	}

	dataCases := []struct {
		lang string
		want string
	}{
		{"go", `[]byte{0x00, 0x41, 0x22, 0x5c, 0x0a, 0x80, 0xff}`},
		{"py", `b"\x00A\"\\\n\x80\xff"`},
		{"ts", `new Uint8Array([0x00, 0x41, 0x22, 0x5c, 0x0a, 0x80, 0xff])`},
		{"java", `new byte[]{(byte) 0x00, (byte) 0x41, (byte) 0x22, (byte) 0x5c, (byte) 0x0a, (byte) 0x80, (byte) 0xff}`},
		{"kt", `byteArrayOf(0x00.toByte(), 0x41.toByte(), 0x22.toByte(), 0x5c.toByte(), 0x0a.toByte(), 0x80.toByte(), 0xff.toByte())`},
		{"swift", `Data([0x00, 0x41, 0x22, 0x5c, 0x0a, 0x80, 0xff])`},
		{"dart", `Uint8List.fromList(<int>[0x00, 0x41, 0x22, 0x5c, 0x0a, 0x80, 0xff])`},
		{"rs", `b"\0A\"\\\n\x80\xff"`},
		{"cs", `new byte[] { 0x00, 0x41, 0x22, 0x5c, 0x0a, 0x80, 0xff }`},
		{"cpp", `std::string_view("\000A\"\\\n\200\377", 7)`},
		{"unknown", `[]byte{0x00, 0x41, 0x22, 0x5c, 0x0a, 0x80, 0xff}`},
	}
	for _, tc := range dataCases {
		t.Run("data_"+tc.lang, func(t *testing.T) {
			t.Parallel()
			if got := codegen.FormatBytesLiteral(raw, tc.lang); got != tc.want {
				t.Errorf("FormatBytesLiteral(raw, %q) = %s, want %s", tc.lang, got, tc.want)
			}
		})
	}
}
