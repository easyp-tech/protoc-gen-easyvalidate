package harness

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/types/descriptorpb"
)

func TestRustRunnerMetadata(t *testing.T) {
	t.Parallel()

	runner := NewRustRunner()
	if got := runner.Language(); got != "rust" {
		t.Fatalf("Language() = %q, want %q", got, "rust")
	}
}

func TestLowerEditionsForProst(t *testing.T) {
	t.Parallel()

	if got := LowerEditionsForProst(nil); got != nil {
		t.Fatalf("LowerEditionsForProst(nil) = %v, want nil", got)
	}

	fds := &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			{
				Name:    new("editions_case.proto"),
				Package: new("demo.editions"),
				Syntax:  new("editions"),
				Edition: descriptorpb.Edition_EDITION_2023.Enum(),
				MessageType: []*descriptorpb.DescriptorProto{
					{
						Name: new("Sample"),
						Field: []*descriptorpb.FieldDescriptorProto{
							{
								Name:         new("explicit_default"),
								Number:       new(int32(1)),
								Label:        descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:         descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(),
								DefaultValue: new("-42"),
							},
							{
								Name:   new("implicit_scalar"),
								Number: new(int32(2)),
								Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:   descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(),
								Options: &descriptorpb.FieldOptions{
									Features: &descriptorpb.FeatureSet{
										FieldPresence: descriptorpb.FeatureSet_IMPLICIT.Enum(),
									},
								},
							},
							{
								Name:   new("legacy_req"),
								Number: new(int32(3)),
								Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
								Options: &descriptorpb.FieldOptions{
									Features: &descriptorpb.FeatureSet{
										FieldPresence: descriptorpb.FeatureSet_LEGACY_REQUIRED.Enum(),
									},
								},
							},
							{
								Name:   new("expanded_rep"),
								Number: new(int32(4)),
								Label:  descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
								Type:   descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(),
								Options: &descriptorpb.FieldOptions{
									Features: &descriptorpb.FeatureSet{
										RepeatedFieldEncoding: descriptorpb.FeatureSet_EXPANDED.Enum(),
									},
								},
							},
							{
								Name:       new("oneof_member"),
								Number:     new(int32(5)),
								Label:      descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:       descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
								OneofIndex: new(int32(0)),
							},
							{
								Name:     new("delimited_group"),
								Number:   new(int32(6)),
								Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
								TypeName: new(".demo.editions.Sample.Group"),
								Options: &descriptorpb.FieldOptions{
									Features: &descriptorpb.FeatureSet{
										MessageEncoding: descriptorpb.FeatureSet_DELIMITED.Enum(),
									},
								},
							},
						},
						OneofDecl: []*descriptorpb.OneofDescriptorProto{
							{Name: new("choice")},
						},
					},
				},
			},
			{
				Name:    new("plain_proto2.proto"),
				Package: new("demo.p2"),
				Syntax:  new("proto2"),
			},
		},
	}

	lowered := LowerEditionsForProst(fds)
	if fds.GetFile()[0].GetSyntax() != "editions" {
		t.Fatal("LowerEditionsForProst mutated input FileDescriptorSet")
	}

	edFile := lowered.GetFile()[0]
	if edFile.GetSyntax() != "proto3" {
		t.Fatalf("lowered syntax = %q, want proto3", edFile.GetSyntax())
	}
	if edFile.Edition != nil {
		t.Fatalf("lowered edition = %v, want nil", edFile.Edition)
	}

	fields := edFile.GetMessageType()[0].GetField()
	if !fields[0].GetProto3Optional() || fields[0].GetDefaultValue() != "-42" {
		t.Fatalf("explicit_default field = %+v, want proto3_optional=true default=-42", fields[0])
	}
	if fields[1].GetProto3Optional() {
		t.Fatal("implicit_scalar should not be proto3_optional")
	}
	if fields[2].GetLabel() != descriptorpb.FieldDescriptorProto_LABEL_REQUIRED {
		t.Fatalf("legacy_req label = %v, want LABEL_REQUIRED", fields[2].GetLabel())
	}
	if fields[3].GetOptions().Packed == nil || fields[3].GetOptions().GetPacked() {
		t.Fatalf("expanded_rep packed = %v, want false", fields[3].GetOptions().Packed)
	}
	if fields[4].GetProto3Optional() {
		t.Fatal("real oneof member must not be marked proto3_optional")
	}
	if !fields[5].GetProto3Optional() || fields[5].GetType() != descriptorpb.FieldDescriptorProto_TYPE_GROUP {
		t.Fatalf("delimited_group = %+v, want proto3_optional=true TYPE_GROUP", fields[5])
	}
	if lowered.GetFile()[1].GetSyntax() != "proto2" {
		t.Fatalf("proto2 file syntax = %q, want proto2", lowered.GetFile()[1].GetSyntax())
	}
}

func TestBuildAndRenderRustModTree(t *testing.T) {
	t.Parallel()

	prostPkgs := map[string]bool{
		"buf.validate":                                 true,
		"buf.validate.conformance.cases":               true,
		"buf.validate.conformance.cases.other_package": true,
		"buf.validate.conformance.harness":             true,
	}
	validatePkgs := map[string]bool{
		"buf.validate.conformance.cases":               true,
		"buf.validate.conformance.cases.other_package": true,
	}

	root := buildRustModTree(prostPkgs, validatePkgs)
	var out bytes.Buffer
	renderRustModChildren(&out, root, 0)
	got := out.String()

	for _, want := range []string{
		"pub mod buf {",
		"pub mod validate {",
		`include!(concat!(env!("OUT_DIR"), "/buf.validate.rs"));`,
		`include!(concat!(env!("OUT_DIR"), "/buf.validate.conformance.cases.rs"));`,
		`include!(concat!(env!("CARGO_MANIFEST_DIR"), "/src/gen/buf.validate.conformance.cases.validate.rs"));`,
		"pub mod other_package {",
		`include!(concat!(env!("CARGO_MANIFEST_DIR"), "/src/gen/buf.validate.conformance.cases.other_package.validate.rs"));`,
		"pub mod harness {",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered module tree missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "buf.validate.validate.rs") {
		t.Errorf("unexpected validator include for buf.validate:\n%s", got)
	}
}

func TestBuildRustConformanceExecutor(t *testing.T) {
	t.Parallel()
	if os.Getenv("EASYVALIDATE_BUILD_RUST_CONFORMANCE") != "1" {
		t.Skip("set EASYVALIDATE_BUILD_RUST_CONFORMANCE=1 to build the Rust conformance executor")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	cfg := Config{
		Lang:        "rust",
		PVDir:       filepath.Join(repoRoot, ".tmp", "protovalidate"),
		OutDir:      filepath.Join(repoRoot, ".tmp", "conformance-rust"),
		RepoRoot:    repoRoot,
		TestingRoot: filepath.Join(repoRoot, ".tmp", "protovalidate", "proto", "protovalidate-testing"),
	}
	bin, err := NewRegistry(NewRustRunner()).Build(t.Context(), cfg)
	if err != nil {
		t.Fatalf("build rust conformance executor: %v", err)
	}
	if _, statErr := os.Stat(bin); statErr != nil {
		t.Fatalf("expected executor binary at %q: %v", bin, statErr)
	}
}
