package validateruntime

import (
	"bytes"
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"unicode/utf8"
)

// UTF8Len returns the number of Unicode code points (runes) in s (0 allocs).
func UTF8Len(s string) uint64 {
	return uint64(utf8.RuneCountInString(s))
}

// IsValidUTF8 reports whether b consists entirely of valid UTF-8 runes (0 allocs).
func IsValidUTF8(b []byte) bool {
	return utf8.Valid(b)
}

// IsUUID validates standard canonical 36-byte hyphenated UUID (8-4-4-4-12 hex, 0 allocs).
func IsUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !isHexDigit(c) {
				return false
			}
		}
	}
	return true
}

// IsTUUID validates trimmed 32-char hexadecimal UUID without hyphens (0 allocs).
func IsTUUID(s string) bool {
	if len(s) != 32 {
		return false
	}
	for i := 0; i < 32; i++ {
		if !isHexDigit(s[i]) {
			return false
		}
	}
	return true
}

// IsUUIDBytes validates a 16-byte raw binary UUID (0 allocs).
func IsUUIDBytes(b []byte) bool {
	return len(b) == 16
}

// IsULID validates a 26-char Crockford Base32 ULID with timestamp <= 7ZZZZZZZZZ (0 allocs).
func IsULID(s string) bool {
	if len(s) != 26 {
		return false
	}
	// First character must be '0'..'7' so 48-bit timestamp does not overflow.
	if s[0] < '0' || s[0] > '7' {
		return false
	}
	for i := 0; i < 26; i++ {
		if !isCrockfordBase32(s[i]) {
			return false
		}
	}
	return true
}

func isCrockfordBase32(c byte) bool {
	if c >= '0' && c <= '9' {
		return true
	}
	if c >= 'a' && c <= 'z' {
		c -= 'a' - 'A'
	}
	if c < 'A' || c > 'Z' {
		return false
	}
	return c != 'I' && c != 'L' && c != 'O' && c != 'U'
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// IsIP validates an IPv4 or IPv6 address (strictly rejecting zone IDs, 0 allocs).
func IsIP(s string) bool {
	return IsIPv4(s) || IsIPv6(s)
}

// IsIPv4 validates dotted-quad IPv4 without leading zeros or zone IDs (0 allocs).
func IsIPv4(s string) bool {
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Is4() && addr.Zone() == ""
}

// IsIPv6 validates IPv6 address (allowing standard forms and non-empty non-NUL zone IDs, 0 allocs).
func IsIPv6(s string) bool {
	if len(s) == 0 {
		return false
	}
	if idx := strings.IndexByte(s, '%'); idx >= 0 {
		if idx == len(s)-1 {
			return false
		}
		for i := idx + 1; i < len(s); i++ {
			if s[i] == 0x00 {
				return false
			}
		}
	}
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Is6()
}

// IsIPVersion validates IP string with optional version (0 = any, 4 = IPv4, 6 = IPv6).
func IsIPVersion(s string, ver int64) bool {
	switch ver {
	case 0:
		return IsIP(s)
	case 4:
		return IsIPv4(s)
	case 6:
		return IsIPv6(s)
	default:
		return false
	}
}

// IsIPBytes validates raw 4-byte or 16-byte IP slices (0 allocs).
func IsIPBytes(b []byte) bool   { return len(b) == 4 || len(b) == 16 }
func IsIPv4Bytes(b []byte) bool { return len(b) == 4 }
func IsIPv6Bytes(b []byte) bool { return len(b) == 16 }

// IsIPWithPrefixLen validates an IP address with CIDR prefix length (host bits may be non-zero).
func IsIPWithPrefixLen(s string) bool {
	return IsIPPrefixCheck(s, 0, false)
}

func IsIPv4WithPrefixLen(s string) bool {
	return IsIPPrefixCheck(s, 4, false)
}

func IsIPv6WithPrefixLen(s string) bool {
	return IsIPPrefixCheck(s, 6, false)
}

// IsIPPrefix validates a canonical network prefix (all host bits must be zero).
func IsIPPrefix(s string) bool   { return IsIPPrefixCheck(s, 0, true) }
func IsIPv4Prefix(s string) bool { return IsIPPrefixCheck(s, 4, true) }
func IsIPv6Prefix(s string) bool { return IsIPPrefixCheck(s, 6, true) }

// IsIPPrefixCheck implements protovalidate's isIpPrefix(version, strict) semantics (0 allocs).
func IsIPPrefixCheck(s string, ver int64, strict bool) bool {
	if strings.ContainsRune(s, '%') {
		return false
	}
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return false
	}
	switch ver {
	case 0:
	case 4:
		if !p.Addr().Is4() {
			return false
		}
	case 6:
		if !p.Addr().Is6() {
			return false
		}
	default:
		return false
	}
	if strict && p.Masked() != p {
		return false
	}
	return true
}

// IsHostname validates RFC 1034 / protovalidate hostnames (0 allocs).
// Max 253 chars (excluding optional single trailing dot); labels 1..63 ASCII alnum/hyphen;
// final label must not be all digits.
func IsHostname(s string) bool {
	if len(s) == 0 {
		return false
	}
	if s[len(s)-1] == '.' {
		s = s[:len(s)-1]
	}
	if len(s) == 0 || len(s) > 253 {
		return false
	}
	allDigitsLast := true
	labelLen := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			if labelLen == 0 || labelLen > 63 || s[i-1] == '-' {
				return false
			}
			labelLen = 0
			allDigitsLast = true
			continue
		}
		if labelLen == 0 && c == '-' {
			return false
		}
		isDig := c >= '0' && c <= '9'
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !isDig && !isAlpha && c != '-' {
			return false
		}
		if !isDig {
			allDigitsLast = false
		}
		labelLen++
	}
	if labelLen == 0 || labelLen > 63 || s[len(s)-1] == '-' {
		return false
	}
	return !allDigitsLast
}

// IsAddress validates either a valid hostname or a valid IP address (0 allocs).
func IsAddress(s string) bool {
	return IsIP(s) || IsHostname(s)
}

// IsHostAndPort validates host:port or host (when portRequired is false) per protovalidate (0 allocs).
func IsHostAndPort(s string, portRequired bool) bool {
	if len(s) == 0 {
		return false
	}
	var host, port string
	hasPort := false
	if s[0] == '[' {
		closeIdx := strings.LastIndexByte(s, ']')
		if closeIdx < 0 {
			return false
		}
		host = s[1:closeIdx]
		if !IsIPv6(host) {
			return false
		}
		rest := s[closeIdx+1:]
		if rest == "" {
			return !portRequired
		}
		if rest[0] != ':' {
			return false
		}
		port = rest[1:]
		hasPort = true
	} else {
		colon := strings.LastIndexByte(s, ':')
		if colon < 0 {
			if portRequired {
				return false
			}
			return IsHostname(s) || IsIPv4(s)
		}
		host = s[:colon]
		port = s[colon+1:]
		hasPort = true
		if !IsHostname(host) && !IsIPv4(host) {
			return false
		}
	}
	if !hasPort {
		return !portRequired
	}
	if len(port) == 0 || len(port) > 5 {
		return false
	}
	if len(port) > 1 && port[0] == '0' {
		return false
	}
	var val uint64
	for i := 0; i < len(port); i++ {
		if port[i] < '0' || port[i] > '9' {
			return false
		}
		val = val*10 + uint64(port[i]-'0')
	}
	return val <= 65535
}

// IsEmail validates an email address per WHATWG HTML5 / protovalidate rules (0 allocs).
func IsEmail(s string) bool {
	if len(s) == 0 {
		return false
	}
	at := strings.IndexByte(s, '@')
	if at <= 0 || at == len(s)-1 || strings.IndexByte(s[at+1:], '@') >= 0 {
		return false
	}
	local := s[:at]
	domain := s[at+1:]
	if !isEmailLocal(local) {
		return false
	}
	return isHTML5EmailDomain(domain)
}

func isEmailLocal(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '.' && !isEmailAText(c) {
			return false
		}
	}
	return true
}

func isHTML5EmailDomain(s string) bool {
	if len(s) == 0 || s[len(s)-1] == '.' {
		return false
	}
	labelLen := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			if labelLen == 0 || labelLen > 63 || s[i-1] == '-' {
				return false
			}
			labelLen = 0
			continue
		}
		if labelLen == 0 && c == '-' {
			return false
		}
		isDig := c >= '0' && c <= '9'
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !isDig && !isAlpha && c != '-' {
			return false
		}
		labelLen++
	}
	return labelLen > 0 && labelLen <= 63 && s[len(s)-1] != '-'
}

func isEmailAText(c byte) bool {
	if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '/', '=', '?', '^', '_', '`', '{', '|', '}', '~':
		return true
	default:
		return false
	}
}

// IsURI validates an RFC 3986 absolute URI (scheme ":" hier-part [ "?" query ] [ "#" fragment ], 0 allocs).
func IsURI(s string) bool {
	if len(s) == 0 {
		return false
	}
	colon := strings.IndexByte(s, ':')
	if colon <= 0 {
		return false
	}
	if !isURIScheme(s[:colon]) {
		return false
	}
	return validateURIRemainder(s[colon+1:])
}

// IsURIRef validates an RFC 3986 URI reference (absolute URI or relative-ref, 0 allocs).
func IsURIRef(s string) bool {
	if len(s) == 0 {
		return true
	}
	colon := strings.IndexByte(s, ':')
	slash := strings.IndexByte(s, '/')
	qmark := strings.IndexByte(s, '?')
	hash := strings.IndexByte(s, '#')
	if colon >= 0 && (slash < 0 || colon < slash) && (qmark < 0 || colon < qmark) && (hash < 0 || colon < hash) {
		// In RFC 3986, a ':' before the first '/', '?', or '#' MUST terminate a valid scheme;
		// path-noscheme cannot contain ':' in its first segment.
		if colon == 0 || !isURIScheme(s[:colon]) {
			return false
		}
		return validateURIRemainder(s[colon+1:])
	}
	return validateURIRemainder(s)
}

func isURIScheme(s string) bool {
	if len(s) == 0 {
		return false
	}
	c0 := s[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z')) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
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
	if q := strings.IndexByte(rest, '?'); q >= 0 {
		if !isValidQueryOrFrag(rest[q+1:]) {
			return false
		}
		rest = rest[:q]
	}
	// Optional authority.
	if strings.HasPrefix(rest, "//") {
		rest = rest[2:]
		authEnd := strings.IndexByte(rest, '/')
		var auth, path string
		if authEnd >= 0 {
			auth = rest[:authEnd]
			path = rest[authEnd:]
		} else {
			auth = rest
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
	var host, port string
	if auth[0] == '[' {
		closeIdx := strings.IndexByte(auth, ']')
		if closeIdx < 0 {
			return false
		}
		host = auth[1:closeIdx]
		if !isValidIPLiteral(host) {
			return false
		}
		rem := auth[closeIdx+1:]
		if rem != "" {
			if rem[0] != ':' {
				return false
			}
			port = rem[1:]
		}
	} else {
		if colon := strings.LastIndexByte(auth, ':'); colon >= 0 {
			host = auth[:colon]
			port = auth[colon+1:]
		} else {
			host = auth
		}
		if !isValidRegName(host) {
			return false
		}
	}
	for i := 0; i < len(port); i++ {
		if port[i] < '0' || port[i] > '9' {
			return false
		}
	}
	return true
}

func isValidIPLiteral(s string) bool {
	if len(s) == 0 {
		return false
	}
	// IPv6 or IPvFuture (v<hex>.<chars>).
	if s[0] == 'v' || s[0] == 'V' {
		dot := strings.IndexByte(s, '.')
		if dot <= 1 || dot == len(s)-1 {
			return false
		}
		for i := 1; i < dot; i++ {
			if !isHexDigit(s[i]) {
				return false
			}
		}
		for i := dot + 1; i < len(s); i++ {
			c := s[i]
			if !isURIUnreserved(c) && !isURISubDelim(c) && c != ':' {
				return false
			}
		}
		return true
	}
	// Handle RFC 6874 %25 zone encoding: raw '%' without %25 is forbidden in URIs,
	// and zone must be non-empty (unreserved / pct-encoded)+ decoding to valid UTF-8.
	if pct := strings.IndexByte(s, '%'); pct >= 0 {
		if !strings.HasPrefix(s[pct:], "%25") {
			return false
		}
		zone := s[pct+3:]
		if len(zone) == 0 || !isValidURIZoneID(zone) {
			return false
		}
		addr, err := netip.ParseAddr(s[:pct])
		return err == nil && addr.Is6() && addr.Zone() == ""
	}
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Is6() && addr.Zone() == ""
}

func isValidURIZoneID(s string) bool {
	var utf8Buf [4]byte
	utf8Len := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		var decoded byte
		if c == '%' {
			if i+2 >= len(s) {
				return false
			}
			hi, ok1 := fromHex(s[i+1])
			lo, ok2 := fromHex(s[i+2])
			if !ok1 || !ok2 {
				return false
			}
			decoded = (hi << 4) | lo
			i += 2
		} else if isURIUnreserved(c) {
			decoded = c
		} else {
			return false
		}
		if !feedUTF8Byte(&utf8Buf, &utf8Len, decoded) {
			return false
		}
	}
	return utf8Len == 0
}

func isValidUserInfo(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' {
			if i+2 >= len(s) || !isHexDigit(s[i+1]) || !isHexDigit(s[i+2]) {
				return false
			}
			i += 2
			continue
		}
		if !isURIUnreserved(c) && !isURISubDelim(c) && c != ':' {
			return false
		}
	}
	return true
}

func isValidRegName(s string) bool {
	var utf8Buf [4]byte
	utf8Len := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		var decoded byte
		if c == '%' {
			if i+2 >= len(s) {
				return false
			}
			hi, ok1 := fromHex(s[i+1])
			lo, ok2 := fromHex(s[i+2])
			if !ok1 || !ok2 {
				return false
			}
			decoded = (hi << 4) | lo
			i += 2
		} else if isURIUnreserved(c) || isURISubDelim(c) {
			decoded = c
		} else {
			return false
		}
		if !feedUTF8Byte(&utf8Buf, &utf8Len, decoded) {
			return false
		}
	}
	return utf8Len == 0
}

func fromHex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

// feedUTF8Byte incrementally validates UTF-8 sequences without allocating.
func feedUTF8Byte(buf *[4]byte, n *int, b byte) bool {
	if *n == 0 {
		if b < 0x80 {
			return true
		}
		if b < 0xC2 || b > 0xF4 {
			return false
		}
		buf[0] = b
		*n = 1
		return true
	}
	if b&0xC0 != 0x80 {
		return false
	}
	buf[*n] = b
	*n++
	var want int
	switch {
	case buf[0] < 0xE0:
		want = 2
	case buf[0] < 0xF0:
		want = 3
	default:
		want = 4
	}
	if *n < want {
		return true
	}
	ok := utf8.Valid(buf[:want])
	*n = 0
	return ok
}

func isValidURIPath(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' {
			if i+2 >= len(s) || !isHexDigit(s[i+1]) || !isHexDigit(s[i+2]) {
				return false
			}
			i += 2
			continue
		}
		if !isURIPChar(c) && c != '/' {
			return false
		}
	}
	return true
}

func isValidQueryOrFrag(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' {
			if i+2 >= len(s) || !isHexDigit(s[i+1]) || !isHexDigit(s[i+2]) {
				return false
			}
			i += 2
			continue
		}
		if !isURIPChar(c) && c != '/' && c != '?' {
			return false
		}
	}
	return true
}

func isURIPChar(c byte) bool {
	return isURIUnreserved(c) || isURISubDelim(c) || c == ':' || c == '@'
}

func isURIUnreserved(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
		c == '-' || c == '.' || c == '_' || c == '~'
}

func isURISubDelim(c byte) bool {
	switch c {
	case '!', '$', '&', '\'', '(', ')', '*', '+', ',', ';', '=':
		return true
	default:
		return false
	}
}

// IsProtobufFQN validates a protobuf fully qualified identifier without leading dot
// (e.g. "foo.bar.Baz", 0 allocs).
func IsProtobufFQN(s string) bool {
	if len(s) == 0 || s[0] == '.' || s[len(s)-1] == '.' {
		return false
	}
	return isProtoIdentChain(s)
}

// IsProtobufDotFQN validates a protobuf FQN with a required leading dot (e.g. ".foo.bar.Baz", 0 allocs).
func IsProtobufDotFQN(s string) bool {
	if len(s) < 2 || s[0] != '.' || s[len(s)-1] == '.' {
		return false
	}
	return isProtoIdentChain(s[1:])
}

func isProtoIdentChain(s string) bool {
	start := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			if start {
				return false
			}
			start = true
			continue
		}
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDig := c >= '0' && c <= '9'
		if start {
			if !isAlpha {
				return false
			}
			start = false
		} else if !isAlpha && !isDig {
			return false
		}
	}
	return !start
}

// IsHTTPHeaderName validates HTTP header names (strict RFC 9110 tchar or non-strict no NUL/CR/LF, 0 allocs).
func IsHTTPHeaderName(s string, strict bool) bool {
	if len(s) == 0 {
		return false
	}
	if !strict {
		for i := 0; i < len(s); i++ {
			if s[i] == 0x00 || s[i] == '\r' || s[i] == '\n' {
				return false
			}
		}
		return true
	}
	start := 0
	if s[0] == ':' {
		// HTTP/2 pseudo-header starts with ':' followed by >=1 tchar.
		if len(s) == 1 {
			return false
		}
		start = 1
	}
	for i := start; i < len(s); i++ {
		if !isHTTPTChar(s[i]) {
			return false
		}
	}
	return true
}

func isHTTPTChar(c byte) bool {
	if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	default:
		return false
	}
}

// IsHTTPHeaderValue validates HTTP header field values (strict visible ASCII/HTAB/SP/obs-text or non-strict no NUL/CR/LF, 0 allocs).
func IsHTTPHeaderValue(s string, strict bool) bool {
	if !strict {
		for i := 0; i < len(s); i++ {
			if s[i] == 0x00 || s[i] == '\r' || s[i] == '\n' {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\t' && (c < 0x20 || c == 0x7f) {
			return false
		}
	}
	return true
}

// IsInfFloat64 implements CEL isInf(sign) semantics (sign==0: any Inf, >0: +Inf, <0: -Inf).
func IsInfFloat64(v float64, sign int64) bool {
	if sign > 0 {
		return math.IsInf(v, 1)
	}
	if sign < 0 {
		return math.IsInf(v, -1)
	}
	return math.IsInf(v, 0)
}

// IsFinite32 / IsFinite64 return true iff v is neither NaN nor ±Inf.
func IsFinite32(v float32) bool {
	return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0)
}

func IsFinite64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// UniqueComparable checks whether all elements in a slice are unique without allocating
// for small slices (<= 16 elements via O(n^2) scan, map fallback for larger slices).
func UniqueComparable[T comparable](items []T) bool {
	n := len(items)
	if n <= 1 {
		return true
	}
	if n <= 16 {
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if items[i] == items[j] {
					return false
				}
			}
		}
		return true
	}
	seen := make(map[T]struct{}, n)
	for _, v := range items {
		if _, ok := seen[v]; ok {
			return false
		}
		seen[v] = struct{}{}
	}
	return true
}

// UniqueBytes checks uniqueness of [][]byte slices (0 allocs for <= 16 items).
func UniqueBytes(items [][]byte) bool {
	n := len(items)
	if n <= 1 {
		return true
	}
	if n <= 16 {
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if bytes.Equal(items[i], items[j]) {
					return false
				}
			}
		}
		return true
	}
	seen := make(map[string]struct{}, n)
	for _, b := range items {
		k := string(b)
		if _, ok := seen[k]; ok {
			return false
		}
		seen[k] = struct{}{}
	}
	return true
}

// FieldMaskContainsPath implements protovalidate's FieldMask in/not_in prefix matching:
// a path matches allowed if path == f or strings.HasPrefix(path, f+".").
func FieldMaskMatchesAny(path string, list []string) bool {
	for _, f := range list {
		if path == f || (len(path) > len(f) && path[len(f)] == '.' && strings.HasPrefix(path, f)) {
			return true
		}
	}
	return false
}

// FieldMaskEqual compares two path slices element-for-element.
func FieldMaskEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// CELFormat provides basic CEL strings.format("%s %d", args...) formatting for AOT CEL messages.
func CELFormat(format string, args ...any) string {
	var b strings.Builder
	argIdx := 0
	for i := 0; i < len(format); i++ {
		if format[i] != '%' || i+1 >= len(format) {
			b.WriteByte(format[i])
			continue
		}
		i++
		if format[i] == '%' {
			b.WriteByte('%')
			continue
		}
		if argIdx >= len(args) {
			b.WriteByte('%')
			b.WriteByte(format[i])
			continue
		}
		val := args[argIdx]
		argIdx++
		switch format[i] {
		case 's':
			b.WriteString(fmt.Sprint(val))
		case 'd':
			switch x := val.(type) {
			case int64:
				b.WriteString(strconv.FormatInt(x, 10))
			case uint64:
				b.WriteString(strconv.FormatUint(x, 10))
			case int32:
				b.WriteString(strconv.FormatInt(int64(x), 10))
			case uint32:
				b.WriteString(strconv.FormatUint(uint64(x), 10))
			default:
				b.WriteString(fmt.Sprint(val))
			}
		case 'f':
			b.WriteString(fmt.Sprintf("%f", val))
		case 'x':
			b.WriteString(fmt.Sprintf("%x", val))
		case 'X':
			b.WriteString(fmt.Sprintf("%X", val))
		default:
			b.WriteString(fmt.Sprint(val))
		}
	}
	return b.String()
}
