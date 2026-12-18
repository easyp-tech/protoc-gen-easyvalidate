package runtimeembed

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"testing"
	"testing/fstest"
)

func TestFormatVectorsJSONEmbedded(t *testing.T) {
	t.Parallel()

	raw := FormatVectorsJSON()
	if len(raw) == 0 {
		t.Fatal("FormatVectorsJSON returned empty slice")
	}

	var parsed struct {
		Version    int              `json:"version"`
		Validators map[string][]any `json:"validators"`
		UTF8Counts []map[string]any `json:"utf8_counts"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal embedded format_vectors.json: %v", err)
	}
	if parsed.Version != 1 {
		t.Fatalf("unexpected version: got %d, want 1", parsed.Version)
	}
	if len(parsed.Validators) == 0 || len(parsed.UTF8Counts) == 0 {
		t.Fatalf("expected non-empty validators (%d) and utf8_counts (%d)", len(parsed.Validators), len(parsed.UTF8Counts))
	}

	// Mutating the returned slice must not affect subsequent calls.
	origFirst := raw[0]
	raw[0] = 'X'
	again := FormatVectorsJSON()
	if again[0] != origFirst {
		t.Fatalf("FormatVectorsJSON did not return a defensive copy: got %q, want %q", again[0], origFirst)
	}
}

func TestNormalizeLang(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want string
	}{
		{"go", "go"},
		{"py", "python"},
		{"python", "python"},
		{" TS ", "typescript"},
		{"typescript", "typescript"},
		{"java", "java"},
		{"KT", "kotlin"},
		{"kotlin", "kotlin"},
		{"swift", "swift"},
		{"dart", "dart"},
		{"rs", "rust"},
		{"rust", "rust"},
		{"cs", "csharp"},
		{"csharp", "csharp"},
		{"cpp", "cpp"},
		{"   ", ""},
	}

	for _, tc := range cases {
		if got := NormalizeLang(tc.in); got != tc.want {
			t.Errorf("NormalizeLang(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDefaultRegistryAllLanguages(t *testing.T) {
	t.Parallel()

	wantLangs := []string{"cpp", "csharp", "dart", "java", "kotlin", "python", "rust", "swift", "typescript"}
	if langs := SupportedLanguages(); !slices.Equal(langs, wantLangs) {
		t.Fatalf("SupportedLanguages() = %v, want %v", langs, wantLangs)
	}

	reg := DefaultRegistry()
	cases := []struct {
		query    string
		wantLang string
	}{
		{query: "python", wantLang: "python"},
		{query: "py", wantLang: "python"},
		{query: "typescript", wantLang: "typescript"},
		{query: "ts", wantLang: "typescript"},
		{query: "java", wantLang: "java"},
		{query: "kotlin", wantLang: "kotlin"},
		{query: "kt", wantLang: "kotlin"},
		{query: "swift", wantLang: "swift"},
		{query: "dart", wantLang: "dart"},
		{query: "rust", wantLang: "rust"},
		{query: "rs", wantLang: "rust"},
		{query: "csharp", wantLang: "csharp"},
		{query: "cs", wantLang: "csharp"},
		{query: "cpp", wantLang: "cpp"},
	}
	for _, tc := range cases {
		if !reg.Has(tc.query) {
			t.Errorf("DefaultRegistry().Has(%q) = false, want true", tc.query)
		}
		bundle, err := Lookup(tc.query)
		if err != nil {
			t.Fatalf("Lookup(%q) unexpected error: %v", tc.query, err)
		}
		if bundle.Lang != tc.wantLang {
			t.Errorf("Lookup(%q).Lang = %q, want %q", tc.query, bundle.Lang, tc.wantLang)
		}
		if len(bundle.Files) == 0 {
			t.Errorf("Lookup(%q) returned empty file list", tc.query)
		}
	}

	if _, err := Lookup("cobol"); !errors.Is(err, ErrBundleNotFound) {
		t.Fatalf("Lookup(cobol) error = %v, want ErrBundleNotFound", err)
	}
	if _, err := Lookup("   "); !errors.Is(err, ErrInvalidLang) {
		t.Fatalf("Lookup(empty) error = %v, want ErrInvalidLang", err)
	}
}

func TestBundleFromFS(t *testing.T) {
	t.Parallel()

	memFS := fstest.MapFS{
		"python/src/errors.py":  {Data: []byte("class ValidationError(Exception): pass\n")},
		"python/src/formats.py": {Data: []byte("def is_email(v): return True\n")},
	}

	bundle, err := BundleFromFS("py", memFS, []FileMapping{
		{EmbedPath: "python/src/errors.py", RelPath: "_easyvalidate/errors.py"},
		{EmbedPath: "python/src/formats.py", RelPath: "_easyvalidate/formats.py"},
	})
	if err != nil {
		t.Fatalf("BundleFromFS failed: %v", err)
	}
	if bundle.Lang != "python" {
		t.Fatalf("bundle.Lang = %q, want %q", bundle.Lang, "python")
	}
	if len(bundle.Files) != 2 {
		t.Fatalf("len(bundle.Files) = %d, want 2", len(bundle.Files))
	}
	if bundle.Files[0].RelPath != "_easyvalidate/errors.py" || bundle.Files[1].RelPath != "_easyvalidate/formats.py" {
		t.Fatalf("unexpected file order: %+v", bundle.Files)
	}
	if !bytes.Equal(bundle.Files[0].Content, memFS["python/src/errors.py"].Data) {
		t.Fatalf("unexpected file[0] content: %q", bundle.Files[0].Content)
	}

	// Defensive copy check against mutating MapFS backing slice.
	memFS["python/src/errors.py"].Data[0] = 'X'
	if bundle.Files[0].Content[0] == 'X' {
		t.Fatal("BundleFromFS did not clone file content")
	}
}

func TestBundleFromFSErrors(t *testing.T) {
	t.Parallel()

	memFS := fstest.MapFS{
		"a.txt": {Data: []byte("ok")},
	}

	t.Run("empty_lang", func(t *testing.T) {
		t.Parallel()

		if _, err := BundleFromFS("", memFS, []FileMapping{{EmbedPath: "a.txt", RelPath: "a.txt"}}); !errors.Is(err, ErrInvalidLang) {
			t.Fatalf("got %v, want ErrInvalidLang", err)
		}
	})

	t.Run("nil_fs", func(t *testing.T) {
		t.Parallel()

		if _, err := BundleFromFS("python", nil, []FileMapping{{EmbedPath: "a.txt", RelPath: "a.txt"}}); !errors.Is(err, ErrNilFS) {
			t.Fatalf("got %v, want ErrNilFS", err)
		}
	})

	t.Run("empty_mappings", func(t *testing.T) {
		t.Parallel()

		if _, err := BundleFromFS("python", memFS, nil); !errors.Is(err, ErrEmptyBundle) {
			t.Fatalf("got %v, want ErrEmptyBundle", err)
		}
	})

	t.Run("missing_embed_file", func(t *testing.T) {
		t.Parallel()

		_, err := BundleFromFS("python", memFS, []FileMapping{{EmbedPath: "missing.txt", RelPath: "missing.txt"}})
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("got %v, want fs.ErrNotExist", err)
		}
	})

	t.Run("invalid_rel_paths", func(t *testing.T) {
		t.Parallel()

		badPaths := []string{"", ".", "..", "../escape.py", "a/../b.py", "/abs.py", "dir/", "a//b.py", `a\b.py`}
		for _, bad := range badPaths {
			_, err := BundleFromFS("python", memFS, []FileMapping{{EmbedPath: "a.txt", RelPath: bad}})
			if !errors.Is(err, ErrInvalidFilePath) {
				t.Errorf("RelPath %q: got %v, want ErrInvalidFilePath", bad, err)
			}
		}
	})

	t.Run("duplicate_rel_path", func(t *testing.T) {
		t.Parallel()

		_, err := BundleFromFS("python", memFS, []FileMapping{
			{EmbedPath: "a.txt", RelPath: "dup.py"},
			{EmbedPath: "a.txt", RelPath: "dup.py"},
		})
		if !errors.Is(err, ErrDuplicateFilePath) {
			t.Fatalf("got %v, want ErrDuplicateFilePath", err)
		}
	})
}

func TestRegistryLifecycleAndDefensiveCloning(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()
	src := []byte("export const GENCODE_VERSION = 1;\n")

	err := reg.RegisterBundle(InlineBundle{
		Lang: "ts",
		Files: []InlineFile{
			{RelPath: "_easyvalidate_runtime.ts", Content: src},
		},
	})
	if err != nil {
		t.Fatalf("RegisterBundle(ts) failed: %v", err)
	}
	err = reg.Register("py", func() (InlineBundle, error) {
		return BundleFromFiles("python", InlineFile{
			RelPath: "_easyvalidate_runtime.py",
			Content: []byte("GENCODE_VERSION = 1\n"),
		})
	})
	if err != nil {
		t.Fatalf("Register(py) failed: %v", err)
	}

	// Mutating original slice must not affect registered bundle.
	src[0] = 'Z'

	if !reg.Has("typescript") || !reg.Has("ts") || !reg.Has("python") || !reg.Has("py") || reg.Has("rust") || reg.Has("") {
		t.Fatal("Has returned unexpected result")
	}

	wantLangs := []string{"python", "typescript"}
	if got := reg.Languages(); !slices.Equal(got, wantLangs) {
		t.Fatalf("Languages() = %v, want %v", got, wantLangs)
	}

	tsBundle, err := reg.Lookup("typescript")
	if err != nil {
		t.Fatalf("Lookup(typescript) failed: %v", err)
	}
	if tsBundle.Lang != "typescript" || len(tsBundle.Files) != 1 || tsBundle.Files[0].Content[0] != 'e' {
		t.Fatalf("unexpected typescript bundle: %+v", tsBundle)
	}

	// Mutating returned bundle must not corrupt subsequent Lookups.
	tsBundle.Files[0].Content[0] = 'Q'
	tsBundleAgain, err := reg.Lookup("TS")
	if err != nil {
		t.Fatalf("Lookup(TS) failed: %v", err)
	}
	if tsBundleAgain.Files[0].Content[0] != 'e' {
		t.Fatalf("Lookup did not return a defensive clone: got %q", tsBundleAgain.Files[0].Content)
	}

	cloned := tsBundleAgain.Clone()
	cloned.Files[0].Content[0] = 'M'
	if tsBundleAgain.Files[0].Content[0] != 'e' {
		t.Fatal("InlineBundle.Clone did not deep copy file bytes")
	}
}

func TestRegistryValidationErrors(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()

	if err := reg.Register("", func() (InlineBundle, error) { return InlineBundle{}, nil }); !errors.Is(err, ErrInvalidLang) {
		t.Fatalf("Register(empty) = %v, want ErrInvalidLang", err)
	}
	if err := reg.Register("python", nil); !errors.Is(err, ErrNilProvider) {
		t.Fatalf("Register(nil provider) = %v, want ErrNilProvider", err)
	}
	if err := reg.RegisterBundle(InlineBundle{Lang: "python"}); !errors.Is(err, ErrEmptyBundle) {
		t.Fatalf("RegisterBundle(empty) = %v, want ErrEmptyBundle", err)
	}
	if err := reg.RegisterBundle(InlineBundle{Lang: "", Files: []InlineFile{{RelPath: "a.py", Content: []byte("x")}}}); !errors.Is(err, ErrInvalidLang) {
		t.Fatalf("RegisterBundle(empty lang) = %v, want ErrInvalidLang", err)
	}
	if err := reg.RegisterBundle(InlineBundle{Lang: "python", Files: []InlineFile{{RelPath: "../bad.py", Content: []byte("x")}}}); !errors.Is(err, ErrInvalidFilePath) {
		t.Fatalf("RegisterBundle(bad path) = %v, want ErrInvalidFilePath", err)
	}

	if err := reg.RegisterBundle(InlineBundle{Lang: "python", Files: []InlineFile{{RelPath: "rt.py", Content: []byte("ok")}}}); err != nil {
		t.Fatalf("RegisterBundle(python) failed: %v", err)
	}
	if err := reg.Register("py", func() (InlineBundle, error) { return InlineBundle{}, nil }); !errors.Is(err, ErrDuplicateBundle) {
		t.Fatalf("Register duplicate alias py = %v, want ErrDuplicateBundle", err)
	}

	sentinelErr := errors.New("boom")
	if err := reg.Register("rust", func() (InlineBundle, error) { return InlineBundle{}, sentinelErr }); err != nil {
		t.Fatalf("Register(rust) failed: %v", err)
	}
	if _, err := reg.Lookup("rs"); !errors.Is(err, sentinelErr) {
		t.Fatalf("Lookup(rs) = %v, want sentinelErr", err)
	}

	if err := reg.Register("swift", func() (InlineBundle, error) {
		return InlineBundle{
			Lang:  "dart",
			Files: []InlineFile{{RelPath: "rt.swift", Content: []byte("ok")}},
		}, nil
	}); err != nil {
		t.Fatalf("Register(swift) failed: %v", err)
	}
	if _, err := reg.Lookup("swift"); !errors.Is(err, ErrLangMismatch) {
		t.Fatalf("Lookup(swift) = %v, want ErrLangMismatch", err)
	}
}
