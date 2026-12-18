"""RFC format validators and AOT CEL runtime helpers for EasyValidate Python."""

from __future__ import annotations

import math
import re
from collections.abc import Callable, Sequence
from datetime import datetime, timedelta, timezone
from typing import Any

from .errors import ValidationRuntimeError

_NANOS_PER_MILLISECOND = 1_000_000
_NANOS_PER_SECOND = 1_000_000_000
_NANOS_PER_MINUTE = 60 * _NANOS_PER_SECOND
_NANOS_PER_HOUR = 3600 * _NANOS_PER_SECOND
_EPOCH_UTC = datetime(1970, 1, 1, tzinfo=timezone.utc)

_UUID_RE = re.compile(r"\A[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\Z")
_TUUID_RE = re.compile(r"\A[0-9a-fA-F]{32}\Z")
_ULID_RE = re.compile(r"\A[0-7][0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{25}\Z")
_EMAIL_RE = re.compile(
    r"\A[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@"
    r"[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?"
    r"(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*\Z"
)
_HOSTNAME_LABELS_RE = re.compile(
    r"\A[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?"
    r"(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*\Z"
)
_PROTO_IDENT_CHAIN_RE = re.compile(r"\A[a-zA-Z_][a-zA-Z0-9_]*(?:\.[a-zA-Z_][a-zA-Z0-9_]*)*\Z")
_URI_SCHEME_RE = re.compile(r"\A[a-zA-Z][a-zA-Z0-9+.-]*\Z")
_HTTP_HEADER_NAME_STRICT_RE = re.compile(r"\A:?[!#$%&'*+\-.^_`|~0-9a-zA-Z]+\Z")
_ASCII_HEX_1_4_RE = re.compile(r"\A[0-9a-fA-F]{1,4}\Z")
_ASCII_DIGITS_RE = re.compile(r"\A[0-9]+\Z")
_ASCII_LOWER_TRANS = str.maketrans(
    "ABCDEFGHIJKLMNOPQRSTUVWXYZ",
    "abcdefghijklmnopqrstuvwxyz",
)
_ASCII_UPPER_TRANS = str.maketrans(
    "abcdefghijklmnopqrstuvwxyz",
    "ABCDEFGHIJKLMNOPQRSTUVWXYZ",
)

_HEX_DIGITS = frozenset("0123456789abcdefABCDEF")
_URI_UNRESERVED = frozenset("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~")
_URI_SUB_DELIMS = frozenset("!$&'()*+,;=")
_URI_REG_NAME_RAW = _URI_UNRESERVED | _URI_SUB_DELIMS
_URI_USERINFO_RAW = _URI_REG_NAME_RAW | {":"}
_URI_PCHAR_RAW = _URI_USERINFO_RAW | {"@"}
_URI_PATH_RAW = _URI_PCHAR_RAW | {"/"}
_URI_QUERY_FRAG_RAW = _URI_PATH_RAW | {"?"}


def utf8_len(value: str) -> int:
    """Return the number of Unicode code points in value."""
    return len(value)


def utf8_byte_len(value: str) -> int:
    """Return the UTF-8 encoded byte length of value."""
    return len(value.encode("utf-8"))


def is_valid_utf8(raw: bytes) -> bool:
    """Report whether raw bytes form valid UTF-8."""
    try:
        raw.decode("utf-8")
    except UnicodeDecodeError:
        return False
    return True


def is_uuid(value: str) -> bool:
    """Validate canonical 36-char hyphenated UUID (8-4-4-4-12 hex)."""
    return len(value) == 36 and _UUID_RE.match(value) is not None


def is_tuuid(value: str) -> bool:
    """Validate trimmed 32-char hexadecimal UUID without hyphens."""
    return len(value) == 32 and _TUUID_RE.match(value) is not None


def is_uuid_bytes(raw: bytes) -> bool:
    """Validate a raw 16-byte binary UUID."""
    return len(raw) == 16


def is_ulid(value: str) -> bool:
    """Validate a 26-char Crockford Base32 ULID with timestamp <= 7ZZZZZZZZZ."""
    return len(value) == 26 and _ULID_RE.match(value) is not None


def _parse_ipv4_int(value: str) -> int | None:
    if not value or len(value) > 15 or not value.isascii():
        return None
    parts = value.split(".")
    if len(parts) != 4:
        return None
    result = 0
    for part in parts:
        plen = len(part)
        if plen == 0 or plen > 3:
            return None
        if plen > 1 and part[0] == "0":
            return None
        if not part.isdigit():
            return None
        octet = int(part)
        if octet > 255:
            return None
        result = (result << 8) | octet
    return result


def _parse_ipv6_groups(parts: list[str], allow_v4: bool) -> list[int] | None:
    groups: list[int] = []
    last_idx = len(parts) - 1
    for idx, part in enumerate(parts):
        if allow_v4 and idx == last_idx and "." in part:
            v4 = _parse_ipv4_int(part)
            if v4 is None:
                return None
            groups.append(v4 >> 16)
            groups.append(v4 & 0xFFFF)
            continue
        if _ASCII_HEX_1_4_RE.match(part) is None:
            return None
        groups.append(int(part, 16))
    return groups


def _parse_ipv6_int(value: str) -> int | None:
    if not value or not value.isascii():
        return None
    if "::" in value:
        left_str, right_str = value.split("::", 1)
        if "::" in right_str:
            return None
        if left_str.startswith(":") or left_str.endswith(":") or right_str.startswith(":") or right_str.endswith(":"):
            return None
        left_groups = _parse_ipv6_groups(left_str.split(":"), allow_v4=False) if left_str else []
        if left_groups is None:
            return None
        right_groups = _parse_ipv6_groups(right_str.split(":"), allow_v4=True) if right_str else []
        if right_groups is None:
            return None
        total = len(left_groups) + len(right_groups)
        if total >= 8:
            return None
        all_groups = left_groups + [0] * (8 - total) + right_groups
    else:
        if value.startswith(":") or value.endswith(":"):
            return None
        parsed_groups = _parse_ipv6_groups(value.split(":"), allow_v4=True)
        if parsed_groups is None or len(parsed_groups) != 8:
            return None
        all_groups = parsed_groups
    result = 0
    for grp in all_groups:
        result = (result << 16) | grp
    return result


def is_ipv4(value: str) -> bool:
    """Validate dotted-quad IPv4 without leading zeros or zone IDs."""
    return _parse_ipv4_int(value) is not None


def is_ipv6(value: str) -> bool:
    """Validate IPv6 address (allowing standard forms and non-empty non-NUL zone IDs)."""
    if not value:
        return False
    pct = value.find("%")
    if pct >= 0:
        zone = value[pct + 1 :]
        if not zone or "\x00" in zone:
            return False
        value = value[:pct]
    return _parse_ipv6_int(value) is not None


def is_ip(value: str) -> bool:
    """Validate an IPv4 or IPv6 address."""
    return is_ipv4(value) or is_ipv6(value)


def is_ip_version(value: str, version: int) -> bool:
    """Validate IP string with optional version (0 = any, 4 = IPv4, 6 = IPv6)."""
    if version == 0:
        return is_ip(value)
    if version == 4:
        return is_ipv4(value)
    if version == 6:
        return is_ipv6(value)
    return False


def is_ip_bytes(raw: bytes) -> bool:
    """Validate raw 4-byte IPv4 or 16-byte IPv6 bytes."""
    return len(raw) in (4, 16)


def is_ipv4_bytes(raw: bytes) -> bool:
    """Validate raw 4-byte IPv4 bytes."""
    return len(raw) == 4


def is_ipv6_bytes(raw: bytes) -> bool:
    """Validate raw 16-byte IPv6 bytes."""
    return len(raw) == 16


def is_ip_prefix_check(value: str, version: int, strict: bool) -> bool:
    """Implement protovalidate isIpPrefix(version, strict) semantics."""
    if not value or "%" in value:
        return False
    slash = value.find("/")
    if slash <= 0 or slash == len(value) - 1:
        return False
    addr_part = value[:slash]
    pfx_part = value[slash + 1 :]
    if len(pfx_part) > 3 or not pfx_part.isascii() or not pfx_part.isdigit():
        return False
    if len(pfx_part) > 1 and pfx_part[0] == "0":
        return False
    bits = int(pfx_part)

    if version in (0, 4):
        v4 = _parse_ipv4_int(addr_part)
        if v4 is not None:
            if bits > 32:
                return False
            return not (strict and bits < 32 and (v4 & ((1 << (32 - bits)) - 1)) != 0)
        if version == 4:
            return False

    if version in (0, 6):
        v6 = _parse_ipv6_int(addr_part)
        if v6 is not None:
            if bits > 128:
                return False
            return not (strict and bits < 128 and (v6 & ((1 << (128 - bits)) - 1)) != 0)

    return False


def is_ip_with_prefixlen(value: str) -> bool:
    """Validate IPv4 or IPv6 address with CIDR prefix length."""
    return is_ip_prefix_check(value, 0, False)


def is_ipv4_with_prefixlen(value: str) -> bool:
    """Validate IPv4 address with CIDR prefix length."""
    return is_ip_prefix_check(value, 4, False)


def is_ipv6_with_prefixlen(value: str) -> bool:
    """Validate IPv6 address with CIDR prefix length."""
    return is_ip_prefix_check(value, 6, False)


def is_ip_prefix(value: str) -> bool:
    """Validate canonical IPv4 or IPv6 network prefix (all host bits zero)."""
    return is_ip_prefix_check(value, 0, True)


def is_ipv4_prefix(value: str) -> bool:
    """Validate canonical IPv4 network prefix (all host bits zero)."""
    return is_ip_prefix_check(value, 4, True)


def is_ipv6_prefix(value: str) -> bool:
    """Validate canonical IPv6 network prefix (all host bits zero)."""
    return is_ip_prefix_check(value, 6, True)


def is_hostname(value: str) -> bool:
    """Validate RFC 1034 / protovalidate hostnames."""
    if not value:
        return False
    if value[-1] == ".":
        value = value[:-1]
    if not value or len(value) > 253:
        return False
    if _HOSTNAME_LABELS_RE.match(value) is None:
        return False
    dot = value.rfind(".")
    last_label = value[dot + 1 :] if dot >= 0 else value
    return not last_label.isdigit()


def is_address(value: str) -> bool:
    """Validate either a valid hostname or a valid IP address."""
    return is_ip(value) or is_hostname(value)


def _is_valid_port(port: str) -> bool:
    if not port or len(port) > 5 or not port.isascii() or not port.isdigit():
        return False
    if len(port) > 1 and port[0] == "0":
        return False
    return int(port) <= 65535


def is_host_and_port(value: str, port_required: bool) -> bool:
    """Validate host:port or optional host per protovalidate rules."""
    if not value:
        return False
    if value[0] == "[":
        close_idx = value.rfind("]")
        if close_idx < 0 or not is_ipv6(value[1:close_idx]):
            return False
        rest = value[close_idx + 1 :]
        if not rest:
            return not port_required
        if rest[0] != ":":
            return False
        return _is_valid_port(rest[1:])
    colon = value.rfind(":")
    if colon < 0:
        return not port_required and (is_hostname(value) or is_ipv4(value))
    host = value[:colon]
    port = value[colon + 1 :]
    return (is_hostname(host) or is_ipv4(host)) and _is_valid_port(port)


def is_email(value: str) -> bool:
    """Validate an email address per WHATWG HTML5 / protovalidate rules."""
    return bool(value) and _EMAIL_RE.match(value) is not None


def _has_valid_pct_hex(value: str, idx: int) -> bool:
    return idx + 2 < len(value) and value[idx + 1] in _HEX_DIGITS and value[idx + 2] in _HEX_DIGITS


def _validate_pct_encoded_utf8(value: str, allowed_raw: frozenset[str]) -> bool:
    buf = bytearray()
    idx = 0
    n = len(value)
    while idx < n:
        ch = value[idx]
        if ch == "%":
            if not _has_valid_pct_hex(value, idx):
                return False
            buf.append(int(value[idx + 1 : idx + 3], 16))
            idx += 3
        elif ch in allowed_raw:
            buf.append(ord(ch))
            idx += 1
        else:
            return False
    try:
        buf.decode("utf-8")
    except UnicodeDecodeError:
        return False
    return True


def _validate_pct_charset(value: str, allowed_raw: frozenset[str]) -> bool:
    idx = 0
    n = len(value)
    while idx < n:
        ch = value[idx]
        if ch == "%":
            if not _has_valid_pct_hex(value, idx):
                return False
            idx += 3
        elif ch in allowed_raw:
            idx += 1
        else:
            return False
    return True


def _is_valid_ipvfuture(value: str) -> bool:
    dot = value.find(".")
    if dot <= 1 or dot == len(value) - 1:
        return False
    for ch in value[1:dot]:
        if ch not in _HEX_DIGITS:
            return False
    return all(ch in _URI_USERINFO_RAW for ch in value[dot + 1 :])


def _is_valid_ip_literal(value: str) -> bool:
    if not value:
        return False
    if value[0] in ("v", "V"):
        return _is_valid_ipvfuture(value)
    pct = value.find("%")
    if pct >= 0:
        if not value[pct:].startswith("%25"):
            return False
        zone = value[pct + 3 :]
        if not zone or not _validate_pct_encoded_utf8(zone, _URI_UNRESERVED):
            return False
        value = value[:pct]
    return _parse_ipv6_int(value) is not None


def _is_valid_uri_authority(auth: str) -> bool:
    at = auth.find("@")
    if at >= 0:
        if not _validate_pct_charset(auth[:at], _URI_USERINFO_RAW):
            return False
        auth = auth[at + 1 :]
    if not auth:
        return True
    if auth[0] == "[":
        close_idx = auth.find("]")
        if close_idx < 0 or not _is_valid_ip_literal(auth[1:close_idx]):
            return False
        rem = auth[close_idx + 1 :]
        if not rem:
            return True
        if rem[0] != ":":
            return False
        port = rem[1:]
    else:
        colon = auth.rfind(":")
        if colon >= 0:
            host = auth[:colon]
            port = auth[colon + 1 :]
        else:
            host = auth
            port = ""
        if not _validate_pct_encoded_utf8(host, _URI_REG_NAME_RAW):
            return False
    return not port or _ASCII_DIGITS_RE.match(port) is not None


def _validate_uri_remainder(rest: str) -> bool:
    hash_idx = rest.find("#")
    if hash_idx >= 0:
        if not _validate_pct_charset(rest[hash_idx + 1 :], _URI_QUERY_FRAG_RAW):
            return False
        rest = rest[:hash_idx]
    qmark = rest.find("?")
    if qmark >= 0:
        if not _validate_pct_charset(rest[qmark + 1 :], _URI_QUERY_FRAG_RAW):
            return False
        rest = rest[:qmark]
    if rest.startswith("//"):
        rest = rest[2:]
        slash = rest.find("/")
        if slash >= 0:
            auth = rest[:slash]
            path = rest[slash:]
        else:
            auth = rest
            path = ""
        if not _is_valid_uri_authority(auth):
            return False
        return _validate_pct_charset(path, _URI_PATH_RAW)
    return _validate_pct_charset(rest, _URI_PATH_RAW)


def is_uri(value: str) -> bool:
    """Validate an RFC 3986 absolute URI."""
    if not value:
        return False
    colon = value.find(":")
    if colon <= 0 or _URI_SCHEME_RE.match(value[:colon]) is None:
        return False
    return _validate_uri_remainder(value[colon + 1 :])


def is_uri_ref(value: str) -> bool:
    """Validate an RFC 3986 URI reference (absolute URI or relative-ref)."""
    if not value:
        return True
    colon = value.find(":")
    if colon >= 0:
        has_prefix_colon = True
        for delim in ("/", "?", "#"):
            pos = value.find(delim)
            if 0 <= pos < colon:
                has_prefix_colon = False
                break
        if has_prefix_colon:
            if colon == 0 or _URI_SCHEME_RE.match(value[:colon]) is None:
                return False
            return _validate_uri_remainder(value[colon + 1 :])
    return _validate_uri_remainder(value)


def is_protobuf_fqn(value: str) -> bool:
    """Validate a protobuf fully qualified identifier without leading dot."""
    return bool(value) and _PROTO_IDENT_CHAIN_RE.match(value) is not None


def is_protobuf_dot_fqn(value: str) -> bool:
    """Validate a protobuf FQN with a required leading dot."""
    return len(value) >= 2 and value[0] == "." and _PROTO_IDENT_CHAIN_RE.match(value[1:]) is not None


def _has_no_nul_or_crlf(value: str) -> bool:
    return "\x00" not in value and "\r" not in value and "\n" not in value


def is_http_header_name(value: str, strict: bool = True) -> bool:
    """Validate HTTP header names (strict RFC 9110 tchar or non-strict no NUL/CR/LF)."""
    if not value:
        return False
    if not strict:
        return _has_no_nul_or_crlf(value)
    if value == ":":
        return False
    return _HTTP_HEADER_NAME_STRICT_RE.match(value) is not None


def is_http_header_value(value: str, strict: bool = True) -> bool:
    """Validate HTTP header values (strict RFC 9110 field-value or non-strict no NUL/CR/LF)."""
    if not strict:
        return _has_no_nul_or_crlf(value)
    for ch in value:
        code = ord(ch)
        if code != 0x09 and (code < 0x20 or code == 0x7F):
            return False
    return True


def is_finite(value: float) -> bool:
    """Report whether value is neither NaN nor +/-Inf."""
    return math.isfinite(value)


def is_nan(value: float) -> bool:
    """Report whether value is NaN."""
    return math.isnan(value)


def is_inf(value: float, sign: int = 0) -> bool:
    """Implement CEL isInf(sign) semantics (sign==0: any Inf, >0: +Inf, <0: -Inf)."""
    if not math.isinf(value):
        return False
    if sign > 0:
        return value > 0
    if sign < 0:
        return value < 0
    return True


def unique_items(items: Sequence[Any]) -> bool:
    """Check whether all elements in a sequence are unique (treating NaN as distinct from itself)."""
    count = len(items)
    if count <= 1:
        return True
    seen: set[Any] = set()
    for item in items:
        if isinstance(item, float) and math.isnan(item):
            continue
        if item in seen:
            return False
        seen.add(item)
    return True


def field_mask_matches_any(path: str, allowed: Sequence[str]) -> bool:
    """Implement protovalidate FieldMask in/not_in prefix matching."""
    for entry in allowed:
        if path == entry or (len(path) > len(entry) and path[len(entry)] == "." and path.startswith(entry)):
            return True
    return False


def field_mask_equal(left: Sequence[str], right: Sequence[str]) -> bool:
    """Compare two FieldMask path sequences element-for-element."""
    if len(left) != len(right):
        return False
    return all(a == b for a, b in zip(left, right, strict=True))


def ts_to_ns(ts: Any) -> int:
    """Convert a google.protobuf.Timestamp message into exact UTC epoch nanoseconds."""
    if ts is None:
        return 0
    return int(ts.seconds) * _NANOS_PER_SECOND + int(ts.nanos)


def dur_to_ns(dur: Any) -> int:
    """Convert a google.protobuf.Duration message into exact nanoseconds."""
    if dur is None:
        return 0
    return int(dur.seconds) * _NANOS_PER_SECOND + int(dur.nanos)


def bytes_regex_match(pattern: re.Pattern[str], raw: bytes, set_runtime_error: Callable[[str], bool]) -> bool | None:
    """Validate raw bytes as UTF-8 and match compiled regex; returns None if runtime error was set."""
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError:
        set_runtime_error("value must be valid UTF-8 to apply regexp")
        return None
    return pattern.search(text) is not None


def cel_float_div(left: float, right: float) -> float:
    """CEL IEEE-754 float division returning +/-Inf or NaN on division by zero."""
    if right == 0.0:
        if left == 0.0 or math.isnan(left):
            return math.nan
        sign = math.copysign(1.0, left) * math.copysign(1.0, right)
        return math.copysign(math.inf, sign)
    return left / right


def cel_div(left: int, right: int) -> int:
    """CEL integer division (truncates toward zero, raises ValidationRuntimeError on /0)."""
    if right == 0:
        raise ValidationRuntimeError("division by zero")
    quot = abs(left) // abs(right)
    return -quot if (left < 0) ^ (right < 0) else quot


def cel_mod(left: int, right: int) -> int:
    """CEL integer modulo (sign matches dividend, raises ValidationRuntimeError on %0)."""
    if right == 0:
        raise ValidationRuntimeError("modulo by zero")
    rem = abs(left) % abs(right)
    return -rem if left < 0 else rem


def cel_index(container: Any, key: Any) -> Any:
    """CEL list/map indexing raising ValidationRuntimeError on out-of-range or missing key."""
    try:
        return container[key]
    except (IndexError, KeyError, TypeError) as exc:
        raise ValidationRuntimeError(f"index error: {exc}") from exc


def cel_split(value: str, sep: str, limit: int | None = None) -> list[str]:
    """Implement CEL strings.split(sep[, limit])."""
    if limit is not None:
        if limit == 0:
            return []
        if limit == 1:
            return [value]
        if limit > 1:
            if not sep:
                chars = list(value)
                if len(chars) <= limit:
                    return chars
                return [*chars[: limit - 1], "".join(chars[limit - 1 :])]
            return value.split(sep, limit - 1)
    if not sep:
        return list(value)
    return value.split(sep)


def cel_replace(value: str, old: str, new: str, limit: int = -1) -> str:
    """Implement CEL strings.replace(old, new[, limit])."""
    if limit == 0:
        return value
    if limit < 0:
        return value.replace(old, new)
    return value.replace(old, new, limit)


def cel_lower_ascii(value: str) -> str:
    """Lowercase ASCII characters only (CEL strings.lowerAscii)."""
    return value.translate(_ASCII_LOWER_TRANS)


def cel_upper_ascii(value: str) -> str:
    """Uppercase ASCII characters only (CEL strings.upperAscii)."""
    return value.translate(_ASCII_UPPER_TRANS)


def cel_trim(value: str) -> str:
    """Trim leading and trailing Unicode whitespace (CEL strings.trim)."""
    return value.strip()


def cel_substring(value: str, start: int, end: int | None = None) -> str:
    """Implement CEL strings.substring(start[, end])."""
    length = len(value)
    if start < 0 or start > length:
        raise ValidationRuntimeError(f"substring start out of range: {start}")
    if end is None:
        return value[start:]
    if end < start or end > length:
        raise ValidationRuntimeError(f"substring end out of range: {end}")
    return value[start:end]


def cel_char_at(value: str, index: int) -> str:
    """Implement CEL strings.charAt(index)."""
    if index < 0 or index > len(value):
        raise ValidationRuntimeError(f"charAt index out of range: {index}")
    if index == len(value):
        return ""
    return value[index]


def cel_index_of(value: str, substr: str, offset: int = 0) -> int:
    """Implement CEL strings.indexOf(substr[, offset])."""
    if offset < 0 or offset > len(value):
        raise ValidationRuntimeError(f"indexOf offset out of range: {offset}")
    return value.find(substr, offset)


def cel_last_index_of(value: str, substr: str, offset: int | None = None) -> int:
    """Implement CEL strings.lastIndexOf(substr[, offset])."""
    if offset is None:
        return value.rfind(substr)
    if offset < 0 or offset > len(value):
        raise ValidationRuntimeError(f"lastIndexOf offset out of range: {offset}")
    return value.rfind(substr, 0, offset + len(substr))


def cel_join(items: Sequence[str], sep: str = "") -> str:
    """Implement CEL strings.join([sep])."""
    return sep.join(items)


def cel_reverse(value: str) -> str:
    """Implement CEL strings.reverse()."""
    return value[::-1]


def cel_format(fmt: str, args: Sequence[Any]) -> str:
    """Implement CEL strings.format('%s %d', [...]) formatting."""
    out: list[str] = []
    arg_idx = 0
    idx = 0
    length = len(fmt)
    while idx < length:
        ch = fmt[idx]
        if ch != "%" or idx + 1 >= length:
            out.append(ch)
            idx += 1
            continue
        idx += 1
        verb = fmt[idx]
        idx += 1
        if verb == "%":
            out.append("%")
            continue
        if arg_idx >= len(args):
            out.append("%")
            out.append(verb)
            continue
        val = args[arg_idx]
        arg_idx += 1
        if verb == "s":
            if isinstance(val, bool):
                out.append("true" if val else "false")
            elif isinstance(val, bytes):
                out.append(val.decode("utf-8", errors="replace"))
            else:
                out.append(str(val))
        elif verb == "d":
            out.append(f"{int(val):d}")
        elif verb == "f":
            out.append(f"{float(val):f}")
        elif verb == "x":
            if isinstance(val, bytes):
                out.append(val.hex())
            elif isinstance(val, str):
                out.append(val.encode("utf-8").hex())
            else:
                out.append(f"{int(val):x}")
        elif verb == "X":
            if isinstance(val, bytes):
                out.append(val.hex().upper())
            elif isinstance(val, str):
                out.append(val.encode("utf-8").hex().upper())
            else:
                out.append(f"{int(val):X}")
        else:
            out.append(str(val))
    return "".join(out)


def cel_string(val: Any) -> str:
    """Implement CEL string(val) conversion."""
    if isinstance(val, bool):
        return "true" if val else "false"
    if isinstance(val, bytes):
        try:
            return val.decode("utf-8")
        except UnicodeDecodeError as exc:
            raise ValidationRuntimeError("invalid UTF-8 in string() conversion") from exc
    return str(val)


def cel_bytes(val: Any) -> bytes:
    """Implement CEL bytes(val) conversion."""
    if isinstance(val, bytes):
        return val
    if isinstance(val, str):
        return val.encode("utf-8")
    return bytes(val)


def cel_bool(val: Any) -> bool:
    """Implement CEL bool(val) conversion."""
    if isinstance(val, bool):
        return val
    if isinstance(val, str):
        if val in ("1", "t", "T", "TRUE", "true", "True"):
            return True
        if val in ("0", "f", "F", "FALSE", "false", "False"):
            return False
        raise ValidationRuntimeError(f"cannot convert {val!r} to bool")
    return bool(val)


def cel_int(val: Any) -> int:
    """Implement CEL int(val) conversion."""
    if isinstance(val, bool):
        return 1 if val else 0
    if isinstance(val, float):
        if not math.isfinite(val):
            raise ValidationRuntimeError("cannot convert non-finite float to int")
        return int(val)
    return int(val)


def cel_uint(val: Any) -> int:
    """Implement CEL uint(val) conversion."""
    res = cel_int(val)
    if res < 0:
        raise ValidationRuntimeError("uint conversion range error")
    return res


def _ns_to_utc_datetime(ns: int) -> datetime:
    sec, rem_ns = divmod(ns, _NANOS_PER_SECOND)
    return _EPOCH_UTC + timedelta(seconds=sec, microseconds=rem_ns // 1000)


def cel_ts_unix(ns: int) -> int:
    """Convert nanosecond timestamp to Unix epoch seconds."""
    return ns // _NANOS_PER_SECOND


def cel_ts_year(ns: int) -> int:
    """Return UTC calendar year for nanosecond timestamp."""
    return _ns_to_utc_datetime(ns).year


def cel_ts_month(ns: int) -> int:
    """Return 0-indexed UTC month (0..11) per CEL getMonth()."""
    return _ns_to_utc_datetime(ns).month - 1


def cel_ts_date(ns: int) -> int:
    """Return 1-indexed UTC day of month (1..31) per CEL getDate()."""
    return _ns_to_utc_datetime(ns).day


def cel_ts_day_of_week(ns: int) -> int:
    """Return 0-indexed UTC day of week (0=Sunday..6=Saturday) per CEL getDayOfWeek()."""
    return (_ns_to_utc_datetime(ns).weekday() + 1) % 7


def cel_ts_hours(ns: int) -> int:
    """Return UTC hour (0..23) for nanosecond timestamp."""
    return _ns_to_utc_datetime(ns).hour


def cel_ts_minutes(ns: int) -> int:
    """Return UTC minute (0..59) for nanosecond timestamp."""
    return _ns_to_utc_datetime(ns).minute


def cel_ts_seconds(ns: int) -> int:
    """Return UTC second (0..59) for nanosecond timestamp."""
    return _ns_to_utc_datetime(ns).second


def cel_ts_milliseconds(ns: int) -> int:
    """Return millisecond component (0..999) for nanosecond timestamp."""
    return (ns % _NANOS_PER_SECOND) // _NANOS_PER_MILLISECOND


def cel_dur_hours(ns: int) -> int:
    """Return whole hours of a nanosecond duration (truncated toward zero)."""
    return cel_div(ns, _NANOS_PER_HOUR)


def cel_dur_minutes(ns: int) -> int:
    """Return whole minutes of a nanosecond duration (truncated toward zero)."""
    return cel_div(ns, _NANOS_PER_MINUTE)


def cel_dur_seconds(ns: int) -> int:
    """Return whole seconds of a nanosecond duration (truncated toward zero)."""
    return cel_div(ns, _NANOS_PER_SECOND)


def cel_dur_milliseconds(ns: int) -> int:
    """Return whole milliseconds of a nanosecond duration (truncated toward zero)."""
    return cel_div(ns, _NANOS_PER_MILLISECOND)
