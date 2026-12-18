// Package runtimeembed provides canonical embedded runtime sources for
// runtime=inline code generation and the shared RFC format test-vector spec.
//
// Waves 1-3 add per-language embed files (runtime/embed_<lang>.go) containing
// //go:embed directives and exported <Lang>Bundle() (InlineBundle, error)
// constructors built via BundleFromFS or BundleFromFiles. That keeps parallel
// language additions merge-conflict free while satisfying gochecknoglobals and
// gochecknoinits.
package runtimeembed

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

var (
	// ErrBundleNotFound indicates no inline runtime bundle is registered for the requested language.
	ErrBundleNotFound = errors.New("inline runtime bundle not found")
	// ErrDuplicateBundle indicates a language bundle was registered more than once.
	ErrDuplicateBundle = errors.New("duplicate inline runtime bundle")
	// ErrInvalidLang indicates an empty or invalid language name.
	ErrInvalidLang = errors.New("invalid runtime language")
	// ErrEmptyBundle indicates an inline runtime bundle contains zero files.
	ErrEmptyBundle = errors.New("inline runtime bundle has no files")
	// ErrInvalidFilePath indicates an inline runtime file path is empty, absolute, or escapes its root.
	ErrInvalidFilePath = errors.New("invalid inline runtime file path")
	// ErrDuplicateFilePath indicates an inline runtime bundle defines two files with the same RelPath.
	ErrDuplicateFilePath = errors.New("duplicate inline runtime file path")
	// ErrNilProvider indicates a nil BundleProvider was supplied to Register.
	ErrNilProvider = errors.New("nil inline runtime bundle provider")
	// ErrNilFS indicates a nil fs.FS was supplied to BundleFromFS.
	ErrNilFS = errors.New("nil embedded filesystem")
	// ErrLangMismatch indicates a provider returned a bundle whose Lang does not match its registration key.
	ErrLangMismatch = errors.New("inline runtime bundle language mismatch")
)

//go:embed spec/format_vectors.json
var formatVectorsJSON []byte

// InlineFile represents a single runtime source file emitted when runtime=inline.
type InlineFile struct {
	RelPath string
	Content []byte
}

// Clone returns a deep copy of InlineFile so callers cannot mutate backing slices.
func (file InlineFile) Clone() InlineFile {
	return InlineFile{
		RelPath: file.RelPath,
		Content: bytes.Clone(file.Content),
	}
}

// InlineBundle holds the ordered canonical runtime source files for a target language.
type InlineBundle struct {
	Lang  string
	Files []InlineFile
}

// Clone returns a deep copy of InlineBundle and all its files.
func (bundle InlineBundle) Clone() InlineBundle {
	cloned := make([]InlineFile, len(bundle.Files))
	for idx, file := range bundle.Files {
		cloned[idx] = file.Clone()
	}

	return InlineBundle{
		Lang:  bundle.Lang,
		Files: cloned,
	}
}

// FileMapping maps a source path inside an embedded fs.FS to its emitted relative path.
type FileMapping struct {
	EmbedPath string
	RelPath   string
}

// BundleProvider constructs a target language's InlineBundle on demand.
type BundleProvider func() (InlineBundle, error)

// Registry maps normalized language names to inline runtime bundle providers.
type Registry struct {
	providers map[string]BundleProvider
}

// NewRegistry creates an empty inline runtime Registry.
func NewRegistry() *Registry {
	return &Registry{
		providers: make(map[string]BundleProvider),
	}
}

// DefaultRegistry constructs a Registry containing all built-in embedded
// inline runtime bundles compiled into this binary.
//
// Wave 1 ships Python, TypeScript, Java, and Kotlin inline bundles;
// Wave 2 adds Swift, Dart, and Rust inline bundles; Wave 3 adds further
// per-language runtime/embed_<lang>.go files (exporting <Lang>Bundle)
// and registers them here during wave integration.
func DefaultRegistry() *Registry {
	reg := NewRegistry()
	mustRegister(reg, "python", PythonBundle)
	mustRegister(reg, "typescript", TypeScriptBundle)
	mustRegister(reg, "java", JavaBundle)
	mustRegister(reg, "kotlin", KotlinBundle)
	mustRegister(reg, "swift", SwiftBundle)
	mustRegister(reg, "dart", DartBundle)
	mustRegister(reg, "rust", RustBundle)

	return reg
}

func mustRegister(reg *Registry, lang string, provider BundleProvider) {
	err := reg.Register(lang, provider)
	if err != nil {
		panic(fmt.Sprintf("runtimeembed: register built-in bundle %q: %v", lang, err))
	}
}

// Lookup returns the canonical inline runtime bundle for lang from DefaultRegistry.
func Lookup(lang string) (InlineBundle, error) {
	return DefaultRegistry().Lookup(lang)
}

// SupportedLanguages returns the deterministically sorted list of languages
// with built-in inline runtime bundles in DefaultRegistry.
func SupportedLanguages() []string {
	return DefaultRegistry().Languages()
}

// FormatVectorsJSON returns a defensive copy of the canonical shared
// runtime/spec/format_vectors.json specification embedded in this package.
func FormatVectorsJSON() []byte {
	return bytes.Clone(formatVectorsJSON)
}

// NormalizeLang trims, lowercases, and canonicalizes target language aliases
// (py->python, ts->typescript, kt->kotlin, rs->rust, cs->csharp).
func NormalizeLang(lang string) string {
	switch normalized := strings.ToLower(strings.TrimSpace(lang)); normalized {
	case "py":
		return "python"
	case "ts":
		return "typescript"
	case "kt":
		return "kotlin"
	case "rs":
		return "rust"
	case "cs":
		return "csharp"
	default:
		return normalized
	}
}

// BundleFromFS reads canonical inline runtime files from an embedded fs.FS
// according to mappings, preserving the explicit mapping order.
func BundleFromFS(lang string, fsys fs.FS, mappings []FileMapping) (InlineBundle, error) {
	canonical := NormalizeLang(lang)
	if canonical == "" {
		return InlineBundle{}, fmt.Errorf("%w: empty language", ErrInvalidLang)
	}
	if fsys == nil {
		return InlineBundle{}, ErrNilFS
	}
	if len(mappings) == 0 {
		return InlineBundle{}, fmt.Errorf("%w for %q", ErrEmptyBundle, canonical)
	}

	files := make([]InlineFile, 0, len(mappings))
	seen := make(map[string]struct{}, len(mappings))
	for _, mapping := range mappings {
		err := validateRelPath(mapping.RelPath, seen)
		if err != nil {
			return InlineBundle{}, err
		}
		raw, readErr := fs.ReadFile(fsys, mapping.EmbedPath)
		if readErr != nil {
			return InlineBundle{}, fmt.Errorf("read embedded file %q for %q: %w", mapping.EmbedPath, canonical, readErr)
		}
		files = append(files, InlineFile{
			RelPath: mapping.RelPath,
			Content: bytes.Clone(raw),
		})
	}

	return InlineBundle{
		Lang:  canonical,
		Files: files,
	}, nil
}

// BundleFromFiles constructs and validates an InlineBundle from in-memory files,
// defensively cloning file contents while preserving the explicit file order.
func BundleFromFiles(lang string, files ...InlineFile) (InlineBundle, error) {
	canonical := NormalizeLang(lang)
	if canonical == "" {
		return InlineBundle{}, fmt.Errorf("%w: empty language", ErrInvalidLang)
	}
	if len(files) == 0 {
		return InlineBundle{}, fmt.Errorf("%w for %q", ErrEmptyBundle, canonical)
	}

	cloned := make([]InlineFile, 0, len(files))
	seen := make(map[string]struct{}, len(files))
	for _, file := range files {
		err := validateRelPath(file.RelPath, seen)
		if err != nil {
			return InlineBundle{}, err
		}
		cloned = append(cloned, file.Clone())
	}

	return InlineBundle{
		Lang:  canonical,
		Files: cloned,
	}, nil
}

// Register binds a BundleProvider to lang (normalized via NormalizeLang).
func (reg *Registry) Register(lang string, provider BundleProvider) error {
	canonical := NormalizeLang(lang)
	if canonical == "" {
		return fmt.Errorf("%w: empty language", ErrInvalidLang)
	}
	if provider == nil {
		return fmt.Errorf("%w for %q", ErrNilProvider, canonical)
	}
	if _, exists := reg.providers[canonical]; exists {
		return fmt.Errorf("%w for %q", ErrDuplicateBundle, canonical)
	}
	reg.providers[canonical] = provider

	return nil
}

// RegisterBundle validates and registers a static InlineBundle under bundle.Lang.
func (reg *Registry) RegisterBundle(bundle InlineBundle) error {
	validated, err := BundleFromFiles(bundle.Lang, bundle.Files...)
	if err != nil {
		return err
	}

	return reg.Register(validated.Lang, func() (InlineBundle, error) {
		return validated.Clone(), nil
	})
}

// Lookup resolves lang (including aliases), validates the provided bundle, and returns a defensive copy.
func (reg *Registry) Lookup(lang string) (InlineBundle, error) {
	canonical := NormalizeLang(lang)
	if canonical == "" {
		return InlineBundle{}, fmt.Errorf("%w: empty language", ErrInvalidLang)
	}
	provider, ok := reg.providers[canonical]
	if !ok {
		return InlineBundle{}, fmt.Errorf("%w for %q", ErrBundleNotFound, canonical)
	}
	bundle, err := provider()
	if err != nil {
		return InlineBundle{}, fmt.Errorf("load inline runtime bundle for %q: %w", canonical, err)
	}
	if NormalizeLang(bundle.Lang) != canonical {
		return InlineBundle{}, fmt.Errorf("%w: expected %q, got %q", ErrLangMismatch, canonical, bundle.Lang)
	}

	return BundleFromFiles(canonical, bundle.Files...)
}

// Has reports whether an inline runtime bundle is registered for lang.
func (reg *Registry) Has(lang string) bool {
	canonical := NormalizeLang(lang)
	if canonical == "" {
		return false
	}
	_, ok := reg.providers[canonical]

	return ok
}

// Languages returns all registered canonical language names sorted deterministically.
func (reg *Registry) Languages() []string {
	langs := make([]string, 0, len(reg.providers))
	for lang := range reg.providers {
		langs = append(langs, lang)
	}
	slices.Sort(langs)

	return langs
}

func validateRelPath(relPath string, seen map[string]struct{}) error {
	if relPath == "" || relPath == "." || strings.ContainsRune(relPath, '\\') || !fs.ValidPath(relPath) {
		return fmt.Errorf("%w: %q", ErrInvalidFilePath, relPath)
	}
	if _, dup := seen[relPath]; dup {
		return fmt.Errorf("%w: %q", ErrDuplicateFilePath, relPath)
	}
	seen[relPath] = struct{}{}

	return nil
}
