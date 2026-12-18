package validateruntime

import (
	"bytes"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// UTF8Len returns the number of Unicode code points (runes) in str (0 allocs).
func UTF8Len(str string) uint64 {
	return uint64(max(0, utf8.RuneCountInString(str)))
}

// IsValidUTF8 reports whether raw consists entirely of valid UTF-8 runes (0 allocs).
func IsValidUTF8(raw []byte) bool {
	return utf8.Valid(raw)
}

// IsUUID validates standard canonical 36-byte hyphenated UUID (8-4-4-4-12 hex, 0 allocs).
func IsUUID(str string) bool {
	if len(str) != 36 {
		return false
	}
	for idx := range 36 {
		ch := str[idx]
		switch idx {
		case 8, 13, 18, 23:
			if ch != '-' {
				return false
			}
		default:
			if !isHexDigit(ch) {
				return false
			}
		}
	}

	return true
}

// IsTUUID validates trimmed 32-char hexadecimal UUID without hyphens (0 allocs).
func IsTUUID(str string) bool {
	if len(str) != 32 {
		return false
	}
	for idx := range 32 {
		if !isHexDigit(str[idx]) {
			return false
		}
	}

	return true
}

// IsUUIDBytes validates a 16-byte raw binary UUID (0 allocs).
func IsUUIDBytes(raw []byte) bool {
	return len(raw) == 16
}

// IsULID validates a 26-char Crockford Base32 ULID with timestamp <= 7ZZZZZZZZZ (0 allocs).
func IsULID(str string) bool {
	if len(str) != 26 {
		return false
	}
	// First character must be '0'..'7' so 48-bit timestamp does not overflow.
	if str[0] < '0' || str[0] > '7' {
		return false
	}
	for idx := range 26 {
		if !isCrockfordBase32(str[idx]) {
			return false
		}
	}

	return true
}

func isCrockfordBase32(ch byte) bool {
	if isASCIIDigit(ch) {
		return true
	}
	if ch >= 'a' && ch <= 'z' {
		ch -= 'a' - 'A'
	}
	if ch < 'A' || ch > 'Z' {
		return false
	}

	return ch != 'I' && ch != 'L' && ch != 'O' && ch != 'U'
}

func isASCIIAlpha(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func isASCIIDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}

func isHexDigit(ch byte) bool {
	return isASCIIDigit(ch) || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
}

// IsIP validates an IPv4 or IPv6 address (0 allocs).
func IsIP(str string) bool {
	return IsIPv4(str) || IsIPv6(str)
}

// IsIPv4 validates dotted-quad IPv4 without leading zeros or zone IDs (0 allocs).
func IsIPv4(str string) bool {
	addr, err := netip.ParseAddr(str)

	return err == nil && addr.Is4() && addr.Zone() == ""
}

// IsIPv6 validates IPv6 address (allowing standard forms and non-empty non-NUL zone IDs, 0 allocs).
func IsIPv6(str string) bool {
	if len(str) == 0 {
		return false
	}
	if idx := strings.IndexByte(str, '%'); idx >= 0 {
		if idx == len(str)-1 || strings.IndexByte(str[idx+1:], 0x00) >= 0 {
			return false
		}
	}
	addr, err := netip.ParseAddr(str)

	return err == nil && addr.Is6()
}

// IsIPVersion validates IP string with optional version (0 = any, 4 = IPv4, 6 = IPv6).
func IsIPVersion(str string, ver int64) bool {
	switch ver {
	case 0:
		return IsIP(str)
	case 4:
		return IsIPv4(str)
	case 6:
		return IsIPv6(str)
	default:
		return false
	}
}

// IsIPBytes validates raw 4-byte or 16-byte IP slices (0 allocs).
func IsIPBytes(raw []byte) bool   { return len(raw) == 4 || len(raw) == 16 }
func IsIPv4Bytes(raw []byte) bool { return len(raw) == 4 }
func IsIPv6Bytes(raw []byte) bool { return len(raw) == 16 }

// IsIPWithPrefixLen validates an IP address with CIDR prefix length (host bits may be non-zero).
func IsIPWithPrefixLen(str string) bool   { return IsIPPrefixCheck(str, 0, false) }
func IsIPv4WithPrefixLen(str string) bool { return IsIPPrefixCheck(str, 4, false) }
func IsIPv6WithPrefixLen(str string) bool { return IsIPPrefixCheck(str, 6, false) }

// IsIPPrefix validates a canonical network prefix (all host bits must be zero).
func IsIPPrefix(str string) bool   { return IsIPPrefixCheck(str, 0, true) }
func IsIPv4Prefix(str string) bool { return IsIPPrefixCheck(str, 4, true) }
func IsIPv6Prefix(str string) bool { return IsIPPrefixCheck(str, 6, true) }

// IsIPPrefixCheck implements protovalidate's isIpPrefix(version, strict) semantics (0 allocs).
func IsIPPrefixCheck(str string, ver int64, strict bool) bool {
	if strings.ContainsRune(str, '%') {
		return false
	}
	pfx, err := netip.ParsePrefix(str)
	if err != nil || !matchesIPVersion(pfx.Addr(), ver) {
		return false
	}

	return !strict || pfx.Masked() == pfx
}

func matchesIPVersion(addr netip.Addr, ver int64) bool {
	switch ver {
	case 0:
		return true
	case 4:
		return addr.Is4()
	case 6:
		return addr.Is6()
	default:
		return false
	}
}

// IsHostname validates RFC 1034 / protovalidate hostnames (0 allocs).
// Max 253 chars (excluding optional single trailing dot); labels 1..63 ASCII alnum/hyphen;
// final label must not be all digits.
func IsHostname(str string) bool {
	if len(str) == 0 {
		return false
	}
	if str[len(str)-1] == '.' {
		str = str[:len(str)-1]
	}
	if len(str) == 0 || len(str) > 253 {
		return false
	}

	return validateDomainLabels(str, true)
}

func validateDomainLabels(str string, rejectAllDigitsLast bool) bool {
	allDigitsLast := true
	labelLen := 0
	for idx := range len(str) {
		ch := str[idx]
		if ch == '.' {
			if !isValidLabelEnd(labelLen, str, idx) {
				return false
			}
			labelLen = 0
			allDigitsLast = true

			continue
		}
		if !isValidLabelChar(ch, labelLen == 0) {
			return false
		}
		if !isASCIIDigit(ch) {
			allDigitsLast = false
		}
		labelLen++
	}
	if !isValidLabelEnd(labelLen, str, len(str)) {
		return false
	}

	return !rejectAllDigitsLast || !allDigitsLast
}

func isValidLabelEnd(labelLen int, str string, endIdx int) bool {
	return labelLen > 0 && labelLen <= 63 && str[endIdx-1] != '-'
}

func isValidLabelChar(ch byte, isFirst bool) bool {
	if isFirst && ch == '-' {
		return false
	}

	return isASCIIDigit(ch) || isASCIIAlpha(ch) || ch == '-'
}

// IsAddress validates either a valid hostname or a valid IP address (0 allocs).
func IsAddress(str string) bool {
	return IsIP(str) || IsHostname(str)
}

// IsHostAndPort validates host:port or host (when portRequired is false) per protovalidate (0 allocs).
func IsHostAndPort(str string, portRequired bool) bool {
	if len(str) == 0 {
		return false
	}
	if str[0] == '[' {
		return isBracketedHostAndPort(str, portRequired)
	}
	colon := strings.LastIndexByte(str, ':')
	if colon < 0 {
		return !portRequired && (IsHostname(str) || IsIPv4(str))
	}
	host, port := str[:colon], str[colon+1:]

	return (IsHostname(host) || IsIPv4(host)) && isValidPortNumber(port)
}

func isBracketedHostAndPort(str string, portRequired bool) bool {
	closeIdx := strings.LastIndexByte(str, ']')
	if closeIdx < 0 || !IsIPv6(str[1:closeIdx]) {
		return false
	}
	rest := str[closeIdx+1:]
	if rest == "" {
		return !portRequired
	}
	if rest[0] != ':' {
		return false
	}

	return isValidPortNumber(rest[1:])
}

func isValidPortNumber(port string) bool {
	if len(port) == 0 || len(port) > 5 {
		return false
	}
	if len(port) > 1 && port[0] == '0' {
		return false
	}
	var val uint64
	for idx := range len(port) {
		if !isASCIIDigit(port[idx]) {
			return false
		}
		val = val*10 + uint64(port[idx]-'0')
	}

	return val <= 65535
}

// IsEmail validates an email address per WHATWG HTML5 / protovalidate rules (0 allocs).
func IsEmail(str string) bool {
	if len(str) == 0 {
		return false
	}
	at := strings.IndexByte(str, '@')
	if at <= 0 || at == len(str)-1 || strings.IndexByte(str[at+1:], '@') >= 0 {
		return false
	}
	if !isEmailLocal(str[:at]) {
		return false
	}

	return isHTML5EmailDomain(str[at+1:])
}

func isEmailLocal(str string) bool {
	if len(str) == 0 {
		return false
	}
	for idx := range len(str) {
		ch := str[idx]
		if ch != '.' && !isEmailAText(ch) {
			return false
		}
	}

	return true
}

func isHTML5EmailDomain(str string) bool {
	if len(str) == 0 || str[len(str)-1] == '.' {
		return false
	}

	return validateDomainLabels(str, false)
}

func isEmailAText(ch byte) bool {
	if isASCIIAlpha(ch) || isASCIIDigit(ch) {
		return true
	}
	switch ch {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '/', '=', '?', '^', '_', '`', '{', '|', '}', '~':
		return true
	default:
		return false
	}
}

// IsURI validates an RFC 3986 absolute URI (scheme ":" hier-part [ "?" query ] [ "#" fragment ], 0 allocs).
func IsURI(str string) bool {
	if len(str) == 0 {
		return false
	}
	colon := strings.IndexByte(str, ':')
	if colon <= 0 || !isURIScheme(str[:colon]) {
		return false
	}

	return validateURIRemainder(str[colon+1:])
}

// IsURIRef validates an RFC 3986 URI reference (absolute URI or relative-ref, 0 allocs).
func IsURIRef(str string) bool {
	if len(str) == 0 {
		return true
	}
	if colon, hasPrefixColon := leadingSchemeColon(str); hasPrefixColon {
		// In RFC 3986, a ':' before the first '/', '?', or '#' MUST terminate a valid scheme;
		// path-noscheme cannot contain ':' in its first segment.
		if colon == 0 || !isURIScheme(str[:colon]) {
			return false
		}

		return validateURIRemainder(str[colon+1:])
	}

	return validateURIRemainder(str)
}

func leadingSchemeColon(str string) (int, bool) {
	colon := strings.IndexByte(str, ':')
	if colon < 0 {
		return -1, false
	}
	for _, delim := range [...]byte{'/', '?', '#'} {
		if pos := strings.IndexByte(str, delim); pos >= 0 && pos < colon {
			return -1, false
		}
	}

	return colon, true
}

func isURIScheme(str string) bool {
	if len(str) == 0 || !isASCIIAlpha(str[0]) {
		return false
	}
	for idx := 1; idx < len(str); idx++ {
		if !isURISchemeChar(str[idx]) {
			return false
		}
	}

	return true
}

func isURISchemeChar(ch byte) bool {
	return isASCIIAlpha(ch) || isASCIIDigit(ch) || ch == '+' || ch == '-' || ch == '.'
}

func validateURIRemainder(rest string) bool {
	// Split fragment.
	if hash := strings.IndexByte(rest, '#'); hash >= 0 {
		if !isValidQueryOrFrag(rest[hash+1:]) {
			return false
		}
		rest = rest[:hash]
	}
	// Split query.
	if qmark := strings.IndexByte(rest, '?'); qmark >= 0 {
		if !isValidQueryOrFrag(rest[qmark+1:]) {
			return false
		}
		rest = rest[:qmark]
	}
	// Optional authority.
	if strings.HasPrefix(rest, "//") {
		rest = rest[2:]
		authEnd := strings.IndexByte(rest, '/')
		auth, path := rest, ""
		if authEnd >= 0 {
			auth = rest[:authEnd]
			path = rest[authEnd:]
		}
		if !isValidURIAuthority(auth) {
			return false
		}

		return isValidURIPath(path)
	}

	return isValidURIPath(rest)
}

func isValidURIAuthority(auth string) bool {
	if at := strings.IndexByte(auth, '@'); at >= 0 {
		if !isValidUserInfo(auth[:at]) {
			return false
		}
		auth = auth[at+1:]
	}
	if len(auth) == 0 {
		return true
	}
	port, ok := parseURIAuthorityHost(auth)
	if !ok {
		return false
	}

	return isAllASCIIDigits(port)
}

func parseURIAuthorityHost(auth string) (string, bool) {
	if auth[0] == '[' {
		closeIdx := strings.IndexByte(auth, ']')
		if closeIdx < 0 || !isValidIPLiteral(auth[1:closeIdx]) {
			return "", false
		}
		rem := auth[closeIdx+1:]
		if rem == "" {
			return "", true
		}
		if rem[0] != ':' {
			return "", false
		}

		return rem[1:], true
	}
	host, port := auth, ""
	if colon := strings.LastIndexByte(auth, ':'); colon >= 0 {
		host = auth[:colon]
		port = auth[colon+1:]
	}

	return port, isValidRegName(host)
}

func isAllASCIIDigits(str string) bool {
	for idx := range len(str) {
		if !isASCIIDigit(str[idx]) {
			return false
		}
	}

	return true
}

func isValidIPLiteral(str string) bool {
	if len(str) == 0 {
		return false
	}
	// IPv6 or IPvFuture (v<hex>.<chars>).
	if str[0] == 'v' || str[0] == 'V' {
		return isValidIPvFuture(str)
	}
	// Handle RFC 6874 %25 zone encoding: raw '%' without %25 is forbidden in URIs,
	// and zone must be non-empty (unreserved / pct-encoded)+ decoding to valid UTF-8.
	if pct := strings.IndexByte(str, '%'); pct >= 0 {
		if !strings.HasPrefix(str[pct:], "%25") {
			return false
		}
		zone := str[pct+3:]
		if len(zone) == 0 || !isValidURIZoneID(zone) {
			return false
		}
		str = str[:pct]
	}
	addr, err := netip.ParseAddr(str)

	return err == nil && addr.Is6() && addr.Zone() == ""
}

func isValidIPvFuture(str string) bool {
	dot := strings.IndexByte(str, '.')
	if dot <= 1 || dot == len(str)-1 {
		return false
	}
	for idx := 1; idx < dot; idx++ {
		if !isHexDigit(str[idx]) {
			return false
		}
	}
	for idx := dot + 1; idx < len(str); idx++ {
		ch := str[idx]
		if !isURIUnreserved(ch) && !isURISubDelim(ch) && ch != ':' {
			return false
		}
	}

	return true
}

func isValidURIZoneID(str string) bool {
	return validatePctEncodedUTF8(str, isURIUnreserved)
}

func isValidUserInfo(str string) bool {
	for idx := 0; idx < len(str); idx++ {
		ch := str[idx]
		if ch == '%' {
			if !hasValidPctHex(str, idx) {
				return false
			}
			idx += 2

			continue
		}
		if !isURIUnreserved(ch) && !isURISubDelim(ch) && ch != ':' {
			return false
		}
	}

	return true
}

func isValidRegName(str string) bool {
	return validatePctEncodedUTF8(str, isRegNameChar)
}

func isRegNameChar(ch byte) bool {
	return isURIUnreserved(ch) || isURISubDelim(ch)
}

func validatePctEncodedUTF8(str string, allowRaw func(byte) bool) bool {
	var utf8Buf [4]byte
	utf8Len := 0
	for idx := 0; idx < len(str); idx++ {
		ch := str[idx]
		var decoded byte
		switch {
		case ch == '%':
			val, ok := decodePctByte(str, idx)
			if !ok {
				return false
			}
			decoded = val
			idx += 2
		case allowRaw(ch):
			decoded = ch
		default:
			return false
		}
		if !feedUTF8Byte(&utf8Buf, &utf8Len, decoded) {
			return false
		}
	}

	return utf8Len == 0
}

func hasValidPctHex(str string, idx int) bool {
	return idx+2 < len(str) && isHexDigit(str[idx+1]) && isHexDigit(str[idx+2])
}

func decodePctByte(str string, idx int) (byte, bool) {
	if idx+2 >= len(str) {
		return 0, false
	}
	hi, ok1 := fromHex(str[idx+1])
	lo, ok2 := fromHex(str[idx+2])
	if !ok1 || !ok2 {
		return 0, false
	}

	return (hi << 4) | lo, true
}

func fromHex(ch byte) (byte, bool) {
	switch {
	case ch >= '0' && ch <= '9':
		return ch - '0', true
	case ch >= 'a' && ch <= 'f':
		return ch - 'a' + 10, true
	case ch >= 'A' && ch <= 'F':
		return ch - 'A' + 10, true
	default:
		return 0, false
	}
}

// feedUTF8Byte incrementally validates UTF-8 sequences without allocating.
func feedUTF8Byte(buf *[4]byte, count *int, raw byte) bool {
	if *count == 0 {
		if raw < 0x80 {
			return true
		}
		if raw < 0xC2 || raw > 0xF4 {
			return false
		}
		buf[0] = raw
		*count = 1

		return true
	}
	if raw&0xC0 != 0x80 {
		return false
	}
	buf[*count] = raw
	*count++
	want := utf8LeadLen(buf[0])
	if *count < want {
		return true
	}
	ok := utf8.Valid(buf[:want])
	*count = 0

	return ok
}

func utf8LeadLen(lead byte) int {
	switch {
	case lead < 0xE0:
		return 2
	case lead < 0xF0:
		return 3
	default:
		return 4
	}
}

func isValidURIPath(str string) bool {
	for idx := 0; idx < len(str); idx++ {
		ch := str[idx]
		if ch == '%' {
			if !hasValidPctHex(str, idx) {
				return false
			}
			idx += 2

			continue
		}
		if !isURIPChar(ch) && ch != '/' {
			return false
		}
	}

	return true
}

func isValidQueryOrFrag(str string) bool {
	for idx := 0; idx < len(str); idx++ {
		ch := str[idx]
		if ch == '%' {
			if !hasValidPctHex(str, idx) {
				return false
			}
			idx += 2

			continue
		}
		if !isURIPChar(ch) && ch != '/' && ch != '?' {
			return false
		}
	}

	return true
}

func isURIPChar(ch byte) bool {
	return isURIUnreserved(ch) || isURISubDelim(ch) || ch == ':' || ch == '@'
}

func isURIUnreserved(ch byte) bool {
	return isASCIIAlpha(ch) || isASCIIDigit(ch) || ch == '-' || ch == '.' || ch == '_' || ch == '~'
}

func isURISubDelim(ch byte) bool {
	switch ch {
	case '!', '$', '&', '\'', '(', ')', '*', '+', ',', ';', '=':
		return true
	default:
		return false
	}
}

// IsProtobufFQN validates a protobuf fully qualified identifier without leading dot
// (e.g. "foo.bar.Baz", 0 allocs).
func IsProtobufFQN(str string) bool {
	if len(str) == 0 || str[0] == '.' || str[len(str)-1] == '.' {
		return false
	}

	return isProtoIdentChain(str)
}

// IsProtobufDotFQN validates a protobuf FQN with a required leading dot (e.g. ".foo.bar.Baz", 0 allocs).
func IsProtobufDotFQN(str string) bool {
	if len(str) < 2 || str[0] != '.' || str[len(str)-1] == '.' {
		return false
	}

	return isProtoIdentChain(str[1:])
}

func isProtoIdentChain(str string) bool {
	start := true
	for idx := range len(str) {
		ch := str[idx]
		if ch == '.' {
			if start {
				return false
			}
			start = true

			continue
		}
		if !isProtoIdentChar(ch, start) {
			return false
		}
		start = false
	}

	return !start
}

func isProtoIdentChar(ch byte, isFirst bool) bool {
	if isASCIIAlpha(ch) || ch == '_' {
		return true
	}

	return !isFirst && isASCIIDigit(ch)
}

// IsHTTPHeaderName validates HTTP header names (strict RFC 9110 tchar or non-strict no NUL/CR/LF, 0 allocs).
func IsHTTPHeaderName(str string, strict bool) bool {
	if len(str) == 0 {
		return false
	}
	if !strict {
		return hasNoNULOrCRLF(str)
	}
	start := 0
	if str[0] == ':' {
		// HTTP/2 pseudo-header starts with ':' followed by >=1 tchar.
		if len(str) == 1 {
			return false
		}
		start = 1
	}
	for idx := start; idx < len(str); idx++ {
		if !isHTTPTChar(str[idx]) {
			return false
		}
	}

	return true
}

func hasNoNULOrCRLF(str string) bool {
	for idx := range len(str) {
		if str[idx] == 0x00 || str[idx] == '\r' || str[idx] == '\n' {
			return false
		}
	}

	return true
}

func isHTTPTChar(ch byte) bool {
	if isASCIIAlpha(ch) || isASCIIDigit(ch) {
		return true
	}
	switch ch {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	default:
		return false
	}
}

// IsHTTPHeaderValue validates HTTP header field values (strict visible ASCII/HTAB/SP/obs-text or non-strict no NUL/CR/LF, 0 allocs).
func IsHTTPHeaderValue(str string, strict bool) bool {
	if !strict {
		return hasNoNULOrCRLF(str)
	}
	for idx := range len(str) {
		ch := str[idx]
		if ch != '\t' && (ch < 0x20 || ch == 0x7f) {
			return false
		}
	}

	return true
}

// IsInfFloat64 implements CEL isInf(sign) semantics (sign==0: any Inf, >0: +Inf, <0: -Inf).
func IsInfFloat64(val float64, sign int64) bool {
	if sign > 0 {
		return math.IsInf(val, 1)
	}
	if sign < 0 {
		return math.IsInf(val, -1)
	}

	return math.IsInf(val, 0)
}

// IsFinite32 reports whether val is neither NaN nor ±Inf.
func IsFinite32(val float32) bool {
	return !math.IsNaN(float64(val)) && !math.IsInf(float64(val), 0)
}

// IsFinite64 reports whether val is neither NaN nor ±Inf.
func IsFinite64(val float64) bool {
	return !math.IsNaN(val) && !math.IsInf(val, 0)
}

// UniqueComparable checks whether all elements in a slice are unique without allocating
// for small slices (<= 16 elements via O(n^2) scan, map fallback for larger slices).
func UniqueComparable[T comparable](items []T) bool {
	count := len(items)
	if count <= 1 {
		return true
	}
	if count <= 16 {
		for idx, left := range items {
			if slices.Contains(items[idx+1:], left) {
				return false
			}
		}

		return true
	}
	seen := make(map[T]struct{}, count)
	for _, item := range items {
		if _, ok := seen[item]; ok {
			return false
		}
		seen[item] = struct{}{}
	}

	return true
}

// UniqueBytes checks uniqueness of [][]byte slices (0 allocs for <= 16 items).
func UniqueBytes(items [][]byte) bool {
	count := len(items)
	if count <= 1 {
		return true
	}
	if count <= 16 {
		for idx, left := range items {
			for _, right := range items[idx+1:] {
				if bytes.Equal(left, right) {
					return false
				}
			}
		}

		return true
	}
	seen := make(map[string]struct{}, count)
	for _, item := range items {
		key := string(item)
		if _, ok := seen[key]; ok {
			return false
		}
		seen[key] = struct{}{}
	}

	return true
}

// FieldMaskMatchesAny implements protovalidate's FieldMask in/not_in prefix matching:
// a path matches allowed if path == f or strings.HasPrefix(path, f+".").
func FieldMaskMatchesAny(path string, list []string) bool {
	for _, entry := range list {
		if path == entry || (len(path) > len(entry) && path[len(entry)] == '.' && strings.HasPrefix(path, entry)) {
			return true
		}
	}

	return false
}

// FieldMaskEqual compares two path slices element-for-element.
func FieldMaskEqual(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for idx := range left {
		if left[idx] != right[idx] {
			return false
		}
	}

	return true
}

// CELFormat provides basic CEL strings.format("%s %d", args...) formatting for AOT CEL messages.
func CELFormat(format string, args ...any) string {
	var buf strings.Builder
	argIdx := 0
	for idx := 0; idx < len(format); idx++ {
		if format[idx] != '%' || idx+1 >= len(format) {
			buf.WriteByte(format[idx])

			continue
		}
		idx++
		if format[idx] == '%' {
			buf.WriteByte('%')

			continue
		}
		if argIdx >= len(args) {
			buf.WriteByte('%')
			buf.WriteByte(format[idx])

			continue
		}
		writeCELFormatVerb(&buf, format[idx], args[argIdx])
		argIdx++
	}

	return buf.String()
}

func writeCELFormatVerb(buf *strings.Builder, verb byte, val any) {
	switch verb {
	case 's':
		_, _ = fmt.Fprint(buf, val)
	case 'd':
		writeCELFormatDecimal(buf, val)
	case 'f':
		_, _ = fmt.Fprintf(buf, "%f", val)
	case 'x':
		_, _ = fmt.Fprintf(buf, "%x", val)
	case 'X':
		_, _ = fmt.Fprintf(buf, "%X", val)
	default:
		_, _ = fmt.Fprint(buf, val)
	}
}

func writeCELFormatDecimal(buf *strings.Builder, val any) {
	switch num := val.(type) {
	case int64:
		buf.WriteString(strconv.FormatInt(num, 10))
	case uint64:
		buf.WriteString(strconv.FormatUint(num, 10))
	case int32:
		buf.WriteString(strconv.FormatInt(int64(num), 10))
	case uint32:
		buf.WriteString(strconv.FormatUint(uint64(num), 10))
	default:
		_, _ = fmt.Fprint(buf, val)
	}
}
