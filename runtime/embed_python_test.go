package runtimeembed

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPythonBundleMatchesCanonicalSources(t *testing.T) {
	t.Parallel()

	bundle, err := PythonBundle()
	if err != nil {
		t.Fatalf("PythonBundle() failed: %v", err)
	}
	if bundle.Lang != "python" {
		t.Fatalf("bundle.Lang = %q, want %q", bundle.Lang, "python")
	}

	wantFiles := []string{
		"__init__.py",
		"errors.py",
		"formats.py",
		"grpc.py",
		"options.py",
		"state.py",
		"version.py",
		"py.typed",
	}
	if len(bundle.Files) != len(wantFiles) {
		t.Fatalf("len(bundle.Files) = %d, want %d", len(bundle.Files), len(wantFiles))
	}

	for idx, name := range wantFiles {
		file := bundle.Files[idx]
		wantRel := "_easyvalidate_runtime/" + name
		if file.RelPath != wantRel {
			t.Errorf("file[%d].RelPath = %q, want %q", idx, file.RelPath, wantRel)
		}
		diskPath := filepath.Join("python", "easyp_validate_runtime", name)
		diskBytes, readErr := os.ReadFile(diskPath)
		if readErr != nil {
			t.Fatalf("read canonical file %s: %v", diskPath, readErr)
		}
		if !bytes.Equal(file.Content, diskBytes) {
			t.Errorf("embedded %s differs from %s on disk", file.RelPath, diskPath)
		}
	}

	// Verify defensive cloning across repeated calls.
	orig := bundle.Files[0].Content[0]
	bundle.Files[0].Content[0] = 'X'
	again, err := PythonBundle()
	if err != nil {
		t.Fatalf("second PythonBundle() failed: %v", err)
	}
	if again.Files[0].Content[0] != orig {
		t.Fatalf("PythonBundle() did not clone embedded content")
	}
}
