package runtimeembed

import (
	"bytes"
	"strings"
	"testing"
)

func TestCSharpBundle(t *testing.T) {
	t.Parallel()

	bundle, err := CSharpBundle()
	if err != nil {
		t.Fatalf("CSharpBundle() failed: %v", err)
	}
	if bundle.Lang != "csharp" {
		t.Fatalf("bundle.Lang = %q, want %q", bundle.Lang, "csharp")
	}
	if len(bundle.Files) != 1 {
		t.Fatalf("len(bundle.Files) = %d, want 1", len(bundle.Files))
	}
	file := bundle.Files[0]
	if file.RelPath != CSharpInlineFileName {
		t.Fatalf("RelPath = %q, want %q", file.RelPath, CSharpInlineFileName)
	}
	content := string(file.Content)

	if strings.Count(content, "using System;\n") != 1 {
		t.Fatalf("expected exactly one `using System;` directive in inline bundle")
	}
	if strings.Count(content, "using Google.Protobuf;\n") != 1 {
		t.Fatalf("expected exactly one `using Google.Protobuf;` directive in inline bundle")
	}
	if !strings.Contains(content, "#nullable enable") {
		t.Fatal("inline bundle missing #nullable enable")
	}

	requiredSymbols := []string{
		"public static class GencodeVersion",
		"public interface IGencodeVersion1",
		"public interface IValidatable",
		"public sealed class FieldPathElement",
		"public sealed class Violation",
		"public class ValidationError",
		"public sealed class ValidationException",
		"public sealed class ValidationRuntimeException",
		"public sealed class ValidateOptions",
		"public sealed class ValidationState",
		"public readonly struct ProtoInstant",
		"public readonly struct ProtoDuration",
		"public static class FormatValidators",
		"public static ulong Utf8Len(",
		"public static ulong Utf8ByteLen(",
		"public static bool IsEmail(",
		"public static bool IsIpPrefixCheck(",
		"RegexOptions.NonBacktracking",
	}
	for _, sym := range requiredSymbols {
		if !strings.Contains(content, sym) {
			t.Errorf("inline bundle missing expected symbol %q", sym)
		}
	}

	// Ensure defensive cloning and alias lookup work when registered in a Registry.
	reg := NewRegistry()
	if err := reg.Register("cs", CSharpBundle); err != nil {
		t.Fatalf("Register(cs) failed: %v", err)
	}
	lookedUp, err := reg.Lookup("csharp")
	if err != nil {
		t.Fatalf("Lookup(csharp) failed: %v", err)
	}
	if !bytes.Equal(lookedUp.Files[0].Content, file.Content) {
		t.Fatal("Registry Lookup returned different content from CSharpBundle")
	}
}
