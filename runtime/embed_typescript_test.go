package runtimeembed

import (
	"bytes"
	"strings"
	"testing"
)

func TestTypeScriptBundle(t *testing.T) {
	t.Parallel()

	bundle, err := TypeScriptBundle()
	if err != nil {
		t.Fatalf("TypeScriptBundle() failed: %v", err)
	}
	if bundle.Lang != "typescript" {
		t.Fatalf("bundle.Lang = %q, want %q", bundle.Lang, "typescript")
	}
	if len(bundle.Files) != 1 {
		t.Fatalf("len(bundle.Files) = %d, want 1", len(bundle.Files))
	}
	file := bundle.Files[0]
	if file.RelPath != TypeScriptInlineFileName {
		t.Fatalf("RelPath = %q, want %q", file.RelPath, TypeScriptInlineFileName)
	}
	content := string(file.Content)
	if strings.Contains(content, `from "./`) {
		t.Fatalf("inline bundle still contains relative imports:\n%s", content)
	}

	requiredExports := []string{
		"export const GENCODE_VERSION = 1",
		"export class ValidationError",
		"export class Violation",
		"export class ValidationRuntimeError",
		"export interface ValidateOptions",
		"export class ValidationState",
		"export function resolveContextMask",
		"export function contextAllows",
		"export function isEmail",
		"export function isIpPrefixCheck",
		"export function utf8Len",
		"export function utf8ByteLen",
		"export function createValidateInterceptor",
	}
	for _, sym := range requiredExports {
		if !strings.Contains(content, sym) {
			t.Errorf("inline bundle missing expected export %q", sym)
		}
	}

	// Ensure defensive cloning works when registered in a Registry.
	reg := NewRegistry()
	if err := reg.Register("ts", TypeScriptBundle); err != nil {
		t.Fatalf("Register(ts) failed: %v", err)
	}
	lookedUp, err := reg.Lookup("typescript")
	if err != nil {
		t.Fatalf("Lookup(typescript) failed: %v", err)
	}
	if !bytes.Equal(lookedUp.Files[0].Content, file.Content) {
		t.Fatal("Registry Lookup returned different content from TypeScriptBundle")
	}
}
