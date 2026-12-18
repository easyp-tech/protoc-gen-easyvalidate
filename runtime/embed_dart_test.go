package runtimeembed

import (
	"bytes"
	"strings"
	"testing"
)

func TestDartBundle(t *testing.T) {
	t.Parallel()

	bundle, err := DartBundle()
	if err != nil {
		t.Fatalf("DartBundle() failed: %v", err)
	}
	if bundle.Lang != "dart" {
		t.Fatalf("bundle.Lang = %q, want %q", bundle.Lang, "dart")
	}
	if len(bundle.Files) != 1 {
		t.Fatalf("len(bundle.Files) = %d, want 1", len(bundle.Files))
	}
	file := bundle.Files[0]
	if file.RelPath != DartInlineFileName {
		t.Fatalf("RelPath = %q, want %q", file.RelPath, DartInlineFileName)
	}
	content := string(file.Content)

	forbidden := []string{
		"import 'errors.dart';",
		"import 'options.dart';",
		"import 'state.dart';",
		"import 'formats.dart';",
		"import 'version.dart';",
		"import 'dart:io'",
		"import 'dart:ffi'",
		"package:easyvalidate_runtime",
	}
	for _, bad := range forbidden {
		if strings.Contains(content, bad) {
			t.Errorf("inline dart bundle contains forbidden substring %q", bad)
		}
	}

	requiredSymbols := []string{
		"import 'dart:convert';",
		"import 'dart:typed_data';",
		"import 'package:fixnum/fixnum.dart';",
		"import 'package:protobuf/protobuf.dart';",
		"const int gencodeVersion = 1;",
		"void enforceGencodeVersion(int version)",
		"final class ValidationError implements Exception",
		"final class Violation",
		"final class ValidationRuntimeError implements Exception",
		"final class ValidateOptions",
		"final class ValidationState",
		"Int64 resolveContextMask(",
		"bool contextAllows(",
		"int compareUint64(",
		"bool isEmail(String str)",
		"bool isIpPrefixCheck(",
		"int utf8Len(String str)",
		"int utf8ByteLen(String str)",
		"int readEnumValue(",
	}
	for _, sym := range requiredSymbols {
		if !strings.Contains(content, sym) {
			t.Errorf("inline dart bundle missing expected symbol %q", sym)
		}
	}

	// Verify all import directives appear strictly before any non-import declarations.
	seenDecl := false
	for line := range strings.SplitSeq(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.HasPrefix(trimmed, "import ") {
			if seenDecl {
				t.Fatalf("found import directive after declaration: %q", trimmed)
			}
		} else {
			seenDecl = true
		}
	}

	// Ensure defensive cloning works when registered in a Registry.
	reg := NewRegistry()
	if err := reg.Register("dart", DartBundle); err != nil {
		t.Fatalf("Register(dart) failed: %v", err)
	}
	lookedUp, err := reg.Lookup("dart")
	if err != nil {
		t.Fatalf("Lookup(dart) failed: %v", err)
	}
	if !bytes.Equal(lookedUp.Files[0].Content, file.Content) {
		t.Fatal("Registry Lookup returned different content from DartBundle")
	}
}
