package pipeline

import (
	"slices"
	"strings"
	"sync"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
)

type rendererRegistry struct {
	mu        sync.RWMutex
	factories map[string]codegen.RendererFactory
}

//nolint:gochecknoglobals // Conflict-free per-language renderer registry populated by register_<lang>.go files.
var defaultRendererRegistry = &rendererRegistry{}

// RegisterRenderer registers a RendererFactory for a canonical target language name.
// Per-language files (register_<lang>.go) call RegisterRenderer during package init
// so each language target lands without editing run.go.
func RegisterRenderer(lang string, factory codegen.RendererFactory) {
	if factory == nil {
		panic("pipeline: nil renderer factory")
	}
	canonical := normalizeRegistryLang(lang)
	if canonical == "" {
		panic("pipeline: empty renderer language")
	}

	defaultRendererRegistry.mu.Lock()
	defer defaultRendererRegistry.mu.Unlock()
	if defaultRendererRegistry.factories == nil {
		defaultRendererRegistry.factories = make(map[string]codegen.RendererFactory)
	}
	defaultRendererRegistry.factories[canonical] = factory
}

// RegisteredLanguages returns the sorted list of currently registered renderer languages.
func RegisteredLanguages() []string {
	defaultRendererRegistry.mu.RLock()
	defer defaultRendererRegistry.mu.RUnlock()

	langs := make([]string, 0, len(defaultRendererRegistry.factories))
	for lang := range defaultRendererRegistry.factories {
		langs = append(langs, lang)
	}
	slices.Sort(langs)

	return langs
}

func lookupRenderer(lang string) (codegen.RendererFactory, bool) {
	canonical := normalizeRegistryLang(lang)
	if canonical == "" {
		canonical = codegen.LangGo
	}

	defaultRendererRegistry.mu.RLock()
	defer defaultRendererRegistry.mu.RUnlock()
	factory, ok := defaultRendererRegistry.factories[canonical]

	return factory, ok
}

func normalizeRegistryLang(lang string) string {
	trimmed := strings.ToLower(strings.TrimSpace(lang))
	if trimmed == "" {
		return ""
	}
	canonical, err := codegen.NormalizeLang(trimmed)
	if err == nil {
		return canonical
	}

	return trimmed
}
