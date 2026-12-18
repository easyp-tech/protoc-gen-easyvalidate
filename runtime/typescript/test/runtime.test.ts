import assert from "node:assert/strict";
import test from "node:test";

import {
  ConnectValidationError,
  GENCODE_VERSION,
  ValidationError,
  ValidationRuntimeError,
  ValidationState,
  bytesContains,
  bytesEqual,
  bytesHasPrefix,
  bytesHasSuffix,
  celCharAt,
  celFormat,
  celIndexOf,
  celLastIndexOf,
  celLowerAscii,
  celReplace,
  celReverse,
  celSplit,
  celSubstring,
  celUpperAscii,
  contextAllows,
  createValidateInterceptor,
  decodeUtf8Strict,
  durationToNanos,
  enforceGencodeVersion,
  fieldMaskEqual,
  fieldMaskMatchesAny,
  formatFieldPath,
  hasOwnField,
  isFinite32,
  isFinite64,
  isInfFloat64,
  isIpBytes,
  isIpv4Bytes,
  isIpv6Bytes,
  isUuidBytes,
  isValidUtf8,
  resolveContextMask,
  timestampToNanos,
  tsDate,
  tsDayOfWeek,
  tsFullYear,
  tsHours,
  tsMilliseconds,
  tsMinutes,
  tsMonth,
  tsSeconds,
  tsUnixSeconds,
  uniqueBytes,
  uniqueValues,
} from "../dist/index.js";

test("gencode version guard", () => {
  assert.equal(GENCODE_VERSION, 1);
  enforceGencodeVersion(1);
  assert.throws(() => enforceGencodeVersion(2), /incompatible/);
});

test("ValidationState field paths, subscripts, FieldMask, skips, and error API", () => {
  const fixedDate = new Date("2026-12-18T10:00:00.000Z");
  const st = ValidationState.fromOptions(
    {
      failFast: false,
      fieldMask: { paths: ["user.email", "tags"] },
      skippedFields: ["user.internal"],
      contexts: ["create"],
      includeShadow: true,
      now: fixedDate,
    },
    true,
  );

  assert.equal(st.nowNanos(), BigInt(fixedDate.getTime()) * 1_000_000n);
  assert.equal(st.shouldSkipField("user"), false);
  assert.equal(st.shouldSkipField("other"), true);

  st.pushField(1, "user", 11);
  assert.equal(st.shouldSkipField("email"), false);
  assert.equal(st.shouldSkipField("name"), true);
  assert.equal(st.shouldSkipField("internal"), true);

  st.pushSkips(["secret", "meta.hidden"]);
  assert.equal(st.shouldSkipField("secret"), true);
  st.pushField(2, "meta", 11);
  assert.equal(st.shouldSkipField("hidden"), true);
  st.popField();
  st.popSkips();

  st.setTopIndex(3);
  st.addViolation("r1", "string.email", "C1", "bad email", false, false);
  st.setTopBoolKey(true);
  st.addViolation("r2", "map.keys.bool.const", "C2", "bad key", true, false);
  st.setTopIntKey(-5n);
  st.setTopUintKey(7n);
  st.setTopStringKey("env");
  st.addViolation("r3", "string.min_len", "C3", "shadow issue", false, true);
  st.clearTopSubscript();
  st.popField();

  const err = st.error();
  assert.ok(err instanceof ValidationError);
  assert.equal(err.violations.length, 3);
  assert.equal(err.hasCode("C1"), true);
  assert.equal(err.hasCode("MISSING"), false);
  assert.equal(err.hasRuleId("r2"), true);
  assert.equal(err.hasRuleId("missing"), false);
  assert.deepEqual(err.codes(), ["C1", "C2", "C3"]);
  assert.deepEqual(err.fieldViolations(), [
    { field: "user[3]", description: "bad email", reason: "C1" },
    { field: "user[true]", description: "bad key", reason: "C2" },
    { field: 'user["env"]', description: "shadow issue", reason: "C3" },
  ]);
  assert.equal(err.violations[2].shadow, true);
  assert.equal(err.violations[1].forKey, true);
});

test("formatFieldPath handles all subscript types", () => {
  const path = formatFieldPath([
    { fieldNumber: 1, fieldName: "a", fieldType: 11, subscript: "intKey", intKey: -2n },
    { fieldNumber: 2, fieldName: "b", fieldType: 11, subscript: "uintKey", uintKey: 9n },
    { fieldNumber: 3, fieldName: "c", fieldType: 11, subscript: "boolKey", boolKey: false },
    { fieldNumber: 4, fieldName: "d", fieldType: 11, subscript: "index", index: 1 },
    { fieldNumber: 5, fieldName: "e", fieldType: 11, subscript: "stringKey", stringKey: "x" },
  ]);
  assert.equal(path, 'a[-2].b[9].c[false].d[1].e["x"]');
});

test("ValidationRuntimeError halts state", () => {
  const st = ValidationState.fromOptions(undefined, false);
  assert.equal(st.setRuntimeError("invalid utf8"), true);
  assert.equal(st.stop(), true);
  assert.throws(() => st.throwIfError(), (err: unknown) => {
    assert.ok(err instanceof ValidationRuntimeError);
    assert.match(err.message, /invalid utf8/);
    return true;
  });
});

test("64-bit context bitmask supports bits >= 32", () => {
  const known: string[] = [];
  for (let i = 0; i < 45; i++) {
    known.push(`ctx_${i}`);
  }
  const mask = resolveContextMask(["ctx_40"], undefined, known);
  assert.equal(mask, 1n << 40n);
  assert.equal(contextAllows(mask, 1n << 40n, 0n), true);
  assert.equal(contextAllows(mask, 1n << 41n, 0n), false);
  assert.equal(contextAllows(mask, 0n, 1n << 40n), false);
  assert.equal(resolveContextMask([], ["ctx_1"], known), 1n << 1n);
});

test("bytes, UTF-8, float, unique, fieldMask, and temporal helpers", () => {
  assert.equal(isValidUtf8(new Uint8Array([0x61, 0xc3, 0xa9, 0xf0, 0x9f, 0x98, 0x80])), true);
  assert.equal(isValidUtf8(new Uint8Array([0xff])), false);
  assert.equal(isValidUtf8(new Uint8Array([0xc0, 0xaf])), false);
  assert.equal(isValidUtf8(new Uint8Array([0xed, 0xa0, 0x80])), false);
  assert.equal(decodeUtf8Strict(new Uint8Array([0xef, 0xbb, 0xbf, 0x61])), "\ufeffa");
  assert.equal(decodeUtf8Strict(new Uint8Array([0xff])), undefined);

  const a = new Uint8Array([1, 2, 3, 4]);
  assert.equal(bytesEqual(a, new Uint8Array([1, 2, 3, 4])), true);
  assert.equal(bytesHasPrefix(a, new Uint8Array([1, 2])), true);
  assert.equal(bytesHasSuffix(a, new Uint8Array([3, 4])), true);
  assert.equal(bytesContains(a, new Uint8Array([2, 3])), true);
  assert.equal(bytesContains(a, new Uint8Array([2, 4])), false);

  assert.equal(isIpBytes(new Uint8Array(4)), true);
  assert.equal(isIpv4Bytes(new Uint8Array(4)), true);
  assert.equal(isIpv6Bytes(new Uint8Array(16)), true);
  assert.equal(isUuidBytes(new Uint8Array(16)), true);

  assert.equal(isFinite32(1.5), true);
  assert.equal(isFinite32(1e300), false);
  assert.equal(isFinite64(1e300), true);
  assert.equal(isFinite64(Number.NaN), false);
  assert.equal(isInfFloat64(Infinity, 1), true);
  assert.equal(isInfFloat64(-Infinity, -1), true);
  assert.equal(isInfFloat64(Infinity, -1), false);

  assert.equal(uniqueValues([1, 2, 3]), true);
  assert.equal(uniqueValues([1, 2, 1]), false);
  assert.equal(uniqueValues([Number.NaN, Number.NaN]), true);
  const big = Array.from({ length: 30 }, (_, i) => i);
  assert.equal(uniqueValues(big), true);
  assert.equal(uniqueValues([...big, 0]), false);
  assert.equal(uniqueBytes([new Uint8Array([1]), new Uint8Array([2])]), true);
  assert.equal(uniqueBytes([new Uint8Array([1]), new Uint8Array([1])]), false);

  assert.equal(fieldMaskEqual(["a", "b"], ["a", "b"]), true);
  assert.equal(fieldMaskMatchesAny("a.b", ["a"]), true);
  assert.equal(fieldMaskMatchesAny("ab", ["a"]), false);

  const ts = timestampToNanos({ seconds: 1700000000n, nanos: 123_456_789 });
  assert.equal(ts, 1700000000_123456789n);
  assert.equal(tsUnixSeconds(ts), 1700000000n);
  assert.equal(tsFullYear(ts), 2023n);
  assert.equal(tsMonth(ts), 10n); // November (0-indexed)
  assert.equal(tsDate(ts), 14n);
  assert.equal(tsDayOfWeek(ts), 2n); // Tuesday
  assert.equal(tsHours(ts), 22n);
  assert.equal(tsMinutes(ts), 13n);
  assert.equal(tsSeconds(ts), 20n);
  assert.equal(tsMilliseconds(ts), 123n);
  assert.equal(durationToNanos({ seconds: -2n, nanos: -500_000_000 }), -2_500_000_000n);

  const proto = { inherited: "default" };
  const obj = Object.create(proto) as { inherited: string; own?: string };
  assert.equal(hasOwnField(obj, "inherited"), false);
  obj.own = "set";
  assert.equal(hasOwnField(obj, "own"), true);
});

test("CEL string and formatting helpers", () => {
  assert.equal(celLowerAscii("AbC-É"), "abc-É");
  assert.equal(celUpperAscii("AbC-é"), "ABC-é");
  assert.deepEqual(celSplit("a,b,c", ",", 2n), ["a", "b,c"]);
  assert.deepEqual(celSplit("a,b,c", ",", 0n), []);
  assert.equal(celReplace("a-b-c", "-", "_", 1n), "a_b-c");
  assert.equal(celIndexOf("a😀b😀c", "b"), 2n);
  assert.equal(celLastIndexOf("a😀b😀c", "😀"), 3n);
  assert.equal(celSubstring("a😀b", 1n, 2n), "😀");
  assert.equal(celCharAt("a😀b", 1n), "😀");
  assert.equal(celReverse("a😀b"), "b😀a");
  assert.equal(celFormat("hi %s %d %x %X %%", "ts", 42n, 255n, 255n), "hi ts 42 ff FF %");
});

test("Connect-ES validation interceptor", async () => {
  const interceptor = createValidateInterceptor({
    "demo.v1.Req": (msg) => {
      const m = msg as { ok?: boolean };
      if (!m.ok) {
        const st = ValidationState.fromOptions();
        st.addViolation("bool.const", "bool.const", "DEMO_NOT_OK", "must be ok", false, false);
        st.throwIfError();
      }
    },
  });

  const wrapped = interceptor(async (req) => ({ passed: true, req }));
  const okRes = await wrapped({ stream: false, message: { $typeName: "demo.v1.Req", ok: true } as { $typeName: string } });
  assert.equal((okRes as { passed: boolean }).passed, true);

  await assert.rejects(
    () => wrapped({ stream: false, message: { $typeName: "demo.v1.Req", ok: false } as { $typeName: string } }),
    (err: unknown) => {
      assert.ok(err instanceof ConnectValidationError);
      assert.equal(err.code, 3);
      assert.equal(err.validationError.hasCode("DEMO_NOT_OK"), true);
      return true;
    },
  );
});
