use crate::error::ValidationRuntimeError;

const NANOS_PER_SECOND: i128 = 1_000_000_000;
const NANOS_PER_MILLISECOND: i128 = 1_000_000;
const NANOS_PER_MINUTE: i128 = 60_000_000_000;
const NANOS_PER_HOUR: i128 = 3_600_000_000_000;
const SECS_PER_DAY: i128 = 86_400;

/// Returns the number of Unicode scalar values (code points) in `s` (0 allocs).
#[inline]
pub fn utf8_len(s: &str) -> u64 {
    s.chars().count() as u64
}

/// Returns the UTF-8 encoded byte length of `s` (0 allocs).
#[inline(always)]
pub fn utf8_byte_len(s: &str) -> u64 {
    s.len() as u64
}

/// Reports whether `raw` consists entirely of valid UTF-8 byte sequences (0 allocs).
#[inline]
pub fn is_valid_utf8(raw: &[u8]) -> bool {
    ::core::str::from_utf8(raw).is_ok()
}

/// Validates a canonical 36-byte hyphenated UUID (`8-4-4-4-12` hex, 0 allocs).
#[inline]
pub fn is_uuid(s: &str) -> bool {
    let bytes = s.as_bytes();
    if bytes.len() != 36 {
        return false;
    }
    for (idx, &ch) in bytes.iter().enumerate() {
        match idx {
            8 | 13 | 18 | 23 => {
                if ch != b'-' {
                    return false;
                }
            }
            _ => {
                if !ch.is_ascii_hexdigit() {
                    return false;
                }
            }
        }
    }
    true
}

/// Validates a trimmed 32-char hexadecimal UUID without hyphens (0 allocs).
#[inline]
pub fn is_tuuid(s: &str) -> bool {
    let bytes = s.as_bytes();
    bytes.len() == 32 && bytes.iter().all(u8::is_ascii_hexdigit)
}

/// Validates a 16-byte raw binary UUID (0 allocs).
#[inline(always)]
pub fn is_uuid_bytes(raw: &[u8]) -> bool {
    raw.len() == 16
}

/// Validates a 26-char Crockford Base32 ULID with timestamp `<= 7ZZZZZZZZZ` (0 allocs).
#[inline]
pub fn is_ulid(s: &str) -> bool {
    let bytes = s.as_bytes();
    if bytes.len() != 26 {
        return false;
    }
    if !(b'0'..=b'7').contains(&bytes[0]) {
        return false;
    }
    bytes.iter().all(|&ch| is_crockford_base32(ch))
}

#[inline]
fn is_crockford_base32(ch: u8) -> bool {
    if ch.is_ascii_digit() {
        return true;
    }
    let upper = ch.to_ascii_uppercase();
    upper.is_ascii_uppercase() && !matches!(upper, b'I' | b'L' | b'O' | b'U')
}

#[inline]
fn hex_nibble(ch: u8) -> Option<u8> {
    match ch {
        b'0'..=b'9' => Some(ch - b'0'),
        b'a'..=b'f' => Some(ch - b'a' + 10),
        b'A'..=b'F' => Some(ch - b'A' + 10),
        _ => None,
    }
}

/// Parses strict dotted-quad IPv4 without leading zeros or zone IDs into a big-endian `u32`.
fn parse_ipv4(bytes: &[u8]) -> Option<u32> {
    if bytes.len() < 7 || bytes.len() > 15 {
        return None;
    }
    let mut addr = 0u32;
    let mut octets = 0u8;
    let mut idx = 0usize;
    let end = bytes.len();
    while idx < end {
        if octets == 4 {
            return None;
        }
        let digit_start = idx;
        let mut val = 0u32;
        while idx < end && bytes[idx] != b'.' {
            let ch = bytes[idx];
            if !ch.is_ascii_digit() {
                return None;
            }
            val = val * 10 + u32::from(ch - b'0');
            if val > 255 {
                return None;
            }
            idx += 1;
        }
        let digits = idx - digit_start;
        if digits == 0 || (digits > 1 && bytes[digit_start] == b'0') {
            return None;
        }
        addr = (addr << 8) | val;
        octets += 1;
        if idx < end {
            idx += 1;
            if idx == end {
                return None;
            }
        }
    }
    if octets == 4 { Some(addr) } else { None }
}

/// Parses IPv6 (optionally allowing `%zone`) into an unsigned 128-bit address without allocating.
fn parse_ipv6(bytes: &[u8], allow_zone: bool) -> Option<u128> {
    if bytes.is_empty() {
        return None;
    }
    let end = if let Some(pct) = bytes.iter().position(|&b| b == b'%') {
        if !allow_zone || pct == bytes.len() - 1 || bytes[pct + 1..].contains(&0) {
            return None;
        }
        pct
    } else {
        bytes.len()
    };
    if end < 2 {
        return None;
    }

    let mut groups = [0u16; 8];
    let mut group_len = 0usize;
    let mut ellipsis_pos: Option<usize> = None;
    let mut idx = 0usize;

    if bytes[0] == b':' {
        if bytes[1] != b':' {
            return None;
        }
        ellipsis_pos = Some(0);
        idx = 2;
        if idx == end {
            return Some(0);
        }
    }

    while idx < end {
        if group_len >= 8 {
            return None;
        }
        let group_start = idx;
        let mut val = 0u16;
        let mut digits = 0u8;
        let mut saw_dot = false;
        while idx < end {
            let ch = bytes[idx];
            if ch == b':' {
                break;
            }
            if ch == b'.' {
                saw_dot = true;
                break;
            }
            let nib = hex_nibble(ch)?;
            if digits == 4 {
                return None;
            }
            val = (val << 4) | u16::from(nib);
            digits += 1;
            idx += 1;
        }
        if saw_dot {
            if group_len > 6 {
                return None;
            }
            let v4 = parse_ipv4(&bytes[group_start..end])?;
            groups[group_len] = ((v4 >> 16) & 0xffff) as u16;
            groups[group_len + 1] = (v4 & 0xffff) as u16;
            group_len += 2;
            break;
        }
        if digits == 0 {
            return None;
        }
        groups[group_len] = val;
        group_len += 1;
        if idx == end {
            break;
        }
        idx += 1; // consume ':'
        if idx == end {
            return None;
        }
        if bytes[idx] == b':' {
            if ellipsis_pos.is_some() {
                return None;
            }
            ellipsis_pos = Some(group_len);
            idx += 1;
            if idx == end {
                break;
            }
            if bytes[idx] == b':' {
                return None;
            }
        }
    }

    match ellipsis_pos {
        None => {
            if group_len != 8 {
                return None;
            }
        }
        Some(_) => {
            if group_len >= 8 {
                return None;
            }
        }
    }

    let mut out = 0u128;
    let zeros = 8 - group_len;
    for (pos, &grp) in groups.iter().take(group_len).enumerate() {
        if ellipsis_pos == Some(pos) {
            out <<= zeros * 16;
        }
        out = (out << 16) | u128::from(grp);
    }
    if ellipsis_pos == Some(group_len) {
        out <<= zeros * 16;
    }
    Some(out)
}

/// Validates an IPv4 or IPv6 address (0 allocs).
#[inline]
pub fn is_ip(s: &str) -> bool {
    is_ipv4(s) || is_ipv6(s)
}

/// Validates a dotted-quad IPv4 address without leading zeros or zone IDs (0 allocs).
#[inline]
pub fn is_ipv4(s: &str) -> bool {
    parse_ipv4(s.as_bytes()).is_some()
}

/// Validates an IPv6 address (allowing standard forms and non-empty non-NUL zone IDs, 0 allocs).
#[inline]
pub fn is_ipv6(s: &str) -> bool {
    parse_ipv6(s.as_bytes(), true).is_some()
}

/// Validates an IP string with optional version (`0` = any, `4` = IPv4, `6` = IPv6).
#[inline]
pub fn is_ip_version(s: &str, ver: i64) -> bool {
    match ver {
        0 => is_ip(s),
        4 => is_ipv4(s),
        6 => is_ipv6(s),
        _ => false,
    }
}

/// Validates raw 4-byte or 16-byte IP slices (0 allocs).
#[inline(always)]
pub fn is_ip_bytes(raw: &[u8]) -> bool {
    raw.len() == 4 || raw.len() == 16
}

/// Validates raw 4-byte IPv4 slices (0 allocs).
#[inline(always)]
pub fn is_ipv4_bytes(raw: &[u8]) -> bool {
    raw.len() == 4
}

/// Validates raw 16-byte IPv6 slices (0 allocs).
#[inline(always)]
pub fn is_ipv6_bytes(raw: &[u8]) -> bool {
    raw.len() == 16
}

/// Validates an IP address with CIDR prefix length (host bits may be non-zero).
#[inline]
pub fn is_ip_with_prefixlen(s: &str) -> bool {
    is_ip_prefix_check(s, 0, false)
}

/// Validates an IPv4 address with CIDR prefix length.
#[inline]
pub fn is_ipv4_with_prefixlen(s: &str) -> bool {
    is_ip_prefix_check(s, 4, false)
}

/// Validates an IPv6 address with CIDR prefix length.
#[inline]
pub fn is_ipv6_with_prefixlen(s: &str) -> bool {
    is_ip_prefix_check(s, 6, false)
}

/// Validates a canonical IP network prefix (all host bits must be zero).
#[inline]
pub fn is_ip_prefix(s: &str) -> bool {
    is_ip_prefix_check(s, 0, true)
}

/// Validates a canonical IPv4 network prefix.
#[inline]
pub fn is_ipv4_prefix(s: &str) -> bool {
    is_ip_prefix_check(s, 4, true)
}

/// Validates a canonical IPv6 network prefix.
#[inline]
pub fn is_ipv6_prefix(s: &str) -> bool {
    is_ip_prefix_check(s, 6, true)
}

/// Implements protovalidate's `isIpPrefix(version, strict)` semantics (0 allocs).
pub fn is_ip_prefix_check(s: &str, ver: i64, strict: bool) -> bool {
    let bytes = s.as_bytes();
    if bytes.contains(&b'%') {
        return false;
    }
    let Some(slash) = bytes.iter().position(|&b| b == b'/') else {
        return false;
    };
    if slash == 0 || slash == bytes.len() - 1 {
        return false;
    }
    let Some(pfx_len) = parse_prefix_len(&bytes[slash + 1..]) else {
        return false;
    };
    if !matches!(ver, 0 | 4 | 6) {
        return false;
    }
    let ip_bytes = &bytes[..slash];
    if ver == 0 || ver == 4 {
        if let Some(v4) = parse_ipv4(ip_bytes) {
            if pfx_len > 32 {
                return false;
            }
            if !strict || pfx_len == 32 {
                return true;
            }
            if pfx_len == 0 {
                return v4 == 0;
            }
            let host_mask = u32::MAX >> pfx_len;
            return (v4 & host_mask) == 0;
        }
        if ver == 4 {
            return false;
        }
    }
    let Some(v6) = parse_ipv6(ip_bytes, false) else {
        return false;
    };
    if pfx_len > 128 {
        return false;
    }
    if !strict || pfx_len == 128 {
        return true;
    }
    if pfx_len == 0 {
        return v6 == 0;
    }
    let host_mask = (1u128 << (128 - pfx_len)) - 1;
    (v6 & host_mask) == 0
}

fn parse_prefix_len(bytes: &[u8]) -> Option<u32> {
    if bytes.is_empty() || bytes.len() > 3 {
        return None;
    }
    if bytes.len() > 1 && bytes[0] == b'0' {
        return None;
    }
    let mut val = 0u32;
    for &ch in bytes {
        if !ch.is_ascii_digit() {
            return None;
        }
        val = val * 10 + u32::from(ch - b'0');
    }
    Some(val)
}

/// Validates RFC 1034 / protovalidate hostnames (0 allocs).
pub fn is_hostname(s: &str) -> bool {
    let mut bytes = s.as_bytes();
    if bytes.is_empty() {
        return false;
    }
    if bytes[bytes.len() - 1] == b'.' {
        bytes = &bytes[..bytes.len() - 1];
    }
    if bytes.is_empty() || bytes.len() > 253 {
        return false;
    }
    validate_domain_labels(bytes, true)
}

fn validate_domain_labels(bytes: &[u8], reject_all_digits_last: bool) -> bool {
    let mut all_digits_last = true;
    let mut label_len = 0usize;
    for (idx, &ch) in bytes.iter().enumerate() {
        if ch == b'.' {
            if label_len == 0 || label_len > 63 || bytes[idx - 1] == b'-' {
                return false;
            }
            label_len = 0;
            all_digits_last = true;
            continue;
        }
        if label_len == 0 && ch == b'-' {
            return false;
        }
        if !(ch.is_ascii_alphanumeric() || ch == b'-') {
            return false;
        }
        if !ch.is_ascii_digit() {
            all_digits_last = false;
        }
        label_len += 1;
    }
    if label_len == 0 || label_len > 63 || bytes[bytes.len() - 1] == b'-' {
        return false;
    }
    !reject_all_digits_last || !all_digits_last
}

/// Validates either a valid hostname or a valid IP address (0 allocs).
#[inline]
pub fn is_address(s: &str) -> bool {
    is_ip(s) || is_hostname(s)
}

/// Validates `host:port` or `host` (when `port_required` is false) per protovalidate (0 allocs).
pub fn is_host_and_port(s: &str, port_required: bool) -> bool {
    let bytes = s.as_bytes();
    if bytes.is_empty() {
        return false;
    }
    if bytes[0] == b'[' {
        let Some(close_idx) = bytes.iter().rposition(|&b| b == b']') else {
            return false;
        };
        if parse_ipv6(&bytes[1..close_idx], true).is_none() {
            return false;
        }
        let rest = &bytes[close_idx + 1..];
        if rest.is_empty() {
            return !port_required;
        }
        if rest[0] != b':' {
            return false;
        }
        return is_valid_port_number(&rest[1..]);
    }
    let Some(colon) = bytes.iter().rposition(|&b| b == b':') else {
        return !port_required && (is_hostname(s) || is_ipv4(s));
    };
    let host = &s[..colon];
    (is_hostname(host) || is_ipv4(host)) && is_valid_port_number(&bytes[colon + 1..])
}

fn is_valid_port_number(bytes: &[u8]) -> bool {
    if bytes.is_empty() || bytes.len() > 5 {
        return false;
    }
    if bytes.len() > 1 && bytes[0] == b'0' {
        return false;
    }
    let mut val = 0u32;
    for &ch in bytes {
        if !ch.is_ascii_digit() {
            return false;
        }
        val = val * 10 + u32::from(ch - b'0');
    }
    val <= 65535
}

/// Validates an email address per WHATWG HTML5 / protovalidate rules (0 allocs).
pub fn is_email(s: &str) -> bool {
    let bytes = s.as_bytes();
    if bytes.is_empty() {
        return false;
    }
    let Some(at) = bytes.iter().position(|&b| b == b'@') else {
        return false;
    };
    if at == 0 || at == bytes.len() - 1 || bytes[at + 1..].contains(&b'@') {
        return false;
    }
    if !bytes[..at]
        .iter()
        .all(|&ch| ch == b'.' || is_email_atext(ch))
    {
        return false;
    }
    let domain = &bytes[at + 1..];
    if domain.is_empty() || domain[domain.len() - 1] == b'.' {
        return false;
    }
    validate_domain_labels(domain, false)
}

#[inline]
fn is_email_atext(ch: u8) -> bool {
    ch.is_ascii_alphanumeric()
        || matches!(
            ch,
            b'!' | b'#'
                | b'$'
                | b'%'
                | b'&'
                | b'\''
                | b'*'
                | b'+'
                | b'-'
                | b'/'
                | b'='
                | b'?'
                | b'^'
                | b'_'
                | b'`'
                | b'{'
                | b'|'
                | b'}'
                | b'~'
        )
}

/// Validates an RFC 3986 absolute URI (0 allocs).
pub fn is_uri(s: &str) -> bool {
    let bytes = s.as_bytes();
    if bytes.is_empty() {
        return false;
    }
    let Some(colon) = bytes.iter().position(|&b| b == b':') else {
        return false;
    };
    if colon == 0 || !is_uri_scheme(&bytes[..colon]) {
        return false;
    }
    validate_uri_remainder(&bytes[colon + 1..])
}

/// Validates an RFC 3986 URI reference (absolute URI or relative reference, 0 allocs).
pub fn is_uri_ref(s: &str) -> bool {
    let bytes = s.as_bytes();
    if bytes.is_empty() {
        return true;
    }
    if let Some(colon) = leading_scheme_colon(bytes) {
        if colon == 0 || !is_uri_scheme(&bytes[..colon]) {
            return false;
        }
        return validate_uri_remainder(&bytes[colon + 1..]);
    }
    validate_uri_remainder(bytes)
}

fn leading_scheme_colon(bytes: &[u8]) -> Option<usize> {
    let colon = bytes.iter().position(|&b| b == b':')?;
    for &ch in &bytes[..colon] {
        if matches!(ch, b'/' | b'?' | b'#') {
            return None;
        }
    }
    Some(colon)
}

fn is_uri_scheme(bytes: &[u8]) -> bool {
    if bytes.is_empty() || !bytes[0].is_ascii_alphabetic() {
        return false;
    }
    bytes[1..]
        .iter()
        .all(|&ch| ch.is_ascii_alphanumeric() || matches!(ch, b'+' | b'-' | b'.'))
}

fn validate_uri_remainder(mut rest: &[u8]) -> bool {
    if let Some(hash) = rest.iter().position(|&b| b == b'#') {
        if !is_valid_query_or_frag(&rest[hash + 1..]) {
            return false;
        }
        rest = &rest[..hash];
    }
    if let Some(qmark) = rest.iter().position(|&b| b == b'?') {
        if !is_valid_query_or_frag(&rest[qmark + 1..]) {
            return false;
        }
        rest = &rest[..qmark];
    }
    if let Some(after) = rest.strip_prefix(b"//") {
        let (auth, path) = match after.iter().position(|&b| b == b'/') {
            Some(pos) => (&after[..pos], &after[pos..]),
            None => (after, &[][..]),
        };
        if !is_valid_uri_authority(auth) {
            return false;
        }
        return is_valid_uri_path(path);
    }
    is_valid_uri_path(rest)
}

fn is_valid_uri_authority(mut auth: &[u8]) -> bool {
    if let Some(at) = auth.iter().position(|&b| b == b'@') {
        if !is_valid_user_info(&auth[..at]) {
            return false;
        }
        auth = &auth[at + 1..];
    }
    if auth.is_empty() {
        return true;
    }
    if auth[0] == b'[' {
        let Some(close_idx) = auth.iter().position(|&b| b == b']') else {
            return false;
        };
        if !is_valid_ip_literal(&auth[1..close_idx]) {
            return false;
        }
        let rem = &auth[close_idx + 1..];
        if rem.is_empty() {
            return true;
        }
        if rem[0] != b':' {
            return false;
        }
        return rem[1..].iter().all(u8::is_ascii_digit);
    }
    let (host, port) = match auth.iter().rposition(|&b| b == b':') {
        Some(colon) => (&auth[..colon], &auth[colon + 1..]),
        None => (auth, &[][..]),
    };
    validate_pct_encoded_utf8(host, is_reg_name_char) && port.iter().all(u8::is_ascii_digit)
}

fn is_valid_ip_literal(mut bytes: &[u8]) -> bool {
    if bytes.is_empty() {
        return false;
    }
    if matches!(bytes[0], b'v' | b'V') {
        return is_valid_ipv_future(bytes);
    }
    if let Some(pct) = bytes.iter().position(|&b| b == b'%') {
        if !bytes[pct..].starts_with(b"%25") {
            return false;
        }
        let zone = &bytes[pct + 3..];
        if zone.is_empty() || !validate_pct_encoded_utf8(zone, is_uri_unreserved) {
            return false;
        }
        bytes = &bytes[..pct];
    }
    parse_ipv6(bytes, false).is_some()
}

fn is_valid_ipv_future(bytes: &[u8]) -> bool {
    let Some(dot) = bytes.iter().position(|&b| b == b'.') else {
        return false;
    };
    if dot <= 1 || dot == bytes.len() - 1 {
        return false;
    }
    if !bytes[1..dot].iter().all(u8::is_ascii_hexdigit) {
        return false;
    }
    bytes[dot + 1..]
        .iter()
        .all(|&ch| is_uri_unreserved(ch) || is_uri_sub_delim(ch) || ch == b':')
}

fn is_valid_user_info(bytes: &[u8]) -> bool {
    let mut idx = 0usize;
    while idx < bytes.len() {
        let ch = bytes[idx];
        if ch == b'%' {
            if !has_valid_pct_hex(bytes, idx) {
                return false;
            }
            idx += 3;
            continue;
        }
        if !is_uri_unreserved(ch) && !is_uri_sub_delim(ch) && ch != b':' {
            return false;
        }
        idx += 1;
    }
    true
}

fn validate_pct_encoded_utf8(bytes: &[u8], allow_raw: fn(u8) -> bool) -> bool {
    let mut utf8_buf = [0u8; 4];
    let mut utf8_len = 0usize;
    let mut idx = 0usize;
    while idx < bytes.len() {
        let ch = bytes[idx];
        let decoded = if ch == b'%' {
            let Some(val) = decode_pct_byte(bytes, idx) else {
                return false;
            };
            idx += 3;
            val
        } else if allow_raw(ch) {
            idx += 1;
            ch
        } else {
            return false;
        };
        if !feed_utf8_byte(&mut utf8_buf, &mut utf8_len, decoded) {
            return false;
        }
    }
    utf8_len == 0
}

fn has_valid_pct_hex(bytes: &[u8], idx: usize) -> bool {
    idx + 2 < bytes.len()
        && bytes[idx + 1].is_ascii_hexdigit()
        && bytes[idx + 2].is_ascii_hexdigit()
}

fn decode_pct_byte(bytes: &[u8], idx: usize) -> Option<u8> {
    if idx + 2 >= bytes.len() {
        return None;
    }
    let hi = hex_nibble(bytes[idx + 1])?;
    let lo = hex_nibble(bytes[idx + 2])?;
    Some((hi << 4) | lo)
}

fn feed_utf8_byte(buf: &mut [u8; 4], count: &mut usize, raw: u8) -> bool {
    if *count == 0 {
        if raw < 0x80 {
            return true;
        }
        if !(0xC2..=0xF4).contains(&raw) {
            return false;
        }
        buf[0] = raw;
        *count = 1;
        return true;
    }
    if raw & 0xC0 != 0x80 {
        return false;
    }
    buf[*count] = raw;
    *count += 1;
    let want = if buf[0] < 0xE0 {
        2
    } else if buf[0] < 0xF0 {
        3
    } else {
        4
    };
    if *count < want {
        return true;
    }
    let ok = ::core::str::from_utf8(&buf[..want]).is_ok();
    *count = 0;
    ok
}

fn is_valid_uri_path(bytes: &[u8]) -> bool {
    let mut idx = 0usize;
    while idx < bytes.len() {
        let ch = bytes[idx];
        if ch == b'%' {
            if !has_valid_pct_hex(bytes, idx) {
                return false;
            }
            idx += 3;
            continue;
        }
        if !is_uri_pchar(ch) && ch != b'/' {
            return false;
        }
        idx += 1;
    }
    true
}

fn is_valid_query_or_frag(bytes: &[u8]) -> bool {
    let mut idx = 0usize;
    while idx < bytes.len() {
        let ch = bytes[idx];
        if ch == b'%' {
            if !has_valid_pct_hex(bytes, idx) {
                return false;
            }
            idx += 3;
            continue;
        }
        if !is_uri_pchar(ch) && ch != b'/' && ch != b'?' {
            return false;
        }
        idx += 1;
    }
    true
}

#[inline]
fn is_uri_pchar(ch: u8) -> bool {
    is_uri_unreserved(ch) || is_uri_sub_delim(ch) || ch == b':' || ch == b'@'
}

#[inline]
fn is_reg_name_char(ch: u8) -> bool {
    is_uri_unreserved(ch) || is_uri_sub_delim(ch)
}

#[inline]
fn is_uri_unreserved(ch: u8) -> bool {
    ch.is_ascii_alphanumeric() || matches!(ch, b'-' | b'.' | b'_' | b'~')
}

#[inline]
fn is_uri_sub_delim(ch: u8) -> bool {
    matches!(
        ch,
        b'!' | b'$' | b'&' | b'\'' | b'(' | b')' | b'*' | b'+' | b',' | b';' | b'='
    )
}

/// Validates a protobuf fully qualified identifier without leading dot (0 allocs).
pub fn is_protobuf_fqn(s: &str) -> bool {
    let bytes = s.as_bytes();
    if bytes.is_empty() || bytes[0] == b'.' || bytes[bytes.len() - 1] == b'.' {
        return false;
    }
    is_proto_ident_chain(bytes)
}

/// Validates a protobuf FQN with a required leading dot (0 allocs).
pub fn is_protobuf_dot_fqn(s: &str) -> bool {
    let bytes = s.as_bytes();
    if bytes.len() < 2 || bytes[0] != b'.' || bytes[bytes.len() - 1] == b'.' {
        return false;
    }
    is_proto_ident_chain(&bytes[1..])
}

fn is_proto_ident_chain(bytes: &[u8]) -> bool {
    let mut at_start = true;
    for &ch in bytes {
        if ch == b'.' {
            if at_start {
                return false;
            }
            at_start = true;
            continue;
        }
        if !(ch.is_ascii_alphabetic() || ch == b'_' || (!at_start && ch.is_ascii_digit())) {
            return false;
        }
        at_start = false;
    }
    !at_start
}

/// Validates HTTP header names (strict RFC 9110 `tchar` or non-strict no NUL/CR/LF, 0 allocs).
pub fn is_http_header_name(s: &str, strict: bool) -> bool {
    let bytes = s.as_bytes();
    if bytes.is_empty() {
        return false;
    }
    if !strict {
        return has_no_nul_or_crlf(bytes);
    }
    let start = if bytes[0] == b':' {
        if bytes.len() == 1 {
            return false;
        }
        1
    } else {
        0
    };
    bytes[start..].iter().all(|&ch| is_http_tchar(ch))
}

/// Validates HTTP header field values (strict RFC 9110 or non-strict no NUL/CR/LF, 0 allocs).
pub fn is_http_header_value(s: &str, strict: bool) -> bool {
    let bytes = s.as_bytes();
    if !strict {
        return has_no_nul_or_crlf(bytes);
    }
    bytes
        .iter()
        .all(|&ch| ch == b'\t' || (ch >= 0x20 && ch != 0x7f))
}

#[inline]
fn has_no_nul_or_crlf(bytes: &[u8]) -> bool {
    bytes.iter().all(|&ch| !matches!(ch, 0x00 | b'\r' | b'\n'))
}

#[inline]
fn is_http_tchar(ch: u8) -> bool {
    ch.is_ascii_alphanumeric()
        || matches!(
            ch,
            b'!' | b'#'
                | b'$'
                | b'%'
                | b'&'
                | b'\''
                | b'*'
                | b'+'
                | b'-'
                | b'.'
                | b'^'
                | b'_'
                | b'`'
                | b'|'
                | b'~'
        )
}

/// Reports whether an `f32` is finite (neither NaN nor +/-Inf).
#[inline(always)]
pub fn is_finite_f32(val: f32) -> bool {
    val.is_finite()
}

/// Reports whether an `f64` is finite (neither NaN nor +/-Inf).
#[inline(always)]
pub fn is_finite_f64(val: f64) -> bool {
    val.is_finite()
}

/// Implements CEL `isInf(sign)` semantics (`0`: any Inf, `>0`: +Inf, `<0`: -Inf).
#[inline]
pub fn is_inf_f64(val: f64, sign: i64) -> bool {
    if sign > 0 {
        val.is_infinite() && val.is_sign_positive()
    } else if sign < 0 {
        val.is_infinite() && val.is_sign_negative()
    } else {
        val.is_infinite()
    }
}

/// Reports whether `haystack` contains `needle` as a contiguous byte subsequence (0 allocs).
#[inline]
pub fn bytes_contains(haystack: &[u8], needle: &[u8]) -> bool {
    if needle.is_empty() {
        return true;
    }
    haystack.windows(needle.len()).any(|w| w == needle)
}

/// Checks uniqueness of hashable items (0 allocs for `<= 16` items).
#[inline]
pub fn unique_hash<T: Eq + ::core::hash::Hash>(items: &[T]) -> bool {
    let count = items.len();
    if count <= 1 {
        return true;
    }
    if count <= 16 {
        for i in 0..count {
            let left = &items[i];
            for right in &items[i + 1..] {
                if left == right {
                    return false;
                }
            }
        }
        return true;
    }
    let mut seen = ::std::collections::HashSet::with_capacity(count);
    for item in items {
        if !seen.insert(item) {
            return false;
        }
    }
    true
}

/// Checks uniqueness of `f32` values (0 allocs for `<= 16` items; IEEE-754 `NaN != NaN`, `-0.0 == 0.0`).
#[inline]
pub fn unique_f32(items: &[f32]) -> bool {
    let count = items.len();
    if count <= 1 {
        return true;
    }
    if count <= 16 {
        for i in 0..count {
            let left = items[i];
            for &right in &items[i + 1..] {
                if left == right {
                    return false;
                }
            }
        }
        return true;
    }
    let mut seen = ::std::collections::HashSet::with_capacity(count);
    for &item in items {
        if item.is_nan() {
            continue;
        }
        let bits = if item == 0.0 { 0.0f32 } else { item }.to_bits();
        if !seen.insert(bits) {
            return false;
        }
    }
    true
}

/// Checks uniqueness of `f64` values (0 allocs for `<= 16` items; IEEE-754 `NaN != NaN`, `-0.0 == 0.0`).
#[inline]
pub fn unique_f64(items: &[f64]) -> bool {
    let count = items.len();
    if count <= 1 {
        return true;
    }
    if count <= 16 {
        for i in 0..count {
            let left = items[i];
            for &right in &items[i + 1..] {
                if left == right {
                    return false;
                }
            }
        }
        return true;
    }
    let mut seen = ::std::collections::HashSet::with_capacity(count);
    for &item in items {
        if item.is_nan() {
            continue;
        }
        let bits = if item == 0.0 { 0.0f64 } else { item }.to_bits();
        if !seen.insert(bits) {
            return false;
        }
    }
    true
}

/// Checks uniqueness of byte-slice items (`Vec<u8>` or `bytes::Bytes`, 0 allocs for `<= 16` items).
#[inline]
pub fn unique_bytes<T: AsRef<[u8]>>(items: &[T]) -> bool {
    let count = items.len();
    if count <= 1 {
        return true;
    }
    if count <= 16 {
        for i in 0..count {
            let left = items[i].as_ref();
            for right in &items[i + 1..] {
                if left == right.as_ref() {
                    return false;
                }
            }
        }
        return true;
    }
    let mut seen = ::std::collections::HashSet::with_capacity(count);
    for item in items {
        if !seen.insert(item.as_ref()) {
            return false;
        }
    }
    true
}

/// Converts a `prost_types::Timestamp` to exact signed UTC epoch nanoseconds.
#[inline(always)]
pub fn timestamp_to_nanos(ts: &prost_types::Timestamp) -> i128 {
    i128::from(ts.seconds) * NANOS_PER_SECOND + i128::from(ts.nanos)
}

/// Converts a `prost_types::Duration` to exact signed nanoseconds.
#[inline(always)]
pub fn duration_to_nanos(dur: &prost_types::Duration) -> i128 {
    i128::from(dur.seconds) * NANOS_PER_SECOND + i128::from(dur.nanos)
}

/// Implements protovalidate's `FieldMask` `in` / `not_in` prefix matching (0 allocs).
#[inline]
pub fn field_mask_matches_any(path: &str, list: &[&str]) -> bool {
    for &entry in list {
        if path == entry
            || (path.len() > entry.len()
                && path.as_bytes()[entry.len()] == b'.'
                && path.starts_with(entry))
        {
            return true;
        }
    }
    false
}

/// Compares a `FieldMask.paths` slice element-for-element against expected static paths (0 allocs).
#[inline]
pub fn field_mask_equal(left: &[String], right: &[&str]) -> bool {
    if left.len() != right.len() {
        return false;
    }
    left.iter()
        .zip(right.iter())
        .all(|(lhs, &rhs)| lhs.as_str() == rhs)
}

/// Decomposes UTC epoch nanoseconds into `(year, month_0_based, day_1_based, dow_sun0, hour, min, sec, ms)`.
#[inline]
fn civil_from_nanos(nanos: i128) -> (i64, i64, i64, i64, i64, i64, i64, i64) {
    let secs = nanos.div_euclid(NANOS_PER_SECOND);
    let rem_nanos = nanos.rem_euclid(NANOS_PER_SECOND);
    let days = secs.div_euclid(SECS_PER_DAY);
    let day_secs = secs.rem_euclid(SECS_PER_DAY);

    let z = days + 719_468;
    let era = z.div_euclid(146_097);
    let doe = (z - era * 146_097) as u64;
    let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
    let y = i128::from(yoe) + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let day = (doy - (153 * mp + 2) / 5 + 1) as i64;
    let month_1 = if mp < 10 { mp + 3 } else { mp - 9 };
    let year = (y + i128::from(month_1 <= 2)) as i64;
    let month_0 = (month_1 - 1) as i64;
    let dow = (days + 4).rem_euclid(7) as i64;

    let hour = (day_secs / 3_600) as i64;
    let min = ((day_secs % 3_600) / 60) as i64;
    let sec = (day_secs % 60) as i64;
    let ms = (rem_nanos / NANOS_PER_MILLISECOND) as i64;

    (year, month_0, day, dow, hour, min, sec, ms)
}

/// Returns the UTC full year for a nanosecond timestamp (CEL `getFullYear()`).
#[inline]
pub fn ts_full_year(nanos: i128) -> i64 {
    civil_from_nanos(nanos).0
}

/// Returns the 0-based UTC month (`0..=11`) for a nanosecond timestamp (CEL `getMonth()`).
#[inline]
pub fn ts_month(nanos: i128) -> i64 {
    civil_from_nanos(nanos).1
}

/// Returns the 1-based UTC day of month (`1..=31`) for a nanosecond timestamp (CEL `getDate()`).
#[inline]
pub fn ts_date(nanos: i128) -> i64 {
    civil_from_nanos(nanos).2
}

/// Returns the UTC day of week (`0 = Sunday .. 6 = Saturday`) for a nanosecond timestamp.
#[inline]
pub fn ts_day_of_week(nanos: i128) -> i64 {
    civil_from_nanos(nanos).3
}

/// Returns the UTC hour (`0..=23`) for a nanosecond timestamp (CEL `getHours()`).
#[inline]
pub fn ts_hours(nanos: i128) -> i64 {
    civil_from_nanos(nanos).4
}

/// Returns the UTC minute (`0..=59`) for a nanosecond timestamp (CEL `getMinutes()`).
#[inline]
pub fn ts_minutes(nanos: i128) -> i64 {
    civil_from_nanos(nanos).5
}

/// Returns the UTC second (`0..=59`) for a nanosecond timestamp (CEL `getSeconds()`).
#[inline]
pub fn ts_seconds(nanos: i128) -> i64 {
    civil_from_nanos(nanos).6
}

/// Returns the UTC millisecond (`0..=999`) for a nanosecond timestamp (CEL `getMilliseconds()`).
#[inline]
pub fn ts_milliseconds(nanos: i128) -> i64 {
    civil_from_nanos(nanos).7
}

/// Returns floor Unix seconds for a nanosecond timestamp (CEL `int(ts)`).
#[inline]
pub fn ts_unix_seconds(nanos: i128) -> i64 {
    nanos.div_euclid(NANOS_PER_SECOND) as i64
}

/// Returns whole hours for a nanosecond duration (CEL `dur.getHours()`).
#[inline]
pub fn dur_hours(nanos: i128) -> i64 {
    (nanos / NANOS_PER_HOUR) as i64
}

/// Returns whole minutes for a nanosecond duration (CEL `dur.getMinutes()`).
#[inline]
pub fn dur_minutes(nanos: i128) -> i64 {
    (nanos / NANOS_PER_MINUTE) as i64
}

/// Returns whole seconds for a nanosecond duration (CEL `dur.getSeconds()`).
#[inline]
pub fn dur_seconds(nanos: i128) -> i64 {
    (nanos / NANOS_PER_SECOND) as i64
}

/// Returns whole milliseconds for a nanosecond duration (CEL `dur.getMilliseconds()`).
#[inline]
pub fn dur_milliseconds(nanos: i128) -> i64 {
    (nanos / NANOS_PER_MILLISECOND) as i64
}

/// Checked signed 64-bit integer division for CEL expressions.
#[inline]
pub fn cel_div_i64(lhs: i64, rhs: i64) -> Result<i64, ValidationRuntimeError> {
    if rhs == 0 {
        return Err(ValidationRuntimeError::new("division by zero"));
    }
    lhs.checked_div(rhs)
        .ok_or_else(|| ValidationRuntimeError::new("int64 overflow"))
}

/// Checked signed 64-bit integer modulo for CEL expressions.
#[inline]
pub fn cel_rem_i64(lhs: i64, rhs: i64) -> Result<i64, ValidationRuntimeError> {
    if rhs == 0 {
        return Err(ValidationRuntimeError::new("modulo by zero"));
    }
    lhs.checked_rem(rhs)
        .ok_or_else(|| ValidationRuntimeError::new("int64 overflow"))
}

/// Checked unsigned 64-bit integer division for CEL expressions.
#[inline]
pub fn cel_div_u64(lhs: u64, rhs: u64) -> Result<u64, ValidationRuntimeError> {
    if rhs == 0 {
        return Err(ValidationRuntimeError::new("division by zero"));
    }
    Ok(lhs / rhs)
}

/// Checked unsigned 64-bit integer modulo for CEL expressions.
#[inline]
pub fn cel_rem_u64(lhs: u64, rhs: u64) -> Result<u64, ValidationRuntimeError> {
    if rhs == 0 {
        return Err(ValidationRuntimeError::new("modulo by zero"));
    }
    Ok(lhs % rhs)
}

/// Checked list indexing for CEL expressions (`list[idx]`).
#[inline]
pub fn cel_index_slice<T>(slice: &[T], idx: i64) -> Result<&T, ValidationRuntimeError> {
    if idx < 0 {
        return Err(ValidationRuntimeError::new("index out of range"));
    }
    let pos = usize::try_from(idx)
        .map_err(|_| ValidationRuntimeError::new("index out of range"))?;
    slice
        .get(pos)
        .ok_or_else(|| ValidationRuntimeError::new("index out of range"))
}

/// Trait abstracting `HashMap` and `BTreeMap` key lookups for generated CEL code.
pub trait CelMapLookup<K: ?Sized> {
    /// Map value type.
    type Value;
    /// Looks up `key` in the map.
    fn cel_get(&self, key: &K) -> Option<&Self::Value>;
    /// Reports whether `key` exists in the map.
    fn cel_contains_key(&self, key: &K) -> bool;
}

impl<K, V, S, Q> CelMapLookup<Q> for ::std::collections::HashMap<K, V, S>
where
    K: ::core::borrow::Borrow<Q> + Eq + ::core::hash::Hash,
    Q: Eq + ::core::hash::Hash + ?Sized,
    S: ::core::hash::BuildHasher,
{
    type Value = V;

    #[inline]
    fn cel_get(&self, key: &Q) -> Option<&V> {
        self.get(key)
    }

    #[inline]
    fn cel_contains_key(&self, key: &Q) -> bool {
        self.contains_key(key)
    }
}

impl<K, V, Q> CelMapLookup<Q> for ::std::collections::BTreeMap<K, V>
where
    K: ::core::borrow::Borrow<Q> + Ord,
    Q: Ord + ?Sized,
{
    type Value = V;

    #[inline]
    fn cel_get(&self, key: &Q) -> Option<&V> {
        self.get(key)
    }

    #[inline]
    fn cel_contains_key(&self, key: &Q) -> bool {
        self.contains_key(key)
    }
}

impl<M, Q> CelMapLookup<Q> for &M
where
    M: CelMapLookup<Q> + ?Sized,
    Q: ?Sized,
{
    type Value = M::Value;

    #[inline]
    fn cel_get(&self, key: &Q) -> Option<&Self::Value> {
        (**self).cel_get(key)
    }

    #[inline]
    fn cel_contains_key(&self, key: &Q) -> bool {
        (**self).cel_contains_key(key)
    }
}

/// Checked map indexing for CEL expressions (`map[key]`).
#[inline]
pub fn cel_index_map<'m, M, Q>(map: &'m M, key: &Q) -> Result<&'m M::Value, ValidationRuntimeError>
where
    M: CelMapLookup<Q>,
    Q: ?Sized,
{
    map.cel_get(key)
        .ok_or_else(|| ValidationRuntimeError::new("no such key"))
}

/// ASCII-only lowercase helper for CEL `strings.lowerAscii()`.
pub fn cel_lower_ascii(s: &str) -> String {
    s.to_ascii_lowercase()
}

/// ASCII-only uppercase helper for CEL `strings.upperAscii()`.
pub fn cel_upper_ascii(s: &str) -> String {
    s.to_ascii_uppercase()
}

/// Trims Unicode whitespace for CEL `strings.trim()`.
pub fn cel_trim(s: &str) -> String {
    s.trim().to_owned()
}

/// CEL `strings.split(sep, limit?)` helper matching Go `strings.SplitN` semantics.
pub fn cel_split(s: &str, sep: &str, limit: Option<i64>) -> Vec<String> {
    let lim = limit.unwrap_or(-1);
    if lim == 0 {
        return Vec::new();
    }
    if lim == 1 {
        return vec![s.to_owned()];
    }
    if sep.is_empty() {
        let mut chars = s.chars();
        if lim < 0 {
            return chars.map(|c| c.to_string()).collect();
        }
        let max_parts = lim as usize;
        let mut out = Vec::new();
        while out.len() + 1 < max_parts {
            let Some(ch) = chars.next() else {
                return out;
            };
            out.push(ch.to_string());
        }
        let rest: String = chars.collect();
        if !rest.is_empty() || out.is_empty() {
            out.push(rest);
        }
        return out;
    }
    if lim < 0 {
        return s.split(sep).map(str::to_owned).collect();
    }
    s.splitn(lim as usize, sep).map(str::to_owned).collect()
}

/// CEL `strings.replace(old, new, limit?)` helper.
pub fn cel_replace(s: &str, old_sub: &str, new_sub: &str, limit: Option<i64>) -> String {
    let lim = limit.unwrap_or(-1);
    if lim == 0 {
        return s.to_owned();
    }
    if lim < 0 {
        return s.replace(old_sub, new_sub);
    }
    s.replacen(old_sub, new_sub, lim as usize)
}

/// CEL `strings.indexOf(sub, offset?)` measured in Unicode code points.
pub fn cel_index_of(s: &str, sub: &str, offset: Option<i64>) -> i64 {
    let off = offset.unwrap_or(0);
    if off < 0 {
        return -1;
    }
    let Some(start_byte) = code_point_to_byte_offset(s, off as usize) else {
        return -1;
    };
    let Some(rel_byte) = s[start_byte..].find(sub) else {
        return -1;
    };
    s[..start_byte + rel_byte].chars().count() as i64
}

/// CEL `strings.lastIndexOf(sub, offset?)` measured in Unicode code points.
pub fn cel_last_index_of(s: &str, sub: &str, offset: Option<i64>) -> i64 {
    let found_byte = match offset {
        None => s.rfind(sub),
        Some(off) => {
            if off < 0 {
                return -1;
            }
            let Some(max_byte) = code_point_to_byte_offset(s, off as usize) else {
                return -1;
            };
            let end_byte = (max_byte + sub.len()).min(s.len());
            let mut valid_end = end_byte;
            while valid_end < s.len() && !s.is_char_boundary(valid_end) {
                valid_end += 1;
            }
            s[..valid_end]
                .rfind(sub)
                .filter(|&pos| pos <= max_byte)
        }
    };
    match found_byte {
        Some(pos) => s[..pos].chars().count() as i64,
        None => -1,
    }
}

/// CEL `strings.substring(start, end?)` measured in Unicode code points.
pub fn cel_substring(s: &str, start: i64, end: Option<i64>) -> String {
    let start_idx = start.max(0) as usize;
    match end {
        None => s.chars().skip(start_idx).collect(),
        Some(e) => {
            if e <= start {
                return String::new();
            }
            let take_len = (e.max(0) as usize).saturating_sub(start_idx);
            s.chars().skip(start_idx).take(take_len).collect()
        }
    }
}

/// CEL `strings.charAt(index)` measured in Unicode code points.
pub fn cel_char_at(s: &str, index: i64) -> String {
    if index < 0 {
        return String::new();
    }
    s.chars()
        .nth(index as usize)
        .map(|c| c.to_string())
        .unwrap_or_default()
}

/// CEL `strings.reverse()` preserving Unicode code points.
pub fn cel_reverse(s: &str) -> String {
    s.chars().rev().collect()
}

fn code_point_to_byte_offset(s: &str, cp_offset: usize) -> Option<usize> {
    if cp_offset == 0 {
        return Some(0);
    }
    let mut count = 0usize;
    for (byte_idx, _) in s.char_indices() {
        if count == cp_offset {
            return Some(byte_idx);
        }
        count += 1;
    }
    if count == cp_offset {
        Some(s.len())
    } else {
        None
    }
}

/// Typed argument for CEL `strings.format("%s %d", [...])`.
#[derive(Debug, Clone, Copy)]
pub enum CelFormatArg<'a> {
    /// String slice argument.
    Str(&'a str),
    /// Signed 64-bit integer argument.
    Int(i64),
    /// Unsigned 64-bit integer argument.
    Uint(u64),
    /// 64-bit floating-point argument.
    Float(f64),
    /// Boolean argument.
    Bool(bool),
    /// Raw byte slice argument.
    Bytes(&'a [u8]),
}

/// Formats a CEL `strings.format(...)` template using typed [`CelFormatArg`] values.
pub fn cel_format(template: &str, args: &[CelFormatArg<'_>]) -> String {
    use ::core::fmt::Write as _;
    let mut out = String::with_capacity(template.len());
    let bytes = template.as_bytes();
    let mut idx = 0usize;
    let mut arg_idx = 0usize;
    while idx < bytes.len() {
        if bytes[idx] != b'%' || idx + 1 >= bytes.len() {
            let ch = template[idx..].chars().next().unwrap_or('\0');
            out.push(ch);
            idx += ch.len_utf8();
            continue;
        }
        idx += 1;
        if bytes[idx] == b'%' {
            out.push('%');
            idx += 1;
            continue;
        }
        let verb = bytes[idx];
        idx += 1;
        if arg_idx >= args.len() {
            out.push('%');
            out.push(char::from(verb));
            continue;
        }
        let arg = args[arg_idx];
        arg_idx += 1;
        match verb {
            b's' => match arg {
                CelFormatArg::Str(s) => out.push_str(s),
                CelFormatArg::Int(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Uint(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Float(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Bool(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Bytes(b) => out.push_str(&String::from_utf8_lossy(b)),
            },
            b'd' => match arg {
                CelFormatArg::Int(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Uint(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Float(v) => {
                    let _ = write!(out, "{}", v as i64);
                }
                CelFormatArg::Bool(v) => {
                    let _ = write!(out, "{}", i32::from(v));
                }
                CelFormatArg::Str(s) => out.push_str(s),
                CelFormatArg::Bytes(b) => out.push_str(&String::from_utf8_lossy(b)),
            },
            b'f' => match arg {
                CelFormatArg::Float(v) => {
                    let _ = write!(out, "{v:.6}");
                }
                CelFormatArg::Int(v) => {
                    let _ = write!(out, "{:.6}", v as f64);
                }
                CelFormatArg::Uint(v) => {
                    let _ = write!(out, "{:.6}", v as f64);
                }
                CelFormatArg::Bool(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Str(s) => out.push_str(s),
                CelFormatArg::Bytes(b) => out.push_str(&String::from_utf8_lossy(b)),
            },
            b'x' => match arg {
                CelFormatArg::Int(v) => {
                    let _ = write!(out, "{v:x}");
                }
                CelFormatArg::Uint(v) => {
                    let _ = write!(out, "{v:x}");
                }
                CelFormatArg::Bytes(b) => {
                    for byte in b {
                        let _ = write!(out, "{byte:02x}");
                    }
                }
                CelFormatArg::Str(s) => {
                    for byte in s.as_bytes() {
                        let _ = write!(out, "{byte:02x}");
                    }
                }
                CelFormatArg::Float(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Bool(v) => {
                    let _ = write!(out, "{v}");
                }
            },
            b'X' => match arg {
                CelFormatArg::Int(v) => {
                    let _ = write!(out, "{v:X}");
                }
                CelFormatArg::Uint(v) => {
                    let _ = write!(out, "{v:X}");
                }
                CelFormatArg::Bytes(b) => {
                    for byte in b {
                        let _ = write!(out, "{byte:02X}");
                    }
                }
                CelFormatArg::Str(s) => {
                    for byte in s.as_bytes() {
                        let _ = write!(out, "{byte:02X}");
                    }
                }
                CelFormatArg::Float(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Bool(v) => {
                    let _ = write!(out, "{v}");
                }
            },
            _ => match arg {
                CelFormatArg::Str(s) => out.push_str(s),
                CelFormatArg::Int(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Uint(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Float(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Bool(v) => {
                    let _ = write!(out, "{v}");
                }
                CelFormatArg::Bytes(b) => out.push_str(&String::from_utf8_lossy(b)),
            },
        }
    }
    out
}

/// Converts a CEL `bytes` value into a UTF-8 `String`, returning a runtime error on invalid UTF-8.
#[inline]
pub fn cel_bytes_to_string(raw: &[u8]) -> Result<String, ValidationRuntimeError> {
    ::core::str::from_utf8(raw)
        .map(str::to_owned)
        .map_err(|_| ValidationRuntimeError::new("invalid UTF-8 in bytes to string conversion"))
}

/// Parses a CEL string into `i64`, returning a runtime error on invalid syntax or range.
#[inline]
pub fn cel_str_to_i64(s: &str) -> Result<i64, ValidationRuntimeError> {
    s.parse::<i64>()
        .map_err(|_| ValidationRuntimeError::new("invalid int conversion"))
}

/// Parses a CEL string into `u64`, returning a runtime error on invalid syntax or range.
#[inline]
pub fn cel_str_to_u64(s: &str) -> Result<u64, ValidationRuntimeError> {
    s.parse::<u64>()
        .map_err(|_| ValidationRuntimeError::new("invalid uint conversion"))
}

/// Parses a CEL string into `f64`, returning a runtime error on invalid syntax.
#[inline]
pub fn cel_str_to_f64(s: &str) -> Result<f64, ValidationRuntimeError> {
    s.parse::<f64>()
        .map_err(|_| ValidationRuntimeError::new("invalid double conversion"))
}

/// Parses a CEL string into `bool`, matching CEL's strict boolean string grammar.
#[inline]
pub fn cel_str_to_bool(s: &str) -> Result<bool, ValidationRuntimeError> {
    match s {
        "1" | "t" | "T" | "true" | "TRUE" | "True" => Ok(true),
        "0" | "f" | "F" | "false" | "FALSE" | "False" => Ok(false),
        _ => Err(ValidationRuntimeError::new("invalid bool conversion")),
    }
}
