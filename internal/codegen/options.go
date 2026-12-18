package codegen

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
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
	// Ignore standard protogen parameters (except default_api_level which informs auto mode).
	switch {
	case name == "paths" || name == "module" || name == "annotate_code":
		return nil
	case strings.HasPrefix(name, "M") || strings.HasPrefix(name, "apilevelM"):
		return nil
	case name == "default_api_level":
		if p.opts.APILevel == APILevelAuto {
			lvl, err := parseAPILevel(value)
			if err != nil {
				p.err = err
				return err
			}
			p.opts.APILevel = lvl
		}
		return nil
	}

	switch name {
	case "lang":
		v := strings.ToLower(strings.TrimSpace(value))
		if v != "go" {
			p.err = fmt.Errorf("unsupported lang %q (supported in v0.1: go)", value)
			return p.err
		}
		p.opts.Lang = v
	case "api_level":
		lvl, err := parseAPILevel(value)
		if err != nil {
			p.err = err
			return err
		}
		p.opts.APILevel = lvl
	case "emit_empty":
		b, err := parseBool(name, value)
		if err != nil {
			p.err = err
			return err
		}
		p.opts.EmitEmpty = b
	case "compat_pgv":
		b, err := parseBool(name, value)
		if err != nil {
			p.err = err
			return err
		}
		p.opts.CompatPGV = b
	case "unique_codes":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "error":
			p.opts.UniqueCodes = valir.UniqueCodesError
		case "warn":
			p.opts.UniqueCodes = valir.UniqueCodesWarn
		case "off":
			p.opts.UniqueCodes = valir.UniqueCodesOff
		default:
			p.err = fmt.Errorf("invalid unique_codes %q (expected error|warn|off)", value)
			return p.err
		}
	case "code_prefix":
		p.opts.CodePrefix = value
	default:
		p.err = fmt.Errorf("unknown plugin option %q", name)
		return p.err
	}
	return nil
}

// Options returns the parsed Options or any accumulated error.
func (p *OptionsParser) Options() (Options, error) {
	return p.opts, p.err
}

// ParseOptions parses a raw comma-separated CodeGeneratorRequest.Parameter string.
func ParseOptions(raw string) (Options, error) {
	p := NewOptionsParser()
	if strings.TrimSpace(raw) == "" {
		return p.Options()
	}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, hasEq := strings.Cut(part, "=")
		if !hasEq {
			v = "true"
		}
		if err := p.Set(strings.TrimSpace(k), strings.TrimSpace(v)); err != nil {
			return Options{}, err
		}
	}
	return p.Options()
}

func parseAPILevel(v string) (APILevel, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "auto":
		return APILevelAuto, nil
	case "open", "api_open":
		return APILevelOpen, nil
	case "hybrid", "api_hybrid":
		return APILevelHybrid, nil
	case "opaque", "api_opaque":
		return APILevelOpaque, nil
	default:
		return APILevelAuto, fmt.Errorf("invalid api_level %q (expected auto|open|hybrid|opaque)", v)
	}
}

func parseBool(name, value string) (bool, error) {
	if value == "" {
		return true, nil
	}
	b, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("invalid boolean for %q: %q", name, value)
	}
	return b, nil
}
