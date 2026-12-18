package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Registry maps canonical target language names to their conformance Runner.
// Each target language provides lang_<lang>.go and registers its constructor
// in DefaultRegistry.
type Registry struct {
	runners map[string]Runner
}

// NewRegistry returns a Registry initialized with the supplied runners.
func NewRegistry(runners ...Runner) *Registry {
	reg := &Registry{
		runners: make(map[string]Runner, len(runners)),
	}
	for _, runner := range runners {
		reg.Register(runner)
	}

	return reg
}

// DefaultRegistry returns a Registry populated with all built-in language runners.
func DefaultRegistry() *Registry {
	return NewRegistry(
		NewGoRunner(),
		NewPythonRunner(),
		NewTypeScriptRunner(),
		NewJavaRunner(),
		NewKotlinRunner(),
		NewSwiftRunner(),
		NewDartRunner(),
		NewRustRunner(),
		NewCSharpRunner(),
		NewCPPRunner(),
	)
}

// Register adds or replaces the runner for its normalized language name.
func (r *Registry) Register(runner Runner) {
	if runner == nil {
		return
	}
	r.runners[NormalizeLang(runner.Language())] = runner
}

// Has reports whether a runner is registered for lang (after alias normalization).
func (r *Registry) Has(lang string) bool {
	_, ok := r.runners[NormalizeLang(lang)]

	return ok
}

// Languages returns the sorted list of canonical language names registered in r.
func (r *Registry) Languages() []string {
	langs := make([]string, 0, len(r.runners))
	for lang := range r.runners {
		langs = append(langs, lang)
	}
	sort.Strings(langs)

	return langs
}

// Build prepares the shared conformance inputs and dispatches to the registered runner for cfg.Lang.
func (r *Registry) Build(ctx context.Context, cfg Config) (string, error) {
	lang := NormalizeLang(cfg.Lang)
	runner, ok := r.runners[lang]
	if !ok {
		return "", fmt.Errorf(
			"%w %q (registered: %s)",
			ErrUnsupportedLanguage,
			cfg.Lang,
			strings.Join(r.Languages(), ", "),
		)
	}
	cfg.Lang = lang

	preparedCfg, err := prepareConfig(cfg)
	if err != nil {
		return "", err
	}

	execBin, err := runner.Build(ctx, preparedCfg)
	if err != nil {
		return "", fmt.Errorf("build %s conformance executor: %w", lang, err)
	}

	return execBin, nil
}

func prepareConfig(cfg Config) (Config, error) {
	if cfg.TestingRoot == "" && cfg.PVDir != "" {
		cfg.TestingRoot = filepath.Join(cfg.PVDir, "proto", "protovalidate-testing")
	}

	if len(cfg.CaseProtos) == 0 || len(cfg.AllProtos) == 0 {
		caseProtos, allProtos, err := DiscoverConformanceProtos(cfg.TestingRoot)
		if err != nil {
			return Config{}, err
		}
		cfg.CaseProtos = caseProtos
		cfg.AllProtos = allProtos
	}

	err := PrepareOutDir(cfg.OutDir)
	if err != nil {
		return Config{}, err
	}

	binDir := filepath.Dir(ExecutorBinPath(cfg.RepoRoot, cfg.Lang))
	err = os.MkdirAll(binDir, DirPerm)
	if err != nil {
		return Config{}, fmt.Errorf("create executor bin dir %q: %w", binDir, err)
	}

	return cfg, nil
}
