import 'dart:convert';
import 'dart:typed_data';

import 'package:fixnum/fixnum.dart';
import 'package:protobuf/protobuf.dart';

import 'errors.dart';

final BigInt _nanosPerSecond = BigInt.from(1000000000);
final BigInt _nanosPerMillisecond = BigInt.from(1000000);
final BigInt _nanosPerMinute = BigInt.from(60000000000);
final BigInt _nanosPerHour = BigInt.from(3600000000000);
final BigInt _minInt64Big = BigInt.parse('-9223372036854775808');
final BigInt _maxInt64Big = BigInt.parse('9223372036854775807');
final BigInt _maxUint64Big = BigInt.parse('18446744073709551615');

final Float32List _f32Scratch = Float32List(1);
const Utf8Decoder _strictUtf8Decoder = Utf8Decoder(allowMalformed: false);

/// Returns the number of Unicode code points in [str] without allocating (handles surrogate pairs).
int utf8Len(String str) {
  var count = 0;
  final len = str.length;
  for (var i = 0; i < len; i++) {
    final code = str.codeUnitAt(i);
    if (code >= 0xd800 && code <= 0xdbff && i + 1 < len) {
      final next = str.codeUnitAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        i++;
      }
    }
    count++;
  }
  return count;
}

/// Returns the UTF-8 encoded byte length of [str] without allocating a byte list.
int utf8ByteLen(String str) {
  var bytes = 0;
  final len = str.length;
  for (var i = 0; i < len; i++) {
    final code = str.codeUnitAt(i);
    if (code < 0x80) {
      bytes += 1;
    } else if (code < 0x800) {
      bytes += 2;
    } else if (code >= 0xd800 && code <= 0xdbff && i + 1 < len) {
      final next = str.codeUnitAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        bytes += 4;
        i++;
        continue;
      }
      bytes += 3;
    } else {
      bytes += 3;
    }
  }
  return bytes;
}

/// Reports whether [raw] consists entirely of valid RFC 3629 UTF-8 byte sequences (zero allocations).
bool isValidUtf8(List<int> raw) {
  final len = raw.length;
  var i = 0;
  while (i < len) {
    final b0 = raw[i];
    if (b0 < 0 || b0 > 0xff) {
      return false;
    }
    if (b0 < 0x80) {
      i++;
      continue;
    }
    if (b0 >= 0xc2 && b0 <= 0xdf) {
      if (i + 1 >= len) {
        return false;
      }
      final b1 = raw[i + 1];
      if (b1 < 0 || b1 > 0xff || (b1 & 0xc0) != 0x80) {
        return false;
      }
      i += 2;
      continue;
    }
    if (b0 >= 0xe0 && b0 <= 0xef) {
      if (i + 2 >= len) {
        return false;
      }
      final b1 = raw[i + 1];
      final b2 = raw[i + 2];
      if (b1 < 0 || b1 > 0xff || b2 < 0 || b2 > 0xff) {
        return false;
      }
      if (!_isValidUtf8ThreeByte(b0, b1, b2)) {
        return false;
      }
      i += 3;
      continue;
    }
    if (b0 >= 0xf0 && b0 <= 0xf4) {
      if (i + 3 >= len) {
        return false;
      }
      final b1 = raw[i + 1];
      final b2 = raw[i + 2];
      final b3 = raw[i + 3];
      if (b1 < 0 || b1 > 0xff || b2 < 0 || b2 > 0xff || b3 < 0 || b3 > 0xff) {
        return false;
      }
      if (!_isValidUtf8FourByte(b0, b1, b2, b3)) {
        return false;
      }
      i += 4;
      continue;
    }
    return false;
  }
  return true;
}

bool _isValidUtf8ThreeByte(int b0, int b1, int b2) {
  if ((b2 & 0xc0) != 0x80) {
    return false;
  }
  if (b0 == 0xe0) {
    return b1 >= 0xa0 && b1 <= 0xbf;
  }
  if (b0 == 0xed) {
    return b1 >= 0x80 && b1 <= 0x9f;
  }
  return (b1 & 0xc0) == 0x80;
}

bool _isValidUtf8FourByte(int b0, int b1, int b2, int b3) {
  if ((b2 & 0xc0) != 0x80 || (b3 & 0xc0) != 0x80) {
    return false;
  }
  if (b0 == 0xf0) {
    return b1 >= 0x90 && b1 <= 0xbf;
  }
  if (b0 == 0xf4) {
    return b1 >= 0x80 && b1 <= 0x8f;
  }
  return (b1 & 0xc0) == 0x80;
}

/// Decodes [raw] bytes as strict RFC 3629 UTF-8 (preserving BOM), returning `null` if invalid.
String? decodeUtf8Strict(List<int> raw) {
  if (!isValidUtf8(raw)) {
    return null;
  }
  return _strictUtf8Decoder.convert(raw);
}

/// Compares two [Int64] values as unsigned 64-bit integers without heap allocation.
int compareUint64(Int64 a, Int64 b) {
  final aNeg = a.isNegative;
  if (aNeg != b.isNegative) {
    return aNeg ? 1 : -1;
  }
  return a.compareTo(b);
}

/// Unsigned 64-bit less-than comparison on [Int64].
bool uint64Lt(Int64 a, Int64 b) => compareUint64(a, b) < 0;

/// Unsigned 64-bit less-than-or-equal comparison on [Int64].
bool uint64Lte(Int64 a, Int64 b) => compareUint64(a, b) <= 0;

/// Unsigned 64-bit greater-than comparison on [Int64].
bool uint64Gt(Int64 a, Int64 b) => compareUint64(a, b) > 0;

/// Unsigned 64-bit greater-than-or-equal comparison on [Int64].
bool uint64Gte(Int64 a, Int64 b) => compareUint64(a, b) >= 0;

/// Converts a signed [Int64] to an exact [BigInt] safely across VM, Web (JS), and Wasm.
BigInt int64ToBigInt(Int64 value) {
  final hi = (value >> 32).toInt();
  final lo = value.toInt32().toInt() & 0xffffffff;
  return (BigInt.from(hi) << 32) | BigInt.from(lo);
}

/// Converts an unsigned 64-bit value stored in [Int64] to an exact non-negative [BigInt].
BigInt uint64ToBigInt(Int64 value) {
  final hi = value.shiftRightUnsigned(32).toInt() & 0xffffffff;
  final lo = value.toInt32().toInt() & 0xffffffff;
  return (BigInt.from(hi) << 32) | BigInt.from(lo);
}

/// Converts a [BigInt] (signed or unsigned 64-bit) to [Int64] safely across VM, Web, and Wasm.
Int64 bigIntToInt64(BigInt value) {
  final lo = (value & BigInt.from(0xffffffff)).toInt();
  final hi = ((value >> 32) & BigInt.from(0xffffffff)).toInt();
  return Int64.fromInts(hi, lo);
}

/// Coerces a signed integer or enum value (`BigInt`, `Int64`, `int`, `ProtobufEnum`) to [BigInt] for CEL.
BigInt celSignedBigInt(Object val) {
  if (val is BigInt) {
    return val;
  }
  if (val is Int64) {
    return int64ToBigInt(val);
  }
  if (val is int) {
    return BigInt.from(val);
  }
  if (val is ProtobufEnum) {
    return BigInt.from(val.value);
  }
  throw ValidationRuntimeError('expected signed integer, got ${val.runtimeType}');
}

/// Coerces an unsigned integer value (`BigInt`, `Int64`, `int`) to non-negative [BigInt] for CEL.
BigInt celUnsignedBigInt(Object val) {
  if (val is BigInt) {
    return val;
  }
  if (val is Int64) {
    return uint64ToBigInt(val);
  }
  if (val is int) {
    return BigInt.from(val);
  }
  throw ValidationRuntimeError('expected unsigned integer, got ${val.runtimeType}');
}

/// Rounds [value] to IEEE-754 binary32 precision without heap allocation.
double roundFloat32(double value) {
  _f32Scratch[0] = value;
  return _f32Scratch[0];
}

/// Reports whether a float32 value is neither NaN nor +-Infinity.
bool isFinite32(double value) => value.isFinite && roundFloat32(value).isFinite;

/// Reports whether a float64 value is neither NaN nor +-Infinity.
bool isFinite64(double value) => value.isFinite;

/// Implements CEL `isInf(sign)` semantics (`sign == 0`: any Inf, `> 0`: +Inf, `< 0`: -Inf).
bool isInfFloat64(double value, [Object sign = 0]) {
  final s = _toSignInt(sign);
  if (s > 0) {
    return value == double.infinity;
  }
  if (s < 0) {
    return value == double.negativeInfinity;
  }
  return value.isInfinite;
}

int _toSignInt(Object sign) {
  if (sign is int) {
    return sign;
  }
  if (sign is BigInt) {
    return sign.sign;
  }
  if (sign is Int64) {
    return sign.isNegative ? -1 : (sign.isZero ? 0 : 1);
  }
  return 0;
}

/// Reads the numeric enum value of singular field [tagNumber] on [msg].
///
/// When [hasKnown] is `true`, returns [knownValue] immediately with zero allocations.
/// Otherwise inspects `msg.unknownFields` for unknown enum varint wire values preserved
/// by `package:protobuf`.
int readEnumValue(
  GeneratedMessage msg,
  int tagNumber,
  bool hasKnown,
  int knownValue,
) {
  if (hasKnown) {
    return knownValue;
  }
  final unknown = msg.unknownFields.getField(tagNumber);
  if (unknown != null && unknown.varints.isNotEmpty) {
    return unknown.varints.last.toInt32().toInt();
  }
  return knownValue;
}

/// Reports whether singular enum field [tagNumber] on [msg] is present
/// (either as a known enum value or as an unknown varint wire value).
bool hasEnumField(GeneratedMessage msg, int tagNumber, bool hasKnown) {
  if (hasKnown) {
    return true;
  }
  final unknown = msg.unknownFields.getField(tagNumber);
  return unknown != null && unknown.varints.isNotEmpty;
}

/// Reports whether [msg] carries an unknown varint field for [tagNumber].
bool hasUnknownVarint(GeneratedMessage msg, int tagNumber) {
  final unknown = msg.unknownFields.getField(tagNumber);
  return unknown != null && unknown.varints.isNotEmpty;
}

/// Validates standard canonical 36-char hyphenated UUID (8-4-4-4-12 hex).
bool isUuid(String str) {
  if (str.length != 36) {
    return false;
  }
  for (var i = 0; i < 36; i++) {
    final ch = str.codeUnitAt(i);
    if (i == 8 || i == 13 || i == 18 || i == 23) {
      if (ch != 0x2d /* '-' */) {
        return false;
      }
    } else if (!_isHexCharCode(ch)) {
      return false;
    }
  }
  return true;
}

/// Validates trimmed 32-char hexadecimal UUID without hyphens.
bool isTuuid(String str) {
  if (str.length != 32) {
    return false;
  }
  for (var i = 0; i < 32; i++) {
    if (!_isHexCharCode(str.codeUnitAt(i))) {
      return false;
    }
  }
  return true;
}

/// Validates a 16-byte raw binary UUID.
bool isUuidBytes(List<int> raw) => raw.length == 16;

/// Validates a 26-char Crockford Base32 ULID with timestamp <= `7ZZZZZZZZZ`.
bool isUlid(String str) {
  if (str.length != 26) {
    return false;
  }
  final first = str.codeUnitAt(0);
  if (first < 0x30 /* '0' */ || first > 0x37 /* '7' */) {
    return false;
  }
  for (var i = 0; i < 26; i++) {
    if (!_isCrockfordBase32Code(str.codeUnitAt(i))) {
      return false;
    }
  }
  return true;
}

bool _isCrockfordBase32Code(int ch) {
  if (_isAsciiDigitCode(ch)) {
    return true;
  }
  final upper = ch >= 0x61 && ch <= 0x7a ? ch - 32 : ch;
  if (upper < 0x41 || upper > 0x5a) {
    return false;
  }
  return upper != 0x49 /* I */ &&
      upper != 0x4c /* L */ &&
      upper != 0x4f /* O */ &&
      upper != 0x55 /* U */;
}

bool _isAsciiAlphaCode(int ch) =>
    (ch >= 0x61 && ch <= 0x7a) || (ch >= 0x41 && ch <= 0x5a);

bool _isAsciiDigitCode(int ch) => ch >= 0x30 && ch <= 0x39;

bool _isHexCharCode(int ch) =>
    (ch >= 0x30 && ch <= 0x39) ||
    (ch >= 0x61 && ch <= 0x66) ||
    (ch >= 0x41 && ch <= 0x46);

int _hexNibble(int ch) {
  if (ch >= 0x30 && ch <= 0x39) {
    return ch - 0x30;
  }
  if (ch >= 0x61 && ch <= 0x66) {
    return ch - 0x61 + 10;
  }
  if (ch >= 0x41 && ch <= 0x46) {
    return ch - 0x41 + 10;
  }
  return -1;
}

/// Parses strict dotted-quad IPv4 without leading zeros or zone IDs into an unsigned 32-bit int, or `null`.
int? _parseIpv4(String str, [int start = 0, int? endArg]) {
  final end = endArg ?? str.length;
  if (end - start < 7 || end - start > 15) {
    return null;
  }
  var addr = 0;
  var octets = 0;
  var i = start;
  while (i < end) {
    if (octets == 4) {
      return null;
    }
    final digitStart = i;
    var val = 0;
    while (i < end && str.codeUnitAt(i) != 0x2e /* '.' */) {
      final ch = str.codeUnitAt(i);
      if (!_isAsciiDigitCode(ch)) {
        return null;
      }
      val = val * 10 + (ch - 0x30);
      if (val > 255) {
        return null;
      }
      i++;
    }
    final digits = i - digitStart;
    if (digits == 0 || (digits > 1 && str.codeUnitAt(digitStart) == 0x30)) {
      return null;
    }
    addr = ((addr << 8) | val) & 0xffffffff;
    octets++;
    if (i < end) {
      i++;
      if (i == end) {
        return null;
      }
    }
  }
  return octets == 4 ? addr : null;
}

/// Parses IPv6 (optionally allowing `%zone`) into an unsigned 128-bit [BigInt], or `null`.
BigInt? _parseIpv6(String str, bool allowZone) {
  if (str.isEmpty) {
    return null;
  }
  var end = str.length;
  final pct = str.indexOf('%');
  if (pct >= 0) {
    if (!allowZone || pct == str.length - 1 || str.indexOf('\x00', pct + 1) >= 0) {
      return null;
    }
    end = pct;
  }
  if (end < 2) {
    return null;
  }

  final groups = <int>[];
  var ellipsisPos = -1;
  var i = 0;

  if (str.codeUnitAt(0) == 0x3a /* ':' */) {
    if (str.codeUnitAt(1) != 0x3a) {
      return null;
    }
    ellipsisPos = 0;
    i = 2;
    if (i == end) {
      return BigInt.zero;
    }
  }

  while (i < end) {
    if (groups.length >= 8) {
      return null;
    }
    final groupStart = i;
    var val = 0;
    var digits = 0;
    var sawDot = false;
    while (i < end) {
      final ch = str.codeUnitAt(i);
      if (ch == 0x3a /* ':' */) {
        break;
      }
      if (ch == 0x2e /* '.' */) {
        sawDot = true;
        break;
      }
      final nib = _hexNibble(ch);
      if (nib < 0 || digits == 4) {
        return null;
      }
      val = (val << 4) | nib;
      digits++;
      i++;
    }
    if (sawDot) {
      if (groups.length > 6) {
        return null;
      }
      final v4 = _parseIpv4(str, groupStart, end);
      if (v4 == null) {
        return null;
      }
      groups
        ..add((v4 >>> 16) & 0xffff)
        ..add(v4 & 0xffff);
      i = end;
      break;
    }
    if (digits == 0) {
      return null;
    }
    groups.add(val);
    if (i == end) {
      break;
    }
    i++;
    if (i == end) {
      return null;
    }
    if (str.codeUnitAt(i) == 0x3a /* ':' */) {
      if (ellipsisPos >= 0) {
        return null;
      }
      ellipsisPos = groups.length;
      i++;
      if (i == end) {
        break;
      }
      if (str.codeUnitAt(i) == 0x3a) {
        return null;
      }
    }
  }

  if (ellipsisPos < 0) {
    if (groups.length != 8) {
      return null;
    }
  } else if (groups.length >= 8) {
    return null;
  }

  var out = BigInt.zero;
  final zeros = 8 - groups.length;
  for (var idx = 0; idx < groups.length; idx++) {
    if (idx == ellipsisPos) {
      out <<= zeros * 16;
    }
    out = (out << 16) | BigInt.from(groups[idx]);
  }
  if (ellipsisPos == groups.length) {
    out <<= zeros * 16;
  }
  return out;
}

/// Validates an IPv4 or IPv6 address.
bool isIp(String str) => isIpv4(str) || isIpv6(str);

/// Validates a dotted-quad IPv4 address without leading zeros or zone IDs.
bool isIpv4(String str) => _parseIpv4(str) != null;

/// Validates an IPv6 address (allowing standard forms and non-empty non-NUL zone IDs).
bool isIpv6(String str) => _parseIpv6(str, true) != null;

/// Validates an IP string with optional version (`0` = any, `4` = IPv4, `6` = IPv6).
bool isIpVersion(String str, Object ver) {
  final v = _toSmallInt(ver);
  if (v == 0) {
    return isIp(str);
  }
  if (v == 4) {
    return isIpv4(str);
  }
  if (v == 6) {
    return isIpv6(str);
  }
  return false;
}

int _toSmallInt(Object value) {
  if (value is int) {
    return value;
  }
  if (value is BigInt) {
    return value.isValidInt ? value.toInt() : -1;
  }
  if (value is Int64) {
    return value.toInt();
  }
  return -1;
}

/// Validates raw 4-byte or 16-byte IP slices.
bool isIpBytes(List<int> raw) => raw.length == 4 || raw.length == 16;

/// Validates raw 4-byte IPv4 slices.
bool isIpv4Bytes(List<int> raw) => raw.length == 4;

/// Validates raw 16-byte IPv6 slices.
bool isIpv6Bytes(List<int> raw) => raw.length == 16;

/// Validates an IP address with CIDR prefix length (host bits may be non-zero).
bool isIpWithPrefixLen(String str) => isIpPrefixCheck(str, 0, false);

/// Validates an IPv4 address with CIDR prefix length.
bool isIpv4WithPrefixLen(String str) => isIpPrefixCheck(str, 4, false);

/// Validates an IPv6 address with CIDR prefix length.
bool isIpv6WithPrefixLen(String str) => isIpPrefixCheck(str, 6, false);

/// Validates a canonical IP network prefix (all host bits must be zero).
bool isIpPrefix(String str) => isIpPrefixCheck(str, 0, true);

/// Validates a canonical IPv4 network prefix.
bool isIpv4Prefix(String str) => isIpPrefixCheck(str, 4, true);

/// Validates a canonical IPv6 network prefix.
bool isIpv6Prefix(String str) => isIpPrefixCheck(str, 6, true);

/// Implements protovalidate's `isIpPrefix(version, strict)` semantics.
bool isIpPrefixCheck(String str, Object ver, bool strict) {
  if (str.contains('%')) {
    return false;
  }
  final slash = str.indexOf('/');
  if (slash <= 0 || slash == str.length - 1) {
    return false;
  }
  final pfxLen = _parsePrefixLen(str, slash + 1, str.length);
  if (pfxLen < 0) {
    return false;
  }
  final version = _toSmallInt(ver);
  if (version != 0 && version != 4 && version != 6) {
    return false;
  }
  final ipStr = str.substring(0, slash);
  if (version == 0 || version == 4) {
    final v4 = _parseIpv4(ipStr);
    if (v4 != null) {
      if (pfxLen > 32) {
        return false;
      }
      if (!strict || pfxLen == 32) {
        return true;
      }
      if (pfxLen == 0) {
        return v4 == 0;
      }
      final hostMask = (0xffffffff >>> pfxLen) & 0xffffffff;
      return (v4 & hostMask) == 0;
    }
    if (version == 4) {
      return false;
    }
  }
  final v6 = _parseIpv6(ipStr, false);
  if (v6 == null || pfxLen > 128) {
    return false;
  }
  if (!strict || pfxLen == 128) {
    return true;
  }
  if (pfxLen == 0) {
    return v6 == BigInt.zero;
  }
  final hostMask = (BigInt.one << (128 - pfxLen)) - BigInt.one;
  return (v6 & hostMask) == BigInt.zero;
}

int _parsePrefixLen(String str, int start, int end) {
  final len = end - start;
  if (len == 0 || len > 3) {
    return -1;
  }
  if (len > 1 && str.codeUnitAt(start) == 0x30) {
    return -1;
  }
  var val = 0;
  for (var i = start; i < end; i++) {
    final ch = str.codeUnitAt(i);
    if (!_isAsciiDigitCode(ch)) {
      return -1;
    }
    val = val * 10 + (ch - 0x30);
  }
  return val;
}

/// Validates RFC 1034 / protovalidate hostnames.
bool isHostname(String str) {
  var end = str.length;
  if (end == 0) {
    return false;
  }
  if (str.codeUnitAt(end - 1) == 0x2e /* '.' */) {
    end--;
  }
  if (end == 0 || end > 253) {
    return false;
  }
  return _validateDomainLabels(str, 0, end, true);
}

bool _validateDomainLabels(
  String str,
  int start,
  int end,
  bool rejectAllDigitsLast,
) {
  var allDigitsLast = true;
  var labelLen = 0;
  for (var i = start; i < end; i++) {
    final ch = str.codeUnitAt(i);
    if (ch == 0x2e /* '.' */) {
      if (labelLen == 0 || labelLen > 63 || str.codeUnitAt(i - 1) == 0x2d) {
        return false;
      }
      labelLen = 0;
      allDigitsLast = true;
      continue;
    }
    if (labelLen == 0 && ch == 0x2d /* '-' */) {
      return false;
    }
    if (!_isAsciiDigitCode(ch) && !_isAsciiAlphaCode(ch) && ch != 0x2d) {
      return false;
    }
    if (!_isAsciiDigitCode(ch)) {
      allDigitsLast = false;
    }
    labelLen++;
  }
  if (labelLen == 0 || labelLen > 63 || str.codeUnitAt(end - 1) == 0x2d) {
    return false;
  }
  return !rejectAllDigitsLast || !allDigitsLast;
}

/// Validates either a valid hostname or a valid IP address.
bool isAddress(String str) => isIp(str) || isHostname(str);

/// Validates `host:port` or `host` (when [portRequired] is `false`) per protovalidate.
bool isHostAndPort(String str, bool portRequired) {
  if (str.isEmpty) {
    return false;
  }
  if (str.codeUnitAt(0) == 0x5b /* '[' */) {
    final closeIdx = str.lastIndexOf(']');
    if (closeIdx < 0 || !isIpv6(str.substring(1, closeIdx))) {
      return false;
    }
    if (closeIdx + 1 == str.length) {
      return !portRequired;
    }
    if (str.codeUnitAt(closeIdx + 1) != 0x3a /* ':' */) {
      return false;
    }
    return _isValidPortNumber(str, closeIdx + 2, str.length);
  }
  final colon = str.lastIndexOf(':');
  if (colon < 0) {
    return !portRequired && (isHostname(str) || isIpv4(str));
  }
  final host = str.substring(0, colon);
  return (isHostname(host) || isIpv4(host)) &&
      _isValidPortNumber(str, colon + 1, str.length);
}

bool _isValidPortNumber(String str, int start, int end) {
  final len = end - start;
  if (len == 0 || len > 5) {
    return false;
  }
  if (len > 1 && str.codeUnitAt(start) == 0x30) {
    return false;
  }
  var val = 0;
  for (var i = start; i < end; i++) {
    final ch = str.codeUnitAt(i);
    if (!_isAsciiDigitCode(ch)) {
      return false;
    }
    val = val * 10 + (ch - 0x30);
  }
  return val <= 65535;
}

/// Validates an email address per WHATWG HTML5 / protovalidate rules.
bool isEmail(String str) {
  if (str.isEmpty) {
    return false;
  }
  final at = str.indexOf('@');
  if (at <= 0 || at == str.length - 1 || str.indexOf('@', at + 1) >= 0) {
    return false;
  }
  for (var i = 0; i < at; i++) {
    final ch = str.codeUnitAt(i);
    if (ch != 0x2e /* '.' */ && !_isEmailAtextCode(ch)) {
      return false;
    }
  }
  if (str.codeUnitAt(str.length - 1) == 0x2e /* '.' */) {
    return false;
  }
  return _validateDomainLabels(str, at + 1, str.length, false);
}

bool _isEmailAtextCode(int ch) {
  if (_isAsciiAlphaCode(ch) || _isAsciiDigitCode(ch)) {
    return true;
  }
  switch (ch) {
    case 0x21: // !
    case 0x23: // #
    case 0x24: // $
    case 0x25: // %
    case 0x26: // &
    case 0x27: // '
    case 0x2a: // *
    case 0x2b: // +
    case 0x2d: // -
    case 0x2f: // /
    case 0x3d: // =
    case 0x3f: // ?
    case 0x5e: // ^
    case 0x5f: // _
    case 0x60: // `
    case 0x7b: // {
    case 0x7c: // |
    case 0x7d: // }
    case 0x7e: // ~
      return true;
    default:
      return false;
  }
}

/// Validates an RFC 3986 absolute URI.
bool isUri(String str) {
  if (str.isEmpty) {
    return false;
  }
  final colon = str.indexOf(':');
  if (colon <= 0 || !_isUriScheme(str, 0, colon)) {
    return false;
  }
  return _validateUriRemainder(str.substring(colon + 1));
}

/// Validates an RFC 3986 URI reference (absolute URI or relative reference).
bool isUriRef(String str) {
  if (str.isEmpty) {
    return true;
  }
  final colon = _leadingSchemeColon(str);
  if (colon >= 0) {
    if (colon == 0 || !_isUriScheme(str, 0, colon)) {
      return false;
    }
    return _validateUriRemainder(str.substring(colon + 1));
  }
  return _validateUriRemainder(str);
}

int _leadingSchemeColon(String str) {
  final colon = str.indexOf(':');
  if (colon < 0) {
    return -1;
  }
  for (var i = 0; i < colon; i++) {
    final ch = str.codeUnitAt(i);
    if (ch == 0x2f /* '/' */ || ch == 0x3f /* '?' */ || ch == 0x23 /* '#' */) {
      return -1;
    }
  }
  return colon;
}

bool _isUriScheme(String str, int start, int end) {
  if (end <= start || !_isAsciiAlphaCode(str.codeUnitAt(start))) {
    return false;
  }
  for (var i = start + 1; i < end; i++) {
    final ch = str.codeUnitAt(i);
    if (!_isAsciiAlphaCode(ch) &&
        !_isAsciiDigitCode(ch) &&
        ch != 0x2b &&
        ch != 0x2d &&
        ch != 0x2e) {
      return false;
    }
  }
  return true;
}

bool _validateUriRemainder(String rest) {
  var cur = rest;
  final hash = cur.indexOf('#');
  if (hash >= 0) {
    if (!_isValidQueryOrFrag(cur, hash + 1, cur.length)) {
      return false;
    }
    cur = cur.substring(0, hash);
  }
  final qmark = cur.indexOf('?');
  if (qmark >= 0) {
    if (!_isValidQueryOrFrag(cur, qmark + 1, cur.length)) {
      return false;
    }
    cur = cur.substring(0, qmark);
  }
  if (cur.startsWith('//')) {
    final after = cur.substring(2);
    final authEnd = after.indexOf('/');
    final auth = authEnd >= 0 ? after.substring(0, authEnd) : after;
    final path = authEnd >= 0 ? after.substring(authEnd) : '';
    if (!_isValidUriAuthority(auth)) {
      return false;
    }
    return _isValidUriPath(path);
  }
  return _isValidUriPath(cur);
}

bool _isValidUriAuthority(String auth) {
  var cur = auth;
  final at = cur.indexOf('@');
  if (at >= 0) {
    if (!_isValidUserInfo(cur, 0, at)) {
      return false;
    }
    cur = cur.substring(at + 1);
  }
  if (cur.isEmpty) {
    return true;
  }
  if (cur.codeUnitAt(0) == 0x5b /* '[' */) {
    final closeIdx = cur.indexOf(']');
    if (closeIdx < 0 || !_isValidIpLiteral(cur.substring(1, closeIdx))) {
      return false;
    }
    final rem = cur.substring(closeIdx + 1);
    if (rem.isEmpty) {
      return true;
    }
    if (rem.codeUnitAt(0) != 0x3a /* ':' */) {
      return false;
    }
    return _isAllAsciiDigits(rem, 1, rem.length);
  }
  final colon = cur.lastIndexOf(':');
  final host = colon >= 0 ? cur.substring(0, colon) : cur;
  final portStart = colon >= 0 ? colon + 1 : cur.length;
  return _validatePctEncodedUtf8(host, _isRegNameCode) &&
      _isAllAsciiDigits(cur, portStart, cur.length);
}

bool _isAllAsciiDigits(String str, int start, int end) {
  for (var i = start; i < end; i++) {
    if (!_isAsciiDigitCode(str.codeUnitAt(i))) {
      return false;
    }
  }
  return true;
}

bool _isValidIpLiteral(String str) {
  if (str.isEmpty) {
    return false;
  }
  final first = str.codeUnitAt(0);
  if (first == 0x76 /* 'v' */ || first == 0x56 /* 'V' */) {
    return _isValidIpvFuture(str);
  }
  var ipPart = str;
  final pct = str.indexOf('%');
  if (pct >= 0) {
    if (!str.startsWith('%25', pct)) {
      return false;
    }
    final zone = str.substring(pct + 3);
    if (zone.isEmpty || !_validatePctEncodedUtf8(zone, _isUriUnreservedCode)) {
      return false;
    }
    ipPart = str.substring(0, pct);
  }
  return _parseIpv6(ipPart, false) != null;
}

bool _isValidIpvFuture(String str) {
  final dot = str.indexOf('.');
  if (dot <= 1 || dot == str.length - 1) {
    return false;
  }
  for (var i = 1; i < dot; i++) {
    if (!_isHexCharCode(str.codeUnitAt(i))) {
      return false;
    }
  }
  for (var i = dot + 1; i < str.length; i++) {
    final ch = str.codeUnitAt(i);
    if (!_isUriUnreservedCode(ch) && !_isUriSubDelimCode(ch) && ch != 0x3a) {
      return false;
    }
  }
  return true;
}

bool _isValidUserInfo(String str, int start, int end) {
  for (var i = start; i < end; i++) {
    final ch = str.codeUnitAt(i);
    if (ch == 0x25 /* '%' */) {
      if (!_hasValidPctHex(str, i, end)) {
        return false;
      }
      i += 2;
      continue;
    }
    if (!_isUriUnreservedCode(ch) && !_isUriSubDelimCode(ch) && ch != 0x3a) {
      return false;
    }
  }
  return true;
}

bool _validatePctEncodedUtf8(String str, bool Function(int) allowRaw) {
  var count = 0;
  var b0 = 0;
  var b1 = 0;
  var b2 = 0;
  var want = 0;

  for (var i = 0; i < str.length; i++) {
    final ch = str.codeUnitAt(i);
    int decoded;
    if (ch == 0x25 /* '%' */) {
      if (i + 2 >= str.length) {
        return false;
      }
      final hi = _hexNibble(str.codeUnitAt(i + 1));
      final lo = _hexNibble(str.codeUnitAt(i + 2));
      if (hi < 0 || lo < 0) {
        return false;
      }
      decoded = (hi << 4) | lo;
      i += 2;
    } else if (allowRaw(ch)) {
      decoded = ch;
    } else {
      return false;
    }

    if (count == 0) {
      if (decoded < 0x80) {
        continue;
      }
      if (decoded < 0xc2 || decoded > 0xf4) {
        return false;
      }
      b0 = decoded;
      want = decoded < 0xe0 ? 2 : (decoded < 0xf0 ? 3 : 4);
      count = 1;
      continue;
    }
    if ((decoded & 0xc0) != 0x80) {
      return false;
    }
    if (count == 1) {
      b1 = decoded;
    } else if (count == 2) {
      b2 = decoded;
    }
    count++;
    if (count < want) {
      continue;
    }
    if (want == 3 && !_isValidUtf8ThreeByte(b0, b1, b2)) {
      return false;
    }
    if (want == 4 && !_isValidUtf8FourByte(b0, b1, b2, decoded)) {
      return false;
    }
    count = 0;
  }
  return count == 0;
}

bool _hasValidPctHex(String str, int idx, int end) =>
    idx + 2 < end &&
    _isHexCharCode(str.codeUnitAt(idx + 1)) &&
    _isHexCharCode(str.codeUnitAt(idx + 2));

bool _isValidUriPath(String str) {
  final end = str.length;
  for (var i = 0; i < end; i++) {
    final ch = str.codeUnitAt(i);
    if (ch == 0x25 /* '%' */) {
      if (!_hasValidPctHex(str, i, end)) {
        return false;
      }
      i += 2;
      continue;
    }
    if (!_isUriPcharCode(ch) && ch != 0x2f /* '/' */) {
      return false;
    }
  }
  return true;
}

bool _isValidQueryOrFrag(String str, int start, int end) {
  for (var i = start; i < end; i++) {
    final ch = str.codeUnitAt(i);
    if (ch == 0x25 /* '%' */) {
      if (!_hasValidPctHex(str, i, end)) {
        return false;
      }
      i += 2;
      continue;
    }
    if (!_isUriPcharCode(ch) && ch != 0x2f /* '/' */ && ch != 0x3f /* '?' */) {
      return false;
    }
  }
  return true;
}

bool _isUriPcharCode(int ch) =>
    _isUriUnreservedCode(ch) ||
    _isUriSubDelimCode(ch) ||
    ch == 0x3a /* ':' */ ||
    ch == 0x40 /* '@' */;

bool _isRegNameCode(int ch) =>
    _isUriUnreservedCode(ch) || _isUriSubDelimCode(ch);

bool _isUriUnreservedCode(int ch) =>
    _isAsciiAlphaCode(ch) ||
    _isAsciiDigitCode(ch) ||
    ch == 0x2d /* '-' */ ||
    ch == 0x2e /* '.' */ ||
    ch == 0x5f /* '_' */ ||
    ch == 0x7e /* '~' */;

bool _isUriSubDelimCode(int ch) {
  switch (ch) {
    case 0x21: // !
    case 0x24: // $
    case 0x26: // &
    case 0x27: // '
    case 0x28: // (
    case 0x29: // )
    case 0x2a: // *
    case 0x2b: // +
    case 0x2c: // ,
    case 0x3b: // ;
    case 0x3d: // =
      return true;
    default:
      return false;
  }
}

/// Validates a protobuf fully qualified identifier without leading dot (e.g. `foo.bar.Baz`).
bool isProtobufFqn(String str) {
  if (str.isEmpty ||
      str.codeUnitAt(0) == 0x2e ||
      str.codeUnitAt(str.length - 1) == 0x2e) {
    return false;
  }
  return _isProtoIdentChain(str, 0);
}

/// Validates a protobuf FQN with a required leading dot (e.g. `.foo.bar.Baz`).
bool isProtobufDotFqn(String str) {
  if (str.length < 2 ||
      str.codeUnitAt(0) != 0x2e ||
      str.codeUnitAt(str.length - 1) == 0x2e) {
    return false;
  }
  return _isProtoIdentChain(str, 1);
}

bool _isProtoIdentChain(String str, int startIdx) {
  var atStart = true;
  for (var i = startIdx; i < str.length; i++) {
    final ch = str.codeUnitAt(i);
    if (ch == 0x2e /* '.' */) {
      if (atStart) {
        return false;
      }
      atStart = true;
      continue;
    }
    if (!_isAsciiAlphaCode(ch) &&
        ch != 0x5f /* '_' */ &&
        (atStart || !_isAsciiDigitCode(ch))) {
      return false;
    }
    atStart = false;
  }
  return !atStart;
}

/// Validates HTTP header names (strict RFC 9110 tchar or non-strict no NUL/CR/LF).
bool isHttpHeaderName(String str, bool strict) {
  if (str.isEmpty) {
    return false;
  }
  if (!strict) {
    return _hasNoNulOrCrlf(str);
  }
  var start = 0;
  if (str.codeUnitAt(0) == 0x3a /* ':' */) {
    if (str.length == 1) {
      return false;
    }
    start = 1;
  }
  for (var i = start; i < str.length; i++) {
    if (!_isHttpTcharCode(str.codeUnitAt(i))) {
      return false;
    }
  }
  return true;
}

/// Validates HTTP header field values (strict visible ASCII/HTAB/SP/obs-text or non-strict no NUL/CR/LF).
bool isHttpHeaderValue(String str, bool strict) {
  if (!strict) {
    return _hasNoNulOrCrlf(str);
  }
  for (var i = 0; i < str.length; i++) {
    final ch = str.codeUnitAt(i);
    if (ch != 0x09 && (ch < 0x20 || ch == 0x7f)) {
      return false;
    }
  }
  return true;
}

bool _hasNoNulOrCrlf(String str) {
  for (var i = 0; i < str.length; i++) {
    final ch = str.codeUnitAt(i);
    if (ch == 0x00 || ch == 0x0d || ch == 0x0a) {
      return false;
    }
  }
  return true;
}

bool _isHttpTcharCode(int ch) {
  if (_isAsciiAlphaCode(ch) || _isAsciiDigitCode(ch)) {
    return true;
  }
  switch (ch) {
    case 0x21: // !
    case 0x23: // #
    case 0x24: // $
    case 0x25: // %
    case 0x26: // &
    case 0x27: // '
    case 0x2a: // *
    case 0x2b: // +
    case 0x2d: // -
    case 0x2e: // .
    case 0x5e: // ^
    case 0x5f: // _
    case 0x60: // `
    case 0x7c: // |
    case 0x7e: // ~
      return true;
    default:
      return false;
  }
}

/// Structural equality for protobuf byte slices (`List<int>` or `Uint8List`).
bool bytesEqual(List<int> left, List<int> right) {
  if (left.length != right.length) {
    return false;
  }
  for (var i = 0; i < left.length; i++) {
    if (left[i] != right[i]) {
      return false;
    }
  }
  return true;
}

/// Reports whether [raw] starts with [prefix].
bool bytesHasPrefix(List<int> raw, List<int> prefix) {
  if (prefix.length > raw.length) {
    return false;
  }
  for (var i = 0; i < prefix.length; i++) {
    if (raw[i] != prefix[i]) {
      return false;
    }
  }
  return true;
}

/// Reports whether [raw] ends with [suffix].
bool bytesHasSuffix(List<int> raw, List<int> suffix) {
  final offset = raw.length - suffix.length;
  if (offset < 0) {
    return false;
  }
  for (var i = 0; i < suffix.length; i++) {
    if (raw[offset + i] != suffix[i]) {
      return false;
    }
  }
  return true;
}

/// Reports whether [raw] contains [sub] as a contiguous subsequence.
bool bytesContains(List<int> raw, List<int> sub) {
  final subLen = sub.length;
  if (subLen == 0) {
    return true;
  }
  final limit = raw.length - subLen;
  if (limit < 0) {
    return false;
  }
  final first = sub[0];
  for (var i = 0; i <= limit; i++) {
    if (raw[i] != first) {
      continue;
    }
    var match = true;
    for (var j = 1; j < subLen; j++) {
      if (raw[i + j] != sub[j]) {
        match = false;
        break;
      }
    }
    if (match) {
      return true;
    }
  }
  return false;
}

/// Concatenates two byte slices into a new [Uint8List].
Uint8List bytesConcat(List<int> left, List<int> right) {
  final out = Uint8List(left.length + right.length);
  out.setRange(0, left.length, left);
  out.setRange(left.length, out.length, right);
  return out;
}

/// Checks uniqueness of comparable items (zero allocations for <= 16 elements; IEEE-754 `NaN != NaN`).
bool uniqueValues<T>(List<T> items) {
  final count = items.length;
  if (count <= 1) {
    return true;
  }
  if (count <= 16) {
    for (var i = 0; i < count; i++) {
      final left = items[i];
      if (left is double && left.isNaN) {
        continue;
      }
      for (var j = i + 1; j < count; j++) {
        if (left == items[j]) {
          return false;
        }
      }
    }
    return true;
  }
  final seen = <T>{};
  for (var i = 0; i < count; i++) {
    final item = items[i];
    if (item is double && item.isNaN) {
      continue;
    }
    if (!seen.add(item)) {
      return false;
    }
  }
  return true;
}

/// Checks uniqueness of byte-slice elements (zero allocations for <= 16 elements).
bool uniqueBytes(List<List<int>> items) {
  final count = items.length;
  if (count <= 1) {
    return true;
  }
  if (count <= 16) {
    for (var i = 0; i < count; i++) {
      for (var j = i + 1; j < count; j++) {
        if (bytesEqual(items[i], items[j])) {
          return false;
        }
      }
    }
    return true;
  }
  final seen = <String>{};
  for (var i = 0; i < count; i++) {
    final key = String.fromCharCodes(items[i]);
    if (!seen.add(key)) {
      return false;
    }
  }
  return true;
}

/// Converts protobuf Timestamp components to exact UTC epoch nanoseconds as [BigInt].
BigInt timestampToNanos(Int64 seconds, int nanos) =>
    int64ToBigInt(seconds) * _nanosPerSecond + BigInt.from(nanos);

/// Converts protobuf Duration components to exact signed nanoseconds as [BigInt].
BigInt durationToNanos(Int64 seconds, int nanos) =>
    int64ToBigInt(seconds) * _nanosPerSecond + BigInt.from(nanos);

/// Implements protovalidate's FieldMask `in`/`not_in` prefix matching.
bool fieldMaskMatchesAny(String path, List<String> list) {
  for (var i = 0; i < list.length; i++) {
    final entry = list[i];
    if (path == entry ||
        (path.length > entry.length &&
            path.codeUnitAt(entry.length) == 0x2e /* '.' */ &&
            path.startsWith(entry))) {
      return true;
    }
  }
  return false;
}

/// Compares two FieldMask path lists element-for-element.
bool fieldMaskEqual(List<String> left, List<String> right) {
  if (left.length != right.length) {
    return false;
  }
  for (var i = 0; i < left.length; i++) {
    if (left[i] != right[i]) {
      return false;
    }
  }
  return true;
}

DateTime _nanosToUtcDateTime(BigInt nanos) {
  var ms = nanos ~/ _nanosPerMillisecond;
  if (nanos.remainder(_nanosPerMillisecond) < BigInt.zero) {
    ms -= BigInt.one;
  }
  return DateTime.fromMillisecondsSinceEpoch(ms.toInt(), isUtc: true);
}

BigInt tsFullYear(BigInt nanos) => BigInt.from(_nanosToUtcDateTime(nanos).year);

BigInt tsMonth(BigInt nanos) =>
    BigInt.from(_nanosToUtcDateTime(nanos).month - 1);

BigInt tsDate(BigInt nanos) => BigInt.from(_nanosToUtcDateTime(nanos).day);

BigInt tsDayOfWeek(BigInt nanos) =>
    BigInt.from(_nanosToUtcDateTime(nanos).weekday % 7);

BigInt tsHours(BigInt nanos) => BigInt.from(_nanosToUtcDateTime(nanos).hour);

BigInt tsMinutes(BigInt nanos) =>
    BigInt.from(_nanosToUtcDateTime(nanos).minute);

BigInt tsSeconds(BigInt nanos) =>
    BigInt.from(_nanosToUtcDateTime(nanos).second);

BigInt tsMilliseconds(BigInt nanos) {
  var rem = nanos.remainder(_nanosPerSecond);
  if (rem < BigInt.zero) {
    rem += _nanosPerSecond;
  }
  return rem ~/ _nanosPerMillisecond;
}

BigInt tsUnixSeconds(BigInt nanos) {
  var sec = nanos ~/ _nanosPerSecond;
  if (nanos.remainder(_nanosPerSecond) < BigInt.zero) {
    sec -= BigInt.one;
  }
  return sec;
}

BigInt durHours(BigInt nanos) => nanos ~/ _nanosPerHour;

BigInt durMinutes(BigInt nanos) => nanos ~/ _nanosPerMinute;

BigInt durSeconds(BigInt nanos) => nanos ~/ _nanosPerSecond;

BigInt durMilliseconds(BigInt nanos) => nanos ~/ _nanosPerMillisecond;

/// Truncating CEL integer division throwing [ValidationRuntimeError] on division by zero.
BigInt celDivInt(BigInt left, BigInt right) {
  if (right == BigInt.zero) {
    throw const ValidationRuntimeError('division by zero');
  }
  return left ~/ right;
}

/// Truncating CEL integer remainder throwing [ValidationRuntimeError] on modulo by zero.
BigInt celModInt(BigInt left, BigInt right) {
  if (right == BigInt.zero) {
    throw const ValidationRuntimeError('modulo by zero');
  }
  return left.remainder(right);
}

/// Bounds-checked CEL list indexing.
T celListGet<T>(List<T> list, BigInt idx) {
  if (!idx.isValidInt) {
    throw ValidationRuntimeError('index out of range: $idx');
  }
  final i = idx.toInt();
  if (i < 0 || i >= list.length) {
    throw ValidationRuntimeError('index out of range: $i');
  }
  return list[i];
}

/// Key-checked CEL map indexing.
V celMapGet<V>(Map<dynamic, V> map, Object? key) {
  if (!map.containsKey(key)) {
    throw ValidationRuntimeError('no such key: $key');
  }
  return map[key] as V;
}

/// ASCII-only lowercase helper for CEL `strings.lowerAscii()`.
String celLowerAscii(String str) {
  StringBuffer? out;
  var last = 0;
  for (var i = 0; i < str.length; i++) {
    final ch = str.codeUnitAt(i);
    if (ch >= 0x41 && ch <= 0x5a) {
      out ??= StringBuffer();
      if (i > last) {
        out.write(str.substring(last, i));
      }
      out.writeCharCode(ch + 32);
      last = i + 1;
    }
  }
  if (out == null) {
    return str;
  }
  if (last < str.length) {
    out.write(str.substring(last));
  }
  return out.toString();
}

/// ASCII-only uppercase helper for CEL `strings.upperAscii()`.
String celUpperAscii(String str) {
  StringBuffer? out;
  var last = 0;
  for (var i = 0; i < str.length; i++) {
    final ch = str.codeUnitAt(i);
    if (ch >= 0x61 && ch <= 0x7a) {
      out ??= StringBuffer();
      if (i > last) {
        out.write(str.substring(last, i));
      }
      out.writeCharCode(ch - 32);
      last = i + 1;
    }
  }
  if (out == null) {
    return str;
  }
  if (last < str.length) {
    out.write(str.substring(last));
  }
  return out.toString();
}

List<String> _codePointsOf(String str) =>
    <String>[for (final r in str.runes) String.fromCharCode(r)];

/// CEL `strings.split(sep, limit?)` helper matching Go `strings.SplitN` semantics.
List<String> celSplit(String str, String sep, [Object? limit]) {
  if (limit == null) {
    if (sep.isEmpty) {
      return _codePointsOf(str);
    }
    return str.split(sep);
  }
  final lim = _toLimitInt(limit);
  if (lim == 0) {
    return <String>[];
  }
  if (lim < 0) {
    if (sep.isEmpty) {
      return _codePointsOf(str);
    }
    return str.split(sep);
  }
  if (lim == 1) {
    return <String>[str];
  }
  if (sep.isEmpty) {
    final cps = _codePointsOf(str);
    if (cps.length <= lim) {
      return cps;
    }
    final head = cps.sublist(0, lim - 1);
    head.add(cps.sublist(lim - 1).join());
    return head;
  }
  final parts = <String>[];
  var pos = 0;
  while (parts.length < lim - 1) {
    final idx = str.indexOf(sep, pos);
    if (idx < 0) {
      break;
    }
    parts.add(str.substring(pos, idx));
    pos = idx + sep.length;
  }
  parts.add(str.substring(pos));
  return parts;
}

int _toLimitInt(Object value) {
  if (value is int) {
    return value;
  }
  if (value is BigInt) {
    return value.toInt();
  }
  if (value is Int64) {
    return value.toInt();
  }
  return -1;
}

/// CEL `strings.replace(old, new, limit?)` helper.
String celReplace(
  String str,
  String oldSub,
  String newSub, [
  Object? limit,
]) {
  final lim = limit == null ? -1 : _toLimitInt(limit);
  if (lim == 0) {
    return str;
  }
  if (lim < 0) {
    if (oldSub.isEmpty) {
      final cps = _codePointsOf(str);
      final buf = StringBuffer();
      for (var i = 0; i <= cps.length; i++) {
        buf.write(newSub);
        if (i < cps.length) {
          buf.write(cps[i]);
        }
      }
      return buf.toString();
    }
    return str.replaceAll(oldSub, newSub);
  }
  if (oldSub.isEmpty) {
    final cps = _codePointsOf(str);
    final buf = StringBuffer();
    var rem = lim;
    for (var i = 0; i <= cps.length; i++) {
      if (rem > 0) {
        buf.write(newSub);
        rem--;
      }
      if (i < cps.length) {
        buf.write(cps[i]);
      }
    }
    return buf.toString();
  }
  final buf = StringBuffer();
  var pos = 0;
  var rem = lim;
  while (rem > 0) {
    final idx = str.indexOf(oldSub, pos);
    if (idx < 0) {
      break;
    }
    buf
      ..write(str.substring(pos, idx))
      ..write(newSub);
    pos = idx + oldSub.length;
    rem--;
  }
  buf.write(str.substring(pos));
  return buf.toString();
}

/// CEL `strings.indexOf(sub, offset?)` measured in Unicode code points.
BigInt celIndexOf(String str, String sub, [Object? offset]) {
  final off = offset == null ? 0 : _toLimitInt(offset);
  if (off < 0) {
    return BigInt.from(-1);
  }
  final startUnit = _codePointOffsetToUtf16(str, off);
  if (startUnit < 0) {
    return BigInt.from(-1);
  }
  final foundUnit = str.indexOf(sub, startUnit);
  if (foundUnit < 0) {
    return BigInt.from(-1);
  }
  return BigInt.from(utf8Len(str.substring(0, foundUnit)));
}

/// CEL `strings.lastIndexOf(sub, offset?)` measured in Unicode code points.
BigInt celLastIndexOf(String str, String sub, [Object? offset]) {
  int foundUnit;
  if (offset == null) {
    foundUnit = str.lastIndexOf(sub);
  } else {
    final off = _toLimitInt(offset);
    if (off < 0) {
      return BigInt.from(-1);
    }
    final maxUnit = _codePointOffsetToUtf16(str, off);
    if (maxUnit < 0) {
      return BigInt.from(-1);
    }
    foundUnit = str.lastIndexOf(sub, maxUnit);
  }
  if (foundUnit < 0) {
    return BigInt.from(-1);
  }
  return BigInt.from(utf8Len(str.substring(0, foundUnit)));
}

/// CEL `strings.substring(start, end?)` measured in Unicode code points.
String celSubstring(String str, Object start, [Object? end]) {
  final cps = _codePointsOf(str);
  final s = _toLimitInt(start);
  final e = end == null ? cps.length : _toLimitInt(end);
  if (s < 0 || s > cps.length || e < s || e > cps.length) {
    throw ValidationRuntimeError('substring range ($s, $e) out of bounds');
  }
  return cps.sublist(s, e).join();
}

/// CEL `strings.charAt(index)` measured in Unicode code points.
String celCharAt(String str, Object index) {
  final idx = _toLimitInt(index);
  final cps = _codePointsOf(str);
  if (idx < 0 || idx >= cps.length) {
    return '';
  }
  return cps[idx];
}

/// CEL `strings.reverse()` preserving Unicode code points.
String celReverse(String str) => _codePointsOf(str).reversed.join();

int _codePointOffsetToUtf16(String str, int cpOffset) {
  var cp = 0;
  var i = 0;
  final len = str.length;
  while (i < len && cp < cpOffset) {
    final code = str.codeUnitAt(i);
    if (code >= 0xd800 && code <= 0xdbff && i + 1 < len) {
      final next = str.codeUnitAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        i++;
      }
    }
    i++;
    cp++;
  }
  return cp == cpOffset ? i : -1;
}

/// Encodes a Dart string into UTF-8 bytes for CEL `bytes(str)`.
Uint8List celToBytes(Object? val) {
  if (val is Uint8List) {
    return val;
  }
  if (val is List<int>) {
    return Uint8List.fromList(val);
  }
  if (val is String) {
    return Uint8List.fromList(utf8.encode(val));
  }
  throw ValidationRuntimeError('cannot convert ${val.runtimeType} to bytes');
}

/// Converts a CEL value (including `List<int>` bytes) to string for CEL `string(x)`.
String celToString(Object? val) {
  if (val is String) {
    return val;
  }
  if (val is List<int>) {
    final decoded = decodeUtf8Strict(val);
    if (decoded == null) {
      throw const ValidationRuntimeError(
        'invalid UTF-8 bytes in string() conversion',
      );
    }
    return decoded;
  }
  return val.toString();
}

/// Converts a CEL value to signed 64-bit [BigInt] for CEL `int(x)`.
BigInt celToInt(Object? val) {
  BigInt res;
  if (val is BigInt) {
    res = val;
  } else if (val is Int64) {
    res = int64ToBigInt(val);
  } else if (val is int) {
    res = BigInt.from(val);
  } else if (val is double) {
    if (!val.isFinite) {
      throw ValidationRuntimeError('cannot convert non-finite double $val to int');
    }
    res = BigInt.from(val.truncate());
  } else if (val is String) {
    final parsed = BigInt.tryParse(val);
    if (parsed == null) {
      throw ValidationRuntimeError('invalid int string: $val');
    }
    res = parsed;
  } else {
    throw ValidationRuntimeError('cannot convert ${val.runtimeType} to int');
  }
  if (res < _minInt64Big || res > _maxInt64Big) {
    throw ValidationRuntimeError('int range overflow: $res');
  }
  return res;
}

/// Converts a CEL value to unsigned 64-bit [BigInt] for CEL `uint(x)`.
BigInt celToUint(Object? val) {
  BigInt res;
  if (val is BigInt) {
    res = val;
  } else if (val is Int64) {
    res = uint64ToBigInt(val);
  } else if (val is int) {
    res = BigInt.from(val);
  } else if (val is double) {
    if (!val.isFinite || val < 0) {
      throw ValidationRuntimeError('cannot convert double $val to uint');
    }
    res = BigInt.from(val.truncate());
  } else if (val is String) {
    final parsed = BigInt.tryParse(val);
    if (parsed == null) {
      throw ValidationRuntimeError('invalid uint string: $val');
    }
    res = parsed;
  } else {
    throw ValidationRuntimeError('cannot convert ${val.runtimeType} to uint');
  }
  if (res < BigInt.zero || res > _maxUint64Big) {
    throw ValidationRuntimeError('uint range overflow: $res');
  }
  return res;
}

/// Converts a CEL value to [double] for CEL `double(x)`.
double celToDouble(Object? val) {
  if (val is double) {
    return val;
  }
  if (val is int) {
    return val.toDouble();
  }
  if (val is BigInt) {
    return val.toDouble();
  }
  if (val is Int64) {
    return val.toDouble();
  }
  if (val is String) {
    final parsed = double.tryParse(val);
    if (parsed == null) {
      throw ValidationRuntimeError('invalid double string: $val');
    }
    return parsed;
  }
  throw ValidationRuntimeError('cannot convert ${val.runtimeType} to double');
}

/// Converts a CEL value to [bool] for CEL `bool(x)`.
bool celToBool(Object? val) {
  if (val is bool) {
    return val;
  }
  if (val is String) {
    if (val == 'true' || val == 'TRUE' || val == 'True' || val == '1') {
      return true;
    }
    if (val == 'false' || val == 'FALSE' || val == 'False' || val == '0') {
      return false;
    }
  }
  throw ValidationRuntimeError('cannot convert $val to bool');
}

/// CEL `strings.format("%s %d", [...])` formatting for AOT CEL messages.
String celFormat(String format, List<Object?> args) {
  final out = StringBuffer();
  var argIdx = 0;
  for (var i = 0; i < format.length; i++) {
    final ch = format[i];
    if (ch != '%' || i + 1 >= format.length) {
      out.write(ch);
      continue;
    }
    i++;
    final verb = format[i];
    if (verb == '%') {
      out.write('%');
      continue;
    }
    if (argIdx >= args.length) {
      out
        ..write('%')
        ..write(verb);
      continue;
    }
    final val = args[argIdx++];
    out.write(_formatCelVerb(verb, val));
  }
  return out.toString();
}

String _formatCelVerb(String verb, Object? val) {
  switch (verb) {
    case 's':
      return celToString(val);
    case 'd':
      return val.toString();
    case 'f':
      if (val is double) {
        return val.toStringAsFixed(6);
      }
      if (val is num) {
        return val.toDouble().toStringAsFixed(6);
      }
      return val.toString();
    case 'x':
      if (val is BigInt) {
        return val.toRadixString(16);
      }
      if (val is int) {
        return val.toRadixString(16);
      }
      return val.toString();
    case 'X':
      if (val is BigInt) {
        return val.toRadixString(16).toUpperCase();
      }
      if (val is int) {
        return val.toRadixString(16).toUpperCase();
      }
      return val.toString();
    default:
      return val.toString();
  }
}
