import Foundation
import SwiftProtobuf

private let evNanosPerSecond: Int64 = 1_000_000_000
private let evNanosPerMillisecond: Int64 = 1_000_000
private let evSecondsPerMinute: Int64 = 60
private let evSecondsPerHour: Int64 = 3_600
private let evSecondsPerDay: Int64 = 86_400

// MARK: - Temporal Value Types (Exact 10,000-year range, zero overflow, macOS 13+ / Linux)

/// Exact normalized UTC timestamp supporting the full protobuf Timestamp range
/// (`0001-01-01T00:00:00Z` through `9999-12-31T23:59:59.999999999Z`) without `Int64` nanosecond overflow.
public struct EVTimestamp: Comparable, Equatable, Hashable, Sendable {
    public let seconds: Int64
    public let nanos: Int32

    public static let zero = EVTimestamp(seconds: 0, nanos: 0)

    public init(seconds: Int64, nanos: Int32 = 0) {
        let q = Int64(nanos) / evNanosPerSecond
        var r = Int64(nanos) % evNanosPerSecond
        var s = seconds &+ q
        if r < 0 {
            r += evNanosPerSecond
            s &-= 1
        }
        self.seconds = s
        self.nanos = Int32(r)
    }

    public init(proto: SwiftProtobuf.Google_Protobuf_Timestamp) {
        self.init(seconds: proto.seconds, nanos: proto.nanos)
    }

    public init(date: Date) {
        let ti = date.timeIntervalSince1970
        let floored = floor(ti)
        let sec = Int64(floored)
        let ns = Int32(((ti - floored) * 1_000_000_000.0).rounded())
        self.init(seconds: sec, nanos: ns)
    }

    public static func now() -> EVTimestamp {
        EVTimestamp(date: Date())
    }

    public static func < (lhs: EVTimestamp, rhs: EVTimestamp) -> Bool {
        if lhs.seconds != rhs.seconds {
            return lhs.seconds < rhs.seconds
        }
        return lhs.nanos < rhs.nanos
    }

    public static func - (lhs: EVTimestamp, rhs: EVTimestamp) -> EVDuration {
        let secDiff = lhs.seconds &- rhs.seconds
        let nanoDiff = Int32(lhs.nanos - rhs.nanos)
        return EVDuration(seconds: secDiff, nanos: nanoDiff)
    }

    public static func + (lhs: EVTimestamp, rhs: EVDuration) -> EVTimestamp {
        EVTimestamp(seconds: lhs.seconds &+ rhs.seconds, nanos: lhs.nanos &+ rhs.nanos)
    }

    public static func + (lhs: EVDuration, rhs: EVTimestamp) -> EVTimestamp {
        rhs + lhs
    }

    public static func - (lhs: EVTimestamp, rhs: EVDuration) -> EVTimestamp {
        EVTimestamp(seconds: lhs.seconds &- rhs.seconds, nanos: lhs.nanos &- rhs.nanos)
    }

    /// Reports whether `self` is within `duration` of `reference` (inclusive).
    public func isWithin(_ duration: EVDuration, of reference: EVTimestamp) -> Bool {
        let forward = self - reference
        let backward = reference - self
        return forward <= duration && backward <= duration
    }

    private func civilComponents() -> (year: Int64, month: Int64, day: Int64, dow: Int64, hour: Int64, minute: Int64, second: Int64) {
        let days = seconds >= 0 ? seconds / evSecondsPerDay : (seconds - (evSecondsPerDay - 1)) / evSecondsPerDay
        let remSec = seconds - days * evSecondsPerDay
        let hour = remSec / evSecondsPerHour
        let minute = (remSec % evSecondsPerHour) / evSecondsPerMinute
        let second = remSec % evSecondsPerMinute
        let dow = ((days + 4) % 7 + 7) % 7

        // Howard Hinnant's exact civil-from-days algorithm.
        let z = days + 719_468
        let era = (z >= 0 ? z : z - 146_096) / 146_097
        let doe = UInt64(z - era * 146_097)
        let yoe = (doe - doe / 1_460 + doe / 36_524 - doe / 146_096) / 365
        let y = Int64(yoe) + era * 400
        let doy = doe - (365 * yoe + yoe / 4 - yoe / 100)
        let mp = (5 * doy + 2) / 153
        let day = Int64(doy - (153 * mp + 2) / 5 + 1)
        let month = Int64(mp < 10 ? mp + 3 : mp - 9)
        let year = y + (month <= 2 ? 1 : 0)
        return (year, month, day, dow, hour, minute, second)
    }

    public var fullYear: Int64 { civilComponents().year }
    /// Zero-based UTC month (`0` = January ... `11` = December), matching CEL `getMonth()`.
    public var month: Int64 { civilComponents().month - 1 }
    /// One-based UTC day of month (`1`...`31`), matching CEL `getDate()`.
    public var date: Int64 { civilComponents().day }
    /// UTC day of week (`0` = Sunday ... `6` = Saturday), matching CEL `getDayOfWeek()`.
    public var dayOfWeek: Int64 { civilComponents().dow }
    public var hours: Int64 { civilComponents().hour }
    public var minutes: Int64 { civilComponents().minute }
    public var secondsOfMinute: Int64 { civilComponents().second }
    public var milliseconds: Int64 { Int64(nanos) / evNanosPerMillisecond }
    public var unixSeconds: Int64 { seconds }
}

/// Exact normalized signed duration supporting the full protobuf Duration range
/// (`-315_576_000_000s` through `+315_576_000_000s`).
/// Internally `nanos` is always normalized to `0..<1_000_000_000` so lexicographical
/// `(seconds, nanos)` comparison is exact for both positive and negative durations.
public struct EVDuration: Comparable, Equatable, Hashable, Sendable {
    public let seconds: Int64
    public let nanos: Int32

    public static let zero = EVDuration(seconds: 0, nanos: 0)

    public init(seconds: Int64, nanos: Int32 = 0) {
        let q = Int64(nanos) / evNanosPerSecond
        var r = Int64(nanos) % evNanosPerSecond
        var s = seconds &+ q
        if r < 0 {
            r += evNanosPerSecond
            s &-= 1
        }
        self.seconds = s
        self.nanos = Int32(r)
    }

    public init(nanos totalNanos: Int64) {
        var s = totalNanos / evNanosPerSecond
        var r = totalNanos % evNanosPerSecond
        if r < 0 {
            r += evNanosPerSecond
            s -= 1
        }
        self.seconds = s
        self.nanos = Int32(r)
    }

    public init(proto: SwiftProtobuf.Google_Protobuf_Duration) {
        self.init(seconds: proto.seconds, nanos: proto.nanos)
    }

    public static func < (lhs: EVDuration, rhs: EVDuration) -> Bool {
        if lhs.seconds != rhs.seconds {
            return lhs.seconds < rhs.seconds
        }
        return lhs.nanos < rhs.nanos
    }

    public static func + (lhs: EVDuration, rhs: EVDuration) -> EVDuration {
        EVDuration(seconds: lhs.seconds &+ rhs.seconds, nanos: lhs.nanos &+ rhs.nanos)
    }

    public static func - (lhs: EVDuration, rhs: EVDuration) -> EVDuration {
        EVDuration(seconds: lhs.seconds &- rhs.seconds, nanos: lhs.nanos &- rhs.nanos)
    }

    public static prefix func - (value: EVDuration) -> EVDuration {
        EVDuration(seconds: 0 &- value.seconds, nanos: 0 &- value.nanos)
    }

    /// Converts `(seconds, nanos)` to sign-symmetric components truncated toward zero for CEL accessors.
    private func signedTruncComponents() -> (sec: Int64, nanos: Int64) {
        if seconds < 0 && nanos > 0 {
            return (seconds + 1, Int64(nanos) - evNanosPerSecond)
        }
        return (seconds, Int64(nanos))
    }

    public var celHours: Int64 { signedTruncComponents().sec / evSecondsPerHour }
    public var celMinutes: Int64 { signedTruncComponents().sec / evSecondsPerMinute }
    public var celSeconds: Int64 { signedTruncComponents().sec }
    public var celMilliseconds: Int64 {
        let comp = signedTruncComponents()
        return comp.sec * 1_000 + comp.nanos / evNanosPerMillisecond
    }
}

// MARK: - Thread-Safe Sendable Regex Wrapper

/// Immutable, thread-safe compiled ICU regular expression holder for Swift 6 strict concurrency.
public final class EVRegex: @unchecked Sendable {
    private let regex: NSRegularExpression

    public init(
        pattern: String,
        ignoreCase: Bool = false,
        dotAll: Bool = false,
        multiline: Bool = false
    ) {
        var opts: NSRegularExpression.Options = [.useUnixLineSeparators]
        if ignoreCase {
            opts.insert(.caseInsensitive)
        }
        if dotAll {
            opts.insert(.dotMatchesLineSeparators)
        }
        if multiline {
            opts.insert(.anchorsMatchLines)
        }
        do {
            self.regex = try NSRegularExpression(pattern: pattern, options: opts)
        } catch {
            preconditionFailure("easyvalidate: failed to compile regex pattern \(pattern): \(error)")
        }
    }

    /// Reports whether `value` contains a match for the compiled pattern without allocating a `NSTextCheckingResult`.
    public func matches(_ value: String) -> Bool {
        let range = NSRange(location: 0, length: value.utf16.count)
        return regex.rangeOfFirstMatch(in: value, options: [], range: range).location != NSNotFound
    }
}

// MARK: - Format Validators & Runtime Helpers

/// Namespace containing RFC format validators, UTF-8/Unicode helpers, uniqueness checks,
/// bytes helpers, and CEL runtime helpers.
public enum EVFormats {
    // MARK: UTF-8 & String Lengths

    /// Returns the number of Unicode code points (scalars) in `str` (NEVER extended grapheme clusters).
    @inline(__always)
    public static func utf8Len(_ str: String) -> UInt64 {
        UInt64(str.unicodeScalars.count)
    }

    /// Returns the UTF-8 encoded byte length of `str`.
    @inline(__always)
    public static func utf8ByteLen(_ str: String) -> UInt64 {
        UInt64(str.utf8.count)
    }

    /// Reports whether `data` consists entirely of valid RFC 3629 UTF-8 byte sequences (0 allocs).
    public static func isValidUTF8(_ data: Data) -> Bool {
        data.withUnsafeBytes { rawBuf in
            guard let base = rawBuf.bindMemory(to: UInt8.self).baseAddress else {
                return true
            }
            let len = rawBuf.count
            var i = 0
            while i < len {
                let b0 = base[i]
                if b0 < 0x80 {
                    i += 1
                    continue
                }
                if b0 >= 0xC2 && b0 <= 0xDF {
                    if i + 1 >= len || (base[i + 1] & 0xC0) != 0x80 {
                        return false
                    }
                    i += 2
                    continue
                }
                if b0 >= 0xE0 && b0 <= 0xEF {
                    if i + 2 >= len || !isValidUTF8ThreeByte(b0, base[i + 1], base[i + 2]) {
                        return false
                    }
                    i += 3
                    continue
                }
                if b0 >= 0xF0 && b0 <= 0xF4 {
                    if i + 3 >= len || !isValidUTF8FourByte(b0, base[i + 1], base[i + 2], base[i + 3]) {
                        return false
                    }
                    i += 4
                    continue
                }
                return false
            }
            return true
        }
    }

    /// Strictly decodes `data` as UTF-8, returning `nil` if `data` contains any invalid UTF-8 sequence.
    public static func decodeUTF8Strict(_ data: Data) -> String? {
        guard isValidUTF8(data) else {
            return nil
        }
        return String(decoding: data, as: UTF8.self)
    }

    @inline(__always)
    private static func isValidUTF8ThreeByte(_ b0: UInt8, _ b1: UInt8, _ b2: UInt8) -> Bool {
        guard (b2 & 0xC0) == 0x80 else { return false }
        if b0 == 0xE0 {
            return b1 >= 0xA0 && b1 <= 0xBF
        }
        if b0 == 0xED {
            return b1 >= 0x80 && b1 <= 0x9F
        }
        return (b1 & 0xC0) == 0x80
    }

    @inline(__always)
    private static func isValidUTF8FourByte(_ b0: UInt8, _ b1: UInt8, _ b2: UInt8, _ b3: UInt8) -> Bool {
        guard (b2 & 0xC0) == 0x80 && (b3 & 0xC0) == 0x80 else { return false }
        if b0 == 0xF0 {
            return b1 >= 0x90 && b1 <= 0xBF
        }
        if b0 == 0xF4 {
            return b1 >= 0x80 && b1 <= 0x8F
        }
        return (b1 & 0xC0) == 0x80
    }

    // MARK: Exact UTF-8 String Comparison & Matching (No Grapheme Merging / No Canonical Equivalence)

    /// Compares two strings for exact UTF-8 byte / code-point sequence equality.
    @inline(__always)
    public static func stringEqual(_ lhs: String, _ rhs: String) -> Bool {
        lhs.utf8.elementsEqual(rhs.utf8)
    }

    /// Compares two strings lexicographically by Unicode scalar / UTF-8 byte order.
    public static func stringCompare(_ lhs: String, _ rhs: String) -> Int {
        var lIt = lhs.utf8.makeIterator()
        var rIt = rhs.utf8.makeIterator()
        while true {
            switch (lIt.next(), rIt.next()) {
            case (nil, nil): return 0
            case (nil, .some): return -1
            case (.some, nil): return 1
            case let (a?, b?):
                if a != b {
                    return a < b ? -1 : 1
                }
            }
        }
    }

    /// Reports whether `str` starts with the exact UTF-8 byte sequence of `prefix`.
    public static func stringHasPrefix(_ str: String, _ prefix: String) -> Bool {
        withUTF8Bytes(str) { sBuf in
            withUTF8Bytes(prefix) { pBuf in
                guard pBuf.count <= sBuf.count else { return false }
                for i in 0..<pBuf.count where sBuf[i] != pBuf[i] {
                    return false
                }
                return true
            }
        }
    }

    /// Reports whether `str` ends with the exact UTF-8 byte sequence of `suffix`.
    public static func stringHasSuffix(_ str: String, _ suffix: String) -> Bool {
        withUTF8Bytes(str) { sBuf in
            withUTF8Bytes(suffix) { pBuf in
                let offset = sBuf.count - pBuf.count
                guard offset >= 0 else { return false }
                for i in 0..<pBuf.count where sBuf[offset + i] != pBuf[i] {
                    return false
                }
                return true
            }
        }
    }

    /// Reports whether `str` contains the exact UTF-8 byte sequence of `sub`.
    public static func stringContains(_ str: String, _ sub: String) -> Bool {
        withUTF8Bytes(str) { sBuf in
            withUTF8Bytes(sub) { pBuf in
                bytesContainBuffer(sBuf, pBuf)
            }
        }
    }

    /// Reports whether `str` matches any element of `allowed` by exact UTF-8 equality.
    public static func stringIn(_ str: String, _ allowed: [String]) -> Bool {
        for item in allowed where stringEqual(str, item) {
            return true
        }
        return false
    }

    // MARK: Byte Buffer Access Helper

    @inline(__always)
    private static func withUTF8Bytes<R>(_ str: String, _ body: (UnsafeBufferPointer<UInt8>) -> R) -> R {
        if let result = str.utf8.withContiguousStorageIfAvailable(body) {
            return result
        }
        return Array(str.utf8).withUnsafeBufferPointer(body)
    }

    @inline(__always)
    private static func isASCIIAlpha(_ ch: UInt8) -> Bool {
        (ch >= 0x61 && ch <= 0x7A) || (ch >= 0x41 && ch <= 0x5A)
    }

    @inline(__always)
    private static func isASCIIDigit(_ ch: UInt8) -> Bool {
        ch >= 0x30 && ch <= 0x39
    }

    @inline(__always)
    private static func isHexDigit(_ ch: UInt8) -> Bool {
        (ch >= 0x30 && ch <= 0x39) || (ch >= 0x61 && ch <= 0x66) || (ch >= 0x41 && ch <= 0x46)
    }

    @inline(__always)
    private static func hexNibble(_ ch: UInt8) -> Int {
        if ch >= 0x30 && ch <= 0x39 { return Int(ch - 0x30) }
        if ch >= 0x61 && ch <= 0x66 { return Int(ch - 0x61) + 10 }
        if ch >= 0x41 && ch <= 0x46 { return Int(ch - 0x41) + 10 }
        return -1
    }

    @inline(__always)
    private static func isCrockfordBase32(_ ch: UInt8) -> Bool {
        if isASCIIDigit(ch) { return true }
        let upper = (ch >= 0x61 && ch <= 0x7A) ? ch - 32 : ch
        guard upper >= 0x41 && upper <= 0x5A else { return false }
        return upper != 0x49 && upper != 0x4C && upper != 0x4F && upper != 0x55
    }

    // MARK: UUID / TUUID / ULID

    /// Validates standard canonical 36-byte hyphenated UUID (`8-4-4-4-12` hex, 0 allocs).
    public static func isUUID(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            guard buf.count == 36 else { return false }
            for i in 0..<36 {
                let ch = buf[i]
                if i == 8 || i == 13 || i == 18 || i == 23 {
                    if ch != 0x2D { return false }
                } else if !isHexDigit(ch) {
                    return false
                }
            }
            return true
        }
    }

    /// Validates trimmed 32-char hexadecimal UUID without hyphens (0 allocs).
    public static func isTUUID(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            guard buf.count == 32 else { return false }
            for i in 0..<32 where !isHexDigit(buf[i]) {
                return false
            }
            return true
        }
    }

    /// Validates a 16-byte raw binary UUID.
    @inline(__always)
    public static func isUUIDBytes(_ raw: Data) -> Bool {
        raw.count == 16
    }

    /// Validates a 26-char Crockford Base32 ULID with timestamp <= `7ZZZZZZZZZ` (0 allocs).
    public static func isULID(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            guard buf.count == 26 else { return false }
            let first = buf[0]
            guard first >= 0x30 && first <= 0x37 else { return false }
            for i in 0..<26 where !isCrockfordBase32(buf[i]) {
                return false
            }
            return true
        }
    }

    // MARK: IPv4 / IPv6 / CIDR Prefixes

    private static func parseIPv4(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> UInt32? {
        let len = end - start
        guard len >= 7 && len <= 15 else { return nil }
        var addr: UInt32 = 0
        var octets = 0
        var i = start
        while i < end {
            if octets == 4 { return nil }
            let digitStart = i
            var val: UInt32 = 0
            while i < end && buf[i] != 0x2E { // '.'
                let ch = buf[i]
                guard isASCIIDigit(ch) else { return nil }
                val = val * 10 + UInt32(ch - 0x30)
                if val > 255 { return nil }
                i += 1
            }
            let digits = i - digitStart
            if digits == 0 || (digits > 1 && buf[digitStart] == 0x30) {
                return nil
            }
            addr = (addr << 8) | val
            octets += 1
            if i < end {
                i += 1 // consume '.'
                if i == end { return nil }
            }
        }
        return octets == 4 ? addr : nil
    }

    private static func parseIPv6(
        _ buf: UnsafeBufferPointer<UInt8>,
        start: Int,
        end rawEnd: Int,
        allowZone: Bool
    ) -> (hi: UInt64, lo: UInt64)? {
        guard rawEnd > start else { return nil }
        var end = rawEnd
        for idx in start..<rawEnd where buf[idx] == 0x25 { // '%'
            if !allowZone || idx == rawEnd - 1 {
                return nil
            }
            for z in (idx + 1)..<rawEnd where buf[z] == 0x00 {
                return nil
            }
            end = idx
            break
        }
        guard end - start >= 2 else { return nil }

        // Stack-allocated fixed storage for up to 8 16-bit groups (0 heap allocations).
        var g0: UInt16 = 0
        var g1: UInt16 = 0
        var g2: UInt16 = 0
        var g3: UInt16 = 0
        var g4: UInt16 = 0
        var g5: UInt16 = 0
        var g6: UInt16 = 0
        var g7: UInt16 = 0
        var groupCount = 0

        @inline(__always)
        func appendGroup(_ value: UInt16) {
            switch groupCount {
            case 0: g0 = value
            case 1: g1 = value
            case 2: g2 = value
            case 3: g3 = value
            case 4: g4 = value
            case 5: g5 = value
            case 6: g6 = value
            case 7: g7 = value
            default: break
            }
            groupCount += 1
        }

        @inline(__always)
        func groupAt(_ idx: Int) -> UInt16 {
            switch idx {
            case 0: return g0
            case 1: return g1
            case 2: return g2
            case 3: return g3
            case 4: return g4
            case 5: return g5
            case 6: return g6
            default: return g7
            }
        }

        var ellipsisPos = -1
        var i = start
        if buf[i] == 0x3A { // ':'
            guard buf[i + 1] == 0x3A else { return nil }
            ellipsisPos = 0
            i += 2
            if i == end {
                return (0, 0)
            }
        }

        while i < end {
            if groupCount >= 8 { return nil }
            let groupStart = i
            var val: UInt16 = 0
            var digits = 0
            var sawDot = false
            while i < end {
                let ch = buf[i]
                if ch == 0x3A { break } // ':'
                if ch == 0x2E { // '.'
                    sawDot = true
                    break
                }
                let nib = hexNibble(ch)
                if nib < 0 || digits == 4 { return nil }
                val = (val << 4) | UInt16(nib)
                digits += 1
                i += 1
            }
            if sawDot {
                if groupCount > 6 { return nil }
                guard let v4 = parseIPv4(buf, start: groupStart, end: end) else { return nil }
                appendGroup(UInt16((v4 >> 16) & 0xFFFF))
                appendGroup(UInt16(v4 & 0xFFFF))
                i = end
                break
            }
            if digits == 0 { return nil }
            appendGroup(val)
            if i == end { break }
            i += 1 // consume ':'
            if i == end { return nil }
            if buf[i] == 0x3A {
                if ellipsisPos >= 0 { return nil }
                ellipsisPos = groupCount
                i += 1
                if i == end { break }
                if buf[i] == 0x3A { return nil }
            }
        }

        if ellipsisPos < 0 {
            guard groupCount == 8 else { return nil }
        } else {
            guard groupCount < 8 else { return nil }
        }

        let zeros = 8 - groupCount
        var hi: UInt64 = 0
        var lo: UInt64 = 0
        var outIdx = 0

        @inline(__always)
        func emitWord(_ w: UInt16) {
            if outIdx < 4 {
                hi = (hi << 16) | UInt64(w)
            } else {
                lo = (lo << 16) | UInt64(w)
            }
            outIdx += 1
        }

        for idx in 0..<groupCount {
            if idx == ellipsisPos {
                for _ in 0..<zeros {
                    emitWord(0)
                }
            }
            emitWord(groupAt(idx))
        }
        if ellipsisPos == groupCount {
            for _ in 0..<zeros {
                emitWord(0)
            }
        }
        return (hi, lo)
    }

    /// Validates an IPv4 or IPv6 address (0 allocs).
    public static func isIP(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            parseIPv4(buf, start: 0, end: buf.count) != nil ||
                parseIPv6(buf, start: 0, end: buf.count, allowZone: true) != nil
        }
    }

    /// Validates a dotted-quad IPv4 address without leading zeros or zone IDs (0 allocs).
    public static func isIPv4(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            parseIPv4(buf, start: 0, end: buf.count) != nil
        }
    }

    /// Validates an IPv6 address (allowing standard forms and non-empty non-NUL zone IDs, 0 allocs).
    public static func isIPv6(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            parseIPv6(buf, start: 0, end: buf.count, allowZone: true) != nil
        }
    }

    /// Validates an IP string with optional version (`0` = any, `4` = IPv4, `6` = IPv6).
    public static func isIPVersion(_ str: String, _ ver: Int64) -> Bool {
        switch ver {
        case 0: return isIP(str)
        case 4: return isIPv4(str)
        case 6: return isIPv6(str)
        default: return false
        }
    }

    @inline(__always) public static func isIPBytes(_ raw: Data) -> Bool { raw.count == 4 || raw.count == 16 }
    @inline(__always) public static func isIPv4Bytes(_ raw: Data) -> Bool { raw.count == 4 }
    @inline(__always) public static func isIPv6Bytes(_ raw: Data) -> Bool { raw.count == 16 }

    public static func isIPWithPrefixLen(_ str: String) -> Bool { isIPPrefixCheck(str, 0, false) }
    public static func isIPv4WithPrefixLen(_ str: String) -> Bool { isIPPrefixCheck(str, 4, false) }
    public static func isIPv6WithPrefixLen(_ str: String) -> Bool { isIPPrefixCheck(str, 6, false) }
    public static func isIPPrefix(_ str: String) -> Bool { isIPPrefixCheck(str, 0, true) }
    public static func isIPv4Prefix(_ str: String) -> Bool { isIPPrefixCheck(str, 4, true) }
    public static func isIPv6Prefix(_ str: String) -> Bool { isIPPrefixCheck(str, 6, true) }

    /// Implements protovalidate's `isIpPrefix(version, strict)` semantics (0 allocs).
    public static func isIPPrefixCheck(_ str: String, _ ver: Int64, _ strict: Bool) -> Bool {
        guard ver == 0 || ver == 4 || ver == 6 else { return false }
        return withUTF8Bytes(str) { buf in
            let len = buf.count
            var slash = -1
            for i in 0..<len {
                let ch = buf[i]
                if ch == 0x25 { return false } // '%' forbidden in CIDR prefix
                if ch == 0x2F && slash < 0 { slash = i }
            }
            guard slash > 0 && slash < len - 1 else { return false }
            let pfxLen = parsePrefixLen(buf, start: slash + 1, end: len)
            guard pfxLen >= 0 else { return false }

            if ver == 0 || ver == 4 {
                if let v4 = parseIPv4(buf, start: 0, end: slash) {
                    guard pfxLen <= 32 else { return false }
                    if !strict || pfxLen == 32 { return true }
                    if pfxLen == 0 { return v4 == 0 }
                    let hostMask: UInt32 = 0xFFFF_FFFF >> UInt32(pfxLen)
                    return (v4 & hostMask) == 0
                }
                if ver == 4 { return false }
            }

            guard let v6 = parseIPv6(buf, start: 0, end: slash, allowZone: false), pfxLen <= 128 else {
                return false
            }
            if !strict || pfxLen == 128 { return true }
            if pfxLen == 0 { return v6.hi == 0 && v6.lo == 0 }
            if pfxLen < 64 {
                let hiHostMask: UInt64 = (UInt64(1) << UInt64(64 - pfxLen)) - 1
                return (v6.hi & hiHostMask) == 0 && v6.lo == 0
            }
            if pfxLen == 64 {
                return v6.lo == 0
            }
            let loHostMask: UInt64 = (UInt64(1) << UInt64(128 - pfxLen)) - 1
            return (v6.lo & loHostMask) == 0
        }
    }

    private static func parsePrefixLen(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> Int {
        let len = end - start
        guard len > 0 && len <= 3 else { return -1 }
        if len > 1 && buf[start] == 0x30 { return -1 }
        var val = 0
        for i in start..<end {
            let ch = buf[i]
            guard isASCIIDigit(ch) else { return -1 }
            val = val * 10 + Int(ch - 0x30)
        }
        return val
    }

    // MARK: Hostname / Address / HostAndPort / Email

    private static func isHostnameRange(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end rawEnd: Int) -> Bool {
        var end = rawEnd
        guard end > start else { return false }
        if buf[end - 1] == 0x2E { // trailing '.'
            end -= 1
        }
        let len = end - start
        guard len > 0 && len <= 253 else { return false }
        return validateDomainLabels(buf, start: start, end: end, rejectAllDigitsLast: true)
    }

    private static func validateDomainLabels(
        _ buf: UnsafeBufferPointer<UInt8>,
        start: Int,
        end: Int,
        rejectAllDigitsLast: Bool
    ) -> Bool {
        var allDigitsLast = true
        var labelLen = 0
        for i in start..<end {
            let ch = buf[i]
            if ch == 0x2E { // '.'
                if labelLen == 0 || labelLen > 63 || buf[i - 1] == 0x2D {
                    return false
                }
                labelLen = 0
                allDigitsLast = true
                continue
            }
            if labelLen == 0 && ch == 0x2D { // '-'
                return false
            }
            if !isASCIIDigit(ch) && !isASCIIAlpha(ch) && ch != 0x2D {
                return false
            }
            if !isASCIIDigit(ch) {
                allDigitsLast = false
            }
            labelLen += 1
        }
        if labelLen == 0 || labelLen > 63 || buf[end - 1] == 0x2D {
            return false
        }
        return !rejectAllDigitsLast || !allDigitsLast
    }

    /// Validates RFC 1034 / protovalidate hostnames (0 allocs).
    public static func isHostname(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            isHostnameRange(buf, start: 0, end: buf.count)
        }
    }

    /// Validates either a valid hostname or a valid IP address (0 allocs).
    public static func isAddress(_ str: String) -> Bool {
        isIP(str) || isHostname(str)
    }

    /// Validates `host:port` or `host` (when `portRequired` is `false`) per protovalidate (0 allocs).
    public static func isHostAndPort(_ str: String, _ portRequired: Bool) -> Bool {
        withUTF8Bytes(str) { buf in
            let len = buf.count
            guard len > 0 else { return false }
            if buf[0] == 0x5B { // '['
                var closeIdx = -1
                for i in stride(from: len - 1, through: 0, by: -1) where buf[i] == 0x5D { // ']'
                    closeIdx = i
                    break
                }
                guard closeIdx > 1, parseIPv6(buf, start: 1, end: closeIdx, allowZone: true) != nil else {
                    return false
                }
                if closeIdx + 1 == len {
                    return !portRequired
                }
                guard buf[closeIdx + 1] == 0x3A else { return false } // ':'
                return isValidPortNumber(buf, start: closeIdx + 2, end: len)
            }
            var colon = -1
            for i in stride(from: len - 1, through: 0, by: -1) where buf[i] == 0x3A { // ':'
                colon = i
                break
            }
            if colon < 0 {
                return !portRequired && (isHostnameRange(buf, start: 0, end: len) || parseIPv4(buf, start: 0, end: len) != nil)
            }
            let hostOK = isHostnameRange(buf, start: 0, end: colon) || parseIPv4(buf, start: 0, end: colon) != nil
            return hostOK && isValidPortNumber(buf, start: colon + 1, end: len)
        }
    }

    private static func isValidPortNumber(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> Bool {
        let len = end - start
        guard len > 0 && len <= 5 else { return false }
        if len > 1 && buf[start] == 0x30 { return false }
        var val = 0
        for i in start..<end {
            let ch = buf[i]
            guard isASCIIDigit(ch) else { return false }
            val = val * 10 + Int(ch - 0x30)
        }
        return val <= 65_535
    }

    /// Validates an email address per WHATWG HTML5 / protovalidate rules (0 allocs).
    public static func isEmail(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            let len = buf.count
            guard len > 0 else { return false }
            var at = -1
            for i in 0..<len where buf[i] == 0x40 { // '@'
                if at >= 0 { return false }
                at = i
            }
            guard at > 0 && at < len - 1 else { return false }
            for i in 0..<at {
                let ch = buf[i]
                if ch != 0x2E && !isEmailAText(ch) {
                    return false
                }
            }
            if buf[len - 1] == 0x2E { return false }
            return validateDomainLabels(buf, start: at + 1, end: len, rejectAllDigitsLast: false)
        }
    }

    private static func isEmailAText(_ ch: UInt8) -> Bool {
        if isASCIIAlpha(ch) || isASCIIDigit(ch) { return true }
        switch ch {
        case 0x21, 0x23, 0x24, 0x25, 0x26, 0x27, 0x2A, 0x2B, 0x2D, 0x2F,
             0x3D, 0x3F, 0x5E, 0x5F, 0x60, 0x7B, 0x7C, 0x7D, 0x7E:
            return true
        default:
            return false
        }
    }

    // MARK: RFC 3986 URI & URI Reference

    /// Validates an RFC 3986 absolute URI (0 allocs).
    public static func isURI(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            let len = buf.count
            guard len > 0 else { return false }
            var colon = -1
            for i in 0..<len where buf[i] == 0x3A {
                colon = i
                break
            }
            guard colon > 0 && isURIScheme(buf, start: 0, end: colon) else { return false }
            return validateURIRemainder(buf, start: colon + 1, end: len)
        }
    }

    /// Validates an RFC 3986 URI reference (absolute URI or relative reference, 0 allocs).
    public static func isURIRef(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            let len = buf.count
            if len == 0 { return true }
            let colon = leadingSchemeColon(buf, end: len)
            if colon >= 0 {
                guard colon > 0 && isURIScheme(buf, start: 0, end: colon) else { return false }
                return validateURIRemainder(buf, start: colon + 1, end: len)
            }
            return validateURIRemainder(buf, start: 0, end: len)
        }
    }

    private static func leadingSchemeColon(_ buf: UnsafeBufferPointer<UInt8>, end: Int) -> Int {
        for i in 0..<end {
            let ch = buf[i]
            if ch == 0x3A { return i } // ':'
            if ch == 0x2F || ch == 0x3F || ch == 0x23 { return -1 } // '/', '?', '#'
        }
        return -1
    }

    private static func isURIScheme(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> Bool {
        guard end > start && isASCIIAlpha(buf[start]) else { return false }
        for i in (start + 1)..<end {
            let ch = buf[i]
            if !isASCIIAlpha(ch) && !isASCIIDigit(ch) && ch != 0x2B && ch != 0x2D && ch != 0x2E {
                return false
            }
        }
        return true
    }

    private static func validateURIRemainder(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end rawEnd: Int) -> Bool {
        var end = rawEnd
        // Fragment
        for i in start..<end where buf[i] == 0x23 { // '#'
            if !isValidQueryOrFrag(buf, start: i + 1, end: end) { return false }
            end = i
            break
        }
        // Query
        for i in start..<end where buf[i] == 0x3F { // '?'
            if !isValidQueryOrFrag(buf, start: i + 1, end: end) { return false }
            end = i
            break
        }
        // Optional authority
        if end - start >= 2 && buf[start] == 0x2F && buf[start + 1] == 0x2F {
            let authStart = start + 2
            var authEnd = end
            for i in authStart..<end where buf[i] == 0x2F {
                authEnd = i
                break
            }
            guard isValidURIAuthority(buf, start: authStart, end: authEnd) else { return false }
            return isValidURIPath(buf, start: authEnd, end: end)
        }
        return isValidURIPath(buf, start: start, end: end)
    }

    private static func isValidURIAuthority(_ buf: UnsafeBufferPointer<UInt8>, start rawStart: Int, end: Int) -> Bool {
        var start = rawStart
        for i in start..<end where buf[i] == 0x40 { // '@'
            if !isValidUserInfo(buf, start: start, end: i) { return false }
            start = i + 1
            break
        }
        if start == end { return true }
        if buf[start] == 0x5B { // '['
            var closeIdx = -1
            for i in (start + 1)..<end where buf[i] == 0x5D { // ']'
                closeIdx = i
                break
            }
            guard closeIdx > start && isValidIPLiteral(buf, start: start + 1, end: closeIdx) else { return false }
            let remStart = closeIdx + 1
            if remStart == end { return true }
            guard buf[remStart] == 0x3A else { return false }
            return isAllASCIIDigits(buf, start: remStart + 1, end: end)
        }
        var colon = -1
        for i in stride(from: end - 1, through: start, by: -1) where buf[i] == 0x3A {
            colon = i
            break
        }
        let hostEnd = colon >= 0 ? colon : end
        let portStart = colon >= 0 ? colon + 1 : end
        return validatePctEncodedUTF8(buf, start: start, end: hostEnd, allowRaw: isRegNameChar) &&
            isAllASCIIDigits(buf, start: portStart, end: end)
    }

    private static func isAllASCIIDigits(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> Bool {
        for i in start..<end where !isASCIIDigit(buf[i]) {
            return false
        }
        return true
    }

    private static func isValidIPLiteral(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> Bool {
        guard end > start else { return false }
        let first = buf[start]
        if first == 0x76 || first == 0x56 { // 'v' / 'V'
            return isValidIPvFuture(buf, start: start, end: end)
        }
        var ipEnd = end
        for i in start..<end where buf[i] == 0x25 { // '%'
            guard i + 2 < end && buf[i + 1] == 0x32 && buf[i + 2] == 0x35 else { return false } // "%25"
            let zoneStart = i + 3
            guard zoneStart < end && validatePctEncodedUTF8(buf, start: zoneStart, end: end, allowRaw: isURIUnreserved) else {
                return false
            }
            ipEnd = i
            break
        }
        return parseIPv6(buf, start: start, end: ipEnd, allowZone: false) != nil
    }

    private static func isValidIPvFuture(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> Bool {
        var dot = -1
        for i in start..<end where buf[i] == 0x2E {
            dot = i
            break
        }
        guard dot > start + 1 && dot < end - 1 else { return false }
        for i in (start + 1)..<dot where !isHexDigit(buf[i]) {
            return false
        }
        for i in (dot + 1)..<end {
            let ch = buf[i]
            if !isURIUnreserved(ch) && !isURISubDelim(ch) && ch != 0x3A {
                return false
            }
        }
        return true
    }

    private static func isValidUserInfo(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> Bool {
        var i = start
        while i < end {
            let ch = buf[i]
            if ch == 0x25 {
                guard hasValidPctHex(buf, idx: i, end: end) else { return false }
                i += 3
                continue
            }
            if !isURIUnreserved(ch) && !isURISubDelim(ch) && ch != 0x3A {
                return false
            }
            i += 1
        }
        return true
    }

    private static func validatePctEncodedUTF8(
        _ buf: UnsafeBufferPointer<UInt8>,
        start: Int,
        end: Int,
        allowRaw: (UInt8) -> Bool
    ) -> Bool {
        var count = 0
        var b0: UInt8 = 0
        var b1: UInt8 = 0
        var b2: UInt8 = 0
        var want = 0

        var i = start
        while i < end {
            let ch = buf[i]
            let decoded: UInt8
            if ch == 0x25 { // '%'
                guard i + 2 < end else { return false }
                let hi = hexNibble(buf[i + 1])
                let lo = hexNibble(buf[i + 2])
                guard hi >= 0 && lo >= 0 else { return false }
                decoded = UInt8((hi << 4) | lo)
                i += 3
            } else if allowRaw(ch) {
                decoded = ch
                i += 1
            } else {
                return false
            }

            if count == 0 {
                if decoded < 0x80 { continue }
                if decoded < 0xC2 || decoded > 0xF4 { return false }
                b0 = decoded
                want = decoded < 0xE0 ? 2 : (decoded < 0xF0 ? 3 : 4)
                count = 1
                continue
            }
            if (decoded & 0xC0) != 0x80 { return false }
            if count == 1 {
                b1 = decoded
            } else if count == 2 {
                b2 = decoded
            }
            count += 1
            if count < want { continue }
            if want == 3 && !isValidUTF8ThreeByte(b0, b1, b2) { return false }
            if want == 4 && !isValidUTF8FourByte(b0, b1, b2, decoded) { return false }
            count = 0
        }
        return count == 0
    }

    @inline(__always)
    private static func hasValidPctHex(_ buf: UnsafeBufferPointer<UInt8>, idx: Int, end: Int) -> Bool {
        idx + 2 < end && isHexDigit(buf[idx + 1]) && isHexDigit(buf[idx + 2])
    }

    private static func isValidURIPath(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> Bool {
        var i = start
        while i < end {
            let ch = buf[i]
            if ch == 0x25 {
                guard hasValidPctHex(buf, idx: i, end: end) else { return false }
                i += 3
                continue
            }
            if !isURIPChar(ch) && ch != 0x2F { return false }
            i += 1
        }
        return true
    }

    private static func isValidQueryOrFrag(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> Bool {
        var i = start
        while i < end {
            let ch = buf[i]
            if ch == 0x25 {
                guard hasValidPctHex(buf, idx: i, end: end) else { return false }
                i += 3
                continue
            }
            if !isURIPChar(ch) && ch != 0x2F && ch != 0x3F { return false }
            i += 1
        }
        return true
    }

    @inline(__always)
    private static func isURIPChar(_ ch: UInt8) -> Bool {
        isURIUnreserved(ch) || isURISubDelim(ch) || ch == 0x3A || ch == 0x40
    }

    @inline(__always)
    private static func isRegNameChar(_ ch: UInt8) -> Bool {
        isURIUnreserved(ch) || isURISubDelim(ch)
    }

    @inline(__always)
    private static func isURIUnreserved(_ ch: UInt8) -> Bool {
        isASCIIAlpha(ch) || isASCIIDigit(ch) || ch == 0x2D || ch == 0x2E || ch == 0x5F || ch == 0x7E
    }

    @inline(__always)
    private static func isURISubDelim(_ ch: UInt8) -> Bool {
        switch ch {
        case 0x21, 0x24, 0x26, 0x27, 0x28, 0x29, 0x2A, 0x2B, 0x2C, 0x3B, 0x3D:
            return true
        default:
            return false
        }
    }

    // MARK: Protobuf FQN & HTTP Header Validators

    /// Validates a protobuf fully qualified identifier without leading dot (e.g. `"foo.bar.Baz"`, 0 allocs).
    public static func isProtobufFQN(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            let len = buf.count
            guard len > 0 && buf[0] != 0x2E && buf[len - 1] != 0x2E else { return false }
            return isProtoIdentChain(buf, start: 0, end: len)
        }
    }

    /// Validates a protobuf FQN with a required leading dot (e.g. `".foo.bar.Baz"`, 0 allocs).
    public static func isProtobufDotFQN(_ str: String) -> Bool {
        withUTF8Bytes(str) { buf in
            let len = buf.count
            guard len >= 2 && buf[0] == 0x2E && buf[len - 1] != 0x2E else { return false }
            return isProtoIdentChain(buf, start: 1, end: len)
        }
    }

    private static func isProtoIdentChain(_ buf: UnsafeBufferPointer<UInt8>, start: Int, end: Int) -> Bool {
        var atStart = true
        for i in start..<end {
            let ch = buf[i]
            if ch == 0x2E { // '.'
                if atStart { return false }
                atStart = true
                continue
            }
            if !isASCIIAlpha(ch) && ch != 0x5F && (atStart || !isASCIIDigit(ch)) {
                return false
            }
            atStart = false
        }
        return !atStart
    }

    /// Validates HTTP header names (strict RFC 9110 tchar or non-strict no NUL/CR/LF, 0 allocs).
    public static func isHTTPHeaderName(_ str: String, _ strict: Bool) -> Bool {
        withUTF8Bytes(str) { buf in
            let len = buf.count
            guard len > 0 else { return false }
            if !strict {
                return hasNoNULOrCRLF(buf)
            }
            var start = 0
            if buf[0] == 0x3A { // HTTP/2 pseudo-header ':'
                guard len > 1 else { return false }
                start = 1
            }
            for i in start..<len where !isHTTPTChar(buf[i]) {
                return false
            }
            return true
        }
    }

    /// Validates HTTP header field values (strict visible ASCII/HTAB/SP/obs-text or non-strict no NUL/CR/LF, 0 allocs).
    public static func isHTTPHeaderValue(_ str: String, _ strict: Bool) -> Bool {
        withUTF8Bytes(str) { buf in
            if !strict {
                return hasNoNULOrCRLF(buf)
            }
            for i in 0..<buf.count {
                let ch = buf[i]
                if ch != 0x09 && (ch < 0x20 || ch == 0x7F) {
                    return false
                }
            }
            return true
        }
    }

    private static func hasNoNULOrCRLF(_ buf: UnsafeBufferPointer<UInt8>) -> Bool {
        for i in 0..<buf.count {
            let ch = buf[i]
            if ch == 0x00 || ch == 0x0D || ch == 0x0A {
                return false
            }
        }
        return true
    }

    private static func isHTTPTChar(_ ch: UInt8) -> Bool {
        if isASCIIAlpha(ch) || isASCIIDigit(ch) { return true }
        switch ch {
        case 0x21, 0x23, 0x24, 0x25, 0x26, 0x27, 0x2A, 0x2B,
             0x2D, 0x2E, 0x5E, 0x5F, 0x60, 0x7C, 0x7E:
            return true
        default:
            return false
        }
    }

    // MARK: Floats & Bytes

    @inline(__always) public static func isFinite32(_ val: Float) -> Bool { val.isFinite }
    @inline(__always) public static func isFinite64(_ val: Double) -> Bool { val.isFinite }

    /// Implements CEL `isInf(sign)` semantics (`sign == 0`: any Inf, `> 0`: +Inf, `< 0`: -Inf).
    public static func isInfFloat64(_ val: Double, _ sign: Int64 = 0) -> Bool {
        if sign > 0 { return val == Double.infinity }
        if sign < 0 { return val == -Double.infinity }
        return val.isInfinite
    }

    public static func bytesHasPrefix(_ raw: Data, _ prefix: Data) -> Bool {
        guard prefix.count <= raw.count else { return false }
        if prefix.isEmpty { return true }
        return raw.withUnsafeBytes { rBuf in
            prefix.withUnsafeBytes { pBuf in
                let r = rBuf.bindMemory(to: UInt8.self)
                let p = pBuf.bindMemory(to: UInt8.self)
                for i in 0..<p.count where r[i] != p[i] {
                    return false
                }
                return true
            }
        }
    }

    public static func bytesHasSuffix(_ raw: Data, _ suffix: Data) -> Bool {
        let offset = raw.count - suffix.count
        guard offset >= 0 else { return false }
        if suffix.isEmpty { return true }
        return raw.withUnsafeBytes { rBuf in
            suffix.withUnsafeBytes { pBuf in
                let r = rBuf.bindMemory(to: UInt8.self)
                let p = pBuf.bindMemory(to: UInt8.self)
                for i in 0..<p.count where r[offset + i] != p[i] {
                    return false
                }
                return true
            }
        }
    }

    public static func bytesContains(_ raw: Data, _ sub: Data) -> Bool {
        if sub.isEmpty { return true }
        guard sub.count <= raw.count else { return false }
        return raw.withUnsafeBytes { rBuf in
            sub.withUnsafeBytes { pBuf in
                bytesContainBuffer(rBuf.bindMemory(to: UInt8.self), pBuf.bindMemory(to: UInt8.self))
            }
        }
    }

    private static func bytesContainBuffer(
        _ haystack: UnsafeBufferPointer<UInt8>,
        _ needle: UnsafeBufferPointer<UInt8>
    ) -> Bool {
        let subLen = needle.count
        if subLen == 0 { return true }
        let limit = haystack.count - subLen
        guard limit >= 0 else { return false }
        let first = needle[0]
        for i in 0...limit where haystack[i] == first {
            var matched = true
            var j = 1
            while j < subLen {
                if haystack[i + j] != needle[j] {
                    matched = false
                    break
                }
                j += 1
            }
            if matched { return true }
        }
        return false
    }

    // MARK: Uniqueness Helpers (Zero Allocations for <= 16 items)

    /// Checks uniqueness of hashable items (0 allocations for <= 16 items).
    public static func uniqueValues<T: Hashable>(_ items: [T]) -> Bool {
        let count = items.count
        if count <= 1 { return true }
        if count <= 16 {
            for i in 0..<count {
                let left = items[i]
                for j in (i + 1)..<count where left == items[j] {
                    return false
                }
            }
            return true
        }
        var seen = Set<T>(minimumCapacity: count)
        for item in items {
            if !seen.insert(item).inserted {
                return false
            }
        }
        return true
    }

    /// Checks uniqueness of `String` items by exact UTF-8 byte sequence (never Unicode canonical equivalence).
    public static func uniqueStrings(_ items: [String]) -> Bool {
        let count = items.count
        if count <= 1 { return true }
        if count <= 16 {
            for i in 0..<count {
                let left = items[i]
                for j in (i + 1)..<count where stringEqual(left, items[j]) {
                    return false
                }
            }
            return true
        }
        var seen = Set<[UInt8]>(minimumCapacity: count)
        for item in items {
            if !seen.insert(Array(item.utf8)).inserted {
                return false
            }
        }
        return true
    }

    /// Checks uniqueness of `Float` items with IEEE-754 `NaN != NaN` semantics.
    public static func uniqueFloats(_ items: [Float]) -> Bool {
        let count = items.count
        if count <= 1 { return true }
        if count <= 16 {
            for i in 0..<count {
                let left = items[i]
                if left.isNaN { continue }
                for j in (i + 1)..<count where left == items[j] {
                    return false
                }
            }
            return true
        }
        var seen = Set<Float>(minimumCapacity: count)
        for item in items {
            if item.isNaN { continue }
            let normalized: Float = item == 0 ? 0 : item
            if !seen.insert(normalized).inserted {
                return false
            }
        }
        return true
    }

    /// Checks uniqueness of `Double` items with IEEE-754 `NaN != NaN` semantics.
    public static func uniqueDoubles(_ items: [Double]) -> Bool {
        let count = items.count
        if count <= 1 { return true }
        if count <= 16 {
            for i in 0..<count {
                let left = items[i]
                if left.isNaN { continue }
                for j in (i + 1)..<count where left == items[j] {
                    return false
                }
            }
            return true
        }
        var seen = Set<Double>(minimumCapacity: count)
        for item in items {
            if item.isNaN { continue }
            let normalized: Double = item == 0 ? 0 : item
            if !seen.insert(normalized).inserted {
                return false
            }
        }
        return true
    }

    /// Checks uniqueness of `Data` items (0 allocations for <= 16 items).
    public static func uniqueBytes(_ items: [Data]) -> Bool {
        uniqueValues(items)
    }

    // MARK: FieldMask Helpers

    /// Implements protovalidate's `FieldMask` `in` / `not_in` prefix matching.
    public static func fieldMaskMatchesAny(_ path: String, _ list: [String]) -> Bool {
        withUTF8Bytes(path) { pBuf in
            for entry in list {
                let matched = withUTF8Bytes(entry) { eBuf -> Bool in
                    guard pBuf.count >= eBuf.count else { return false }
                    for i in 0..<eBuf.count where pBuf[i] != eBuf[i] {
                        return false
                    }
                    return pBuf.count == eBuf.count || pBuf[eBuf.count] == 0x2E // '.'
                }
                if matched { return true }
            }
            return false
        }
    }

    /// Compares two `FieldMask` path arrays element-for-element.
    public static func fieldMaskEqual(_ left: [String], _ right: [String]) -> Bool {
        guard left.count == right.count else { return false }
        for i in 0..<left.count where !stringEqual(left[i], right[i]) {
            return false
        }
        return true
    }

    // MARK: CEL Throwing Arithmetic, Indexing & Casting Helpers

    public static func celAdd(_ lhs: Int64, _ rhs: Int64) throws -> Int64 {
        let (res, overflow) = lhs.addingReportingOverflow(rhs)
        if overflow { throw ValidationRuntimeError("int64 overflow") }
        return res
    }

    public static func celSub(_ lhs: Int64, _ rhs: Int64) throws -> Int64 {
        let (res, overflow) = lhs.subtractingReportingOverflow(rhs)
        if overflow { throw ValidationRuntimeError("int64 overflow") }
        return res
    }

    public static func celMul(_ lhs: Int64, _ rhs: Int64) throws -> Int64 {
        let (res, overflow) = lhs.multipliedReportingOverflow(by: rhs)
        if overflow { throw ValidationRuntimeError("int64 overflow") }
        return res
    }

    public static func celDiv(_ lhs: Int64, _ rhs: Int64) throws -> Int64 {
        if rhs == 0 { throw ValidationRuntimeError("division by zero") }
        if lhs == Int64.min && rhs == -1 { throw ValidationRuntimeError("int64 overflow") }
        return lhs / rhs
    }

    public static func celMod(_ lhs: Int64, _ rhs: Int64) throws -> Int64 {
        if rhs == 0 { throw ValidationRuntimeError("modulo by zero") }
        if lhs == Int64.min && rhs == -1 { throw ValidationRuntimeError("int64 overflow") }
        return lhs % rhs
    }

    public static func celNeg(_ val: Int64) throws -> Int64 {
        if val == Int64.min { throw ValidationRuntimeError("int64 overflow") }
        return -val
    }

    public static func celAddU(_ lhs: UInt64, _ rhs: UInt64) throws -> UInt64 {
        let (res, overflow) = lhs.addingReportingOverflow(rhs)
        if overflow { throw ValidationRuntimeError("uint64 overflow") }
        return res
    }

    public static func celSubU(_ lhs: UInt64, _ rhs: UInt64) throws -> UInt64 {
        let (res, overflow) = lhs.subtractingReportingOverflow(rhs)
        if overflow { throw ValidationRuntimeError("uint64 overflow") }
        return res
    }

    public static func celMulU(_ lhs: UInt64, _ rhs: UInt64) throws -> UInt64 {
        let (res, overflow) = lhs.multipliedReportingOverflow(by: rhs)
        if overflow { throw ValidationRuntimeError("uint64 overflow") }
        return res
    }

    public static func celDivU(_ lhs: UInt64, _ rhs: UInt64) throws -> UInt64 {
        if rhs == 0 { throw ValidationRuntimeError("division by zero") }
        return lhs / rhs
    }

    public static func celModU(_ lhs: UInt64, _ rhs: UInt64) throws -> UInt64 {
        if rhs == 0 { throw ValidationRuntimeError("modulo by zero") }
        return lhs % rhs
    }

    public static func celListIndex<T>(_ arr: [T], _ idx: Int64) throws -> T {
        guard idx >= 0 && idx < Int64(arr.count) else {
            throw ValidationRuntimeError("index out of bounds: \(idx)")
        }
        return arr[Int(idx)]
    }

    public static func celMapLookup<K: Hashable, V>(_ dict: [K: V], _ key: K) throws -> V {
        guard let val = dict[key] else {
            throw ValidationRuntimeError("no such key: \(key)")
        }
        return val
    }

    public static func celMapLookupInt32<V>(_ dict: [Int32: V], _ key: Int64) throws -> V {
        guard let k32 = Int32(exactly: key), let val = dict[k32] else {
            throw ValidationRuntimeError("no such key: \(key)")
        }
        return val
    }

    public static func celMapLookupUInt32<V>(_ dict: [UInt32: V], _ key: UInt64) throws -> V {
        guard let k32 = UInt32(exactly: key), let val = dict[k32] else {
            throw ValidationRuntimeError("no such key: \(key)")
        }
        return val
    }

    public static func celMapContainsInt32<V>(_ dict: [Int32: V], _ key: Int64) -> Bool {
        guard let k32 = Int32(exactly: key) else { return false }
        return dict[k32] != nil
    }

    public static func celMapContainsUInt32<V>(_ dict: [UInt32: V], _ key: UInt64) -> Bool {
        guard let k32 = UInt32(exactly: key) else { return false }
        return dict[k32] != nil
    }

    public static func celToInt64(_ val: Int64) -> Int64 { val }

    public static func celToInt64(_ val: UInt64) throws -> Int64 {
        guard let out = Int64(exactly: val) else {
            throw ValidationRuntimeError("range error converting uint64 to int64")
        }
        return out
    }

    public static func celToInt64(_ val: Double) throws -> Int64 {
        guard val.isFinite else {
            throw ValidationRuntimeError("range error converting non-finite double to int64")
        }
        let trunc = val.rounded(.towardZero)
        guard trunc >= Double(Int64.min) && trunc < 9_223_372_036_854_775_808.0 else {
            throw ValidationRuntimeError("range error converting double to int64")
        }
        return Int64(trunc)
    }

    public static func celToInt64(_ val: String) throws -> Int64 {
        guard let out = Int64(val) else {
            throw ValidationRuntimeError("cannot parse int64 from \(val)")
        }
        return out
    }

    public static func celToInt64(_ val: EVTimestamp) -> Int64 {
        val.unixSeconds
    }

    public static func celToUInt64(_ val: UInt64) -> UInt64 { val }

    public static func celToUInt64(_ val: Int64) throws -> UInt64 {
        guard let out = UInt64(exactly: val) else {
            throw ValidationRuntimeError("range error converting int64 to uint64")
        }
        return out
    }

    public static func celToUInt64(_ val: Double) throws -> UInt64 {
        guard val.isFinite else {
            throw ValidationRuntimeError("range error converting non-finite double to uint64")
        }
        let trunc = val.rounded(.towardZero)
        guard trunc >= 0.0 && trunc < 18_446_744_073_709_551_616.0 else {
            throw ValidationRuntimeError("range error converting double to uint64")
        }
        return UInt64(trunc)
    }

    public static func celToUInt64(_ val: String) throws -> UInt64 {
        guard let out = UInt64(val) else {
            throw ValidationRuntimeError("cannot parse uint64 from \(val)")
        }
        return out
    }

    public static func celToDouble(_ val: Double) -> Double { val }
    public static func celToDouble(_ val: Int64) -> Double { Double(val) }
    public static func celToDouble(_ val: UInt64) -> Double { Double(val) }
    public static func celToDouble(_ val: String) throws -> Double {
        guard let out = Double(val) else {
            throw ValidationRuntimeError("cannot parse double from \(val)")
        }
        return out
    }

    public static func celToBool(_ val: Bool) -> Bool { val }
    public static func celToBool(_ val: String) throws -> Bool {
        switch val {
        case "1", "t", "T", "true", "TRUE", "True": return true
        case "0", "f", "F", "false", "FALSE", "False": return false
        default: throw ValidationRuntimeError("cannot parse bool from \(val)")
        }
    }

    public static func celToBytes(_ val: String) -> Data { Data(val.utf8) }
    public static func celToBytes(_ val: Data) -> Data { val }

    public static func celToString(_ val: Any) throws -> String {
        if let str = val as? String { return str }
        if let data = val as? Data {
            guard let decoded = decodeUTF8Strict(data) else {
                throw ValidationRuntimeError("invalid UTF-8 bytes in string() conversion")
            }
            return decoded
        }
        return String(describing: val)
    }

    // MARK: CEL String Extension Helpers (Unicode Scalar Semantics)

    /// ASCII-only lowercase helper for CEL `strings.lowerAscii()`.
    public static func celLowerAscii(_ str: String) -> String {
        var bytes = Array(str.utf8)
        var changed = false
        for i in 0..<bytes.count {
            let b = bytes[i]
            if b >= 0x41 && b <= 0x5A {
                bytes[i] = b + 32
                changed = true
            }
        }
        return changed ? String(decoding: bytes, as: UTF8.self) : str
    }

    /// ASCII-only uppercase helper for CEL `strings.upperAscii()`.
    public static func celUpperAscii(_ str: String) -> String {
        var bytes = Array(str.utf8)
        var changed = false
        for i in 0..<bytes.count {
            let b = bytes[i]
            if b >= 0x61 && b <= 0x7A {
                bytes[i] = b - 32
                changed = true
            }
        }
        return changed ? String(decoding: bytes, as: UTF8.self) : str
    }

    /// Unicode-whitespace trim helper for CEL `strings.trim()` (operates on Unicode scalars).
    public static func celTrim(_ str: String) -> String {
        let scalars = str.unicodeScalars
        var start = scalars.startIndex
        var end = scalars.endIndex
        while start < end && scalars[start].properties.isWhitespace {
            start = scalars.index(after: start)
        }
        while end > start {
            let prev = scalars.index(before: end)
            if scalars[prev].properties.isWhitespace {
                end = prev
            } else {
                break
            }
        }
        return String(scalars[start..<end])
    }

    /// CEL `strings.split(sep, limit?)` helper operating on exact UTF-8 bytes / Unicode scalars.
    public static func celSplit(_ str: String, _ sep: String, _ limit: Int64? = nil) -> [String] {
        if let lim = limit {
            if lim == 0 { return [] }
            if lim == 1 { return [str] }
        }
        let maxParts = (limit != nil && limit! > 0) ? Int(limit!) : -1
        if sep.isEmpty {
            let scalars = Array(str.unicodeScalars)
            if maxParts < 0 || scalars.count <= maxParts {
                return scalars.map { String($0) }
            }
            var parts: [String] = []
            parts.reserveCapacity(maxParts)
            for i in 0..<(maxParts - 1) {
                parts.append(String(scalars[i]))
            }
            parts.append(String(String.UnicodeScalarView(scalars[(maxParts - 1)...])))
            return parts
        }
        let sBytes = Array(str.utf8)
        let sepBytes = Array(sep.utf8)
        var parts: [String] = []
        var pos = 0
        while pos <= sBytes.count {
            if maxParts > 0 && parts.count == maxParts - 1 {
                break
            }
            if let found = findBytesIndex(sBytes, sepBytes, from: pos) {
                parts.append(String(decoding: sBytes[pos..<found], as: UTF8.self))
                pos = found + sepBytes.count
            } else {
                break
            }
        }
        parts.append(String(decoding: sBytes[pos..<sBytes.count], as: UTF8.self))
        return parts
    }

    /// CEL `strings.replace(old, new, limit?)` helper operating on exact UTF-8 bytes / Unicode scalars.
    public static func celReplace(_ str: String, _ oldSub: String, _ newSub: String, _ limit: Int64? = nil) -> String {
        let lim = limit ?? -1
        if lim == 0 { return str }
        if oldSub.isEmpty {
            let scalars = Array(str.unicodeScalars)
            var out = ""
            var rem = lim
            for i in 0...scalars.count {
                if rem != 0 {
                    out.append(newSub)
                    if rem > 0 { rem -= 1 }
                }
                if i < scalars.count {
                    out.unicodeScalars.append(scalars[i])
                }
            }
            return out
        }
        let sBytes = Array(str.utf8)
        let oldBytes = Array(oldSub.utf8)
        let newBytes = Array(newSub.utf8)
        var out: [UInt8] = []
        out.reserveCapacity(sBytes.count)
        var pos = 0
        var rem = lim
        while rem != 0 {
            guard let found = findBytesIndex(sBytes, oldBytes, from: pos) else {
                break
            }
            out.append(contentsOf: sBytes[pos..<found])
            out.append(contentsOf: newBytes)
            pos = found + oldBytes.count
            if rem > 0 { rem -= 1 }
        }
        out.append(contentsOf: sBytes[pos..<sBytes.count])
        return String(decoding: out, as: UTF8.self)
    }

    /// CEL `strings.indexOf(sub, offset?)` measured in Unicode scalar indices.
    public static func celIndexOf(_ str: String, _ sub: String, _ offset: Int64 = 0) -> Int64 {
        let scalars = str.unicodeScalars
        let total = Int64(scalars.count)
        guard offset >= 0 && offset <= total else { return -1 }
        let startScalarIdx = scalars.index(scalars.startIndex, offsetBy: Int(offset))
        let sBytes = Array(str.utf8)
        let startByteOffset = str.utf8.distance(from: str.utf8.startIndex, to: startScalarIdx.samePosition(in: str.utf8) ?? str.utf8.endIndex)
        let subBytes = Array(sub.utf8)
        if subBytes.isEmpty { return offset }
        guard let foundByte = findBytesIndex(sBytes, subBytes, from: startByteOffset) else { return -1 }
        return Int64(String(decoding: sBytes[0..<foundByte], as: UTF8.self).unicodeScalars.count)
    }

    /// CEL `strings.lastIndexOf(sub, offset?)` measured in Unicode scalar indices.
    public static func celLastIndexOf(_ str: String, _ sub: String, _ offset: Int64? = nil) -> Int64 {
        let scalars = str.unicodeScalars
        let total = Int64(scalars.count)
        let maxScalarOffset: Int64
        if let off = offset {
            guard off >= 0 && off <= total else { return -1 }
            maxScalarOffset = off
        } else {
            maxScalarOffset = total
        }
        let subBytes = Array(sub.utf8)
        if subBytes.isEmpty { return maxScalarOffset }
        let sBytes = Array(str.utf8)
        let maxScalarIdx = scalars.index(scalars.startIndex, offsetBy: Int(maxScalarOffset))
        let maxByteOffset = str.utf8.distance(from: str.utf8.startIndex, to: maxScalarIdx.samePosition(in: str.utf8) ?? str.utf8.endIndex)
        let searchLimit = min(maxByteOffset, sBytes.count - subBytes.count)
        guard searchLimit >= 0 else { return -1 }
        for i in stride(from: searchLimit, through: 0, by: -1) where sBytes[i] == subBytes[0] {
            var matched = true
            var j = 1
            while j < subBytes.count {
                if sBytes[i + j] != subBytes[j] {
                    matched = false
                    break
                }
                j += 1
            }
            if matched {
                return Int64(String(decoding: sBytes[0..<i], as: UTF8.self).unicodeScalars.count)
            }
        }
        return -1
    }

    /// CEL `strings.substring(start, end?)` measured in Unicode scalar indices.
    public static func celSubstring(_ str: String, _ start: Int64, _ end: Int64? = nil) throws -> String {
        let scalars = Array(str.unicodeScalars)
        let count = Int64(scalars.count)
        let s = Int(start)
        let e = Int(end ?? count)
        guard start >= 0 && start <= count && Int64(e) >= start && Int64(e) <= count else {
            throw ValidationRuntimeError("substring index out of bounds")
        }
        return String(String.UnicodeScalarView(scalars[s..<e]))
    }

    /// CEL `strings.charAt(index)` measured in Unicode scalar indices.
    public static func celCharAt(_ str: String, _ index: Int64) throws -> String {
        let scalars = Array(str.unicodeScalars)
        let count = Int64(scalars.count)
        guard index >= 0 && index <= count else {
            throw ValidationRuntimeError("charAt index out of bounds")
        }
        if index == count { return "" }
        return String(scalars[Int(index)])
    }

    /// CEL `strings.reverse()` preserving Unicode scalar order.
    public static func celReverse(_ str: String) -> String {
        String(String.UnicodeScalarView(str.unicodeScalars.reversed()))
    }

    /// CEL `list.join(sep?)` helper.
    public static func celJoin(_ items: [String], _ sep: String = "") -> String {
        items.joined(separator: sep)
    }

    /// Basic CEL `strings.format("%s %d", args...)` formatting for AOT CEL messages.
    public static func celFormat(_ format: String, _ args: Any...) throws -> String {
        let scalars = Array(format.unicodeScalars)
        var out = ""
        var argIdx = 0
        var i = 0
        while i < scalars.count {
            let sc = scalars[i]
            if sc != "%" || i + 1 >= scalars.count {
                out.unicodeScalars.append(sc)
                i += 1
                continue
            }
            i += 1
            let verb = scalars[i]
            i += 1
            if verb == "%" {
                out.append("%")
                continue
            }
            if argIdx >= args.count {
                out.append("%")
                out.unicodeScalars.append(verb)
                continue
            }
            let val = args[argIdx]
            argIdx += 1
            out.append(try formatCELVerb(verb, val))
        }
        return out
    }

    private static func formatCELVerb(_ verb: UnicodeScalar, _ val: Any) throws -> String {
        switch verb {
        case "s":
            return try celToString(val)
        case "d":
            if let v = val as? Int64 { return String(v) }
            if let v = val as? UInt64 { return String(v) }
            if let v = val as? Int32 { return String(v) }
            if let v = val as? UInt32 { return String(v) }
            return String(describing: val)
        case "f":
            if let v = val as? Double { return String(format: "%f", v) }
            if let v = val as? Float { return String(format: "%f", Double(v)) }
            return String(describing: val)
        case "x":
            if let v = val as? Int64 { return String(v, radix: 16, uppercase: false) }
            if let v = val as? UInt64 { return String(v, radix: 16, uppercase: false) }
            return String(describing: val)
        case "X":
            if let v = val as? Int64 { return String(v, radix: 16, uppercase: true) }
            if let v = val as? UInt64 { return String(v, radix: 16, uppercase: true) }
            return String(describing: val)
        default:
            return String(describing: val)
        }
    }

    private static func findBytesIndex(_ haystack: [UInt8], _ needle: [UInt8], from start: Int) -> Int? {
        let subLen = needle.count
        if subLen == 0 { return start }
        let limit = haystack.count - subLen
        guard start <= limit else { return nil }
        let first = needle[0]
        for i in start...limit where haystack[i] == first {
            var matched = true
            var j = 1
            while j < subLen {
                if haystack[i + j] != needle[j] {
                    matched = false
                    break
                }
                j += 1
            }
            if matched { return i }
        }
        return nil
    }
}
