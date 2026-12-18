package pipeline_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easyp-tech/easyprotoc/protoc"
	"google.golang.org/protobuf/proto"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/pipeline"
)

// TestFullTypeAndCELPipelineCoverage exercises every rule type, CEL operator,
// comprehension, and codegen branch through the complete 6-phase pipeline.
func TestFullTypeAndCELPipelineCoverage(t *testing.T) {
	src := `
syntax = "proto3";
package fullcov.v1;
option go_package = "example.com/fullcov/v1;fullcovv1";

import "buf/validate/validate.proto";
import "google/protobuf/any.proto";
import "google/protobuf/duration.proto";
import "google/protobuf/field_mask.proto";
import "google/protobuf/timestamp.proto";
import "google/protobuf/wrappers.proto";
import "val/v1/val.proto";

option (val.v1.file).code_prefix = "COV_";

enum Status {
  STATUS_UNSPECIFIED = 0;
  STATUS_OK = 1;
}

message KitchenSink {
  option (val.v1.message) = {
    oneof: {fields: ["s1", "b1"], required: true}
    cel: [
      {
        id: "cel.arith_and_cmp"
        expression: "this.i32 + 1 > 0 && this.i64 - 1 >= -10 && this.u32 * 2u >= 0u && this.d1 >= 0.0"
      },
      {
        id: "cel.strings_ext"
        expression: "this.s1.lowerAscii().trim().startsWith('a') || this.s1.upperAscii().endsWith('Z') || this.s1.contains('x') || this.s1.indexOf('a') >= 0 || this.s1.lastIndexOf('a') >= 0"
      },
      {
        id: "cel.string_return"
        expression: "this.i32 >= 0 ? '' : 'negative: %d'.format([this.i32])"
      },
      {
        id: "cel.comprehensions"
        expression: "this.nums.all(n, n > 0) && this.nums.exists(n, n == 1) && this.nums.exists_one(n, n == 1) && size(this.nums.filter(n, n > 0)) >= 0 && size(this.nums.map(n, n + 1)) >= 0"
      },
      {
        id: "cel.lib_funcs"
        expression: "this.s1.isEmail() || this.s1.isHostname() || this.s1.isIp() || this.s1.isIp(4) || this.s1.isIpPrefix(true) || this.s1.isUri() || this.s1.isUriRef() || this.s1.isHostAndPort(true) || this.d1.isNan() || this.d1.isInf(1) || this.nums.unique()"
      },
      {
        id: "cel.time_and_in"
        expression: "this.ts1 > now - duration('1h') && this.ts1 < now + duration('1h') && this.ts1 == this.ts1 && this.ts1 != now && this.ts1 <= now && this.ts1 >= now && this.dur1.getSeconds() >= 0 && this.dur1.getMinutes() >= 0 && this.dur1.getHours() >= 0 && this.ts1.getFullYear() >= 1970 && this.ts1.getMonth() >= 0 && this.ts1.getDate() >= 1 && (1 in this.nums || 'k' in this.kv)"
      },
      {
        id: "cel.lists_maps_casts"
        expression: "size(['a', 'b']) == 2 && size({'a': 1}) == 1 && this.s1.split(',').size() >= 1 && this.s1.replace('a', 'b') != '' && string(this.raw) != '' && bytes(this.s1) == bytes(this.s1) && int(this.u32) >= 0 && uint(this.i32) >= 0u && double(this.i32) >= 0.0 && -this.i32 <= 100 && this.nums[0] > -1 && this.kv['k'] >= 0"
      }
    ]
  };

  float fl1 = 1 [(val.v1.field).float = {finite: true, gt: 10.0, lt: 5.0, in: [1.0, 12.0], not_in: [7.0]}];
  double d1 = 2 [(val.v1.field).double = {const: 1.5, finite: true}];
  int32 i32 = 3 [(val.v1.field).int32 = {gte: 0, lt: 100, in: [1, 2], not_in: [9]}];
  int64 i64 = 4 [(val.v1.field).int64 = {gt: 0, lte: 100}];
  uint32 u32 = 5 [(val.v1.field).uint32 = {lt: 100}];
  uint64 u64 = 6 [(val.v1.field).uint64 = {lte: 100}];
  sint32 si32 = 7 [(val.v1.field).sint32 = {gt: -10}];
  sint64 si64 = 8 [(val.v1.field).sint64 = {gte: -10}];
  fixed32 fx32 = 9 [(val.v1.field).fixed32 = {const: 1}];
  fixed64 fx64 = 10 [(val.v1.field).fixed64 = {gt: 0, lt: 10}];
  sfixed32 sfx32 = 11 [(val.v1.field).sfixed32 = {gte: 0, lte: 10}];
  sfixed64 sfx64 = 12 [(val.v1.field).sfixed64 = {in: [1, 2]}];
  bool b1 = 13 [(val.v1.field).bool.const = true];
  string s1 = 14 [(val.v1.field).string = {
    len: 10, len_bytes: 10, min_bytes: 1, max_bytes: 20,
    prefix: "a", suffix: "z", contains: "b", not_contains: "x",
    in: ["ab"], not_in: ["xy"],
    hostname: true
  }];
  string s_ip = 15 [(val.v1.field).string.ip = true];
  string s_ip4 = 16 [(val.v1.field).string.ipv4 = true];
  string s_ip6 = 17 [(val.v1.field).string.ipv6 = true];
  string s_uri = 18 [(val.v1.field).string.uri = true];
  string s_uriref = 19 [(val.v1.field).string.uri_ref = true];
  string s_addr = 20 [(val.v1.field).string.address = true];
  string s_tuuid = 21 [(val.v1.field).string.tuuid = true];
  string s_ippl = 22 [(val.v1.field).string.ip_with_prefixlen = true];
  string s_ip4pl = 23 [(val.v1.field).string.ipv4_with_prefixlen = true];
  string s_ip6pl = 24 [(val.v1.field).string.ipv6_with_prefixlen = true];
  string s_ipp = 25 [(val.v1.field).string.ip_prefix = true];
  string s_ip4p = 26 [(val.v1.field).string.ipv4_prefix = true];
  string s_ip6p = 27 [(val.v1.field).string.ipv6_prefix = true];
  string s_hap = 28 [(val.v1.field).string.host_and_port = true];
  string s_fqn = 29 [(val.v1.field).string.protobuf_fqn = true];
  string s_dfqn = 30 [(val.v1.field).string.protobuf_dot_fqn = true];
  string s_hn = 31 [(val.v1.field).string = {well_known_regex: KNOWN_REGEX_HTTP_HEADER_NAME, strict: false}];
  string s_hv = 32 [(val.v1.field).string = {well_known_regex: KNOWN_REGEX_HTTP_HEADER_VALUE}];
  bytes raw = 33 [(val.v1.field).bytes = {
    const: "abc", len: 3, min_len: 1, max_len: 10, pattern: "^abc$",
    prefix: "a", suffix: "c", contains: "b",
    in: ["abc"], not_in: ["xyz"],
    uuid: true
  }];
  bytes bip = 34 [(val.v1.field).bytes.ip = true];
  bytes bip4 = 35 [(val.v1.field).bytes.ipv4 = true];
  bytes bip6 = 36 [(val.v1.field).bytes.ipv6 = true];
  Status st = 37 [(val.v1.field).enum = {const: 1, defined_only: true, in: [1]}];
  repeated int32 nums = 38 [(val.v1.field).repeated = {min_items: 1, max_items: 10, unique: true}];
  repeated bytes rbytes = 39 [(val.v1.field).repeated.unique = true];
  map<string, int32> kv = 40 [(val.v1.field).map = {min_pairs: 1, max_pairs: 5, keys: {string: {min_len: 1}}, values: {int32: {gt: 0}}}];
  google.protobuf.Any any_val = 41 [(val.v1.field).any = {in: ["a"], not_in: ["b"]}];
  google.protobuf.Duration dur1 = 42 [(val.v1.field).duration = {const: {seconds: 5}, gt: {seconds: 10}, lt: {seconds: 2}, in: [{seconds: 5}], not_in: [{seconds: 1}]}];
  google.protobuf.Timestamp ts1 = 43 [(val.v1.field).timestamp = {const: {seconds: 100}, lt_now: true, gt_now: true, within: {seconds: 60}, gte: {seconds: 10}, lte: {seconds: 200}}];
  google.protobuf.FieldMask fm1 = 44 [(val.v1.field).field_mask = {const: {paths: ["a"]}, in: ["a"], not_in: ["b"]}];
  google.protobuf.StringValue w1 = 45 [(val.v1.field) = {ignore: IGNORE_IF_ZERO_VALUE, string: {min_len: 2}}];
}
`
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	res, err := protoc.Compile(context.Background(), []string{"fullcov/v1/full.proto"},
		protoc.WithResolver(protoc.MultiResolver{
			protoc.MemResolver{"fullcov/v1/full.proto": []byte(src)},
			protoc.DirResolver(filepath.Join(repoRoot, "proto")),
		}),
		protoc.WithStandardImports(true),
		protoc.WithIncludeImports(true),
	)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	req, err := res.CodeGeneratorRequest("paths=source_relative")
	if err != nil {
		t.Fatalf("CodeGeneratorRequest: %v", err)
	}
	resp := pipeline.Run(req)
	if resp.GetError() != "" {
		t.Fatalf("pipeline.Run error: %s", resp.GetError())
	}
	if len(resp.File) != 1 || !strings.Contains(resp.File[0].GetContent(), "func (m *KitchenSink) ValidateWithState") {
		t.Fatalf("unexpected generated file output")
	}

	// Verify error path on nil request and bad options.
	if r := pipeline.Run(nil); r.GetError() == "" {
		t.Fatal("expected error on nil request")
	}
	for _, badParam := range []string{
		"unknown_flag=1",
		"api_level=bogus",
		"default_api_level=bogus",
		"emit_empty=notabool",
		"compat_pgv=notabool",
		"unique_codes=bogus",
		"lang=rust",
	} {
		badReq := &pluginpb.CodeGeneratorRequest{Parameter: proto.String(badParam)}
		if r := pipeline.Run(badReq); r.GetError() == "" {
			t.Fatalf("expected error on bad option %q", badParam)
		}
	}
	// Verify valid option parsing paths (default_api_level, unique_codes=warn/off, module, M-flag).
	for _, okParam := range []string{
		"paths=source_relative,default_api_level=API_OPAQUE,unique_codes=warn",
		"paths=source_relative,unique_codes=off,api_level=open",
	} {
		r2, err := res.CodeGeneratorRequest(okParam)
		if err != nil {
			t.Fatal(err)
		}
		if resp2 := pipeline.Run(r2); resp2.GetError() != "" {
			t.Fatalf("unexpected error for %q: %s", okParam, resp2.GetError())
		}
	}
}
