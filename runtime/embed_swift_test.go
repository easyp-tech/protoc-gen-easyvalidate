package runtimeembed

import (
	"bytes"
	"strings"
	"testing"
)

func TestSwiftBundle(t *testing.T) {
	t.Parallel()

	bundle, err := SwiftBundle()
	if err != nil {
		t.Fatalf("SwiftBundle() failed: %v", err)
	}
	if bundle.Lang != "swift" {
		t.Fatalf("bundle.Lang = %q, want %q", bundle.Lang, "swift")
	}
	if len(bundle.Files) != 1 {
		t.Fatalf("len(bundle.Files) = %d, want 1", len(bundle.Files))
	}
	file := bundle.Files[0]
	if file.RelPath != SwiftInlineFileName {
		t.Fatalf("RelPath = %q, want %q", file.RelPath, SwiftInlineFileName)
	}
	content := string(file.Content)

	if strings.Count(content, "import Foundation\n") != 1 {
		t.Fatalf("expected exactly one import Foundation in inline bundle")
	}
	if strings.Count(content, "import SwiftProtobuf\n") != 1 {
		t.Fatalf("expected exactly one import SwiftProtobuf in inline bundle")
	}

	requiredSymbols := []string{
		"public let easyValidateGencodeVersion: Int = 1",
		"public protocol Validatable",
		"public struct ValidationError:",
		"public struct Violation:",
		"public struct ValidationRuntimeError:",
		"public struct ValidateOptions:",
		"public struct ValidationState:",
		"public struct EVTimestamp:",
		"public struct EVDuration:",
		"public final class EVRegex:",
		"public enum EVFormats",
		"public func resolveContextMask(",
		"public func contextAllows(",
		"public static func utf8Len(",
		"public static func utf8ByteLen(",
		"public static func isEmail(",
		"public static func isIPPrefixCheck(",
	}
	for _, sym := range requiredSymbols {
		if !strings.Contains(content, sym) {
			t.Errorf("inline bundle missing expected symbol %q", sym)
		}
	}

	// Ensure defensive cloning works when registered in a Registry.
	reg := NewRegistry()
	if err := reg.Register("swift", SwiftBundle); err != nil {
		t.Fatalf("Register(swift) failed: %v", err)
	}
	lookedUp, err := reg.Lookup("swift")
	if err != nil {
		t.Fatalf("Lookup(swift) failed: %v", err)
	}
	if !bytes.Equal(lookedUp.Files[0].Content, file.Content) {
		t.Fatal("Registry Lookup returned different content from SwiftBundle")
	}
}
