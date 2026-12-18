package codegen

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// Canonical target language names accepted by the lang= plugin option.
const (
	LangGo         = "go"
	LangPython     = "python"
	LangTypeScript = "typescript"
	LangJava       = "java"
	LangKotlin     = "kotlin"
	LangSwift      = "swift"
	LangDart       = "dart"
	LangRust       = "rust"
	LangCSharp     = "csharp"
	LangCPP        = "cpp"
)

// Default target-specific option values.
const (
	DefaultTSTarget        = "protobuf-es"
	DefaultTSImportExt     = ".js"
	DefaultSwiftVisibility = "public"
	DefaultCPPHeaderExt    = ".h"
	DefaultCSharpFileExt   = ".Validate.g.cs"
)

var (
	// ErrUnsupportedLang indicates an unsupported target language option.
	ErrUnsupportedLang = errors.New("unsupported lang")
	// ErrInvalidUniqueCodes indicates an unrecognized unique_codes option value.
	ErrInvalidUniqueCodes = errors.New("invalid unique_codes")
	// ErrUnknownOption indicates an unknown plugin parameter name.
	ErrUnknownOption = errors.New("unknown plugin option")
	// ErrInvalidAPILevel indicates an unrecognized api_level option value.
	ErrInvalidAPILevel = errors.New("invalid api_level")
	// ErrInvalidBool indicates a non-boolean value for a boolean option.
	ErrInvalidBool = errors.New("invalid boolean")
	// ErrInvalidRuntime indicates an unrecognized runtime option value.
	ErrInvalidRuntime = errors.New("invalid runtime")
	// ErrInvalidTSTarget indicates an unrecognized ts_target option value.
	ErrInvalidTSTarget = errors.New("invalid ts_target")
	// ErrInvalidTSImportExt indicates an unrecognized ts_import_ext option value.
	ErrInvalidTSImportExt = errors.New("invalid ts_import_ext")
	// ErrInvalidSwiftVisibility indicates an unrecognized swift_visibility option value.
	ErrInvalidSwiftVisibility = errors.New("invalid swift_visibility")
	// ErrInvalidCPPHeaderExt indicates an unrecognized cpp_header_ext option value.
	ErrInvalidCPPHeaderExt = errors.New("invalid cpp_header_ext")
	// ErrInvalidCSharpFileExt indicates an invalid csharp_file_ext option value.
	ErrInvalidCSharpFileExt = errors.New("invalid csharp_file_ext")
)

// APILevel selects which Go protobuf accessor style is emitted.
type APILevel uint8

const (
	APILevelAuto APILevel = iota
	APILevelOpen
	APILevelHybrid
	APILevelOpaque
)

// RuntimeMode selects how generated validators reference runtime helpers.
type RuntimeMode uint8

const (
	// RuntimePackage imports the published native runtime package for the target language.
	RuntimePackage RuntimeMode = iota
	// RuntimeInline emits a self-contained runtime file alongside generated validators.
	RuntimeInline
)

// String returns the canonical CLI parameter name for RuntimeMode.
func (m RuntimeMode) String() string {
	switch m {
	case RuntimePackage:
		return "package"
	case RuntimeInline:
		return "inline"
	default:
		return "unknown"
	}
}

// Options holds parsed plugin parameters from CodeGeneratorRequest.Parameter.
type Options struct {
	Lang            string
	APILevel        APILevel
	EmitEmpty       bool
	CompatPGV       bool
	UniqueCodes     valir.UniqueCodeMode
	CodePrefix      string
	Runtime         RuntimeMode
	TSTarget        string
	TSImportExt     string
	SwiftVisibility string
	CPPHeaderExt    string
	CSharpFileExt   string
}

// DefaultOptions returns the default plugin options.
func DefaultOptions() Options {
	return Options{
		Lang:            LangGo,
		APILevel:        APILevelAuto,
		EmitEmpty:       true,
		CompatPGV:       false,
		UniqueCodes:     valir.UniqueCodesError,
		Runtime:         RuntimePackage,
		TSTarget:        DefaultTSTarget,
		TSImportExt:     DefaultTSImportExt,
		SwiftVisibility: DefaultSwiftVisibility,
		CPPHeaderExt:    DefaultCPPHeaderExt,
		CSharpFileExt:   DefaultCSharpFileExt,
	}
}

// NormalizeLang normalizes a target language or alias to its canonical name.
func NormalizeLang(raw string) (string, error) {
	canonicalByInput := map[string]string{
		LangGo:         LangGo,
		LangPython:     LangPython,
		"py":           LangPython,
		LangTypeScript: LangTypeScript,
		"ts":           LangTypeScript,
		LangJava:       LangJava,
		LangKotlin:     LangKotlin,
		"kt":           LangKotlin,
		LangSwift:      LangSwift,
		LangDart:       LangDart,
		LangRust:       LangRust,
		"rs":           LangRust,
		LangCSharp:     LangCSharp,
		"cs":           LangCSharp,
		LangCPP:        LangCPP,
	}
	canonical, ok := canonicalByInput[strings.ToLower(strings.TrimSpace(raw))]
	if !ok {
		return "", fmt.Errorf(
			"%w %q (supported: go, python, typescript, java, kotlin, swift, dart, rust, csharp, cpp)",
			ErrUnsupportedLang, raw,
		)
	}

	return canonical, nil
}

// OptionsParser parses protogen-compatible key=value parameter pairs.
type OptionsParser struct {
	opts Options
	err  error
}

// NewOptionsParser creates a new OptionsParser initialized with DefaultOptions.
func NewOptionsParser() *OptionsParser {
	return &OptionsParser{opts: DefaultOptions()}
}

// Set conforms to protogen.Options.ParamFunc.
func (p *OptionsParser) Set(name, value string) error {
	if p.err != nil {
		return p.err
	}
	if isIgnoredProtogenParam(name) {
		return nil
	}
	if name == "default_api_level" {
		return p.setDefaultAPILevel(value)
	}
	err := p.applyOption(name, value)
	if err != nil {
		p.err = err
	}

	return err
}

// Options returns the parsed Options or any accumulated error.
func (p *OptionsParser) Options() (Options, error) {
	return p.opts, p.err
}

func isIgnoredProtogenParam(name string) bool {
	return name == "paths" || name == "module" || name == "annotate_code" ||
		strings.HasPrefix(name, "M") || strings.HasPrefix(name, "apilevelM")
}

func (p *OptionsParser) setDefaultAPILevel(value string) error {
	if p.opts.APILevel != APILevelAuto {
		return nil
	}
	lvl, err := parseAPILevel(value)
	if err != nil {
		p.err = err

		return err
	}
	p.opts.APILevel = lvl

	return nil
}

func (p *OptionsParser) applyOption(name, value string) error {
	handled, err := p.applyCoreOption(name, value)
	if handled || err != nil {
		return err
	}
	handled, err = p.applyTargetOption(name, value)
	if handled || err != nil {
		return err
	}

	return fmt.Errorf("%w %q", ErrUnknownOption, name)
}

func (p *OptionsParser) applyCoreOption(name, value string) (bool, error) {
	switch name {
	case "lang":
		lang, err := NormalizeLang(value)
		if err != nil {
			return true, err
		}
		p.opts.Lang = lang

		return true, nil
	case "api_level":
		lvl, err := parseAPILevel(value)
		if err != nil {
			return true, err
		}
		p.opts.APILevel = lvl

		return true, nil
	case "emit_empty", "compat_pgv":
		return true, p.applyBoolOption(name, value)
	case "unique_codes":
		return true, p.applyUniqueCodes(value)
	case "code_prefix":
		p.opts.CodePrefix = value

		return true, nil
	case "runtime":
		return true, p.applyRuntime(value)
	default:
		return false, nil
	}
}

func (p *OptionsParser) applyTargetOption(name, value string) (bool, error) {
	switch name {
	case "ts_target":
		return true, p.applyTSTarget(value)
	case "ts_import_ext":
		return true, p.applyTSImportExt(value)
	case "swift_visibility":
		return true, p.applySwiftVisibility(value)
	case "cpp_header_ext":
		return true, p.applyCPPHeaderExt(value)
	case "csharp_file_ext":
		return true, p.applyCSharpFileExt(value)
	default:
		return false, nil
	}
}

func (p *OptionsParser) applyBoolOption(name, value string) error {
	flag, err := parseBool(name, value)
	if err != nil {
		return err
	}
	if name == "emit_empty" {
		p.opts.EmitEmpty = flag
	} else {
		p.opts.CompatPGV = flag
	}

	return nil
}

func (p *OptionsParser) applyUniqueCodes(value string) error {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "error":
		p.opts.UniqueCodes = valir.UniqueCodesError
	case "warn":
		p.opts.UniqueCodes = valir.UniqueCodesWarn
	case "off":
		p.opts.UniqueCodes = valir.UniqueCodesOff
	default:
		return fmt.Errorf("%w %q (expected error|warn|off)", ErrInvalidUniqueCodes, value)
	}

	return nil
}

func (p *OptionsParser) applyRuntime(value string) error {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "package":
		p.opts.Runtime = RuntimePackage
	case "inline":
		p.opts.Runtime = RuntimeInline
	default:
		return fmt.Errorf("%w %q (expected package|inline)", ErrInvalidRuntime, value)
	}

	return nil
}

func (p *OptionsParser) applyTSTarget(value string) error {
	target := strings.ToLower(strings.TrimSpace(value))
	if target != DefaultTSTarget {
		return fmt.Errorf("%w %q (expected protobuf-es)", ErrInvalidTSTarget, value)
	}
	p.opts.TSTarget = target

	return nil
}

func (p *OptionsParser) applyTSImportExt(value string) error {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case ".js":
		p.opts.TSImportExt = ".js"
	case ".ts":
		p.opts.TSImportExt = ".ts"
	case "", "none":
		p.opts.TSImportExt = ""
	default:
		return fmt.Errorf("%w %q (expected .js|.ts|none)", ErrInvalidTSImportExt, value)
	}

	return nil
}

func (p *OptionsParser) applySwiftVisibility(value string) error {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case DefaultSwiftVisibility:
		p.opts.SwiftVisibility = DefaultSwiftVisibility
	case "internal":
		p.opts.SwiftVisibility = "internal"
	default:
		return fmt.Errorf("%w %q (expected public|internal)", ErrInvalidSwiftVisibility, value)
	}

	return nil
}

func (p *OptionsParser) applyCPPHeaderExt(value string) error {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case ".h":
		p.opts.CPPHeaderExt = ".h"
	case ".hpp":
		p.opts.CPPHeaderExt = ".hpp"
	default:
		return fmt.Errorf("%w %q (expected .h|.hpp)", ErrInvalidCPPHeaderExt, value)
	}

	return nil
}

func (p *OptionsParser) applyCSharpFileExt(value string) error {
	ext := strings.TrimSpace(value)
	if ext == "" || !strings.HasPrefix(ext, ".") || !strings.HasSuffix(strings.ToLower(ext), ".cs") || strings.ContainsAny(ext, `/\`) {
		return fmt.Errorf("%w %q (expected .cs file suffix without path separators)", ErrInvalidCSharpFileExt, value)
	}
	p.opts.CSharpFileExt = ext

	return nil
}

// ParseOptions parses a raw comma-separated CodeGeneratorRequest.Parameter string.
func ParseOptions(raw string) (Options, error) {
	parser := NewOptionsParser()
	if strings.TrimSpace(raw) == "" {
		return parser.Options()
	}
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, val, hasEq := strings.Cut(part, "=")
		if !hasEq {
			val = "true"
		}
		err := parser.Set(strings.TrimSpace(key), strings.TrimSpace(val))
		if err != nil {
			return Options{}, err
		}
	}

	return parser.Options()
}

func parseAPILevel(raw string) (APILevel, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return APILevelAuto, nil
	case "open", "api_open":
		return APILevelOpen, nil
	case "hybrid", "api_hybrid":
		return APILevelHybrid, nil
	case "opaque", "api_opaque":
		return APILevelOpaque, nil
	default:
		return APILevelAuto, fmt.Errorf("%w %q (expected auto|open|hybrid|opaque)", ErrInvalidAPILevel, raw)
	}
}

func parseBool(name, value string) (bool, error) {
	if value == "" {
		return true, nil
	}
	flag, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%w for %q: %q", ErrInvalidBool, name, value)
	}

	return flag, nil
}
