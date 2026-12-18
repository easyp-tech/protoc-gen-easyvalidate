package pipeline_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easyp-tech/easyprotoc/protoc"
	"google.golang.org/protobuf/proto"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/pipeline"
)

func runPipelineOnFile(t *testing.T, relProtoPath, param string, compilerMajor int32) *pluginpb.CodeGeneratorResponse {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs root: %v", err)
	}
	res, err := protoc.Compile(context.Background(), []string{relProtoPath},
		protoc.WithResolver(protoc.MultiResolver{
			protoc.DirResolver(filepath.Join(repoRoot, "internal", "testproto")),
			protoc.DirResolver(filepath.Join(repoRoot, "proto")),
		}),
		protoc.WithStandardImports(true),
		protoc.WithIncludeImports(true),
	)
	if err != nil {
		t.Fatalf("easyprotoc.Compile(%s): %v", relProtoPath, err)
	}
	req, err := res.CodeGeneratorRequest(param)
	if err != nil {
		t.Fatalf("CodeGeneratorRequest: %v", err)
	}
	// Simulate easyp v1.2.0 / service dockerSmoke (no SourceFileDescriptors, varying CompilerVersion).
	req.SourceFileDescriptors = nil
	req.CompilerVersion = &pluginpb.Version{
		Major: new(compilerMajor),
		Minor: proto.Int32(0),
		Patch: proto.Int32(0),
	}

	return pipeline.Run(req)
}

func TestGoldenSnapshots(t *testing.T) {
	t.Parallel()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	writeGolden := os.Getenv("WRITE_GOLDEN") == "1"

	cases := []struct {
		name      string
		protoPath string
		param     string
		golden    string
	}{
		{"allrules_open", "allrules/v1/allrules.proto", "paths=source_relative", "allrules.validate.pb.go.golden"},
		{"opaque_edition2023", "opaque/v1/opaque.proto", "paths=source_relative", "opaque.validate.pb.go.golden"},
		{"proto2_compat", "proto2compat/v1/proto2.proto", "paths=source_relative", "proto2.validate.pb.go.golden"},
		{"pgv_legacy", "pgvlegacy/v1/legacy.proto", "paths=source_relative,compat_pgv=true", "pgvlegacy.validate.pb.go.golden"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp := runPipelineOnFile(t, tc.protoPath, tc.param, 29)
			if resp.GetError() != "" {
				t.Fatalf("pipeline error: %s", resp.GetError())
			}
			if len(resp.GetFile()) != 1 {
				t.Fatalf("expected 1 generated file, got %d", len(resp.GetFile()))
			}
			got := []byte(resp.GetFile()[0].GetContent())

			// Determinism check: second run must produce byte-identical output.
			resp2 := runPipelineOnFile(t, tc.protoPath, tc.param, 1)
			if !bytes.Equal(got, []byte(resp2.GetFile()[0].GetContent())) {
				t.Fatalf("non-deterministic output between runs")
			}

			goldenPath := filepath.Join(repoRoot, "testdata", "golden", tc.golden)
			if writeGolden {
				if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(goldenPath, got, 0o644); err != nil {
					t.Fatal(err)
				}

				return
			}
			want, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden %s (run with WRITE_GOLDEN=1 to create): %v", goldenPath, err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("golden mismatch for %s (run WRITE_GOLDEN=1 to update)", tc.golden)
			}
		})
	}
}

func TestCompatMatrixAndFailFastDiagnostics(t *testing.T) {
	t.Parallel()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	compileMem := func(src, param string) *pluginpb.CodeGeneratorResponse {
		res, err := protoc.Compile(context.Background(), []string{"probe/v1/probe.proto"},
			protoc.WithResolver(protoc.MultiResolver{
				protoc.MemResolver{"probe/v1/probe.proto": []byte(src)},
				protoc.DirResolver(filepath.Join(repoRoot, "proto")),
			}),
			protoc.WithStandardImports(true),
			protoc.WithIncludeImports(true),
		)
		if err != nil {
			t.Fatalf("compile probe: %v", err)
		}
		req, err := res.CodeGeneratorRequest(param)
		if err != nil {
			t.Fatal(err)
		}
		req.SourceFileDescriptors = nil
		req.CompilerVersion = &pluginpb.Version{Major: proto.Int32(29), Minor: proto.Int32(0)}

		return pipeline.Run(req)
	}

	// 1. Service dockerSmoke probe (empty proto, emit_empty=true vs false).
	probeSrc := `syntax = "proto3"; package probe.v1; option go_package = "example.com/probev1;probev1"; message Probe { string x = 1; }`
	rTrue := compileMem(probeSrc, "paths=source_relative,emit_empty=true")
	if rTrue.GetError() != "" || len(rTrue.GetFile()) != 1 {
		t.Fatalf("emit_empty=true failed: err=%q files=%d", rTrue.GetError(), len(rTrue.GetFile()))
	}
	rFalse := compileMem(probeSrc, "paths=source_relative,emit_empty=false")
	if rFalse.GetError() != "" || len(rFalse.GetFile()) != 0 {
		t.Fatalf("emit_empty=false failed: err=%q files=%d", rFalse.GetError(), len(rFalse.GetFile()))
	}

	// 2. Duplicate custom error code fails fast by default, succeeds with unique_codes=off.
	dupCodeSrc := `
syntax = "proto3";
package probe.v1;
import "val/v1/val.proto";
option go_package = "example.com/probev1;probev1";
message Dup {
  string a = 1 [(val.v1.field) = {string: {min_len: 1}, code: "SAME_CODE"}];
  string b = 2 [(val.v1.field) = {string: {min_len: 1}, code: "SAME_CODE"}];
}`
	rDup := compileMem(dupCodeSrc, "paths=source_relative")
	if !strings.Contains(rDup.GetError(), "duplicate custom validation code") {
		t.Fatalf("expected duplicate code error, got: %q", rDup.GetError())
	}
	rDupOff := compileMem(dupCodeSrc, "paths=source_relative,unique_codes=off")
	if rDupOff.GetError() != "" {
		t.Fatalf("expected unique_codes=off to succeed, got: %s", rDupOff.GetError())
	}

	// 3. Conflicting type rules across buf.validate and val.v1 fail fast.
	conflictSrc := `
syntax = "proto3";
package probe.v1;
import "buf/validate/validate.proto";
import "val/v1/val.proto";
option go_package = "example.com/probev1;probev1";
message Conflict {
  string a = 1 [
    (buf.validate.field).string.min_len = 2,
    (val.v1.field).string.min_len = 3
  ];
}`
	rConf := compileMem(conflictSrc, "paths=source_relative")
	if !strings.Contains(rConf.GetError(), "conflicting type validation rules") {
		t.Fatalf("expected conflicting dialect error, got: %q", rConf.GetError())
	}
}
