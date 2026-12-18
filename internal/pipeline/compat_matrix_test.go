package pipeline_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easyp-tech/easyprotoc/protoc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/pipeline"
)

func TestCompatMatrixCompilerRequestsAndOptions(t *testing.T) {
	t.Parallel()
	fds := compileProtosToFDS(t,
		"allrules/v1/allrules.proto",
		"opaque/v1/opaque.proto",
		"proto2compat/v1/proto2.proto",
		"pgvlegacy/v1/legacy.proto",
	)

	cases := []struct {
		name       string
		targets    []string
		param      string
		compilerV  *pluginpb.Version
		wantSubstr []string
		noSubstr   []string
		wantErr    bool
	}{
		{
			name:      "service_dockerSmoke_protoc_29_0",
			targets:   []string{"allrules/v1/allrules.proto"},
			param:     "paths=source_relative",
			compilerV: &pluginpb.Version{Major: proto.Int32(29), Minor: proto.Int32(0), Patch: proto.Int32(0)},
			wantSubstr: []string{
				"func (m *CreateOrderRequest) Validate() error",
				"func (m *Ping) Validate() error",
			},
		},
		{
			name:      "easyp_v1_no_compiler_version_empty_param",
			targets:   []string{"allrules/v1/allrules.proto"},
			param:     "",
			compilerV: nil,
			wantSubstr: []string{
				"func (m *CreateOrderRequest) ValidateAll() error",
			},
		},
		{
			name:    "emit_empty_false_skips_ruleless_messages",
			targets: []string{"allrules/v1/allrules.proto"},
			param:   "paths=source_relative,emit_empty=false",
			wantSubstr: []string{
				"func (m *CreateOrderRequest) Validate() error",
			},
			noSubstr: []string{
				"func (m *Ping) Validate() error",
			},
		},
		{
			name:    "api_level_opaque_override_on_proto3",
			targets: []string{"allrules/v1/allrules.proto"},
			param:   "paths=source_relative,api_level=opaque",
			wantSubstr: []string{
				"m.HasPayment()",
				"m.HasCardToken()",
			},
		},
		{
			name:    "api_level_hybrid_override_on_editions",
			targets: []string{"opaque/v1/opaque.proto"},
			param:   "paths=source_relative,api_level=hybrid",
			wantSubstr: []string{
				"m.HasContact()",
				"m.GetEmail()",
			},
		},
		{
			name:    "proto2_open_api",
			targets: []string{"proto2compat/v1/proto2.proto"},
			param:   "paths=source_relative,api_level=open",
			wantSubstr: []string{
				"m.Name != nil",
				"m.GetEmail()",
			},
		},
		{
			name:    "pgv_compat_enabled_with_global_code_prefix",
			targets: []string{"pgvlegacy/v1/legacy.proto"},
			param:   "paths=source_relative,compat_pgv=true,code_prefix=SVC",
			wantSubstr: []string{
				"SVC_INT32_GTE_LTE",
				"PGV_USER_EMAIL_INVALID",
			},
		},
		{
			name:    "unsupported_lang_fails_cleanly",
			targets: []string{"allrules/v1/allrules.proto"},
			param:   "lang=cobol",
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := &pluginpb.CodeGeneratorRequest{
				FileToGenerate:  tc.targets,
				ProtoFile:       fds.GetFile(),
				Parameter:       new(tc.param),
				CompilerVersion: tc.compilerV,
			}
			resp := pipeline.Run(req)
			if tc.wantErr {
				if resp.GetError() == "" {
					t.Fatalf("expected error response, got success")
				}

				return
			}
			if resp.GetError() != "" {
				t.Fatalf("unexpected error: %s", resp.GetError())
			}
			if len(resp.GetFile()) != 1 {
				t.Fatalf("expected 1 generated file, got %d", len(resp.GetFile()))
			}
			content := resp.GetFile()[0].GetContent()
			for _, sub := range tc.wantSubstr {
				if !strings.Contains(content, sub) {
					t.Errorf("generated file missing %q", sub)
				}
			}
			for _, bad := range tc.noSubstr {
				if strings.Contains(content, bad) {
					t.Errorf("generated file must not contain %q", bad)
				}
			}
			// Verify SupportedFeatures advertises proto3 optional + editions.
			wantFeat := uint64(pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL |
				pluginpb.CodeGeneratorResponse_FEATURE_SUPPORTS_EDITIONS)
			if resp.GetSupportedFeatures()&wantFeat != wantFeat {
				t.Fatalf("SupportedFeatures missing required flags: %#x", resp.GetSupportedFeatures())
			}
		})
	}
}

// TestCompatOlderBufValidateSchemaVersion ensures descriptors built against an
// older minimal buf/validate/validate.proto (v1.0.0 subset lacking newer v1.3.0
// fields like ulid, field_mask, protobuf_fqn) decode and generate cleanly.
func TestCompatOlderBufValidateSchemaVersion(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()

	// Minimal v1.0.0-era buf/validate/validate.proto with only core fields.
	oldValidate := `syntax = "proto2";
package buf.validate;
import "google/protobuf/descriptor.proto";
extend google.protobuf.FieldOptions {
  optional FieldRules field = 1159;
}
message FieldRules {
  optional bool required = 25;
  oneof type {
    StringRules string = 14;
    Int32Rules int32 = 3;
  }
}
message StringRules {
  optional uint64 min_len = 2;
  optional bool email = 12;
}
message Int32Rules {
  optional int32 gt = 4;
}
`
	userProto := `syntax = "proto3";
package oldschema.v1;
option go_package = "example.com/oldschema/v1;oldschemav1";
import "buf/validate/validate.proto";
message OldUser {
  string email = 1 [(buf.validate.field) = {required: true, string: {email: true}}];
  int32 age = 2 [(buf.validate.field).int32.gt = 0];
}
`
	if err := os.MkdirAll(filepath.Join(tmp, "buf", "validate"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, "oldschema", "v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "buf", "validate", "validate.proto"), []byte(oldValidate), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "oldschema", "v1", "user.proto"), []byte(userProto), 0o644); err != nil {
		t.Fatal(err)
	}

	fds := compileProtosFromDir(t, tmp, "oldschema/v1/user.proto")
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"oldschema/v1/user.proto"},
		ProtoFile:      fds.GetFile(),
		Parameter:      new("paths=source_relative"),
	}
	resp := pipeline.Run(req)
	if resp.GetError() != "" {
		t.Fatalf("failed on v1.0.0-subset validate.proto: %s", resp.GetError())
	}
	if len(resp.GetFile()) != 1 || !strings.Contains(resp.GetFile()[0].GetContent(), "validateruntime.IsEmail") {
		t.Fatalf("expected generated email validator for older validate.proto schema")
	}
}

func compileProtosToFDS(t *testing.T, files ...string) *descriptorpb.FileDescriptorSet {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs root: %v", err)
	}

	return compileProtosWithIncludes(t, []string{
		filepath.Join(repoRoot, "internal", "testproto"),
		filepath.Join(repoRoot, "proto"),
	}, files...)
}

func compileProtosFromDir(t *testing.T, root string, files ...string) *descriptorpb.FileDescriptorSet {
	t.Helper()

	return compileProtosWithIncludes(t, []string{root}, files...)
}

func compileProtosWithIncludes(t *testing.T, includes []string, files ...string) *descriptorpb.FileDescriptorSet {
	t.Helper()
	resolvers := make(protoc.MultiResolver, 0, len(includes))
	for _, inc := range includes {
		resolvers = append(resolvers, protoc.DirResolver(inc))
	}
	res, err := protoc.Compile(context.Background(), files,
		protoc.WithResolver(resolvers),
		protoc.WithStandardImports(true),
		protoc.WithIncludeImports(true),
	)
	if err != nil {
		t.Fatalf("easyprotoc.Compile(%v): %v", files, err)
	}
	req, err := res.CodeGeneratorRequest("")
	if err != nil {
		t.Fatalf("CodeGeneratorRequest: %v", err)
	}

	return &descriptorpb.FileDescriptorSet{File: req.GetProtoFile()}
}
