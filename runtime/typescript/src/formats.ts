import { ValidationRuntimeError } from "./errors.js";
import type { ProtoTimeLike } from "./options.js";

const NANOS_PER_SECOND = 1_000_000_000n;
const NANOS_PER_MILLISECOND_FMT = 1_000_000n;
const NANOS_PER_MINUTE = 60_000_000_000n;
const NANOS_PER_HOUR = 3_600_000_000_000n;

const strictUtf8Decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
const utf8Encoder = new TextEncoder();

/** Returns the number of Unicode code points in str (zero allocations, handles surrogate pairs). */
export function utf8Len(str: string): number {
  let count = 0;
  const len = str.length;
  for (let i = 0; i < len; i++) {
    const code = str.charCodeAt(i);
    if (code >= 0xd800 && code <= 0xdbff && i + 1 < len) {
      const next = str.charCodeAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        i++;
      }
    }
    count++;
  }
  return count;
}

/** Returns the UTF-8 encoded byte length of str without allocating a Uint8Array. */
export function utf8ByteLen(str: string): number {
  let bytes = 0;
  const len = str.length;
  for (let i = 0; i < len; i++) {
    const code = str.charCodeAt(i);
    if (code < 0x80) {
      bytes += 1;
    } else if (code < 0x800) {
      bytes += 2;
    } else if (code >= 0xd800 && code <= 0xdbff && i + 1 < len) {
      const next = str.charCodeAt(i + 1);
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

/** Reports whether raw consists entirely of valid RFC 3629 UTF-8 byte sequences (zero allocations). */
export function isValidUtf8(raw: Uint8Array): boolean {
  const len = raw.length;
  let i = 0;
  while (i < len) {
    const b0 = raw[i];
    if (b0 < 0x80) {
      i++;
      continue;
    }
    if (b0 >= 0xc2 && b0 <= 0xdf) {
      if (i + 1 >= len) {
        return false;
      }
      if ((raw[i + 1] & 0xc0) !== 0x80) {
        return false;
      }
      i += 2;
      continue;
    }
    if (b0 >= 0xe0 && b0 <= 0xef) {
      if (i + 2 >= len) {
        return false;
      }
      const b1 = raw[i + 1];
      const b2 = raw[i + 2];
      if (!isValidUtf8ThreeByte(b0, b1, b2)) {
        return false;
      }
      i += 3;
      continue;
    }
    if (b0 >= 0xf0 && b0 <= 0xf4) {
      if (i + 3 >= len) {
        return false;
      }
      const b1 = raw[i + 1];
      const b2 = raw[i + 2];
      const b3 = raw[i + 3];
      if (!isValidUtf8FourByte(b0, b1, b2, b3)) {
        return false;
      }
      i += 4;
      continue;
    }
    return false;
  }
  return true;
}

function isValidUtf8ThreeByte(b0: number, b1: number, b2: number): boolean {
  if ((b2 & 0xc0) !== 0x80) {
    return false;
  }
  if (b0 === 0xe0) {
    return b1 >= 0xa0 && b1 <= 0xbf;
  }
  if (b0 === 0xed) {
    return b1 >= 0x80 && b1 <= 0x9f;
  }
  return (b1 & 0xc0) === 0x80;
}

function isValidUtf8FourByte(b0: number, b1: number, b2: number, b3: number): boolean {
  if ((b2 & 0xc0) !== 0x80 || (b3 & 0xc0) !== 0x80) {
    return false;
  }
  if (b0 === 0xf0) {
    return b1 >= 0x90 && b1 <= 0xbf;
  }
  if (b0 === 0xf4) {
    return b1 >= 0x80 && b1 <= 0x8f;
  }
  return (b1 & 0xc0) === 0x80;
}

/** Decodes raw bytes as strict UTF-8 (preserving BOM), returning undefined if invalid UTF-8. */
export function decodeUtf8Strict(raw: Uint8Array): string | undefined {
  if (!isValidUtf8(raw)) {
    return undefined;
  }
  return strictUtf8Decoder.decode(raw);
}

/** Checks explicit own-property presence (matching @bufbuild/protobuf v2 proto2/editions/proto3-optional). */
export function hasOwnField(obj: object, prop: string): boolean {
  return (
    Object.prototype.hasOwnProperty.call(obj, prop) &&
    (obj as Record<string, unknown>)[prop] !== undefined
  );
}

/** Validates standard canonical 36-char hyphenated UUID (8-4-4-4-12 hex). */
export function isUuid(str: string): boolean {
  if (str.length !== 36) {
    return false;
  }
  for (let i = 0; i < 36; i++) {
    const ch = str.charCodeAt(i);
    if (i === 8 || i === 13 || i === 18 || i === 23) {
      if (ch !== 0x2d /* '-' */) {
        return false;
      }
    } else if (!isHexCharCode(ch)) {
      return false;
    }
  }
  return true;
}

/** Validates trimmed 32-char hexadecimal UUID without hyphens. */
export function isTuuid(str: string): boolean {
  if (str.length !== 32) {
    return false;
  }
  for (let i = 0; i < 32; i++) {
    if (!isHexCharCode(str.charCodeAt(i))) {
      return false;
    }
  }
  return true;
}

/** Validates a 16-byte raw binary UUID. */
export function isUuidBytes(raw: Uint8Array): boolean {
  return raw.length === 16;
}

/** Validates a 26-char Crockford Base32 ULID with timestamp <= 7ZZZZZZZZZ. */
export function isUlid(str: string): boolean {
  if (str.length !== 26) {
    return false;
  }
  const first = str.charCodeAt(0);
  if (first < 0x30 /* '0' */ || first > 0x37 /* '7' */) {
    return false;
  }
  for (let i = 0; i < 26; i++) {
    if (!isCrockfordBase32Code(str.charCodeAt(i))) {
      return false;
    }
  }
  return true;
}

function isCrockfordBase32Code(ch: number): boolean {
  if (isAsciiDigitCode(ch)) {
    return true;
  }
  const upper = ch >= 0x61 && ch <= 0x7a ? ch - 32 : ch;
  if (upper < 0x41 || upper > 0x5a) {
    return false;
  }
  return upper !== 0x49 /* I */ && upper !== 0x4c /* L */ && upper !== 0x4f /* O */ && upper !== 0x55 /* U */;
}

function isAsciiAlphaCode(ch: number): boolean {
  return (ch >= 0x61 && ch <= 0x7a) || (ch >= 0x41 && ch <= 0x5a);
}

function isAsciiDigitCode(ch: number): boolean {
  return ch >= 0x30 && ch <= 0x39;
}

function isHexCharCode(ch: number): boolean {
  return (
    (ch >= 0x30 && ch <= 0x39) ||
    (ch >= 0x61 && ch <= 0x66) ||
    (ch >= 0x41 && ch <= 0x46)
  );
}

function hexNibble(ch: number): number {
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

/** Parses strict dotted-quad IPv4 without leading zeros or zone IDs into an unsigned 32-bit number, or null. */
function parseIpv4(str: string, start = 0, end = str.length): number | null {
  if (end - start < 7 || end - start > 15) {
    return null;
  }
  let addr = 0;
  let octets = 0;
  let i = start;
  while (i < end) {
    if (octets === 4) {
      return null;
    }
    const digitStart = i;
    let val = 0;
    while (i < end && str.charCodeAt(i) !== 0x2e /* '.' */) {
      const ch = str.charCodeAt(i);
      if (!isAsciiDigitCode(ch)) {
        return null;
      }
      val = val * 10 + (ch - 0x30);
      if (val > 255) {
        return null;
      }
      i++;
    }
    const digits = i - digitStart;
    if (digits === 0 || (digits > 1 && str.charCodeAt(digitStart) === 0x30)) {
      return null;
    }
    addr = ((addr << 8) | val) >>> 0;
    octets++;
    if (i < end) {
      // Must be '.' followed by another octet.
      i++;
      if (i === end) {
        return null;
      }
    }
  }
  return octets === 4 ? addr : null;
}

/** Parses IPv6 (optionally allowing %zone) into an unsigned 128-bit bigint, or null. */
function parseIpv6(str: string, allowZone: boolean): bigint | null {
  if (str.length === 0) {
    return null;
  }
  let end = str.length;
  const pct = str.indexOf("%");
  if (pct >= 0) {
    if (!allowZone || pct === str.length - 1 || str.indexOf("\0", pct + 1) >= 0) {
      return null;
    }
    end = pct;
  }
  if (end < 2) {
    return null;
  }

  const groups: number[] = [];
  let ellipsisPos = -1;
  let i = 0;

  if (str.charCodeAt(0) === 0x3a /* ':' */) {
    if (str.charCodeAt(1) !== 0x3a) {
      return null;
    }
    ellipsisPos = 0;
    i = 2;
    if (i === end) {
      return 0n;
    }
  }

  while (i < end) {
    if (groups.length >= 8) {
      return null;
    }
    const groupStart = i;
    let val = 0;
    let digits = 0;
    let sawDot = false;
    while (i < end) {
      const ch = str.charCodeAt(i);
      if (ch === 0x3a /* ':' */) {
        break;
      }
      if (ch === 0x2e /* '.' */) {
        sawDot = true;
        break;
      }
      const nib = hexNibble(ch);
      if (nib < 0 || digits === 4) {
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
      const v4 = parseIpv4(str, groupStart, end);
      if (v4 === null) {
        return null;
      }
      groups.push((v4 >>> 16) & 0xffff, v4 & 0xffff);
      i = end;
      break;
    }
    if (digits === 0) {
      return null;
    }
    groups.push(val);
    if (i === end) {
      break;
    }
    // Consume ':'
    i++;
    if (i === end) {
      return null;
    }
    if (str.charCodeAt(i) === 0x3a /* ':' */) {
      if (ellipsisPos >= 0) {
        return null;
      }
      ellipsisPos = groups.length;
      i++;
      if (i === end) {
        break;
      }
      if (str.charCodeAt(i) === 0x3a) {
        return null;
      }
    }
  }

  if (ellipsisPos < 0) {
    if (groups.length !== 8) {
      return null;
    }
  } else if (groups.length >= 8) {
    return null;
  }

  let out = 0n;
  const zeros = 8 - groups.length;
  for (let idx = 0; idx < groups.length; idx++) {
    if (idx === ellipsisPos) {
      out <<= BigInt(zeros * 16);
    }
    out = (out << 16n) | BigInt(groups[idx]);
  }
  if (ellipsisPos === groups.length) {
    out <<= BigInt(zeros * 16);
  }
  return out;
}

/** Validates an IPv4 or IPv6 address. */
export function isIp(str: string): boolean {
  return isIpv4(str) || isIpv6(str);
}

/** Validates a dotted-quad IPv4 address without leading zeros or zone IDs. */
export function isIpv4(str: string): boolean {
  return parseIpv4(str) !== null;
}

/** Validates an IPv6 address (allowing standard forms and non-empty non-NUL zone IDs). */
export function isIpv6(str: string): boolean {
  return parseIpv6(str, true) !== null;
}

/** Validates an IP string with optional version (0 = any, 4 = IPv4, 6 = IPv6). */
export function isIpVersion(str: string, ver: number | bigint): boolean {
  const v = typeof ver === "bigint" ? Number(ver) : ver;
  if (v === 0) {
    return isIp(str);
  }
  if (v === 4) {
    return isIpv4(str);
  }
  if (v === 6) {
    return isIpv6(str);
  }
  return false;
}

/** Validates raw 4-byte or 16-byte IP slices. */
export function isIpBytes(raw: Uint8Array): boolean {
  return raw.length === 4 || raw.length === 16;
}

/** Validates raw 4-byte IPv4 slices. */
export function isIpv4Bytes(raw: Uint8Array): boolean {
  return raw.length === 4;
}

/** Validates raw 16-byte IPv6 slices. */
export function isIpv6Bytes(raw: Uint8Array): boolean {
  return raw.length === 16;
}

/** Validates an IP address with CIDR prefix length (host bits may be non-zero). */
export function isIpWithPrefixLen(str: string): boolean {
  return isIpPrefixCheck(str, 0, false);
}

/** Validates an IPv4 address with CIDR prefix length. */
export function isIpv4WithPrefixLen(str: string): boolean {
  return isIpPrefixCheck(str, 4, false);
}

/** Validates an IPv6 address with CIDR prefix length. */
export function isIpv6WithPrefixLen(str: string): boolean {
  return isIpPrefixCheck(str, 6, false);
}

/** Validates a canonical IP network prefix (all host bits must be zero). */
export function isIpPrefix(str: string): boolean {
  return isIpPrefixCheck(str, 0, true);
}

/** Validates a canonical IPv4 network prefix. */
export function isIpv4Prefix(str: string): boolean {
  return isIpPrefixCheck(str, 4, true);
}

/** Validates a canonical IPv6 network prefix. */
export function isIpv6Prefix(str: string): boolean {
  return isIpPrefixCheck(str, 6, true);
}

/** Implements protovalidate's isIpPrefix(version, strict) semantics. */
export function isIpPrefixCheck(str: string, ver: number | bigint, strict: boolean): boolean {
  if (str.indexOf("%") >= 0) {
    return false;
  }
  const slash = str.indexOf("/");
  if (slash <= 0 || slash === str.length - 1) {
    return false;
  }
  const pfxLen = parsePrefixLen(str, slash + 1, str.length);
  if (pfxLen < 0) {
    return false;
  }
  const version = typeof ver === "bigint" ? Number(ver) : ver;
  if (version !== 0 && version !== 4 && version !== 6) {
    return false;
  }
  const ipStr = str.slice(0, slash);
  if (version === 0 || version === 4) {
    const v4 = parseIpv4(ipStr);
    if (v4 !== null) {
      if (pfxLen > 32) {
        return false;
      }
      if (!strict || pfxLen === 32) {
        return true;
      }
      if (pfxLen === 0) {
        return v4 === 0;
      }
      const hostMask = (0xffffffff >>> pfxLen) >>> 0;
      return ((v4 & hostMask) >>> 0) === 0;
    }
    if (version === 4) {
      return false;
    }
  }
  const v6 = parseIpv6(ipStr, false);
  if (v6 === null || pfxLen > 128) {
    return false;
  }
  if (!strict || pfxLen === 128) {
    return true;
  }
  if (pfxLen === 0) {
    return v6 === 0n;
  }
  const hostMask = (1n << BigInt(128 - pfxLen)) - 1n;
  return (v6 & hostMask) === 0n;
}

function parsePrefixLen(str: string, start: number, end: number): number {
  const len = end - start;
  if (len === 0 || len > 3) {
    return -1;
  }
  if (len > 1 && str.charCodeAt(start) === 0x30) {
    return -1;
  }
  let val = 0;
  for (let i = start; i < end; i++) {
    const ch = str.charCodeAt(i);
    if (!isAsciiDigitCode(ch)) {
      return -1;
    }
    val = val * 10 + (ch - 0x30);
  }
  return val;
}

/** Validates RFC 1034 / protovalidate hostnames. */
export function isHostname(str: string): boolean {
  let end = str.length;
  if (end === 0) {
    return false;
  }
  if (str.charCodeAt(end - 1) === 0x2e /* '.' */) {
    end--;
  }
  if (end === 0 || end > 253) {
    return false;
  }
  return validateDomainLabels(str, 0, end, true);
}

function validateDomainLabels(
  str: string,
  start: number,
  end: number,
  rejectAllDigitsLast: boolean,
): boolean {
  let allDigitsLast = true;
  let labelLen = 0;
  for (let i = start; i < end; i++) {
    const ch = str.charCodeAt(i);
    if (ch === 0x2e /* '.' */) {
      if (labelLen === 0 || labelLen > 63 || str.charCodeAt(i - 1) === 0x2d /* '-' */) {
        return false;
      }
      labelLen = 0;
      allDigitsLast = true;
      continue;
    }
    if (labelLen === 0 && ch === 0x2d /* '-' */) {
      return false;
    }
    if (!isAsciiDigitCode(ch) && !isAsciiAlphaCode(ch) && ch !== 0x2d) {
      return false;
    }
    if (!isAsciiDigitCode(ch)) {
      allDigitsLast = false;
    }
    labelLen++;
  }
  if (labelLen === 0 || labelLen > 63 || str.charCodeAt(end - 1) === 0x2d) {
    return false;
  }
  return !rejectAllDigitsLast || !allDigitsLast;
}

/** Validates either a valid hostname or a valid IP address. */
export function isAddress(str: string): boolean {
  return isIp(str) || isHostname(str);
}

/** Validates host:port or host (when portRequired is false) per protovalidate. */
export function isHostAndPort(str: string, portRequired: boolean): boolean {
  if (str.length === 0) {
    return false;
  }
  if (str.charCodeAt(0) === 0x5b /* '[' */) {
    const closeIdx = str.lastIndexOf("]");
    if (closeIdx < 0 || !isIpv6(str.slice(1, closeIdx))) {
      return false;
    }
    if (closeIdx + 1 === str.length) {
      return !portRequired;
    }
    if (str.charCodeAt(closeIdx + 1) !== 0x3a /* ':' */) {
      return false;
    }
    return isValidPortNumber(str, closeIdx + 2, str.length);
  }
  const colon = str.lastIndexOf(":");
  if (colon < 0) {
    return !portRequired && (isHostname(str) || isIpv4(str));
  }
  const host = str.slice(0, colon);
  return (isHostname(host) || isIpv4(host)) && isValidPortNumber(str, colon + 1, str.length);
}

function isValidPortNumber(str: string, start: number, end: number): boolean {
  const len = end - start;
  if (len === 0 || len > 5) {
    return false;
  }
  if (len > 1 && str.charCodeAt(start) === 0x30) {
    return false;
  }
  let val = 0;
  for (let i = start; i < end; i++) {
    const ch = str.charCodeAt(i);
    if (!isAsciiDigitCode(ch)) {
      return false;
    }
    val = val * 10 + (ch - 0x30);
  }
  return val <= 65535;
}

/** Validates an email address per WHATWG HTML5 / protovalidate rules. */
export function isEmail(str: string): boolean {
  if (str.length === 0) {
    return false;
  }
  const at = str.indexOf("@");
  if (at <= 0 || at === str.length - 1 || str.indexOf("@", at + 1) >= 0) {
    return false;
  }
  for (let i = 0; i < at; i++) {
    const ch = str.charCodeAt(i);
    if (ch !== 0x2e /* '.' */ && !isEmailAtextCode(ch)) {
      return false;
    }
  }
  if (str.charCodeAt(str.length - 1) === 0x2e /* '.' */) {
    return false;
  }
  return validateDomainLabels(str, at + 1, str.length, false);
}

function isEmailAtextCode(ch: number): boolean {
  if (isAsciiAlphaCode(ch) || isAsciiDigitCode(ch)) {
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

/** Validates an RFC 3986 absolute URI. */
export function isUri(str: string): boolean {
  if (str.length === 0) {
    return false;
  }
  const colon = str.indexOf(":");
  if (colon <= 0 || !isUriScheme(str, 0, colon)) {
    return false;
  }
  return validateUriRemainder(str.slice(colon + 1));
}

/** Validates an RFC 3986 URI reference (absolute URI or relative reference). */
export function isUriRef(str: string): boolean {
  if (str.length === 0) {
    return true;
  }
  const colon = leadingSchemeColon(str);
  if (colon >= 0) {
    if (colon === 0 || !isUriScheme(str, 0, colon)) {
      return false;
    }
    return validateUriRemainder(str.slice(colon + 1));
  }
  return validateUriRemainder(str);
}

function leadingSchemeColon(str: string): number {
  const colon = str.indexOf(":");
  if (colon < 0) {
    return -1;
  }
  for (let i = 0; i < colon; i++) {
    const ch = str.charCodeAt(i);
    if (ch === 0x2f /* '/' */ || ch === 0x3f /* '?' */ || ch === 0x23 /* '#' */) {
      return -1;
    }
  }
  return colon;
}

function isUriScheme(str: string, start: number, end: number): boolean {
  if (end <= start || !isAsciiAlphaCode(str.charCodeAt(start))) {
    return false;
  }
  for (let i = start + 1; i < end; i++) {
    const ch = str.charCodeAt(i);
    if (!isAsciiAlphaCode(ch) && !isAsciiDigitCode(ch) && ch !== 0x2b && ch !== 0x2d && ch !== 0x2e) {
      return false;
    }
  }
  return true;
}

function validateUriRemainder(rest: string): boolean {
  let cur = rest;
  const hash = cur.indexOf("#");
  if (hash >= 0) {
    if (!isValidQueryOrFrag(cur, hash + 1, cur.length)) {
      return false;
    }
    cur = cur.slice(0, hash);
  }
  const qmark = cur.indexOf("?");
  if (qmark >= 0) {
    if (!isValidQueryOrFrag(cur, qmark + 1, cur.length)) {
      return false;
    }
    cur = cur.slice(0, qmark);
  }
  if (cur.startsWith("//")) {
    const after = cur.slice(2);
    const authEnd = after.indexOf("/");
    const auth = authEnd >= 0 ? after.slice(0, authEnd) : after;
    const path = authEnd >= 0 ? after.slice(authEnd) : "";
    if (!isValidUriAuthority(auth)) {
      return false;
    }
    return isValidUriPath(path);
  }
  return isValidUriPath(cur);
}

function isValidUriAuthority(auth: string): boolean {
  let cur = auth;
  const at = cur.indexOf("@");
  if (at >= 0) {
    if (!isValidUserInfo(cur, 0, at)) {
      return false;
    }
    cur = cur.slice(at + 1);
  }
  if (cur.length === 0) {
    return true;
  }
  if (cur.charCodeAt(0) === 0x5b /* '[' */) {
    const closeIdx = cur.indexOf("]");
    if (closeIdx < 0 || !isValidIpLiteral(cur.slice(1, closeIdx))) {
      return false;
    }
    const rem = cur.slice(closeIdx + 1);
    if (rem.length === 0) {
      return true;
    }
    if (rem.charCodeAt(0) !== 0x3a /* ':' */) {
      return false;
    }
    return isAllAsciiDigits(rem, 1, rem.length);
  }
  const colon = cur.lastIndexOf(":");
  const host = colon >= 0 ? cur.slice(0, colon) : cur;
  const portStart = colon >= 0 ? colon + 1 : cur.length;
  return validatePctEncodedUtf8(host, isRegNameCode) && isAllAsciiDigits(cur, portStart, cur.length);
}

function isAllAsciiDigits(str: string, start: number, end: number): boolean {
  for (let i = start; i < end; i++) {
    if (!isAsciiDigitCode(str.charCodeAt(i))) {
      return false;
    }
  }
  return true;
}

function isValidIpLiteral(str: string): boolean {
  if (str.length === 0) {
    return false;
  }
  const first = str.charCodeAt(0);
  if (first === 0x76 /* 'v' */ || first === 0x56 /* 'V' */) {
    return isValidIpvFuture(str);
  }
  let ipPart = str;
  const pct = str.indexOf("%");
  if (pct >= 0) {
    if (!str.startsWith("%25", pct)) {
      return false;
    }
    const zone = str.slice(pct + 3);
    if (zone.length === 0 || !validatePctEncodedUtf8(zone, isUriUnreservedCode)) {
      return false;
    }
    ipPart = str.slice(0, pct);
  }
  return parseIpv6(ipPart, false) !== null;
}

function isValidIpvFuture(str: string): boolean {
  const dot = str.indexOf(".");
  if (dot <= 1 || dot === str.length - 1) {
    return false;
  }
  for (let i = 1; i < dot; i++) {
    if (!isHexCharCode(str.charCodeAt(i))) {
      return false;
    }
  }
  for (let i = dot + 1; i < str.length; i++) {
    const ch = str.charCodeAt(i);
    if (!isUriUnreservedCode(ch) && !isUriSubDelimCode(ch) && ch !== 0x3a /* ':' */) {
      return false;
    }
  }
  return true;
}

function isValidUserInfo(str: string, start: number, end: number): boolean {
  for (let i = start; i < end; i++) {
    const ch = str.charCodeAt(i);
    if (ch === 0x25 /* '%' */) {
      if (!hasValidPctHex(str, i, end)) {
        return false;
      }
      i += 2;
      continue;
    }
    if (!isUriUnreservedCode(ch) && !isUriSubDelimCode(ch) && ch !== 0x3a /* ':' */) {
      return false;
    }
  }
  return true;
}

function validatePctEncodedUtf8(str: string, allowRaw: (ch: number) => boolean): boolean {
  let count = 0;
  let b0 = 0;
  let b1 = 0;
  let b2 = 0;
  let want = 0;

  for (let i = 0; i < str.length; i++) {
    const ch = str.charCodeAt(i);
    let decoded: number;
    if (ch === 0x25 /* '%' */) {
      if (i + 2 >= str.length) {
        return false;
      }
      const hi = hexNibble(str.charCodeAt(i + 1));
      const lo = hexNibble(str.charCodeAt(i + 2));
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

    if (count === 0) {
      if (decoded < 0x80) {
        continue;
      }
      if (decoded < 0xc2 || decoded > 0xf4) {
        return false;
      }
      b0 = decoded;
      want = decoded < 0xe0 ? 2 : decoded < 0xf0 ? 3 : 4;
      count = 1;
      continue;
    }
    if ((decoded & 0xc0) !== 0x80) {
      return false;
    }
    if (count === 1) {
      b1 = decoded;
    } else if (count === 2) {
      b2 = decoded;
    }
    count++;
    if (count < want) {
      continue;
    }
    if (want === 3 && !isValidUtf8ThreeByte(b0, b1, b2)) {
      return false;
    }
    if (want === 4 && !isValidUtf8FourByte(b0, b1, b2, decoded)) {
      return false;
    }
    count = 0;
  }
  return count === 0;
}

function hasValidPctHex(str: string, idx: number, end: number): boolean {
  return (
    idx + 2 < end &&
    isHexCharCode(str.charCodeAt(idx + 1)) &&
    isHexCharCode(str.charCodeAt(idx + 2))
  );
}

function isValidUriPath(str: string): boolean {
  const end = str.length;
  for (let i = 0; i < end; i++) {
    const ch = str.charCodeAt(i);
    if (ch === 0x25 /* '%' */) {
      if (!hasValidPctHex(str, i, end)) {
        return false;
      }
      i += 2;
      continue;
    }
    if (!isUriPcharCode(ch) && ch !== 0x2f /* '/' */) {
      return false;
    }
  }
  return true;
}

function isValidQueryOrFrag(str: string, start: number, end: number): boolean {
  for (let i = start; i < end; i++) {
    const ch = str.charCodeAt(i);
    if (ch === 0x25 /* '%' */) {
      if (!hasValidPctHex(str, i, end)) {
        return false;
      }
      i += 2;
      continue;
    }
    if (!isUriPcharCode(ch) && ch !== 0x2f /* '/' */ && ch !== 0x3f /* '?' */) {
      return false;
    }
  }
  return true;
}

function isUriPcharCode(ch: number): boolean {
  return isUriUnreservedCode(ch) || isUriSubDelimCode(ch) || ch === 0x3a /* ':' */ || ch === 0x40 /* '@' */;
}

function isRegNameCode(ch: number): boolean {
  return isUriUnreservedCode(ch) || isUriSubDelimCode(ch);
}

function isUriUnreservedCode(ch: number): boolean {
  return (
    isAsciiAlphaCode(ch) ||
    isAsciiDigitCode(ch) ||
    ch === 0x2d /* '-' */ ||
    ch === 0x2e /* '.' */ ||
    ch === 0x5f /* '_' */ ||
    ch === 0x7e /* '~' */
  );
}

function isUriSubDelimCode(ch: number): boolean {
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

/** Validates a protobuf fully qualified identifier without leading dot (e.g. "foo.bar.Baz"). */
export function isProtobufFqn(str: string): boolean {
  if (str.length === 0 || str.charCodeAt(0) === 0x2e || str.charCodeAt(str.length - 1) === 0x2e) {
    return false;
  }
  return isProtoIdentChain(str, 0);
}

/** Validates a protobuf FQN with a required leading dot (e.g. ".foo.bar.Baz"). */
export function isProtobufDotFqn(str: string): boolean {
  if (str.length < 2 || str.charCodeAt(0) !== 0x2e || str.charCodeAt(str.length - 1) === 0x2e) {
    return false;
  }
  return isProtoIdentChain(str, 1);
}

function isProtoIdentChain(str: string, startIdx: number): boolean {
  let atStart = true;
  for (let i = startIdx; i < str.length; i++) {
    const ch = str.charCodeAt(i);
    if (ch === 0x2e /* '.' */) {
      if (atStart) {
        return false;
      }
      atStart = true;
      continue;
    }
    if (!isAsciiAlphaCode(ch) && ch !== 0x5f /* '_' */ && (atStart || !isAsciiDigitCode(ch))) {
      return false;
    }
    atStart = false;
  }
  return !atStart;
}

/** Validates HTTP header names (strict RFC 9110 tchar or non-strict no NUL/CR/LF). */
export function isHttpHeaderName(str: string, strict: boolean): boolean {
  if (str.length === 0) {
    return false;
  }
  if (!strict) {
    return hasNoNulOrCrlf(str);
  }
  let start = 0;
  if (str.charCodeAt(0) === 0x3a /* ':' */) {
    if (str.length === 1) {
      return false;
    }
    start = 1;
  }
  for (let i = start; i < str.length; i++) {
    if (!isHttpTcharCode(str.charCodeAt(i))) {
      return false;
    }
  }
  return true;
}

/** Validates HTTP header field values (strict visible ASCII/HTAB/SP/obs-text or non-strict no NUL/CR/LF). */
export function isHttpHeaderValue(str: string, strict: boolean): boolean {
  if (!strict) {
    return hasNoNulOrCrlf(str);
  }
  for (let i = 0; i < str.length; i++) {
    const ch = str.charCodeAt(i);
    if (ch !== 0x09 && (ch < 0x20 || ch === 0x7f)) {
      return false;
    }
  }
  return true;
}

function hasNoNulOrCrlf(str: string): boolean {
  for (let i = 0; i < str.length; i++) {
    const ch = str.charCodeAt(i);
    if (ch === 0x00 || ch === 0x0d || ch === 0x0a) {
      return false;
    }
  }
  return true;
}

function isHttpTcharCode(ch: number): boolean {
  if (isAsciiAlphaCode(ch) || isAsciiDigitCode(ch)) {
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

/** Reports whether a float32 value is neither NaN nor +-Infinity. */
export function isFinite32(val: number): boolean {
  return Number.isFinite(val) && Number.isFinite(Math.fround(val));
}

/** Reports whether a float64 value is neither NaN nor +-Infinity. */
export function isFinite64(val: number): boolean {
  return Number.isFinite(val);
}

/** Implements CEL isInf(sign) semantics (sign==0: any Inf, >0: +Inf, <0: -Inf). */
export function isInfFloat64(val: number, sign: number | bigint = 0): boolean {
  const s = typeof sign === "bigint" ? Number(sign) : sign;
  if (s > 0) {
    return val === Infinity;
  }
  if (s < 0) {
    return val === -Infinity;
  }
  return val === Infinity || val === -Infinity;
}

/** Constant-time-style structural equality for Uint8Array slices. */
export function bytesEqual(left: Uint8Array, right: Uint8Array): boolean {
  if (left.length !== right.length) {
    return false;
  }
  for (let i = 0; i < left.length; i++) {
    if (left[i] !== right[i]) {
      return false;
    }
  }
  return true;
}

/** Reports whether raw starts with prefix. */
export function bytesHasPrefix(raw: Uint8Array, prefix: Uint8Array): boolean {
  if (prefix.length > raw.length) {
    return false;
  }
  for (let i = 0; i < prefix.length; i++) {
    if (raw[i] !== prefix[i]) {
      return false;
    }
  }
  return true;
}

/** Reports whether raw ends with suffix. */
export function bytesHasSuffix(raw: Uint8Array, suffix: Uint8Array): boolean {
  const offset = raw.length - suffix.length;
  if (offset < 0) {
    return false;
  }
  for (let i = 0; i < suffix.length; i++) {
    if (raw[offset + i] !== suffix[i]) {
      return false;
    }
  }
  return true;
}

/** Reports whether raw contains sub as a contiguous subsequence. */
export function bytesContains(raw: Uint8Array, sub: Uint8Array): boolean {
  const subLen = sub.length;
  if (subLen === 0) {
    return true;
  }
  const limit = raw.length - subLen;
  if (limit < 0) {
    return false;
  }
  const first = sub[0];
  for (let i = 0; i <= limit; i++) {
    if (raw[i] !== first) {
      continue;
    }
    let match = true;
    for (let j = 1; j < subLen; j++) {
      if (raw[i + j] !== sub[j]) {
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

/** Checks uniqueness of comparable items (zero allocations for <= 16 elements; IEEE-754 NaN != NaN). */
export function uniqueValues<T>(items: readonly T[]): boolean {
  const count = items.length;
  if (count <= 1) {
    return true;
  }
  if (count <= 16) {
    for (let i = 0; i < count; i++) {
      const left = items[i];
      for (let j = i + 1; j < count; j++) {
        if (left === items[j]) {
          return false;
        }
      }
    }
    return true;
  }
  const seen = new Set<T>();
  for (let i = 0; i < count; i++) {
    const item = items[i];
    if (typeof item === "number" && Number.isNaN(item)) {
      continue;
    }
    if (seen.has(item)) {
      return false;
    }
    seen.add(item);
  }
  return true;
}

/** Checks uniqueness of Uint8Array elements (zero allocations for <= 16 elements). */
export function uniqueBytes(items: readonly Uint8Array[]): boolean {
  const count = items.length;
  if (count <= 1) {
    return true;
  }
  if (count <= 16) {
    for (let i = 0; i < count; i++) {
      for (let j = i + 1; j < count; j++) {
        if (bytesEqual(items[i], items[j])) {
          return false;
        }
      }
    }
    return true;
  }
  const seen = new Set<string>();
  for (let i = 0; i < count; i++) {
    const key = bytesToBinaryKey(items[i]);
    if (seen.has(key)) {
      return false;
    }
    seen.add(key);
  }
  return true;
}

function bytesToBinaryKey(raw: Uint8Array): string {
  let out = "";
  for (let i = 0; i < raw.length; i++) {
    out += String.fromCharCode(raw[i]);
  }
  return out;
}

/** Converts a protobuf Timestamp to exact UTC epoch nanoseconds as bigint. */
export function timestampToNanos(ts: ProtoTimeLike | undefined): bigint {
  if (ts === undefined) {
    return 0n;
  }
  return ts.seconds * NANOS_PER_SECOND + BigInt(ts.nanos);
}

/** Converts a protobuf Duration to exact signed nanoseconds as bigint. */
export function durationToNanos(dur: ProtoTimeLike | undefined): bigint {
  if (dur === undefined) {
    return 0n;
  }
  return dur.seconds * NANOS_PER_SECOND + BigInt(dur.nanos);
}

/** Implements protovalidate's FieldMask in/not_in prefix matching. */
export function fieldMaskMatchesAny(path: string, list: readonly string[]): boolean {
  for (let i = 0; i < list.length; i++) {
    const entry = list[i];
    if (
      path === entry ||
      (path.length > entry.length &&
        path.charCodeAt(entry.length) === 0x2e /* '.' */ &&
        path.startsWith(entry))
    ) {
      return true;
    }
  }
  return false;
}

/** Compares two FieldMask path arrays element-for-element. */
export function fieldMaskEqual(left: readonly string[], right: readonly string[]): boolean {
  if (left.length !== right.length) {
    return false;
  }
  for (let i = 0; i < left.length; i++) {
    if (left[i] !== right[i]) {
      return false;
    }
  }
  return true;
}

/** Returns exact UTC Date for a nanosecond timestamp (using floor division for negative instants). */
function nanosToUtcDate(nanos: bigint): Date {
  let ms = nanos / NANOS_PER_MILLISECOND_FMT;
  if (nanos % NANOS_PER_MILLISECOND_FMT < 0n) {
    ms -= 1n;
  }
  return new Date(Number(ms));
}

export function tsFullYear(nanos: bigint): bigint {
  return BigInt(nanosToUtcDate(nanos).getUTCFullYear());
}

export function tsMonth(nanos: bigint): bigint {
  return BigInt(nanosToUtcDate(nanos).getUTCMonth());
}

export function tsDate(nanos: bigint): bigint {
  return BigInt(nanosToUtcDate(nanos).getUTCDate());
}

export function tsDayOfWeek(nanos: bigint): bigint {
  return BigInt(nanosToUtcDate(nanos).getUTCDay());
}

export function tsHours(nanos: bigint): bigint {
  return BigInt(nanosToUtcDate(nanos).getUTCHours());
}

export function tsMinutes(nanos: bigint): bigint {
  return BigInt(nanosToUtcDate(nanos).getUTCMinutes());
}

export function tsSeconds(nanos: bigint): bigint {
  return BigInt(nanosToUtcDate(nanos).getUTCSeconds());
}

export function tsMilliseconds(nanos: bigint): bigint {
  let rem = nanos % NANOS_PER_SECOND;
  if (rem < 0n) {
    rem += NANOS_PER_SECOND;
  }
  return rem / NANOS_PER_MILLISECOND_FMT;
}

export function tsUnixSeconds(nanos: bigint): bigint {
  let sec = nanos / NANOS_PER_SECOND;
  if (nanos % NANOS_PER_SECOND < 0n) {
    sec -= 1n;
  }
  return sec;
}

export function durHours(nanos: bigint): bigint {
  return nanos / NANOS_PER_HOUR;
}

export function durMinutes(nanos: bigint): bigint {
  return nanos / NANOS_PER_MINUTE;
}

export function durSeconds(nanos: bigint): bigint {
  return nanos / NANOS_PER_SECOND;
}

export function durMilliseconds(nanos: bigint): bigint {
  return nanos / NANOS_PER_MILLISECOND_FMT;
}

/** ASCII-only lowercase helper for CEL strings.lowerAscii(). */
export function celLowerAscii(str: string): string {
  let out = "";
  let last = 0;
  for (let i = 0; i < str.length; i++) {
    const ch = str.charCodeAt(i);
    if (ch >= 0x41 && ch <= 0x5a) {
      if (i > last) {
        out += str.slice(last, i);
      }
      out += String.fromCharCode(ch + 32);
      last = i + 1;
    }
  }
  if (last === 0) {
    return str;
  }
  return last < str.length ? out + str.slice(last) : out;
}

/** ASCII-only uppercase helper for CEL strings.upperAscii(). */
export function celUpperAscii(str: string): string {
  let out = "";
  let last = 0;
  for (let i = 0; i < str.length; i++) {
    const ch = str.charCodeAt(i);
    if (ch >= 0x61 && ch <= 0x7a) {
      if (i > last) {
        out += str.slice(last, i);
      }
      out += String.fromCharCode(ch - 32);
      last = i + 1;
    }
  }
  if (last === 0) {
    return str;
  }
  return last < str.length ? out + str.slice(last) : out;
}

/** CEL strings.split(sep, limit?) helper matching Go strings.SplitN semantics. */
export function celSplit(str: string, sep: string, limit?: number | bigint): string[] {
  if (limit === undefined) {
    return str.split(sep);
  }
  const lim = typeof limit === "bigint" ? Number(limit) : limit;
  if (lim === 0) {
    return [];
  }
  if (lim < 0) {
    return str.split(sep);
  }
  if (lim === 1) {
    return [str];
  }
  if (sep === "") {
    const cps = Array.from(str);
    if (cps.length <= lim) {
      return cps;
    }
    const head = cps.slice(0, lim - 1);
    head.push(cps.slice(lim - 1).join(""));
    return head;
  }
  const parts: string[] = [];
  let pos = 0;
  while (parts.length < lim - 1) {
    const idx = str.indexOf(sep, pos);
    if (idx < 0) {
      break;
    }
    parts.push(str.slice(pos, idx));
    pos = idx + sep.length;
  }
  parts.push(str.slice(pos));
  return parts;
}

/** CEL strings.replace(old, new, limit?) helper. */
export function celReplace(
  str: string,
  oldSub: string,
  newSub: string,
  limit?: number | bigint,
): string {
  const lim = limit === undefined ? -1 : typeof limit === "bigint" ? Number(limit) : limit;
  if (lim === 0) {
    return str;
  }
  if (lim < 0) {
    return str.split(oldSub).join(newSub);
  }
  if (oldSub === "") {
    const cps = Array.from(str);
    let out = "";
    let rem = lim;
    for (let i = 0; i <= cps.length; i++) {
      if (rem > 0) {
        out += newSub;
        rem--;
      }
      if (i < cps.length) {
        out += cps[i];
      }
    }
    return out;
  }
  let out = "";
  let pos = 0;
  let rem = lim;
  while (rem > 0) {
    const idx = str.indexOf(oldSub, pos);
    if (idx < 0) {
      break;
    }
    out += str.slice(pos, idx) + newSub;
    pos = idx + oldSub.length;
    rem--;
  }
  return out + str.slice(pos);
}

/** CEL strings.indexOf(sub, offset?) measured in Unicode code points. */
export function celIndexOf(str: string, sub: string, offset?: number | bigint): bigint {
  const off = offset === undefined ? 0 : typeof offset === "bigint" ? Number(offset) : offset;
  if (off < 0) {
    return -1n;
  }
  const startUnit = codePointOffsetToUtf16(str, off);
  if (startUnit < 0) {
    return -1n;
  }
  const foundUnit = str.indexOf(sub, startUnit);
  if (foundUnit < 0) {
    return -1n;
  }
  return BigInt(utf8Len(str.slice(0, foundUnit)));
}

/** CEL strings.lastIndexOf(sub, offset?) measured in Unicode code points. */
export function celLastIndexOf(str: string, sub: string, offset?: number | bigint): bigint {
  let foundUnit: number;
  if (offset === undefined) {
    foundUnit = str.lastIndexOf(sub);
  } else {
    const off = typeof offset === "bigint" ? Number(offset) : offset;
    if (off < 0) {
      return -1n;
    }
    const maxUnit = codePointOffsetToUtf16(str, off);
    if (maxUnit < 0) {
      return -1n;
    }
    foundUnit = str.lastIndexOf(sub, maxUnit);
  }
  if (foundUnit < 0) {
    return -1n;
  }
  return BigInt(utf8Len(str.slice(0, foundUnit)));
}

/** CEL strings.substring(start, end?) measured in Unicode code points. */
export function celSubstring(
  str: string,
  start: number | bigint,
  end?: number | bigint,
): string {
  const cps = Array.from(str);
  const s = typeof start === "bigint" ? Number(start) : start;
  const e = end === undefined ? cps.length : typeof end === "bigint" ? Number(end) : end;
  return cps.slice(s, e).join("");
}

/** CEL strings.charAt(index) measured in Unicode code points. */
export function celCharAt(str: string, index: number | bigint): string {
  const idx = typeof index === "bigint" ? Number(index) : index;
  const cps = Array.from(str);
  if (idx < 0 || idx >= cps.length) {
    return "";
  }
  return cps[idx];
}

/** CEL strings.reverse() preserving Unicode code points. */
export function celReverse(str: string): string {
  return Array.from(str).reverse().join("");
}

function codePointOffsetToUtf16(str: string, cpOffset: number): number {
  let cp = 0;
  let i = 0;
  const len = str.length;
  while (i < len && cp < cpOffset) {
    const code = str.charCodeAt(i);
    if (code >= 0xd800 && code <= 0xdbff && i + 1 < len) {
      const next = str.charCodeAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        i++;
      }
    }
    i++;
    cp++;
  }
  return cp === cpOffset ? i : -1;
}

/** Encodes a JS string into UTF-8 bytes for CEL bytes(str). */
export function celToBytes(val: string | Uint8Array): Uint8Array {
  if (val instanceof Uint8Array) {
    return val;
  }
  return utf8Encoder.encode(val);
}

/** Converts a CEL value (including Uint8Array) to string for CEL string(x). */
export function celToString(val: unknown): string {
  if (val instanceof Uint8Array) {
    const decoded = decodeUtf8Strict(val);
    if (decoded === undefined) {
      throw new ValidationRuntimeError("invalid UTF-8 bytes in string() conversion");
    }
    return decoded;
  }
  return String(val);
}

/** Basic CEL strings.format("%s %d", args...) formatting for AOT CEL messages. */
export function celFormat(format: string, ...args: unknown[]): string {
  let out = "";
  let argIdx = 0;
  for (let i = 0; i < format.length; i++) {
    const ch = format[i];
    if (ch !== "%" || i + 1 >= format.length) {
      out += ch;
      continue;
    }
    i++;
    const verb = format[i];
    if (verb === "%") {
      out += "%";
      continue;
    }
    if (argIdx >= args.length) {
      out += `%${verb}`;
      continue;
    }
    const val = args[argIdx++];
    out += formatCelVerb(verb, val);
  }
  return out;
}

function formatCelVerb(verb: string, val: unknown): string {
  switch (verb) {
    case "s":
      return celToString(val);
    case "d":
      return typeof val === "bigint" ? val.toString(10) : String(val);
    case "f":
      return typeof val === "number" ? val.toFixed(6) : String(val);
    case "x":
      if (typeof val === "bigint" || typeof val === "number") {
        return val.toString(16);
      }
      return String(val);
    case "X":
      if (typeof val === "bigint" || typeof val === "number") {
        return val.toString(16).toUpperCase();
      }
      return String(val);
    default:
      return String(val);
  }
}
