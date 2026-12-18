package runtimeembed

import (
	"bytes"
	"strings"
	"testing"
)

func TestRustBundle(t *testing.T) {
	t.Parallel()

	bundle, err := RustBundle()
	if err != nil {
		t.Fatalf("RustBundle() failed: %v", err)
	}
	if bundle.Lang != "rust" {
		t.Fatalf("bundle.Lang = %q, want %q", bundle.Lang, "rust")
	}
	if len(bundle.Files) != 1 {
		t.Fatalf("len(bundle.Files) = %d, want 1", len(bundle.Files))
	}
	file := bundle.Files[0]
	if file.RelPath != RustInlineFileName {
		t.Fatalf("RelPath = %q, want %q", file.RelPath, RustInlineFileName)
	}
	content := string(file.Content)
	if strings.Contains(content, "use crate::") {
		t.Fatalf("inline bundle still contains intra-crate `use crate::` imports:\n%s", content)
	}
	if strings.Contains(content, "#![") {
		t.Fatal("inline bundle must not contain inner #![...] attributes so include!() works anywhere")
	}

	requiredSymbols := []string{
		"pub const GENCODE_VERSION: u32 = 1;",
		"pub const fn enforce_gencode_version",
		"pub trait Validatable",
		"pub struct ValidationError",
		"pub struct Violation",
		"pub struct ValidationRuntimeError",
		"pub struct ValidateOptions",
		"pub struct ValidationState",
		"pub fn resolve_context_mask",
		"pub const fn context_allows",
		"pub fn is_email",
		"pub fn is_ip_prefix_check",
		"pub fn utf8_len",
		"pub fn utf8_byte_len",
		"pub use self::_ev_inline_impl::*;",
	}
	for _, sym := range requiredSymbols {
		if !strings.Contains(content, sym) {
			t.Errorf("inline bundle missing expected symbol %q", sym)
		}
	}

	reg := NewRegistry()
	if err := reg.Register("rs", RustBundle); err != nil {
		t.Fatalf("Register(rs) failed: %v", err)
	}
	lookedUp, err := reg.Lookup("rust")
	if err != nil {
		t.Fatalf("Lookup(rust) failed: %v", err)
	}
	if !bytes.Equal(lookedUp.Files[0].Content, file.Content) {
		t.Fatal("Registry Lookup returned different content from RustBundle")
	}
}
