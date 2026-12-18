import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  isAddress,
  isEmail,
  isHostAndPort,
  isHostname,
  isHttpHeaderName,
  isHttpHeaderValue,
  isIp,
  isIpPrefix,
  isIpPrefixCheck,
  isIpVersion,
  isIpWithPrefixLen,
  isIpv4,
  isIpv4Prefix,
  isIpv4WithPrefixLen,
  isIpv6,
  isIpv6Prefix,
  isIpv6WithPrefixLen,
  isProtobufDotFqn,
  isProtobufFqn,
  isTuuid,
  isUlid,
  isUri,
  isUriRef,
  isUuid,
  isValidUtf8,
  utf8ByteLen,
  utf8Len,
} from "../dist/index.js";

interface FormatVector {
  input: string;
  valid: boolean;
  note: string;
}

interface Utf8CountVector {
  input: string;
  code_points: number;
  bytes: number;
  note: string;
}

interface FormatVectorsSpec {
  version: number;
  validators: Record<string, FormatVector[]>;
  utf8_counts: Utf8CountVector[];
}

const here = dirname(fileURLToPath(import.meta.url));
const specPath = resolve(here, "../../spec/format_vectors.json");
const spec = JSON.parse(readFileSync(specPath, "utf8")) as FormatVectorsSpec;

const dispatch: Record<string, (s: string) => boolean> = {
  address: isAddress,
  email: isEmail,
  host_and_port_optional: (s) => isHostAndPort(s, false),
  host_and_port_required: (s) => isHostAndPort(s, true),
  hostname: isHostname,
  http_header_name_loose: (s) => isHttpHeaderName(s, false),
  http_header_name_strict: (s) => isHttpHeaderName(s, true),
  http_header_value_loose: (s) => isHttpHeaderValue(s, false),
  http_header_value_strict: (s) => isHttpHeaderValue(s, true),
  ip: isIp,
  ip_prefix: isIpPrefix,
  ip_with_prefixlen: isIpWithPrefixLen,
  ipv4: isIpv4,
  ipv4_prefix: isIpv4Prefix,
  ipv4_with_prefixlen: isIpv4WithPrefixLen,
  ipv6: isIpv6,
  ipv6_prefix: isIpv6Prefix,
  ipv6_with_prefixlen: isIpv6WithPrefixLen,
  protobuf_dot_fqn: isProtobufDotFqn,
  protobuf_fqn: isProtobufFqn,
  tuuid: isTuuid,
  ulid: isUlid,
  uri: isUri,
  uri_ref: isUriRef,
  uuid: isUuid,
};

test("format_vectors.json covers all 25 validator groups and passes 100%", () => {
  assert.equal(spec.version, 1);
  const specNames = Object.keys(spec.validators).sort();
  const dispatchNames = Object.keys(dispatch).sort();
  assert.deepEqual(specNames, dispatchNames);

  let totalVectors = 0;
  for (const name of specNames) {
    const fn = dispatch[name];
    const vectors = spec.validators[name];
    assert.ok(vectors.length > 0, `validator ${name} has vectors`);
    for (let i = 0; i < vectors.length; i++) {
      const vec = vectors[i];
      const got = fn(vec.input);
      assert.equal(
        got,
        vec.valid,
        `${name}[${i}] (${JSON.stringify(vec.input)}) [${vec.note}]: got ${got}, want ${vec.valid}`,
      );
      totalVectors++;
    }
  }
  assert.equal(totalVectors + spec.utf8_counts.length, 665);
});

test("IP version and prefix helper parity across format vectors", () => {
  const checks: Array<[string, (s: string) => boolean]> = [
    ["ip", (s) => isIpVersion(s, 0)],
    ["ipv4", (s) => isIpVersion(s, 4)],
    ["ipv6", (s) => isIpVersion(s, 6)],
    ["ip_prefix", (s) => isIpPrefixCheck(s, 0, true)],
    ["ipv4_prefix", (s) => isIpPrefixCheck(s, 4, true)],
    ["ipv6_prefix", (s) => isIpPrefixCheck(s, 6, true)],
    ["ip_with_prefixlen", (s) => isIpPrefixCheck(s, 0, false)],
    ["ipv4_with_prefixlen", (s) => isIpPrefixCheck(s, 4, false)],
    ["ipv6_with_prefixlen", (s) => isIpPrefixCheck(s, 6, false)],
  ];
  for (const [name, fn] of checks) {
    for (const vec of spec.validators[name]) {
      assert.equal(fn(vec.input), vec.valid, `helper ${name}(${JSON.stringify(vec.input)})`);
    }
  }
});

test("utf8_counts vectors match code points and UTF-8 byte counts", () => {
  assert.ok(spec.utf8_counts.length > 0);
  const enc = new TextEncoder();
  for (const vec of spec.utf8_counts) {
    assert.equal(utf8Len(vec.input), vec.code_points, `utf8Len(${JSON.stringify(vec.input)}) [${vec.note}]`);
    assert.equal(utf8ByteLen(vec.input), vec.bytes, `utf8ByteLen(${JSON.stringify(vec.input)}) [${vec.note}]`);
    assert.equal(isValidUtf8(enc.encode(vec.input)), true, `isValidUtf8(${JSON.stringify(vec.input)})`);
  }
});
