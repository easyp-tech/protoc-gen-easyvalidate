import 'dart:typed_data';

import 'package:easyvalidate_runtime/easyvalidate_runtime.dart';
import 'package:fixnum/fixnum.dart';
import 'package:test/test.dart';

void main() {
  group('version guard', () {
    test('accepts current gencodeVersion and rejects out-of-range', () {
      expect(() => enforceGencodeVersion(gencodeVersion), returnsNormally);
      expect(() => enforceGencodeVersion(0), throwsStateError);
      expect(() => enforceGencodeVersion(99), throwsStateError);
    });
  });

  group('Int64 unsigned comparison and BigInt conversion', () {
    test('compareUint64 handles high-bit values accurately', () {
      final zero = Int64.ZERO;
      final maxSigned = Int64.MAX_VALUE;
      final highBit = Int64.MIN_VALUE; // 0x8000_0000_0000_0000 unsigned
      final maxUnsigned = Int64.fromInts(0xffffffff, 0xffffffff); // -1 signed

      expect(compareUint64(zero, maxSigned), lessThan(0));
      expect(compareUint64(maxSigned, highBit), lessThan(0));
      expect(compareUint64(highBit, maxUnsigned), lessThan(0));
      expect(compareUint64(maxUnsigned, zero), greaterThan(0));
      expect(compareUint64(maxUnsigned, maxUnsigned), equals(0));
      expect(uint64Gt(maxUnsigned, maxSigned), isTrue);
      expect(uint64Lt(maxSigned, highBit), isTrue);
      expect(uint64Lte(highBit, maxUnsigned), isTrue);
      expect(uint64Gte(maxUnsigned, highBit), isTrue);
    });

    test('int64ToBigInt and uint64ToBigInt preserve full 64 bits', () {
      final minSigned = Int64.MIN_VALUE;
      final maxSigned = Int64.MAX_VALUE;
      final maxUnsigned = Int64.fromInts(0xffffffff, 0xffffffff);

      expect(int64ToBigInt(minSigned), equals(BigInt.parse('-9223372036854775808')));
      expect(int64ToBigInt(maxSigned), equals(BigInt.parse('9223372036854775807')));
      expect(int64ToBigInt(maxUnsigned), equals(BigInt.from(-1)));
      expect(uint64ToBigInt(maxUnsigned), equals(BigInt.parse('18446744073709551615')));
      expect(uint64ToBigInt(minSigned), equals(BigInt.parse('9223372036854775808')));
      expect(bigIntToInt64(BigInt.parse('18446744073709551615')), equals(maxUnsigned));
    });
  });

  group('UTF-8 and bytes helpers', () {
    test('strict UTF-8 rejects invalid sequences and accepts valid BOM/astral', () {
      expect(isValidUtf8(<int>[0x41, 0x42]), isTrue);
      expect(isValidUtf8(<int>[0xef, 0xbb, 0xbf, 0x61]), isTrue); // BOM + 'a'
      expect(isValidUtf8(<int>[0xf0, 0x9f, 0x98, 0x80]), isTrue); // 😀
      expect(isValidUtf8(<int>[0x80]), isFalse); // bare continuation
      expect(isValidUtf8(<int>[0xc0, 0xaf]), isFalse); // overlong
      expect(isValidUtf8(<int>[0xed, 0xa0, 0x80]), isFalse); // UTF-16 surrogate
      expect(isValidUtf8(<int>[0xf4, 0x90, 0x80, 0x80]), isFalse); // > U+10FFFF
      expect(decodeUtf8Strict(<int>[0xff, 0xfe]), isNull);
      expect(decodeUtf8Strict(<int>[0xf0, 0x9f, 0x98, 0x80]), equals('😀'));
    });

    test('bytes equality, prefix, suffix, contains, uniqueBytes', () {
      final raw = Uint8List.fromList(<int>[1, 2, 3, 4, 5]);
      expect(bytesEqual(raw, <int>[1, 2, 3, 4, 5]), isTrue);
      expect(bytesEqual(raw, <int>[1, 2, 3, 4, 6]), isFalse);
      expect(bytesHasPrefix(raw, <int>[1, 2]), isTrue);
      expect(bytesHasPrefix(raw, <int>[2, 3]), isFalse);
      expect(bytesHasSuffix(raw, <int>[4, 5]), isTrue);
      expect(bytesHasSuffix(raw, <int>[3, 4]), isFalse);
      expect(bytesContains(raw, <int>[2, 3, 4]), isTrue);
      expect(bytesContains(raw, <int>[2, 4]), isFalse);
      expect(
        uniqueBytes(<List<int>>[
          <int>[1, 2],
          <int>[1, 3],
        ]),
        isTrue,
      );
      expect(
        uniqueBytes(<List<int>>[
          <int>[1, 2],
          <int>[1, 2],
        ]),
        isFalse,
      );
    });

    test('uniqueValues treats IEEE-754 NaN as distinct', () {
      expect(uniqueValues<double>(<double>[double.nan, double.nan]), isTrue);
      expect(uniqueValues<double>(<double>[1.0, 2.0, 1.0]), isFalse);
      final manyNans = List<double>.filled(20, double.nan);
      expect(uniqueValues<double>(manyNans), isTrue);
    });
  });

  group('float32/float64 and temporal helpers', () {
    test('roundFloat32 and finiteness checks', () {
      expect(isFinite32(1.5), isTrue);
      expect(isFinite32(1e40), isFalse); // overflows float32 to infinity
      expect(isFinite64(1e40), isTrue);
      expect(isFinite64(double.nan), isFalse);
      expect(isInfFloat64(double.infinity, 1), isTrue);
      expect(isInfFloat64(double.infinity, -1), isFalse);
      expect(isInfFloat64(double.negativeInfinity, -1), isTrue);
      expect(isInfFloat64(double.negativeInfinity, 0), isTrue);
    });

    test('timestamp and duration accessors match UTC CEL semantics', () {
      // 2026-12-18T15:30:45.123456789Z (Friday = 5)
      final sec = Int64(DateTime.utc(2026, 12, 18, 15, 30, 45).millisecondsSinceEpoch ~/ 1000);
      final nanos = timestampToNanos(sec, 123456789);
      expect(tsFullYear(nanos), equals(BigInt.from(2026)));
      expect(tsMonth(nanos), equals(BigInt.from(11))); // 0-indexed
      expect(tsDate(nanos), equals(BigInt.from(18)));
      expect(tsDayOfWeek(nanos), equals(BigInt.from(5))); // Friday
      expect(tsHours(nanos), equals(BigInt.from(15)));
      expect(tsMinutes(nanos), equals(BigInt.from(30)));
      expect(tsSeconds(nanos), equals(BigInt.from(45)));
      expect(tsMilliseconds(nanos), equals(BigInt.from(123)));
      expect(tsUnixSeconds(nanos), equals(int64ToBigInt(sec)));

      final dur = durationToNanos(Int64(3661), 500000000);
      expect(durHours(dur), equals(BigInt.from(1)));
      expect(durMinutes(dur), equals(BigInt.from(61)));
      expect(durSeconds(dur), equals(BigInt.from(3661)));
      expect(durMilliseconds(dur), equals(BigInt.from(3661500)));
    });
  });

  group('ValidationState, FieldPath, skips, masks, and contexts', () {
    test('formats nested field paths with subscripts', () {
      final st = ValidationState.fromOptions(const ValidateOptions(failFast: false));
      st.pushField(1, 'items', 11);
      st.setTopIndex(2);
      st.pushField(3, 'labels', 11, 9, 9);
      st.setTopStringKey('env');
      st.addViolation('string.min_len', 'string.min_len', 'ERR_ENV', 'too short', false, false);
      st.popField();
      st.popField();

      final err = st.error();
      expect(err, isA<ValidationError>());
      final ve = err! as ValidationError;
      expect(ve.hasCode('ERR_ENV'), isTrue);
      expect(ve.hasRuleId('string.min_len'), isTrue);
      expect(ve.codes(), equals(<String>['ERR_ENV']));
      expect(ve.violations.single.fieldPathString(), equals('items[2].labels["env"]'));
      expect(ve.fieldViolations().single.reason, equals('ERR_ENV'));
    });

    test('context bitmask works across full 64 bits', () {
      final known = List<String>.generate(64, (i) => 'ctx_$i');
      final active = resolveContextMask(<String>['ctx_0', 'ctx_63'], null, known);
      final req63 = Int64.ONE << 63;
      final skip1 = Int64.ONE << 1;
      expect(contextAllows(active, req63, skip1), isTrue);
      expect(contextAllows(active, Int64.ZERO, req63), isFalse);
    });

    test('shouldSkipField respects fieldMask, skippedFields, and pushSkips', () {
      final st = ValidationState.fromOptions(
        const ValidateOptions(
          fieldMask: <String>['shipping.city', 'total_cents'],
          skippedFields: <String>['shipping.internal'],
        ),
      );
      expect(st.shouldSkipField('total_cents'), isFalse);
      expect(st.shouldSkipField('customer_email'), isTrue);
      expect(st.shouldSkipField('shipping'), isFalse);
      st.pushField(5, 'shipping', 11);
      expect(st.shouldSkipField('city'), isFalse);
      expect(st.shouldSkipField('internal'), isTrue);
      expect(st.shouldSkipField('postal_code'), isTrue);
      st.pushSkips(<String>['city']);
      expect(st.shouldSkipField('city'), isTrue);
      st.popSkips();
      expect(st.shouldSkipField('city'), isFalse);
      st.popField();
    });
  });

  group('CEL string and math helpers', () {
    test('celSplit, celReplace, celIndexOf, celSubstring, celReverse, celFormat', () {
      expect(celLowerAscii('Hello-Привет'), equals('hello-Привет'));
      expect(celUpperAscii('Hello-Привет'), equals('HELLO-Привет'));
      expect(celSplit('a,b,c', ',', 2), equals(<String>['a', 'b,c']));
      expect(celReplace('aba', 'a', 'X', 1), equals('Xba'));
      expect(celIndexOf('😀abc', 'b'), equals(BigInt.from(2)));
      expect(celLastIndexOf('😀aba', 'a'), equals(BigInt.from(3)));
      expect(celSubstring('😀hello', 1, 3), equals('he'));
      expect(celCharAt('😀hello', 0), equals('😀'));
      expect(celReverse('😀ab'), equals('ba😀'));
      expect(celFormat('%s=%d (0x%X)', <Object?>['x', BigInt.from(255), BigInt.from(255)]),
          equals('x=255 (0xFF)'));
      expect(celDivInt(BigInt.from(-7), BigInt.from(2)), equals(BigInt.from(-3)));
      expect(celModInt(BigInt.from(-7), BigInt.from(2)), equals(BigInt.from(-1)));
      expect(() => celDivInt(BigInt.one, BigInt.zero), throwsA(isA<ValidationRuntimeError>()));
    });
  });
}
