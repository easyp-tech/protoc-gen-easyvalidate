package runtimeembed

import (
	"bytes"
	"strings"
	"testing"
)

func TestJavaBundle(t *testing.T) {
	t.Parallel()

	bundle, err := JavaBundle()
	if err != nil {
		t.Fatalf("JavaBundle() error = %v", err)
	}
	if bundle.Lang != "java" {
		t.Fatalf("bundle.Lang = %q, want %q", bundle.Lang, "java")
	}
	if len(bundle.Files) != 11 {
		t.Fatalf("len(bundle.Files) = %d, want 11", len(bundle.Files))
	}

	seen := make(map[string]bool, len(bundle.Files))
	for _, file := range bundle.Files {
		seen[file.RelPath] = true
		if len(file.Content) == 0 {
			t.Errorf("embedded file %q is empty", file.RelPath)
		}
		if strings.Contains(string(file.Content), "io.grpc") {
			t.Errorf("inline Java file %q must not depend on io.grpc", file.RelPath)
		}
	}
	for _, want := range []string{
		"tech/easyp/validate/runtime/GencodeVersion.java",
		"tech/easyp/validate/runtime/ValidationException.java",
		"tech/easyp/validate/runtime/ValidationError.java",
		"tech/easyp/validate/runtime/FormatValidators.java",
	} {
		if !seen[want] {
			t.Errorf("JavaBundle missing expected file %q", want)
		}
	}
	if seen["tech/easyp/validate/runtime/EasyValidateServerInterceptor.java"] {
		t.Error("JavaBundle must exclude optional gRPC EasyValidateServerInterceptor.java")
	}

	// Verify defensive cloning across calls.
	orig := bytes.Clone(bundle.Files[0].Content)
	bundle.Files[0].Content[0] = 'X'
	again, err := JavaBundle()
	if err != nil {
		t.Fatalf("second JavaBundle() error = %v", err)
	}
	if !bytes.Equal(again.Files[0].Content, orig) {
		t.Fatal("JavaBundle did not return defensively cloned content")
	}
}

func TestKotlinBundle(t *testing.T) {
	t.Parallel()

	bundle, err := KotlinBundle()
	if err != nil {
		t.Fatalf("KotlinBundle() error = %v", err)
	}
	if bundle.Lang != "kotlin" {
		t.Fatalf("bundle.Lang = %q, want %q", bundle.Lang, "kotlin")
	}
	if len(bundle.Files) != 13 {
		t.Fatalf("len(bundle.Files) = %d, want 13", len(bundle.Files))
	}

	seen := make(map[string]bool, len(bundle.Files))
	for _, file := range bundle.Files {
		seen[file.RelPath] = true
		if len(file.Content) == 0 {
			t.Errorf("embedded file %q is empty", file.RelPath)
		}
		if strings.Contains(string(file.Content), "io.grpc") {
			t.Errorf("inline Kotlin bundle file %q must not depend on io.grpc", file.RelPath)
		}
	}
	for _, want := range []string{
		"tech/easyp/validate/runtime/FormatValidators.java",
		"tech/easyp/validate/runtime/kotlin/ValidateOptionsDsl.kt",
		"tech/easyp/validate/runtime/kotlin/Validatable.kt",
	} {
		if !seen[want] {
			t.Errorf("KotlinBundle missing expected file %q", want)
		}
	}
}
