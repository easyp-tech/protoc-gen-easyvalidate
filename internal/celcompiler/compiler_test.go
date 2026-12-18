package celcompiler

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easyp-tech/easyprotoc/protoc"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func compileProtoFixture(t *testing.T, protoSrc string) (*valir.File, []valir.Diagnostic) {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs root: %v", err)
	}
	mem := protoc.MemResolver{
		"test/v1/test.proto": []byte(protoSrc),
	}
	dirRes := protoc.DirResolver(filepath.Join(repoRoot, "proto"))
	res, err := protoc.Compile(context.Background(), []string{"test/v1/test.proto"},
		protoc.WithResolver(protoc.MultiResolver{mem, dirRes}),
		protoc.WithStandardImports(true),
		protoc.WithIncludeImports(true),
	)
	if err != nil {
		t.Fatalf("easyprotoc.Compile: %v", err)
	}
	fds, err := res.Files()
	if err != nil {
		t.Fatalf("res.Files: %v", err)
	}
	target := fds[len(fds)-1]
	for _, fd := range fds {
		if fd.Path() == "test/v1/test.proto" {
			target = fd

			break
		}
	}
	irFiles, diags := valir.ExtractFiles([]protoreflect.FileDescriptor{target}, valir.ExtractOptions{CompatPGV: true}, fds...)
	comp, err := NewFromDescriptors(fds)
	if err != nil {
		t.Fatalf("NewFromDescriptors: %v", err)
	}
	diags = append(diags, comp.CompileFile(irFiles[0])...)

	return irFiles[0], diags
}

func TestCompileValidAOTCELAndHoistRegex(t *testing.T) {
	t.Parallel()
	src := `
syntax = "proto3";
package test.v1;
import "val/v1/val.proto";
import "google/protobuf/timestamp.proto";

message Booking {
  option (val.v1.message) = {
    cel: [
      {
        id: "booking.time_range"
        code: "BOOKING_INVALID_RANGE"
        message: "end_time must be after start_time"
        expression: "this.end_time > this.start_time"
      },
      {
        id: "booking.tags_nonempty"
        expression: "this.tags.all(t, size(t) > 0 && t.matches('^[a-z0-9-]+$'))"
      }
    ]
  };
  google.protobuf.Timestamp start_time = 1;
  google.protobuf.Timestamp end_time = 2;
  repeated string tags = 3;
  string email = 4 [(val.v1.field).cel = {
    id: "email.valid"
    expression: "this.isEmail()"
  }];
}
`
	f, diags := compileProtoFixture(t, src)
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if len(f.Messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(f.Messages))
	}
	m := f.Messages[0]
	if len(m.CEL) != 2 || m.CEL[0].Compiled == nil || m.CEL[1].Compiled == nil {
		t.Fatalf("expected 2 compiled message CEL rules")
	}
	if len(f.Assets.Regexes) != 1 || f.Assets.Regexes[0].Pattern != "^[a-z0-9-]+$" {
		t.Fatalf("expected 1 hoisted regex asset, got %+v", f.Assets.Regexes)
	}
	if m.Fields[3].Rules == nil || len(m.Fields[3].Rules.CEL) != 1 || m.Fields[3].Rules.CEL[0].Compiled == nil {
		t.Fatalf("expected compiled field CEL rule")
	}
}

func TestCompileFailFastOnMissingFieldAndBadType(t *testing.T) {
	t.Parallel()
	src := `
syntax = "proto3";
package test.v1;
import "buf/validate/validate.proto";

message Bad {
  option (buf.validate.message).cel = {
    id: "missing_field"
    expression: "this.does_not_exist > 0"
  };
  option (buf.validate.message).cel = {
    id: "wrong_output_type"
    expression: "this.count + 1"
  };
  int32 count = 1;
}
`
	_, diags := compileProtoFixture(t, src)
	if len(diags) < 2 {
		t.Fatalf("expected at least 2 compile diagnostics, got %d: %v", len(diags), diags)
	}
	all := diags[0].Error() + "\n" + diags[1].Error()
	if !strings.Contains(all, "does_not_exist") || !strings.Contains(all, "bool or string") {
		t.Fatalf("unexpected diagnostic messages:\n%s", all)
	}
}

func TestCompileFailFastOnUnsupportedDynamicConstruct(t *testing.T) {
	t.Parallel()
	src := `
syntax = "proto3";
package test.v1;
import "val/v1/val.proto";

message BadDynamic {
  string pat = 1;
  string val = 2;
  option (val.v1.message).cel = {
    id: "dynamic_regex"
    expression: "this.val.matches(this.pat)"
  };
}
`
	_, diags := compileProtoFixture(t, src)
	if len(diags) == 0 || !strings.Contains(diags[0].Error(), "non-constant regex") {
		t.Fatalf("expected non-constant regex AOT error, got %v", diags)
	}
}
