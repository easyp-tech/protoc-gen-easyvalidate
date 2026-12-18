package codegen

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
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
)

// APILevel selects which Go protobuf accessor style is emitted.
type APILevel uint8

const (
	APILevelAuto APILevel = iota
	APILevelOpen
	APILevelHybrid
	APILevelOpaque
)

// Options holds parsed plugin parameters from CodeGeneratorRequest.Parameter.
type Options struct {
	Lang        string
	APILevel    APILevel
	EmitEmpty   bool
	CompatPGV   bool
	UniqueCodes valir.UniqueCodeMode
	CodePrefix  string
}

// DefaultOptions returns the default plugin options.
func DefaultOptions() Options {
	return Options{
		Lang:        "go",
		APILevel:    APILevelAuto,
		EmitEmpty:   true,
		CompatPGV:   false,
		UniqueCodes: valir.UniqueCodesError,
	}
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
	switch name {
	case "lang":
		lang := strings.ToLower(strings.TrimSpace(value))
		if lang != "go" {
			return fmt.Errorf("%w %q (supported in v0.1: go)", ErrUnsupportedLang, value)
		}
		p.opts.Lang = lang

		return nil
	case "api_level":
		lvl, err := parseAPILevel(value)
		if err != nil {
			return err
		}
		p.opts.APILevel = lvl

		return nil
	case "emit_empty", "compat_pgv":
		return p.applyBoolOption(name, value)
	case "unique_codes":
		return p.applyUniqueCodes(value)
	case "code_prefix":
		p.opts.CodePrefix = value

		return nil
	default:
		return fmt.Errorf("%w %q", ErrUnknownOption, name)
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
