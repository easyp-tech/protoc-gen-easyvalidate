package runtimeembed

import (
	"bytes"
	"strings"
	"testing"
)

func TestCPPBundle(t *testing.T) {
	t.Parallel()

	bundle, err := CPPBundle()
	if err != nil {
		t.Fatalf("CPPBundle() failed: %v", err)
	}
	if bundle.Lang != "cpp" {
		t.Fatalf("bundle.Lang = %q, want %q", bundle.Lang, "cpp")
	}
	if len(bundle.Files) != 1 {
		t.Fatalf("len(bundle.Files) = %d, want 1", len(bundle.Files))
	}

	file := bundle.Files[0]
	if file.RelPath != CPPInlineFileName {
		t.Fatalf("RelPath = %q, want %q", file.RelPath, CPPInlineFileName)
	}

	content := string(file.Content)
	if strings.Contains(content, `#include "easyvalidate/`) {
		t.Fatalf("inline bundle still contains internal easyvalidate includes")
	}

	requiredSymbols := []string{
		"#ifndef EASYVALIDATE_INLINE_RUNTIME_H_",
		"inline constexpr std::uint32_t kGencodeVersion = 1;",
		"struct EnforceGencodeVersion",
		"class ValidationResult",
		"struct ValidationError",
		"struct Violation",
		"struct RuntimeError",
		"struct ValidateOptions",
		"class ValidationState",
		"ResolveContextMask",
		"ContextAllows",
		"IsEmail",
		"IsIPPrefixCheck",
		"UTF8Len",
		"UTF8ByteLen",
		"class CompiledRegex",
		"EASYVALIDATE_NO_RE2",
	}
	for _, sym := range requiredSymbols {
		if !strings.Contains(content, sym) {
			t.Errorf("inline bundle missing expected symbol %q", sym)
		}
	}

	reg := NewRegistry()
	if err := reg.Register("cpp", CPPBundle); err != nil {
		t.Fatalf("Register(cpp) failed: %v", err)
	}
	lookedUp, err := reg.Lookup("cpp")
	if err != nil {
		t.Fatalf("Lookup(cpp) failed: %v", err)
	}
	if !bytes.Equal(lookedUp.Files[0].Content, file.Content) {
		t.Fatal("Registry Lookup returned different content from CPPBundle")
	}
}
