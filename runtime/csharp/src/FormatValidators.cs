using System;
using System.Collections;
using System.Collections.Generic;
using System.Globalization;
using System.Runtime.CompilerServices;
using System.Text;
using System.Text.RegularExpressions;
using System.Text.Unicode;
using Google.Protobuf;
using Google.Protobuf.WellKnownTypes;

namespace EasyP.Validate.Runtime
{
    /// <summary>
    /// Full nanosecond-precision UTC instant matching <c>google.protobuf.Timestamp</c>
    /// without <see cref="DateTimeOffset"/>'s 100-nanosecond tick truncation.
    /// </summary>
    public readonly struct ProtoInstant : IComparable<ProtoInstant>, IEquatable<ProtoInstant>
    {
        private const int NanosPerSecond = 1_000_000_000;
        private const long UnixEpochTicks = 621_355_968_000_000_000L; // DateTime.UnixEpoch.Ticks

        public static readonly ProtoInstant Epoch = new ProtoInstant(0L, 0);

        public ProtoInstant(long seconds, long nanos)
        {
            long carry = nanos / NanosPerSecond;
            long rem = nanos % NanosPerSecond;
            if (rem < 0L)
            {
                rem += NanosPerSecond;
                carry -= 1L;
            }
            Seconds = seconds + carry;
            Nanos = (int)rem;
        }

        public long Seconds { get; }
        public int Nanos { get; }

        public static ProtoInstant UtcNow() => FromDateTimeOffset(DateTimeOffset.UtcNow);

        public static ProtoInstant FromDateTimeOffset(DateTimeOffset dto)
        {
            long ticks = dto.UtcTicks - UnixEpochTicks;
            long secs = Math.DivRem(ticks, TimeSpan.TicksPerSecond, out long remTicks);
            if (remTicks < 0L)
            {
                secs -= 1L;
                remTicks += TimeSpan.TicksPerSecond;
            }
            return new ProtoInstant(secs, remTicks * 100L);
        }

        public static ProtoInstant FromTimestamp(Timestamp? ts)
        {
            return ts is null ? Epoch : new ProtoInstant(ts.Seconds, ts.Nanos);
        }

        public ProtoInstant Plus(ProtoDuration dur) => new ProtoInstant(Seconds + dur.Seconds, (long)Nanos + dur.Nanos);

        public ProtoInstant Minus(ProtoDuration dur) => new ProtoInstant(Seconds - dur.Seconds, (long)Nanos - dur.Nanos);

        public ProtoDuration Minus(ProtoInstant other) => new ProtoDuration(Seconds - other.Seconds, (long)Nanos - other.Nanos);

        public int CompareTo(ProtoInstant other)
        {
            int cmp = Seconds.CompareTo(other.Seconds);
            return cmp != 0 ? cmp : Nanos.CompareTo(other.Nanos);
        }

        public bool Equals(ProtoInstant other) => Seconds == other.Seconds && Nanos == other.Nanos;
        public override bool Equals(object? obj) => obj is ProtoInstant other && Equals(other);
        public override int GetHashCode() => HashCode.Combine(Seconds, Nanos);

        public static bool operator ==(ProtoInstant left, ProtoInstant right) => left.Equals(right);
        public static bool operator !=(ProtoInstant left, ProtoInstant right) => !left.Equals(right);
        public static bool operator <(ProtoInstant left, ProtoInstant right) => left.CompareTo(right) < 0;
        public static bool operator <=(ProtoInstant left, ProtoInstant right) => left.CompareTo(right) <= 0;
        public static bool operator >(ProtoInstant left, ProtoInstant right) => left.CompareTo(right) > 0;
        public static bool operator >=(ProtoInstant left, ProtoInstant right) => left.CompareTo(right) >= 0;
        public static ProtoInstant operator +(ProtoInstant left, ProtoDuration right) => left.Plus(right);
        public static ProtoInstant operator +(ProtoDuration left, ProtoInstant right) => right.Plus(left);
        public static ProtoInstant operator -(ProtoInstant left, ProtoDuration right) => left.Minus(right);
        public static ProtoDuration operator -(ProtoInstant left, ProtoInstant right) => left.Minus(right);

        public override string ToString() => FormatValidators.FormatCelTimestamp(this);
    }

    /// <summary>
    /// Full nanosecond-precision signed duration matching <c>google.protobuf.Duration</c>
    /// without <see cref="TimeSpan"/>'s 100-nanosecond tick truncation.
    /// Internally normalized so <c>0 &lt;= Nanos &lt; 1_000_000_000</c>.
    /// </summary>
    public readonly struct ProtoDuration : IComparable<ProtoDuration>, IEquatable<ProtoDuration>
    {
        private const int NanosPerSecond = 1_000_000_000;

        public static readonly ProtoDuration Zero = new ProtoDuration(0L, 0L);

        public ProtoDuration(long seconds, long nanos)
        {
            long carry = nanos / NanosPerSecond;
            long rem = nanos % NanosPerSecond;
            if (rem < 0L)
            {
                rem += NanosPerSecond;
                carry -= 1L;
            }
            Seconds = seconds + carry;
            Nanos = (int)rem;
        }

        public long Seconds { get; }
        public int Nanos { get; }

        public static ProtoDuration FromNanos(long nanos) => new ProtoDuration(0L, nanos);

        public static ProtoDuration FromDuration(Duration? dur)
        {
            return dur is null ? Zero : new ProtoDuration(dur.Seconds, dur.Nanos);
        }

        public ProtoDuration Negate()
        {
            return Nanos == 0
                ? new ProtoDuration(-Seconds, 0L)
                : new ProtoDuration(-Seconds - 1L, NanosPerSecond - Nanos);
        }

        public ProtoDuration Abs() => Seconds < 0L ? Negate() : this;

        public ProtoDuration Plus(ProtoDuration other) => new ProtoDuration(Seconds + other.Seconds, (long)Nanos + other.Nanos);

        public ProtoDuration Minus(ProtoDuration other) => new ProtoDuration(Seconds - other.Seconds, (long)Nanos - other.Nanos);

        public int CompareTo(ProtoDuration other)
        {
            int cmp = Seconds.CompareTo(other.Seconds);
            return cmp != 0 ? cmp : Nanos.CompareTo(other.Nanos);
        }

        public bool Equals(ProtoDuration other) => Seconds == other.Seconds && Nanos == other.Nanos;
        public override bool Equals(object? obj) => obj is ProtoDuration other && Equals(other);
        public override int GetHashCode() => HashCode.Combine(Seconds, Nanos);

        public static bool operator ==(ProtoDuration left, ProtoDuration right) => left.Equals(right);
        public static bool operator !=(ProtoDuration left, ProtoDuration right) => !left.Equals(right);
        public static bool operator <(ProtoDuration left, ProtoDuration right) => left.CompareTo(right) < 0;
        public static bool operator <=(ProtoDuration left, ProtoDuration right) => left.CompareTo(right) <= 0;
        public static bool operator >(ProtoDuration left, ProtoDuration right) => left.CompareTo(right) > 0;
        public static bool operator >=(ProtoDuration left, ProtoDuration right) => left.CompareTo(right) >= 0;
        public static ProtoDuration operator -(ProtoDuration val) => val.Negate();
        public static ProtoDuration operator +(ProtoDuration left, ProtoDuration right) => left.Plus(right);
        public static ProtoDuration operator -(ProtoDuration left, ProtoDuration right) => left.Minus(right);

        public override string ToString() => FormatValidators.FormatCelDuration(this);
    }

    /// <summary>
    /// Zero-reflection RFC format validators, Unicode/UTF-8 counters, linear-time regex helpers,
    /// and AOT CEL runtime helpers for C# validators generated by protoc-gen-easyvalidate.
    /// </summary>
    public static class FormatValidators
    {
        private static readonly UTF8Encoding StrictUtf8 = new UTF8Encoding(encoderShouldEmitUTF8Identifier: false, throwOnInvalidBytes: true);
        private static readonly TimeSpan FallbackRegexTimeout = TimeSpan.FromSeconds(5);

        // ---------------------------------------------------------------------
        // Regex compilation (.NET 8 linear-time NonBacktracking NFA with safe fallback)
        // ---------------------------------------------------------------------

        /// <summary>
        /// Compiles an RE2-translated regex pattern using .NET 8's linear-time
        /// <see cref="RegexOptions.NonBacktracking"/> NFA engine when supported, falling back
        /// to timeout-guarded compiled execution if the translated pattern uses lookarounds.
        /// </summary>
        public static Regex CompileRegex(string pattern, RegexOptions extraOptions = RegexOptions.None)
        {
            RegexOptions baseOpts = RegexOptions.Compiled | RegexOptions.CultureInvariant | extraOptions;
            try
            {
                return new Regex(pattern, baseOpts | RegexOptions.NonBacktracking);
            }
            catch (NotSupportedException)
            {
                return new Regex(pattern, baseOpts, FallbackRegexTimeout);
            }
        }

        // ---------------------------------------------------------------------
        // Unicode code-point and UTF-8 byte counters (zero heap allocations)
        // ---------------------------------------------------------------------

        /// <summary>Returns the number of Unicode code points in <paramref name="str"/> (not UTF-16 code units).</summary>
        public static ulong Utf8Len(string? str)
        {
            if (string.IsNullOrEmpty(str))
            {
                return 0UL;
            }
            ulong count = 0UL;
            int len = str.Length;
            for (int i = 0; i < len; i++)
            {
                count++;
                if (char.IsHighSurrogate(str[i]) && i + 1 < len && char.IsLowSurrogate(str[i + 1]))
                {
                    i++;
                }
            }
            return count;
        }

        /// <summary>Returns the UTF-8 encoded byte length of <paramref name="str"/> without allocating a <c>byte[]</c>.</summary>
        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public static ulong Utf8ByteLen(string? str)
        {
            if (string.IsNullOrEmpty(str))
            {
                return 0UL;
            }
            return (ulong)Encoding.UTF8.GetByteCount(str);
        }

        /// <summary>Reports whether <paramref name="raw"/> consists entirely of valid UTF-8 sequences.</summary>
        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public static bool IsValidUtf8(ByteString? raw)
        {
            return raw is null || Utf8.IsValid(raw.Span);
        }

        /// <summary>Reports whether <paramref name="raw"/> consists entirely of valid UTF-8 sequences.</summary>
        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public static bool IsValidUtf8(ReadOnlySpan<byte> raw)
        {
            return Utf8.IsValid(raw);
        }

        /// <summary>Strictly decodes UTF-8 bytes to a string, throwing <see cref="ValidationRuntimeException"/> on invalid UTF-8.</summary>
        public static string DecodeStrictUtf8(ByteString? raw)
        {
            if (raw is null || raw.IsEmpty)
            {
                return string.Empty;
            }
            try
            {
                return StrictUtf8.GetString(raw.Span);
            }
            catch (DecoderFallbackException ex)
            {
                throw new ValidationRuntimeException("value must be valid UTF-8 to apply regexp", ex);
            }
        }

        // ---------------------------------------------------------------------
        // UUID, TUUID, ULID
        // ---------------------------------------------------------------------

        /// <summary>Validates canonical 36-char hyphenated UUID (8-4-4-4-12 hex, 0 allocations).</summary>
        public static bool IsUuid(string? str)
        {
            if (str is null || str.Length != 36)
            {
                return false;
            }
            for (int i = 0; i < 36; i++)
            {
                char ch = str[i];
                if (i == 8 || i == 13 || i == 18 || i == 23)
                {
                    if (ch != '-')
                    {
                        return false;
                    }
                }
                else if (!IsHexDigit(ch))
                {
                    return false;
                }
            }
            return true;
        }

        /// <summary>Validates trimmed 32-char hexadecimal UUID without hyphens (0 allocations).</summary>
        public static bool IsTuuid(string? str)
        {
            if (str is null || str.Length != 32)
            {
                return false;
            }
            for (int i = 0; i < 32; i++)
            {
                if (!IsHexDigit(str[i]))
                {
                    return false;
                }
            }
            return true;
        }

        /// <summary>Validates a 16-byte raw binary UUID.</summary>
        public static bool IsUuidBytes(ByteString? raw) => raw is not null && raw.Length == 16;

        /// <summary>Validates a 26-char Crockford Base32 ULID with timestamp &lt;= 7ZZZZZZZZZ (0 allocations).</summary>
        public static bool IsUlid(string? str)
        {
            if (str is null || str.Length != 26)
            {
                return false;
            }
            char first = str[0];
            if (first < '0' || first > '7')
            {
                return false;
            }
            for (int i = 0; i < 26; i++)
            {
                if (!IsCrockfordBase32(str[i]))
                {
                    return false;
                }
            }
            return true;
        }

        private static bool IsCrockfordBase32(char ch)
        {
            if (IsAsciiDigit(ch))
            {
                return true;
            }
            if (ch >= 'a' && ch <= 'z')
            {
                ch = (char)(ch - ('a' - 'A'));
            }
            if (ch < 'A' || ch > 'Z')
            {
                return false;
            }
            return ch != 'I' && ch != 'L' && ch != 'O' && ch != 'U';
        }

        // ---------------------------------------------------------------------
        // IPv4, IPv6, CIDR Prefix (zero allocations, zero DNS)
        // ---------------------------------------------------------------------

        /// <summary>Validates an IPv4 or IPv6 address.</summary>
        public static bool IsIp(string? str) => IsIpv4(str) || IsIpv6(str);

        /// <summary>Validates dotted-quad IPv4 without leading zeros or zone IDs.</summary>
        public static bool IsIpv4(string? str) => str is not null && ParseIpv4Bits(str.AsSpan()) >= 0L;

        /// <summary>Validates an IPv6 address (allowing standard forms and non-empty non-NUL zone IDs).</summary>
        public static bool IsIpv6(string? str)
        {
            if (string.IsNullOrEmpty(str))
            {
                return false;
            }
            return IsIpv6Span(str.AsSpan());
        }

        private static bool IsIpv6Span(ReadOnlySpan<char> span)
        {
            if (span.IsEmpty)
            {
                return false;
            }
            int pct = span.IndexOf('%');
            if (pct >= 0)
            {
                if (pct == span.Length - 1)
                {
                    return false;
                }
                for (int i = pct + 1; i < span.Length; i++)
                {
                    if (span[i] == '\0')
                    {
                        return false;
                    }
                }
                span = span.Slice(0, pct);
            }
            return ParseIpv6Addr(span, out _, out _);
        }

        /// <summary>Validates an IP string with optional version (0 = any, 4 = IPv4, 6 = IPv6).</summary>
        public static bool IsIpVersion(string? str, long version)
        {
            return version switch
            {
                0L => IsIp(str),
                4L => IsIpv4(str),
                6L => IsIpv6(str),
                _ => false,
            };
        }

        public static bool IsIpBytes(ByteString? raw) => raw is not null && (raw.Length == 4 || raw.Length == 16);
        public static bool IsIpv4Bytes(ByteString? raw) => raw is not null && raw.Length == 4;
        public static bool IsIpv6Bytes(ByteString? raw) => raw is not null && raw.Length == 16;

        public static bool IsIpWithPrefixLen(string? str) => IsIpPrefixCheck(str, 0L, false);
        public static bool IsIpv4WithPrefixLen(string? str) => IsIpPrefixCheck(str, 4L, false);
        public static bool IsIpv6WithPrefixLen(string? str) => IsIpPrefixCheck(str, 6L, false);
        public static bool IsIpPrefix(string? str) => IsIpPrefixCheck(str, 0L, true);
        public static bool IsIpv4Prefix(string? str) => IsIpPrefixCheck(str, 4L, true);
        public static bool IsIpv6Prefix(string? str) => IsIpPrefixCheck(str, 6L, true);

        /// <summary>Implements protovalidate <c>isIpPrefix(version, strict)</c> semantics.</summary>
        public static bool IsIpPrefixCheck(string? str, long version, bool strict)
        {
            if (string.IsNullOrEmpty(str))
            {
                return false;
            }
            ReadOnlySpan<char> span = str.AsSpan();
            if (span.IndexOf('%') >= 0)
            {
                return false;
            }
            if (version != 0L && version != 4L && version != 6L)
            {
                return false;
            }
            int slash = span.IndexOf('/');
            if (slash <= 0 || slash == span.Length - 1)
            {
                return false;
            }
            int prefixLen = ParsePrefixLen(span.Slice(slash + 1));
            if (prefixLen < 0)
            {
                return false;
            }
            ReadOnlySpan<char> addrSpan = span.Slice(0, slash);
            if (version == 0L || version == 4L)
            {
                long v4 = ParseIpv4Bits(addrSpan);
                if (v4 >= 0L)
                {
                    if (prefixLen > 32)
                    {
                        return false;
                    }
                    if (!strict)
                    {
                        return true;
                    }
                    if (prefixLen == 0)
                    {
                        return v4 == 0L;
                    }
                    ulong hostMask = prefixLen == 32 ? 0UL : (1UL << (32 - prefixLen)) - 1UL;
                    return ((ulong)v4 & hostMask) == 0UL;
                }
                if (version == 4L)
                {
                    return false;
                }
            }
            if (prefixLen > 128)
            {
                return false;
            }
            if (!ParseIpv6Addr(addrSpan, out ulong hi, out ulong lo))
            {
                return false;
            }
            if (!strict)
            {
                return true;
            }
            if (prefixLen == 0)
            {
                return hi == 0UL && lo == 0UL;
            }
            if (prefixLen < 64)
            {
                ulong hiHostMask = (1UL << (64 - prefixLen)) - 1UL;
                return (hi & hiHostMask) == 0UL && lo == 0UL;
            }
            if (prefixLen == 64)
            {
                return lo == 0UL;
            }
            if (prefixLen == 128)
            {
                return true;
            }
            ulong loHostMask = (1UL << (128 - prefixLen)) - 1UL;
            return (lo & loHostMask) == 0UL;
        }

        private static long ParseIpv4Bits(ReadOnlySpan<char> span)
        {
            if (span.Length < 7 || span.Length > 15)
            {
                return -1L;
            }
            long result = 0L;
            int pos = 0;
            int end = span.Length;
            for (int octet = 0; octet < 4; octet++)
            {
                if (octet > 0)
                {
                    if (pos >= end || span[pos] != '.')
                    {
                        return -1L;
                    }
                    pos++;
                }
                if (pos >= end)
                {
                    return -1L;
                }
                int digitStart = pos;
                int val = 0;
                while (pos < end && IsAsciiDigit(span[pos]))
                {
                    val = val * 10 + (span[pos] - '0');
                    if (val > 255)
                    {
                        return -1L;
                    }
                    pos++;
                }
                int digits = pos - digitStart;
                if (digits == 0 || (digits > 1 && span[digitStart] == '0'))
                {
                    return -1L;
                }
                result = (result << 8) | (uint)val;
            }
            return pos == end ? result : -1L;
        }

        private static bool ParseIpv6Addr(ReadOnlySpan<char> span, out ulong outHi, out ulong outLo)
        {
            outHi = 0UL;
            outLo = 0UL;
            int end = span.Length;
            if (end < 2)
            {
                return false;
            }
            Span<ushort> groups = stackalloc ushort[8];
            int groupCount = 0;
            int ellipsis = -1;
            int i = 0;

            if (span[i] == ':')
            {
                if (i + 1 >= end || span[i + 1] != ':')
                {
                    return false;
                }
                ellipsis = 0;
                i += 2;
                if (i == end)
                {
                    return true;
                }
            }

            while (i < end)
            {
                if (groupCount >= 8)
                {
                    return false;
                }
                int segStart = i;
                int val = 0;
                int digits = 0;
                while (i < end && IsHexDigit(span[i]))
                {
                    val = (val << 4) | HexValue(span[i]);
                    digits++;
                    if (digits > 4)
                    {
                        return false;
                    }
                    i++;
                }
                if (i < end && span[i] == '.')
                {
                    if (ellipsis < 0 && groupCount != 6)
                    {
                        return false;
                    }
                    if (groupCount + 2 > 8)
                    {
                        return false;
                    }
                    long v4 = ParseIpv4Bits(span.Slice(segStart));
                    if (v4 < 0L)
                    {
                        return false;
                    }
                    groups[groupCount++] = (ushort)((v4 >> 16) & 0xFFFFL);
                    groups[groupCount++] = (ushort)(v4 & 0xFFFFL);
                    i = end;
                    break;
                }
                if (digits == 0)
                {
                    return false;
                }
                groups[groupCount++] = (ushort)val;
                if (i == end)
                {
                    break;
                }
                if (span[i] != ':')
                {
                    return false;
                }
                i++;
                if (i == end)
                {
                    return false;
                }
                if (span[i] == ':')
                {
                    if (ellipsis >= 0)
                    {
                        return false;
                    }
                    ellipsis = groupCount;
                    i++;
                    if (i == end)
                    {
                        break;
                    }
                }
            }

            if (ellipsis >= 0)
            {
                if (groupCount >= 8)
                {
                    return false;
                }
                int zeros = 8 - groupCount;
                Span<ushort> expanded = stackalloc ushort[8];
                groups.Slice(0, ellipsis).CopyTo(expanded);
                groups.Slice(ellipsis, groupCount - ellipsis).CopyTo(expanded.Slice(ellipsis + zeros));
                PackIpv6(expanded, out outHi, out outLo);
                return true;
            }
            if (groupCount != 8)
            {
                return false;
            }
            PackIpv6(groups, out outHi, out outLo);
            return true;
        }

        private static void PackIpv6(ReadOnlySpan<ushort> g, out ulong outHi, out ulong outLo)
        {
            outHi = ((ulong)g[0] << 48) | ((ulong)g[1] << 32) | ((ulong)g[2] << 16) | g[3];
            outLo = ((ulong)g[4] << 48) | ((ulong)g[5] << 32) | ((ulong)g[6] << 16) | g[7];
        }

        private static int ParsePrefixLen(ReadOnlySpan<char> span)
        {
            int digits = span.Length;
            if (digits <= 0 || digits > 3)
            {
                return -1;
            }
            if (digits > 1 && span[0] == '0')
            {
                return -1;
            }
            int val = 0;
            for (int i = 0; i < digits; i++)
            {
                char ch = span[i];
                if (!IsAsciiDigit(ch))
                {
                    return -1;
                }
                val = val * 10 + (ch - '0');
            }
            return val;
        }

        // ---------------------------------------------------------------------
        // Hostname, Address, HostAndPort, Email
        // ---------------------------------------------------------------------

        /// <summary>Validates RFC 1034 / protovalidate hostnames (max 253 chars excl. trailing dot).</summary>
        public static bool IsHostname(string? str)
        {
            return str is not null && IsHostnameSpan(str.AsSpan());
        }

        private static bool IsHostnameSpan(ReadOnlySpan<char> span)
        {
            if (span.IsEmpty)
            {
                return false;
            }
            int end = span.Length;
            if (span[end - 1] == '.')
            {
                end--;
            }
            if (end == 0 || end > 253)
            {
                return false;
            }
            return ValidateDomainLabels(span.Slice(0, end), rejectAllDigitsLast: true);
        }

        private static bool ValidateDomainLabels(ReadOnlySpan<char> span, bool rejectAllDigitsLast)
        {
            bool allDigitsLast = true;
            int labelLen = 0;
            for (int i = 0; i < span.Length; i++)
            {
                char ch = span[i];
                if (ch == '.')
                {
                    if (labelLen == 0 || labelLen > 63 || span[i - 1] == '-')
                    {
                        return false;
                    }
                    labelLen = 0;
                    allDigitsLast = true;
                    continue;
                }
                if (labelLen == 0 && ch == '-')
                {
                    return false;
                }
                if (!IsAsciiDigit(ch) && !IsAsciiAlpha(ch) && ch != '-')
                {
                    return false;
                }
                if (!IsAsciiDigit(ch))
                {
                    allDigitsLast = false;
                }
                labelLen++;
            }
            if (labelLen == 0 || labelLen > 63 || span[span.Length - 1] == '-')
            {
                return false;
            }
            return !rejectAllDigitsLast || !allDigitsLast;
        }

        /// <summary>Validates either a valid hostname or a valid IP address.</summary>
        public static bool IsAddress(string? str) => IsIp(str) || IsHostname(str);

        /// <summary>Validates <c>host:port</c> or <c>host</c> (when <paramref name="portRequired"/> is false).</summary>
        public static bool IsHostAndPort(string? str, bool portRequired)
        {
            if (string.IsNullOrEmpty(str))
            {
                return false;
            }
            ReadOnlySpan<char> span = str.AsSpan();
            if (span[0] == '[')
            {
                int closeIdx = span.LastIndexOf(']');
                if (closeIdx < 0 || !IsIpv6Span(span.Slice(1, closeIdx - 1)))
                {
                    return false;
                }
                if (closeIdx == span.Length - 1)
                {
                    return !portRequired;
                }
                if (span[closeIdx + 1] != ':')
                {
                    return false;
                }
                return IsValidPortNumber(span.Slice(closeIdx + 2));
            }
            int colon = span.LastIndexOf(':');
            if (colon < 0)
            {
                return !portRequired && (IsHostnameSpan(span) || ParseIpv4Bits(span) >= 0L);
            }
            ReadOnlySpan<char> host = span.Slice(0, colon);
            return (IsHostnameSpan(host) || ParseIpv4Bits(host) >= 0L)
                && IsValidPortNumber(span.Slice(colon + 1));
        }

        private static bool IsValidPortNumber(ReadOnlySpan<char> span)
        {
            int len = span.Length;
            if (len <= 0 || len > 5)
            {
                return false;
            }
            if (len > 1 && span[0] == '0')
            {
                return false;
            }
            int val = 0;
            for (int i = 0; i < len; i++)
            {
                char ch = span[i];
                if (!IsAsciiDigit(ch))
                {
                    return false;
                }
                val = val * 10 + (ch - '0');
            }
            return val <= 65535;
        }

        /// <summary>Validates an email address per WHATWG HTML5 / protovalidate rules.</summary>
        public static bool IsEmail(string? str)
        {
            if (string.IsNullOrEmpty(str))
            {
                return false;
            }
            ReadOnlySpan<char> span = str.AsSpan();
            int at = span.IndexOf('@');
            if (at <= 0 || at == span.Length - 1 || span.Slice(at + 1).IndexOf('@') >= 0)
            {
                return false;
            }
            for (int i = 0; i < at; i++)
            {
                char ch = span[i];
                if (ch != '.' && !IsEmailAText(ch))
                {
                    return false;
                }
            }
            ReadOnlySpan<char> domain = span.Slice(at + 1);
            if (domain.IsEmpty || domain[domain.Length - 1] == '.')
            {
                return false;
            }
            return ValidateDomainLabels(domain, rejectAllDigitsLast: false);
        }

        private static bool IsEmailAText(char ch)
        {
            if (IsAsciiAlpha(ch) || IsAsciiDigit(ch))
            {
                return true;
            }
            return ch switch
            {
                '!' or '#' or '$' or '%' or '&' or '\'' or '*' or '+' or '-' or '/'
                    or '=' or '?' or '^' or '_' or '`' or '{' or '|' or '}' or '~' => true,
                _ => false,
            };
        }

        // ---------------------------------------------------------------------
        // RFC 3986 URI and URI Reference (with RFC 6874 %25 zone IDs & UTF-8 check)
        // ---------------------------------------------------------------------

        /// <summary>Validates an RFC 3986 absolute URI.</summary>
        public static bool IsUri(string? str)
        {
            if (string.IsNullOrEmpty(str))
            {
                return false;
            }
            ReadOnlySpan<char> span = str.AsSpan();
            int colon = span.IndexOf(':');
            if (colon <= 0 || !IsUriScheme(span.Slice(0, colon)))
            {
                return false;
            }
            return ValidateUriRemainder(span.Slice(colon + 1));
        }

        /// <summary>Validates an RFC 3986 URI reference (absolute URI or relative reference).</summary>
        public static bool IsUriRef(string? str)
        {
            if (str is null)
            {
                return false;
            }
            if (str.Length == 0)
            {
                return true;
            }
            ReadOnlySpan<char> span = str.AsSpan();
            int colon = LeadingSchemeColon(span);
            if (colon >= 0)
            {
                if (colon == 0 || !IsUriScheme(span.Slice(0, colon)))
                {
                    return false;
                }
                return ValidateUriRemainder(span.Slice(colon + 1));
            }
            return ValidateUriRemainder(span);
        }

        private static int LeadingSchemeColon(ReadOnlySpan<char> span)
        {
            int colon = span.IndexOf(':');
            if (colon < 0)
            {
                return -1;
            }
            for (int i = 0; i < colon; i++)
            {
                char ch = span[i];
                if (ch == '/' || ch == '?' || ch == '#')
                {
                    return -1;
                }
            }
            return colon;
        }

        private static bool IsUriScheme(ReadOnlySpan<char> span)
        {
            if (span.IsEmpty || !IsAsciiAlpha(span[0]))
            {
                return false;
            }
            for (int i = 1; i < span.Length; i++)
            {
                char ch = span[i];
                if (!IsAsciiAlpha(ch) && !IsAsciiDigit(ch) && ch != '+' && ch != '-' && ch != '.')
                {
                    return false;
                }
            }
            return true;
        }

        private static bool ValidateUriRemainder(ReadOnlySpan<char> span)
        {
            int hash = span.IndexOf('#');
            if (hash >= 0)
            {
                if (!IsValidQueryOrFrag(span.Slice(hash + 1)))
                {
                    return false;
                }
                span = span.Slice(0, hash);
            }
            int qmark = span.IndexOf('?');
            if (qmark >= 0)
            {
                if (!IsValidQueryOrFrag(span.Slice(qmark + 1)))
                {
                    return false;
                }
                span = span.Slice(0, qmark);
            }
            if (span.Length >= 2 && span[0] == '/' && span[1] == '/')
            {
                ReadOnlySpan<char> afterSlashes = span.Slice(2);
                int slash = afterSlashes.IndexOf('/');
                ReadOnlySpan<char> auth = slash >= 0 ? afterSlashes.Slice(0, slash) : afterSlashes;
                if (!IsValidUriAuthority(auth))
                {
                    return false;
                }
                if (slash >= 0)
                {
                    return IsValidUriPath(afterSlashes.Slice(slash));
                }
                return true;
            }
            return IsValidUriPath(span);
        }

        private static bool IsValidUriAuthority(ReadOnlySpan<char> span)
        {
            int at = span.IndexOf('@');
            if (at >= 0)
            {
                if (!IsValidUserInfo(span.Slice(0, at)))
                {
                    return false;
                }
                span = span.Slice(at + 1);
            }
            if (span.IsEmpty)
            {
                return true;
            }
            if (span[0] == '[')
            {
                int closeIdx = span.IndexOf(']');
                if (closeIdx < 0 || !IsValidIpLiteral(span.Slice(1, closeIdx - 1)))
                {
                    return false;
                }
                ReadOnlySpan<char> rem = span.Slice(closeIdx + 1);
                if (rem.IsEmpty)
                {
                    return true;
                }
                if (rem[0] != ':')
                {
                    return false;
                }
                return IsAllAsciiDigits(rem.Slice(1));
            }
            int colon = span.LastIndexOf(':');
            ReadOnlySpan<char> host = colon >= 0 ? span.Slice(0, colon) : span;
            if (!ValidatePctEncodedUtf8(host, allowSubDelims: true))
            {
                return false;
            }
            if (colon >= 0)
            {
                return IsAllAsciiDigits(span.Slice(colon + 1));
            }
            return true;
        }

        private static bool IsValidIpLiteral(ReadOnlySpan<char> span)
        {
            if (span.IsEmpty)
            {
                return false;
            }
            if (span[0] == 'v' || span[0] == 'V')
            {
                return IsValidIpvFuture(span);
            }
            int pct = span.IndexOf('%');
            if (pct >= 0)
            {
                if (pct + 3 > span.Length || span[pct + 1] != '2' || span[pct + 2] != '5')
                {
                    return false;
                }
                ReadOnlySpan<char> zone = span.Slice(pct + 3);
                if (zone.IsEmpty || !ValidatePctEncodedUtf8(zone, allowSubDelims: false))
                {
                    return false;
                }
                span = span.Slice(0, pct);
            }
            return ParseIpv6Addr(span, out _, out _);
        }

        private static bool IsValidIpvFuture(ReadOnlySpan<char> span)
        {
            int dot = span.IndexOf('.');
            if (dot <= 1 || dot == span.Length - 1)
            {
                return false;
            }
            for (int i = 1; i < dot; i++)
            {
                if (!IsHexDigit(span[i]))
                {
                    return false;
                }
            }
            for (int i = dot + 1; i < span.Length; i++)
            {
                char ch = span[i];
                if (!IsUriUnreserved(ch) && !IsUriSubDelim(ch) && ch != ':')
                {
                    return false;
                }
            }
            return true;
        }

        private static bool IsValidUserInfo(ReadOnlySpan<char> span)
        {
            for (int i = 0; i < span.Length; i++)
            {
                char ch = span[i];
                if (ch == '%')
                {
                    if (!HasValidPctHex(span, i))
                    {
                        return false;
                    }
                    i += 2;
                    continue;
                }
                if (!IsUriUnreserved(ch) && !IsUriSubDelim(ch) && ch != ':')
                {
                    return false;
                }
            }
            return true;
        }

        private static bool ValidatePctEncodedUtf8(ReadOnlySpan<char> span, bool allowSubDelims)
        {
            Span<int> utf8Buf = stackalloc int[4];
            int utf8Len = 0;
            for (int i = 0; i < span.Length; i++)
            {
                char ch = span[i];
                int decoded;
                if (ch == '%')
                {
                    if (!HasValidPctHex(span, i))
                    {
                        return false;
                    }
                    decoded = (HexValue(span[i + 1]) << 4) | HexValue(span[i + 2]);
                    i += 2;
                }
                else if (IsUriUnreserved(ch) || (allowSubDelims && IsUriSubDelim(ch)))
                {
                    decoded = ch;
                }
                else
                {
                    return false;
                }

                if (utf8Len == 0)
                {
                    if (decoded < 0x80)
                    {
                        continue;
                    }
                    if (decoded < 0xC2 || decoded > 0xF4)
                    {
                        return false;
                    }
                    utf8Buf[0] = decoded;
                    utf8Len = 1;
                }
                else
                {
                    if ((decoded & 0xC0) != 0x80)
                    {
                        return false;
                    }
                    utf8Buf[utf8Len++] = decoded;
                    int want = utf8Buf[0] < 0xE0 ? 2 : (utf8Buf[0] < 0xF0 ? 3 : 4);
                    if (utf8Len < want)
                    {
                        continue;
                    }
                    if (!IsValidUtf8Sequence(utf8Buf, want))
                    {
                        return false;
                    }
                    utf8Len = 0;
                }
            }
            return utf8Len == 0;
        }

        private static bool IsValidUtf8Sequence(ReadOnlySpan<int> buf, int len)
        {
            int b0 = buf[0];
            if (len == 2)
            {
                return b0 >= 0xC2 && b0 <= 0xDF && (buf[1] & 0xC0) == 0x80;
            }
            if (len == 3)
            {
                int b1 = buf[1];
                int b2 = buf[2];
                if ((b1 & 0xC0) != 0x80 || (b2 & 0xC0) != 0x80)
                {
                    return false;
                }
                if (b0 == 0xE0 && b1 < 0xA0)
                {
                    return false;
                }
                if (b0 == 0xED && b1 >= 0xA0)
                {
                    return false;
                }
                return true;
            }
            int x1 = buf[1];
            int x2 = buf[2];
            int x3 = buf[3];
            if ((x1 & 0xC0) != 0x80 || (x2 & 0xC0) != 0x80 || (x3 & 0xC0) != 0x80)
            {
                return false;
            }
            if (b0 == 0xF0 && x1 < 0x90)
            {
                return false;
            }
            return !(b0 == 0xF4 && x1 > 0x8F);
        }

        private static bool IsValidUriPath(ReadOnlySpan<char> span)
        {
            for (int i = 0; i < span.Length; i++)
            {
                char ch = span[i];
                if (ch == '%')
                {
                    if (!HasValidPctHex(span, i))
                    {
                        return false;
                    }
                    i += 2;
                    continue;
                }
                if (!IsUriPChar(ch) && ch != '/')
                {
                    return false;
                }
            }
            return true;
        }

        private static bool IsValidQueryOrFrag(ReadOnlySpan<char> span)
        {
            for (int i = 0; i < span.Length; i++)
            {
                char ch = span[i];
                if (ch == '%')
                {
                    if (!HasValidPctHex(span, i))
                    {
                        return false;
                    }
                    i += 2;
                    continue;
                }
                if (!IsUriPChar(ch) && ch != '/' && ch != '?')
                {
                    return false;
                }
            }
            return true;
        }

        private static bool HasValidPctHex(ReadOnlySpan<char> span, int idx)
        {
            return idx + 2 < span.Length && IsHexDigit(span[idx + 1]) && IsHexDigit(span[idx + 2]);
        }

        private static bool IsUriPChar(char ch) => IsUriUnreserved(ch) || IsUriSubDelim(ch) || ch == ':' || ch == '@';

        private static bool IsUriUnreserved(char ch)
        {
            return IsAsciiAlpha(ch) || IsAsciiDigit(ch) || ch == '-' || ch == '.' || ch == '_' || ch == '~';
        }

        private static bool IsUriSubDelim(char ch)
        {
            return ch switch
            {
                '!' or '$' or '&' or '\'' or '(' or ')' or '*' or '+' or ',' or ';' or '=' => true,
                _ => false,
            };
        }

        // ---------------------------------------------------------------------
        // Protobuf FQN & HTTP Header Name / Value
        // ---------------------------------------------------------------------

        /// <summary>Validates a protobuf FQN without leading dot (e.g. <c>foo.bar.Baz</c>).</summary>
        public static bool IsProtobufFqn(string? str)
        {
            if (string.IsNullOrEmpty(str) || str[0] == '.' || str[str.Length - 1] == '.')
            {
                return false;
            }
            return IsProtoIdentChain(str.AsSpan());
        }

        /// <summary>Validates a protobuf FQN with a required leading dot (e.g. <c>.foo.bar.Baz</c>).</summary>
        public static bool IsProtobufDotFqn(string? str)
        {
            if (str is null || str.Length < 2 || str[0] != '.' || str[str.Length - 1] == '.')
            {
                return false;
            }
            return IsProtoIdentChain(str.AsSpan().Slice(1));
        }

        private static bool IsProtoIdentChain(ReadOnlySpan<char> span)
        {
            bool segStart = true;
            for (int i = 0; i < span.Length; i++)
            {
                char ch = span[i];
                if (ch == '.')
                {
                    if (segStart)
                    {
                        return false;
                    }
                    segStart = true;
                    continue;
                }
                if (!(IsAsciiAlpha(ch) || ch == '_' || (!segStart && IsAsciiDigit(ch))))
                {
                    return false;
                }
                segStart = false;
            }
            return !segStart;
        }

        /// <summary>Validates HTTP header names (strict RFC 9110 tchar or non-strict no NUL/CR/LF).</summary>
        public static bool IsHttpHeaderName(string? str, bool strict)
        {
            if (string.IsNullOrEmpty(str))
            {
                return false;
            }
            if (!strict)
            {
                return HasNoNulOrCrLf(str);
            }
            int start = 0;
            if (str[0] == ':')
            {
                if (str.Length == 1)
                {
                    return false;
                }
                start = 1;
            }
            for (int i = start; i < str.Length; i++)
            {
                if (!IsHttpTChar(str[i]))
                {
                    return false;
                }
            }
            return true;
        }

        /// <summary>Validates HTTP header values (strict RFC 9110 visible/HTAB/SP/obs-text or non-strict no NUL/CR/LF).</summary>
        public static bool IsHttpHeaderValue(string? str, bool strict)
        {
            if (str is null)
            {
                return false;
            }
            if (!strict)
            {
                return HasNoNulOrCrLf(str);
            }
            for (int i = 0; i < str.Length; i++)
            {
                char ch = str[i];
                if (ch != '\t' && (ch < 0x20 || ch == 0x7f))
                {
                    return false;
                }
            }
            return true;
        }

        private static bool HasNoNulOrCrLf(string str)
        {
            for (int i = 0; i < str.Length; i++)
            {
                char ch = str[i];
                if (ch == '\0' || ch == '\r' || ch == '\n')
                {
                    return false;
                }
            }
            return true;
        }

        private static bool IsHttpTChar(char ch)
        {
            if (IsAsciiAlpha(ch) || IsAsciiDigit(ch))
            {
                return true;
            }
            return ch switch
            {
                '!' or '#' or '$' or '%' or '&' or '\'' or '*' or '+' or '-' or '.'
                    or '^' or '_' or '`' or '|' or '~' => true,
                _ => false,
            };
        }

        // ---------------------------------------------------------------------
        // Floating-point, uniqueness, membership, ByteString, FieldMask helpers
        // ---------------------------------------------------------------------

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public static bool IsFinite(float val) => float.IsFinite(val);

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public static bool IsFinite(double val) => double.IsFinite(val);

        /// <summary>Implements CEL <c>isInf(sign)</c> semantics (sign == 0: any Inf, &gt;0: +Inf, &lt;0: -Inf).</summary>
        public static bool IsInf(double val, long sign)
        {
            if (sign > 0L)
            {
                return double.IsPositiveInfinity(val);
            }
            if (sign < 0L)
            {
                return double.IsNegativeInfinity(val);
            }
            return double.IsInfinity(val);
        }

        /// <summary>Checks uniqueness of a strongly-typed list (0 allocs for &lt;= 16 items).</summary>
        public static bool UniqueList<T>(IReadOnlyList<T>? items)
        {
            if (items is null)
            {
                return true;
            }
            int count = items.Count;
            if (count <= 1)
            {
                return true;
            }
            if (typeof(T) == typeof(float))
            {
                return UniqueFloats((IReadOnlyList<float>)(object)items);
            }
            if (typeof(T) == typeof(double))
            {
                return UniqueDoubles((IReadOnlyList<double>)(object)items);
            }
            if (typeof(T) == typeof(float?))
            {
                return UniqueNullableFloats((IReadOnlyList<float?>)(object)items);
            }
            if (typeof(T) == typeof(double?))
            {
                return UniqueNullableDoubles((IReadOnlyList<double?>)(object)items);
            }
            if (count <= 16)
            {
                EqualityComparer<T> cmp = EqualityComparer<T>.Default;
                for (int i = 0; i < count; i++)
                {
                    T left = items[i];
                    for (int j = i + 1; j < count; j++)
                    {
                        if (cmp.Equals(left, items[j]))
                        {
                            return false;
                        }
                    }
                }
                return true;
            }
            var seen = new HashSet<T>(count);
            for (int i = 0; i < count; i++)
            {
                if (!seen.Add(items[i]))
                {
                    return false;
                }
            }
            return true;
        }

        /// <summary>IEEE-754 float uniqueness: -0.0f == +0.0f, NaN != NaN (matches protovalidate / CEL).</summary>
        public static bool UniqueFloats(IReadOnlyList<float>? items)
        {
            if (items is null || items.Count <= 1)
            {
                return true;
            }
            int count = items.Count;
            if (count <= 16)
            {
                for (int i = 0; i < count; i++)
                {
                    float left = items[i];
                    if (float.IsNaN(left))
                    {
                        continue;
                    }
                    for (int j = i + 1; j < count; j++)
                    {
                        if (left == items[j])
                        {
                            return false;
                        }
                    }
                }
                return true;
            }
            var seen = new HashSet<int>(count);
            for (int i = 0; i < count; i++)
            {
                float v = items[i];
                if (float.IsNaN(v))
                {
                    continue;
                }
                int bits = BitConverter.SingleToInt32Bits(v == 0.0f ? 0.0f : v);
                if (!seen.Add(bits))
                {
                    return false;
                }
            }
            return true;
        }

        /// <summary>IEEE-754 double uniqueness: -0.0 == +0.0, NaN != NaN (matches protovalidate / CEL).</summary>
        public static bool UniqueDoubles(IReadOnlyList<double>? items)
        {
            if (items is null || items.Count <= 1)
            {
                return true;
            }
            int count = items.Count;
            if (count <= 16)
            {
                for (int i = 0; i < count; i++)
                {
                    double left = items[i];
                    if (double.IsNaN(left))
                    {
                        continue;
                    }
                    for (int j = i + 1; j < count; j++)
                    {
                        if (left == items[j])
                        {
                            return false;
                        }
                    }
                }
                return true;
            }
            var seen = new HashSet<long>(count);
            for (int i = 0; i < count; i++)
            {
                double v = items[i];
                if (double.IsNaN(v))
                {
                    continue;
                }
                long bits = BitConverter.DoubleToInt64Bits(v == 0.0 ? 0.0 : v);
                if (!seen.Add(bits))
                {
                    return false;
                }
            }
            return true;
        }

        private static bool UniqueNullableFloats(IReadOnlyList<float?> items)
        {
            int count = items.Count;
            bool seenNull = false;
            var seen = count > 16 ? new HashSet<int>(count) : null;
            for (int i = 0; i < count; i++)
            {
                float? item = items[i];
                if (!item.HasValue)
                {
                    if (seenNull)
                    {
                        return false;
                    }
                    seenNull = true;
                    continue;
                }
                float v = item.Value;
                if (float.IsNaN(v))
                {
                    continue;
                }
                if (seen != null)
                {
                    if (!seen.Add(BitConverter.SingleToInt32Bits(v == 0.0f ? 0.0f : v)))
                    {
                        return false;
                    }
                }
                else
                {
                    for (int j = i + 1; j < count; j++)
                    {
                        if (items[j].HasValue && v == items[j]!.Value)
                        {
                            return false;
                        }
                    }
                }
            }
            return true;
        }

        private static bool UniqueNullableDoubles(IReadOnlyList<double?> items)
        {
            int count = items.Count;
            bool seenNull = false;
            var seen = count > 16 ? new HashSet<long>(count) : null;
            for (int i = 0; i < count; i++)
            {
                double? item = items[i];
                if (!item.HasValue)
                {
                    if (seenNull)
                    {
                        return false;
                    }
                    seenNull = true;
                    continue;
                }
                double v = item.Value;
                if (double.IsNaN(v))
                {
                    continue;
                }
                if (seen != null)
                {
                    if (!seen.Add(BitConverter.DoubleToInt64Bits(v == 0.0 ? 0.0 : v)))
                    {
                        return false;
                    }
                }
                else
                {
                    for (int j = i + 1; j < count; j++)
                    {
                        if (items[j].HasValue && v == items[j]!.Value)
                        {
                            return false;
                        }
                    }
                }
            }
            return true;
        }

        public static bool ContainsString(string val, string[] set)
        {
            for (int i = 0; i < set.Length; i++)
            {
                if (string.Equals(set[i], val, StringComparison.Ordinal))
                {
                    return true;
                }
            }
            return false;
        }

        public static bool ContainsBytes(ByteString val, ByteString[] set)
        {
            for (int i = 0; i < set.Length; i++)
            {
                if (set[i].Equals(val))
                {
                    return true;
                }
            }
            return false;
        }

        public static bool ContainsDuration(ProtoDuration val, ProtoDuration[] set)
        {
            for (int i = 0; i < set.Length; i++)
            {
                if (set[i].Equals(val))
                {
                    return true;
                }
            }
            return false;
        }

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public static bool BytesStartsWith(ByteString val, ByteString prefix)
            => val.Span.StartsWith(prefix.Span);

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public static bool BytesEndsWith(ByteString val, ByteString suffix)
            => val.Span.EndsWith(suffix.Span);

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public static bool BytesContains(ByteString val, ByteString needle)
            => needle.IsEmpty || val.Span.IndexOf(needle.Span) >= 0;

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public static int BytesCompare(ByteString left, ByteString right)
            => left.Span.SequenceCompareTo(right.Span);

        public static ByteString BytesConcat(ByteString left, ByteString right)
        {
            if (left.IsEmpty)
            {
                return right;
            }
            if (right.IsEmpty)
            {
                return left;
            }
            byte[] buf = new byte[left.Length + right.Length];
            left.Span.CopyTo(buf);
            right.Span.CopyTo(buf.AsSpan(left.Length));
            return ByteString.CopyFrom(buf);
        }

        /// <summary>Protobuf FieldMask path equality (element-for-element).</summary>
        public static bool FieldMaskEqual(IReadOnlyList<string> paths, string[] expected)
        {
            if (paths.Count != expected.Length)
            {
                return false;
            }
            for (int i = 0; i < expected.Length; i++)
            {
                if (!string.Equals(expected[i], paths[i], StringComparison.Ordinal))
                {
                    return false;
                }
            }
            return true;
        }

        /// <summary>Protovalidate FieldMask in/not_in prefix matching: <c>path == entry || path.StartsWith(entry + ".")</c>.</summary>
        public static bool FieldMaskMatchesAny(string path, string[] entries)
        {
            for (int i = 0; i < entries.Length; i++)
            {
                string entry = entries[i];
                if (string.Equals(path, entry, StringComparison.Ordinal)
                    || (path.Length > entry.Length
                        && path[entry.Length] == '.'
                        && path.StartsWith(entry, StringComparison.Ordinal)))
                {
                    return true;
                }
            }
            return false;
        }

        // ---------------------------------------------------------------------
        // Timestamp & Duration helpers (full seconds + nanos precision)
        // ---------------------------------------------------------------------

        public static ProtoInstant ToInstant(Timestamp? ts) => ProtoInstant.FromTimestamp(ts);
        public static ProtoInstant ToInstant(ProtoInstant inst) => inst;

        public static ProtoInstant ToInstant(object? val)
        {
            if (val is ProtoInstant inst)
            {
                return inst;
            }
            if (val is Timestamp ts)
            {
                return ProtoInstant.FromTimestamp(ts);
            }
            return ProtoInstant.Epoch;
        }

        public static ProtoDuration ToDuration(Duration? dur) => ProtoDuration.FromDuration(dur);
        public static ProtoDuration ToDuration(ProtoDuration dur) => dur;

        public static ProtoDuration ToDuration(object? val)
        {
            if (val is ProtoDuration d)
            {
                return d;
            }
            if (val is Duration dur)
            {
                return ProtoDuration.FromDuration(dur);
            }
            return ProtoDuration.Zero;
        }

        public static bool TimestampWithin(ProtoInstant ts, ProtoInstant now, ProtoDuration within)
        {
            ProtoDuration diff = (ts - now).Abs();
            return diff.CompareTo(within) <= 0;
        }

        public static long CelSize(string? str) => (long)Utf8Len(str);
        public static long CelSize(ByteString? bytes) => bytes is null ? 0L : bytes.Length;
        public static long CelSize(ICollection? collection) => collection is null ? 0L : collection.Count;

        // ---------------------------------------------------------------------
        // AOT CEL type conversion helpers
        // ---------------------------------------------------------------------

        public static long ToInt64(long val) => val;
        public static long ToInt64(int val) => val;
        public static long ToInt64(long? val) => val ?? 0L;
        public static long ToInt64(int? val) => val ?? 0L;
        public static long ToInt64(ulong val)
        {
            if (val > long.MaxValue)
            {
                throw new ValidationRuntimeException("uint64 out of int64 range: " + val.ToString(CultureInfo.InvariantCulture));
            }
            return (long)val;
        }
        public static long ToInt64(uint val) => val;
        public static long ToInt64(double val)
        {
            if (double.IsNaN(val) || double.IsInfinity(val) || val < -9223372036854775808.0 || val >= 9223372036854775808.0)
            {
                throw new ValidationRuntimeException("double out of int64 range: " + val.ToString(CultureInfo.InvariantCulture));
            }
            return (long)val;
        }
        public static long ToInt64(float val) => ToInt64((double)val);
        public static long ToInt64(ProtoInstant inst) => inst.Seconds;
        public static long ToInt64(string val)
        {
            if (long.TryParse(val, NumberStyles.AllowLeadingSign, CultureInfo.InvariantCulture, out long res))
            {
                return res;
            }
            throw new ValidationRuntimeException("invalid int conversion: " + val);
        }

        public static long ToInt64(object? val)
        {
            return val switch
            {
                null => 0L,
                long l => l,
                int i => i,
                ulong ul => ToInt64(ul),
                uint ui => ui,
                double d => ToInt64(d),
                float f => ToInt64((double)f),
                System.Enum e => Convert.ToInt64(e, CultureInfo.InvariantCulture),
                ProtoInstant inst => inst.Seconds,
                Timestamp ts => ts.Seconds,
                string s => ToInt64(s),
                _ => throw new ValidationRuntimeException("cannot convert to int64: " + val),
            };
        }

        public static ulong ToUint64(ulong val) => val;
        public static ulong ToUint64(uint val) => val;
        public static ulong ToUint64(ulong? val) => val ?? 0UL;
        public static ulong ToUint64(uint? val) => val ?? 0UL;
        public static ulong ToUint64(long val)
        {
            if (val < 0L)
            {
                throw new ValidationRuntimeException("negative int64 out of uint64 range: " + val.ToString(CultureInfo.InvariantCulture));
            }
            return (ulong)val;
        }
        public static ulong ToUint64(int val) => ToUint64((long)val);
        public static ulong ToUint64(double val)
        {
            if (double.IsNaN(val) || double.IsInfinity(val) || val < 0.0 || val >= 18446744073709551616.0)
            {
                throw new ValidationRuntimeException("double out of uint64 range: " + val.ToString(CultureInfo.InvariantCulture));
            }
            return (ulong)val;
        }
        public static ulong ToUint64(float val) => ToUint64((double)val);
        public static ulong ToUint64(string val)
        {
            if (ulong.TryParse(val, NumberStyles.None, CultureInfo.InvariantCulture, out ulong res))
            {
                return res;
            }
            throw new ValidationRuntimeException("invalid uint conversion: " + val);
        }

        public static ulong ToUint64(object? val)
        {
            return val switch
            {
                null => 0UL,
                ulong ul => ul,
                uint ui => ui,
                long l => ToUint64(l),
                int i => ToUint64((long)i),
                double d => ToUint64(d),
                float f => ToUint64((double)f),
                string s => ToUint64(s),
                _ => throw new ValidationRuntimeException("cannot convert to uint64: " + val),
            };
        }

        public static double ToDouble(double val) => val;
        public static double ToDouble(float val) => val;
        public static double ToDouble(double? val) => val ?? 0.0;
        public static double ToDouble(float? val) => val ?? 0.0;
        public static double ToDouble(long val) => val;
        public static double ToDouble(int val) => val;
        public static double ToDouble(ulong val) => val;
        public static double ToDouble(uint val) => val;
        public static double ToDouble(string val)
        {
            if (double.TryParse(val, NumberStyles.Float, CultureInfo.InvariantCulture, out double res))
            {
                return res;
            }
            throw new ValidationRuntimeException("invalid double conversion: " + val);
        }

        public static double ToDouble(object? val)
        {
            return val switch
            {
                null => 0.0,
                double d => d,
                float f => f,
                long l => l,
                int i => i,
                ulong ul => ul,
                uint ui => ui,
                string s => ToDouble(s),
                _ => throw new ValidationRuntimeException("cannot convert to double: " + val),
            };
        }

        public static bool ToBool(bool val) => val;
        public static bool ToBool(bool? val) => val ?? false;
        public static bool ToBool(string val)
        {
            if (val.Equals("true", StringComparison.OrdinalIgnoreCase) || val == "1" || val.Equals("t", StringComparison.OrdinalIgnoreCase))
            {
                return true;
            }
            if (val.Equals("false", StringComparison.OrdinalIgnoreCase) || val == "0" || val.Equals("f", StringComparison.OrdinalIgnoreCase))
            {
                return false;
            }
            throw new ValidationRuntimeException("invalid bool conversion: " + val);
        }

        public static bool ToBool(object? val)
        {
            return val switch
            {
                null => false,
                bool b => b,
                string s => ToBool(s),
                _ => throw new ValidationRuntimeException("cannot convert to bool: " + val),
            };
        }

        public static string ToStringVal(string? val) => val ?? string.Empty;
        public static string ToStringVal(bool val) => val ? "true" : "false";
        public static string ToStringVal(long val) => val.ToString(CultureInfo.InvariantCulture);
        public static string ToStringVal(int val) => val.ToString(CultureInfo.InvariantCulture);
        public static string ToStringVal(ulong val) => val.ToString(CultureInfo.InvariantCulture);
        public static string ToStringVal(uint val) => val.ToString(CultureInfo.InvariantCulture);
        public static string ToStringVal(double val) => val.ToString("G", CultureInfo.InvariantCulture);
        public static string ToStringVal(float val) => ((double)val).ToString("G", CultureInfo.InvariantCulture);
        public static string ToStringVal(ByteString val) => BytesToString(val);
        public static string ToStringVal(ProtoDuration val) => FormatCelDuration(val);
        public static string ToStringVal(ProtoInstant val) => FormatCelTimestamp(val);

        public static string ToStringVal(object? val)
        {
            return val switch
            {
                null => string.Empty,
                string s => s,
                bool b => b ? "true" : "false",
                ByteString bs => BytesToString(bs),
                ProtoDuration d => FormatCelDuration(d),
                ProtoInstant ts => FormatCelTimestamp(ts),
                IFormattable f => f.ToString(null, CultureInfo.InvariantCulture),
                _ => val.ToString() ?? string.Empty,
            };
        }

        public static ByteString ToBytesVal(ByteString? val) => val ?? ByteString.Empty;

        public static ByteString ToBytesVal(object? val)
        {
            return val switch
            {
                null => ByteString.Empty,
                ByteString b => b,
                _ => throw new ValidationRuntimeException("cannot convert to bytes: " + val),
            };
        }

        public static string BytesToString(ByteString? bytes)
        {
            if (bytes is null || bytes.IsEmpty)
            {
                return string.Empty;
            }
            try
            {
                return StrictUtf8.GetString(bytes.Span);
            }
            catch (DecoderFallbackException ex)
            {
                throw new ValidationRuntimeException("invalid UTF-8 bytes", ex);
            }
        }

        public static ByteString StringToBytes(string? str)
        {
            return string.IsNullOrEmpty(str) ? ByteString.Empty : ByteString.CopyFromUtf8(str);
        }

        // ---------------------------------------------------------------------
        // CEL duration / timestamp parsing, formatting, and timezone accessors
        // ---------------------------------------------------------------------

        public static ProtoDuration ParseCelDuration(string? str)
        {
            if (string.IsNullOrEmpty(str))
            {
                throw new ValidationRuntimeException("empty duration string");
            }
            int pos = 0;
            int len = str.Length;
            bool negative = false;
            if (str[pos] == '-' || str[pos] == '+')
            {
                negative = str[pos] == '-';
                pos++;
            }
            if (pos >= len)
            {
                throw new ValidationRuntimeException("invalid duration: " + str);
            }
            long totalSeconds = 0L;
            long totalNanos = 0L;
            while (pos < len)
            {
                int numStart = pos;
                while (pos < len && IsAsciiDigit(str[pos]))
                {
                    pos++;
                }
                long intPart = pos > numStart
                    ? long.Parse(str.AsSpan(numStart, pos - numStart), CultureInfo.InvariantCulture)
                    : 0L;
                long fracNanos = 0L;
                long fracScale = 1L;
                bool hasFrac = false;
                if (pos < len && str[pos] == '.')
                {
                    hasFrac = true;
                    pos++;
                    int fracStart = pos;
                    while (pos < len && IsAsciiDigit(str[pos]))
                    {
                        if (fracScale < 1_000_000_000L)
                        {
                            fracNanos = fracNanos * 10L + (str[pos] - '0');
                            fracScale *= 10L;
                        }
                        pos++;
                    }
                    if (pos == fracStart && numStart == fracStart - 1)
                    {
                        throw new ValidationRuntimeException("invalid duration: " + str);
                    }
                }
                int unitStart = pos;
                while (pos < len && !IsAsciiDigit(str[pos]) && str[pos] != '.')
                {
                    pos++;
                }
                string unit = str.Substring(unitStart, pos - unitStart);
                long unitNanos = unit switch
                {
                    "ns" => 1L,
                    "us" or "\u00b5s" or "\u03bcs" => 1_000L,
                    "ms" => 1_000_000L,
                    "s" => 1_000_000_000L,
                    "m" => 60_000_000_000L,
                    "h" => 3_600_000_000_000L,
                    _ => throw new ValidationRuntimeException("unknown duration unit: " + unit),
                };
                if (unitNanos >= 1_000_000_000L)
                {
                    long secFactor = unitNanos / 1_000_000_000L;
                    totalSeconds += intPart * secFactor;
                    if (hasFrac)
                    {
                        double fracSec = ((double)fracNanos / fracScale) * secFactor;
                        long addSec = (long)fracSec;
                        totalSeconds += addSec;
                        totalNanos += (long)Math.Round((fracSec - addSec) * 1_000_000_000.0);
                    }
                }
                else
                {
                    totalNanos += intPart * unitNanos;
                    if (hasFrac)
                    {
                        totalNanos += (long)Math.Round(((double)fracNanos / fracScale) * unitNanos);
                    }
                }
            }
            var dur = new ProtoDuration(totalSeconds, totalNanos);
            return negative ? dur.Negate() : dur;
        }

        public static ProtoInstant ParseCelTimestamp(string? str)
        {
            if (string.IsNullOrEmpty(str))
            {
                throw new ValidationRuntimeException("invalid timestamp: empty");
            }
            // Parse RFC 3339 with full nanosecond precision (sub-100ns preserved).
            if (!DateTimeOffset.TryParse(
                str,
                CultureInfo.InvariantCulture,
                DateTimeStyles.RoundtripKind | DateTimeStyles.AssumeUniversal,
                out DateTimeOffset dto))
            {
                throw new ValidationRuntimeException("invalid timestamp: " + str);
            }
            // Extract exact nanosecond fraction from the textual input if present.
            int dot = str.IndexOf('.');
            if (dot >= 0)
            {
                int fracEnd = dot + 1;
                while (fracEnd < str.Length && IsAsciiDigit(str[fracEnd]))
                {
                    fracEnd++;
                }
                int digits = fracEnd - (dot + 1);
                if (digits > 0)
                {
                    long nanos = 0L;
                    int take = Math.Min(digits, 9);
                    for (int i = 0; i < take; i++)
                    {
                        nanos = nanos * 10L + (str[dot + 1 + i] - '0');
                    }
                    for (int i = take; i < 9; i++)
                    {
                        nanos *= 10L;
                    }
                    long wholeSeconds = dto.ToUnixTimeSeconds();
                    return new ProtoInstant(wholeSeconds, nanos);
                }
            }
            return ProtoInstant.FromDateTimeOffset(dto);
        }

        public static string FormatCelDuration(ProtoDuration d)
        {
            long sec = d.Seconds;
            int nano = d.Nanos;
            if (sec < 0L && nano > 0)
            {
                sec++;
                nano = 1_000_000_000 - nano;
                if (sec == 0L)
                {
                    return "-0." + TrimTrailingZeros(nano.ToString("D9", CultureInfo.InvariantCulture)) + "s";
                }
            }
            if (nano == 0)
            {
                return sec.ToString(CultureInfo.InvariantCulture) + "s";
            }
            return sec.ToString(CultureInfo.InvariantCulture)
                + "."
                + TrimTrailingZeros(Math.Abs(nano).ToString("D9", CultureInfo.InvariantCulture))
                + "s";
        }

        public static string FormatCelTimestamp(ProtoInstant ts)
        {
            DateTimeOffset utc = DateTimeOffset.FromUnixTimeSeconds(ts.Seconds);
            string baseStr = utc.ToString("yyyy-MM-dd'T'HH:mm:ss", CultureInfo.InvariantCulture);
            if (ts.Nanos == 0)
            {
                return baseStr + "Z";
            }
            return baseStr + "." + TrimTrailingZeros(ts.Nanos.ToString("D9", CultureInfo.InvariantCulture)) + "Z";
        }

        private static string TrimTrailingZeros(string digits)
        {
            int end = digits.Length;
            while (end > 1 && digits[end - 1] == '0')
            {
                end--;
            }
            return digits.Substring(0, end);
        }

        private static TimeZoneInfo ParseTimeZone(string? tz)
        {
            if (string.IsNullOrEmpty(tz) || tz == "UTC" || tz == "Z" || tz == "Etc/UTC")
            {
                return TimeZoneInfo.Utc;
            }
            // Fixed numeric offset ±HH:MM (CEL standard timezone format).
            if ((tz[0] == '+' || tz[0] == '-') && tz.Length == 6 && tz[3] == ':'
                && IsAsciiDigit(tz[1]) && IsAsciiDigit(tz[2]) && IsAsciiDigit(tz[4]) && IsAsciiDigit(tz[5]))
            {
                int sign = tz[0] == '-' ? -1 : 1;
                int hours = (tz[1] - '0') * 10 + (tz[2] - '0');
                int minutes = (tz[4] - '0') * 10 + (tz[5] - '0');
                if (hours > 14 || minutes > 59 || (hours == 14 && minutes > 0))
                {
                    throw new ValidationRuntimeException("invalid timezone offset: " + tz);
                }
                var offset = new TimeSpan(sign * hours, sign * minutes, 0);
                return TimeZoneInfo.CreateCustomTimeZone(tz, offset, tz, tz);
            }
            try
            {
                return TimeZoneInfo.FindSystemTimeZoneById(tz);
            }
            catch (Exception ex)
            {
                throw new ValidationRuntimeException("invalid timezone: " + tz, ex);
            }
        }

        private static DateTimeOffset ToZoned(ProtoInstant ts, string? tz)
        {
            DateTimeOffset utc = DateTimeOffset.FromUnixTimeSeconds(ts.Seconds);
            return TimeZoneInfo.ConvertTime(utc, ParseTimeZone(tz));
        }

        public static long TimestampGetFullYear(ProtoInstant ts, string? tz) => ToZoned(ts, tz).Year;
        public static long TimestampGetMonth(ProtoInstant ts, string? tz) => ToZoned(ts, tz).Month - 1L;
        public static long TimestampGetDate(ProtoInstant ts, string? tz) => ToZoned(ts, tz).Day;
        public static long TimestampGetDayOfWeek(ProtoInstant ts, string? tz) => (long)ToZoned(ts, tz).DayOfWeek;
        public static long TimestampGetHours(ProtoInstant ts, string? tz) => ToZoned(ts, tz).Hour;
        public static long TimestampGetMinutes(ProtoInstant ts, string? tz) => ToZoned(ts, tz).Minute;
        public static long TimestampGetSeconds(ProtoInstant ts, string? tz) => ToZoned(ts, tz).Second;
        public static long TimestampGetMilliseconds(ProtoInstant ts, string? tz)
        {
            _ = ParseTimeZone(tz);
            return ts.Nanos / 1_000_000L;
        }

        public static long DurationGetSeconds(ProtoDuration d)
        {
            long sec = d.Seconds;
            if (sec < 0L && d.Nanos > 0)
            {
                sec++;
            }
            return sec;
        }

        public static long DurationGetMinutes(ProtoDuration d) => DurationGetSeconds(d) / 60L;
        public static long DurationGetHours(ProtoDuration d) => DurationGetSeconds(d) / 3600L;

        public static long DurationGetMilliseconds(ProtoDuration d)
        {
            long sec = d.Seconds;
            int nano = d.Nanos;
            if (sec < 0L && nano > 0)
            {
                sec++;
                nano -= 1_000_000_000;
            }
            return sec * 1000L + (nano / 1_000_000L);
        }

        // ---------------------------------------------------------------------
        // CEL arithmetic helpers
        // ---------------------------------------------------------------------

        public static long CelDiv(long a, long b)
        {
            if (b == 0L)
            {
                throw new ValidationRuntimeException("division by zero");
            }
            if (a == long.MinValue && b == -1L)
            {
                throw new ValidationRuntimeException("integer overflow");
            }
            return a / b;
        }

        public static long CelMod(long a, long b)
        {
            if (b == 0L)
            {
                throw new ValidationRuntimeException("modulo by zero");
            }
            if (a == long.MinValue && b == -1L)
            {
                return 0L;
            }
            return a % b;
        }

        public static ulong CelDivUnsigned(ulong a, ulong b)
        {
            if (b == 0UL)
            {
                throw new ValidationRuntimeException("division by zero");
            }
            return a / b;
        }

        public static ulong CelModUnsigned(ulong a, ulong b)
        {
            if (b == 0UL)
            {
                throw new ValidationRuntimeException("modulo by zero");
            }
            return a % b;
        }

        // ---------------------------------------------------------------------
        // CEL string extension helpers
        // ---------------------------------------------------------------------

        /// <summary>Compares two strings in Unicode code-point (UTF-8) lexicographical order.</summary>
        public static int CelStringCompare(string a, string b)
        {
            int lenA = a.Length;
            int lenB = b.Length;
            int i = 0;
            int j = 0;
            while (i < lenA && j < lenB)
            {
                int cpA = DecodeCodePoint(a, i, out int stepA);
                int cpB = DecodeCodePoint(b, j, out int stepB);
                if (cpA != cpB)
                {
                    return cpA.CompareTo(cpB);
                }
                i += stepA;
                j += stepB;
            }
            return (lenA - i).CompareTo(lenB - j);
        }

        public static string CelLowerAscii(string str)
        {
            int len = str.Length;
            StringBuilder? outBuf = null;
            for (int i = 0; i < len; i++)
            {
                char ch = str[i];
                if (ch >= 'A' && ch <= 'Z')
                {
                    if (outBuf is null)
                    {
                        outBuf = new StringBuilder(len);
                        outBuf.Append(str, 0, i);
                    }
                    outBuf.Append((char)(ch + ('a' - 'A')));
                }
                else if (outBuf is not null)
                {
                    outBuf.Append(ch);
                }
            }
            return outBuf is null ? str : outBuf.ToString();
        }

        public static string CelUpperAscii(string str)
        {
            int len = str.Length;
            StringBuilder? outBuf = null;
            for (int i = 0; i < len; i++)
            {
                char ch = str[i];
                if (ch >= 'a' && ch <= 'z')
                {
                    if (outBuf is null)
                    {
                        outBuf = new StringBuilder(len);
                        outBuf.Append(str, 0, i);
                    }
                    outBuf.Append((char)(ch - ('a' - 'A')));
                }
                else if (outBuf is not null)
                {
                    outBuf.Append(ch);
                }
            }
            return outBuf is null ? str : outBuf.ToString();
        }

        public static string CelTrim(string str)
        {
            int start = 0;
            int end = str.Length;
            while (start < end)
            {
                int cp = DecodeCodePoint(str, start, out int step);
                if (!IsCelWhitespace(cp))
                {
                    break;
                }
                start += step;
            }
            while (end > start)
            {
                int cp = DecodeCodePointBefore(str, end, out int step);
                if (!IsCelWhitespace(cp))
                {
                    break;
                }
                end -= step;
            }
            return str.Substring(start, end - start);
        }

        private static bool IsCelWhitespace(int cp)
        {
            if (cp <= 0xFFFF)
            {
                return char.IsWhiteSpace((char)cp)
                    || cp == 0x0085
                    || cp == 0x00A0
                    || cp == 0x2007
                    || cp == 0x202F;
            }
            return false;
        }

        public static List<string> CelSplit(string str, string sep, long limit = -1L)
        {
            if (limit == 0L)
            {
                return new List<string>(0);
            }
            if (limit == 1L)
            {
                return new List<string>(1) { str };
            }
            var outList = new List<string>();
            if (sep.Length == 0)
            {
                int idx = 0;
                int len = str.Length;
                while (idx < len)
                {
                    if (limit > 0L && outList.Count == limit - 1L)
                    {
                        outList.Add(str.Substring(idx));
                        return outList;
                    }
                    DecodeCodePoint(str, idx, out int step);
                    outList.Add(str.Substring(idx, step));
                    idx += step;
                }
                return outList;
            }
            int pos = 0;
            while (true)
            {
                if (limit > 0L && outList.Count == limit - 1L)
                {
                    outList.Add(str.Substring(pos));
                    break;
                }
                int found = str.IndexOf(sep, pos, StringComparison.Ordinal);
                if (found < 0)
                {
                    outList.Add(str.Substring(pos));
                    break;
                }
                outList.Add(str.Substring(pos, found - pos));
                pos = found + sep.Length;
            }
            return outList;
        }

        public static string CelReplace(string str, string oldStr, string newStr, long limit = -1L)
        {
            if (limit == 0L)
            {
                return str;
            }
            if (oldStr.Length == 0)
            {
                var outBuf = new StringBuilder(str.Length + newStr.Length * 4);
                long count = 0L;
                int i = 0;
                while (i <= str.Length)
                {
                    if (limit < 0L || count < limit)
                    {
                        outBuf.Append(newStr);
                        count++;
                    }
                    if (i == str.Length)
                    {
                        break;
                    }
                    DecodeCodePoint(str, i, out int step);
                    outBuf.Append(str, i, step);
                    i += step;
                }
                return outBuf.ToString();
            }
            if (limit < 0L)
            {
                return str.Replace(oldStr, newStr, StringComparison.Ordinal);
            }
            var buf = new StringBuilder(str.Length);
            int pos = 0;
            long replaced = 0L;
            while (replaced < limit)
            {
                int found = str.IndexOf(oldStr, pos, StringComparison.Ordinal);
                if (found < 0)
                {
                    break;
                }
                buf.Append(str, pos, found - pos).Append(newStr);
                pos = found + oldStr.Length;
                replaced++;
            }
            buf.Append(str, pos, str.Length - pos);
            return buf.ToString();
        }

        public static long CelIndexOf(string str, string sub, long offsetCp = 0L)
        {
            long totalCp = (long)Utf8Len(str);
            if (offsetCp < 0L || offsetCp > totalCp)
            {
                throw new ValidationRuntimeException("indexOf offset out of range: " + offsetCp.ToString(CultureInfo.InvariantCulture));
            }
            int charOffset = OffsetByCodePoints(str, (int)offsetCp);
            int found = str.IndexOf(sub, charOffset, StringComparison.Ordinal);
            if (found < 0)
            {
                return -1L;
            }
            return CodePointCountSlice(str, 0, found);
        }

        public static long CelLastIndexOf(string str, string sub)
        {
            int found = str.LastIndexOf(sub, StringComparison.Ordinal);
            if (found < 0)
            {
                return -1L;
            }
            return CodePointCountSlice(str, 0, found);
        }

        public static long CelLastIndexOf(string str, string sub, long offsetCp)
        {
            long totalCp = (long)Utf8Len(str);
            if (offsetCp < 0L || offsetCp > totalCp)
            {
                throw new ValidationRuntimeException("lastIndexOf offset out of range: " + offsetCp.ToString(CultureInfo.InvariantCulture));
            }
            int charOffset = OffsetByCodePoints(str, (int)offsetCp);
            // Match Java String.lastIndexOf(sub, charOffset): search backwards starting at charOffset.
            int searchStart = Math.Min(charOffset + sub.Length, str.Length);
            if (sub.Length == 0)
            {
                return offsetCp;
            }
            int found = -1;
            for (int idx = Math.Min(charOffset, str.Length - sub.Length); idx >= 0; idx--)
            {
                if (str.AsSpan(idx, sub.Length).Equals(sub.AsSpan(), StringComparison.Ordinal))
                {
                    found = idx;
                    break;
                }
            }
            _ = searchStart;
            if (found < 0)
            {
                return -1L;
            }
            return CodePointCountSlice(str, 0, found);
        }

        public static string CelSubstring(string str, long startCp)
        {
            return CelSubstring(str, startCp, (long)Utf8Len(str));
        }

        public static string CelSubstring(string str, long startCp, long endCp)
        {
            long totalCp = (long)Utf8Len(str);
            if (startCp < 0L || endCp < startCp || endCp > totalCp)
            {
                throw new ValidationRuntimeException($"substring indices out of range: [{startCp}, {endCp})");
            }
            int startIdx = OffsetByCodePoints(str, (int)startCp);
            int endIdx = OffsetByCodePoints(str, (int)endCp);
            return str.Substring(startIdx, endIdx - startIdx);
        }

        public static string CelCharAt(string str, long indexCp)
        {
            long totalCp = (long)Utf8Len(str);
            if (indexCp < 0L || indexCp > totalCp)
            {
                throw new ValidationRuntimeException("charAt index out of range: " + indexCp.ToString(CultureInfo.InvariantCulture));
            }
            if (indexCp == totalCp)
            {
                return string.Empty;
            }
            int charIdx = OffsetByCodePoints(str, (int)indexCp);
            DecodeCodePoint(str, charIdx, out int step);
            return str.Substring(charIdx, step);
        }

        public static string CelReverse(string str)
        {
            int len = str.Length;
            var outBuf = new StringBuilder(len);
            int i = len;
            while (i > 0)
            {
                DecodeCodePointBefore(str, i, out int step);
                outBuf.Append(str, i - step, step);
                i -= step;
            }
            return outBuf.ToString();
        }

        public static string CelJoin<T>(IReadOnlyList<T> items, string sep = "")
        {
            var outBuf = new StringBuilder();
            for (int i = 0; i < items.Count; i++)
            {
                if (i > 0)
                {
                    outBuf.Append(sep);
                }
                outBuf.Append(ToStringVal(items[i]));
            }
            return outBuf.ToString();
        }

        /// <summary>Formats CEL <c>strings.format("%s %d", args...)</c> messages with <see cref="CultureInfo.InvariantCulture"/>.</summary>
        public static string CelFormat(string format, params object?[] args)
        {
            var buf = new StringBuilder(format.Length + 16);
            int argIdx = 0;
            int len = format.Length;
            for (int i = 0; i < len; i++)
            {
                char ch = format[i];
                if (ch != '%' || i + 1 >= len)
                {
                    buf.Append(ch);
                    continue;
                }
                i++;
                if (format[i] == '%')
                {
                    buf.Append('%');
                    continue;
                }
                int precision = -1;
                if (format[i] == '.')
                {
                    i++;
                    int pStart = i;
                    while (i < len && IsAsciiDigit(format[i]))
                    {
                        i++;
                    }
                    if (i > pStart && i < len)
                    {
                        precision = int.Parse(format.AsSpan(pStart, i - pStart), CultureInfo.InvariantCulture);
                    }
                }
                if (i >= len)
                {
                    break;
                }
                char verb = format[i];
                if (argIdx >= args.Length)
                {
                    buf.Append('%').Append(verb);
                    continue;
                }
                object? val = args[argIdx++];
                switch (verb)
                {
                    case 's':
                        buf.Append(FormatCelStringArg(val));
                        break;
                    case 'd':
                        buf.Append(val is ulong du ? du.ToString(CultureInfo.InvariantCulture) : ToInt64(val).ToString(CultureInfo.InvariantCulture));
                        break;
                    case 'f':
                    {
                        double dv = ToDouble(val);
                        string fmt = precision >= 0 ? "F" + precision.ToString(CultureInfo.InvariantCulture) : "F6";
                        buf.Append(dv.ToString(fmt, CultureInfo.InvariantCulture));
                        break;
                    }
                    case 'e':
                    {
                        double dv = ToDouble(val);
                        string fmt = precision >= 0 ? "e" + precision.ToString(CultureInfo.InvariantCulture) : "e6";
                        buf.Append(dv.ToString(fmt, CultureInfo.InvariantCulture));
                        break;
                    }
                    case 'x':
                        AppendCelHex(buf, val, upper: false);
                        break;
                    case 'X':
                        AppendCelHex(buf, val, upper: true);
                        break;
                    case 'o':
                        buf.Append(FormatBase(val, 8));
                        break;
                    case 'b':
                        buf.Append(FormatBase(val, 2));
                        break;
                    default:
                        buf.Append(FormatCelStringArg(val));
                        break;
                }
            }
            return buf.ToString();
        }

        private static string FormatCelStringArg(object? val)
        {
            return val switch
            {
                null => "null",
                string s => s,
                bool b => b ? "true" : "false",
                ByteString bs => bs.ToStringUtf8(),
                ProtoInstant inst => FormatCelTimestamp(inst),
                ProtoDuration d => FormatCelDuration(d),
                IFormattable f => f.ToString(null, CultureInfo.InvariantCulture),
                _ => val.ToString() ?? string.Empty,
            };
        }

        private static void AppendCelHex(StringBuilder buf, object? val, bool upper)
        {
            if (val is string s)
            {
                AppendHexBytes(buf, Encoding.UTF8.GetBytes(s), upper);
            }
            else if (val is ByteString b)
            {
                AppendHexBytes(buf, b.Span, upper);
            }
            else if (val is ulong u)
            {
                buf.Append(u.ToString(upper ? "X" : "x", CultureInfo.InvariantCulture));
            }
            else
            {
                long l = ToInt64(val);
                buf.Append(l.ToString(upper ? "X" : "x", CultureInfo.InvariantCulture));
            }
        }

        private static string FormatBase(object? val, int radix)
        {
            if (val is ulong u)
            {
                return FormatUnsignedBase(u, radix);
            }
            long l = ToInt64(val);
            if (l < 0L)
            {
                return "-" + FormatUnsignedBase((ulong)(-l), radix);
            }
            return FormatUnsignedBase((ulong)l, radix);
        }

        private static string FormatUnsignedBase(ulong value, int radix)
        {
            if (value == 0UL)
            {
                return "0";
            }
            Span<char> chars = stackalloc char[64];
            int idx = chars.Length;
            ulong r = (ulong)radix;
            while (value > 0UL)
            {
                chars[--idx] = (char)('0' + (int)(value % r));
                value /= r;
            }
            return new string(chars.Slice(idx));
        }

        private static void AppendHexBytes(StringBuilder buf, ReadOnlySpan<byte> bytes, bool upper)
        {
            string hex = upper ? "0123456789ABCDEF" : "0123456789abcdef";
            for (int i = 0; i < bytes.Length; i++)
            {
                byte b = bytes[i];
                buf.Append(hex[(b >> 4) & 0x0F]).Append(hex[b & 0x0F]);
            }
        }

        // ---------------------------------------------------------------------
        // CEL collection indexing, membership, equality, and comprehensions
        // ---------------------------------------------------------------------

        public static T CelListGet<T>(IReadOnlyList<T> list, long idx)
        {
            if (idx < 0L || idx >= list.Count)
            {
                throw new ValidationRuntimeException("list index out of bounds: " + idx.ToString(CultureInfo.InvariantCulture));
            }
            return list[(int)idx];
        }

        public static V CelMapGet<V>(IDictionary<string, V> map, string key)
        {
            if (map.TryGetValue(key, out V? val))
            {
                return val;
            }
            throw new ValidationRuntimeException("no such key: " + key);
        }

        public static V CelMapGet<V>(IDictionary<bool, V> map, bool key)
        {
            if (map.TryGetValue(key, out V? val))
            {
                return val;
            }
            throw new ValidationRuntimeException("no such key: " + (key ? "true" : "false"));
        }

        public static V CelMapGet<V>(IDictionary<long, V> map, long key)
        {
            if (map.TryGetValue(key, out V? val))
            {
                return val;
            }
            throw new ValidationRuntimeException("no such key: " + key.ToString(CultureInfo.InvariantCulture));
        }

        public static V CelMapGet<V>(IDictionary<int, V> map, long key)
        {
            if (key >= int.MinValue && key <= int.MaxValue && map.TryGetValue((int)key, out V? val))
            {
                return val;
            }
            throw new ValidationRuntimeException("no such key: " + key.ToString(CultureInfo.InvariantCulture));
        }

        public static V CelMapGet<V>(IDictionary<ulong, V> map, ulong key)
        {
            if (map.TryGetValue(key, out V? val))
            {
                return val;
            }
            throw new ValidationRuntimeException("no such key: " + key.ToString(CultureInfo.InvariantCulture));
        }

        public static V CelMapGet<V>(IDictionary<uint, V> map, ulong key)
        {
            if (key <= uint.MaxValue && map.TryGetValue((uint)key, out V? val))
            {
                return val;
            }
            throw new ValidationRuntimeException("no such key: " + key.ToString(CultureInfo.InvariantCulture));
        }

        public static object? CelMapGetObj(IDictionary map, object key)
        {
            if (map.Contains(key))
            {
                return map[key];
            }
            if (key is long l && l >= int.MinValue && l <= int.MaxValue && map.Contains((int)l))
            {
                return map[(int)l];
            }
            if (key is ulong u && u <= uint.MaxValue && map.Contains((uint)u))
            {
                return map[(uint)u];
            }
            throw new ValidationRuntimeException("no such key: " + key);
        }

        public static bool CelInMap<V>(string key, IDictionary<string, V> map) => map.ContainsKey(key);
        public static bool CelInMap<V>(bool key, IDictionary<bool, V> map) => map.ContainsKey(key);
        public static bool CelInMap<V>(long key, IDictionary<long, V> map) => map.ContainsKey(key);
        public static bool CelInMap<V>(long key, IDictionary<int, V> map) => key >= int.MinValue && key <= int.MaxValue && map.ContainsKey((int)key);
        public static bool CelInMap<V>(ulong key, IDictionary<ulong, V> map) => map.ContainsKey(key);
        public static bool CelInMap<V>(ulong key, IDictionary<uint, V> map) => key <= uint.MaxValue && map.ContainsKey((uint)key);

        public static bool CelInMapObj(object? key, IDictionary map)
        {
            if (key is null)
            {
                return false;
            }
            if (map.Contains(key))
            {
                return true;
            }
            if (key is long l && l >= int.MinValue && l <= int.MaxValue)
            {
                return map.Contains((int)l);
            }
            if (key is ulong u && u <= uint.MaxValue)
            {
                return map.Contains((uint)u);
            }
            return false;
        }

        public static bool CelInList(long elem, IReadOnlyList<int> list)
        {
            for (int i = 0; i < list.Count; i++)
            {
                if (list[i] == elem)
                {
                    return true;
                }
            }
            return false;
        }

        public static bool CelInList(long elem, IReadOnlyList<long> list)
        {
            for (int i = 0; i < list.Count; i++)
            {
                if (list[i] == elem)
                {
                    return true;
                }
            }
            return false;
        }

        public static bool CelInList(ulong elem, IReadOnlyList<uint> list)
        {
            for (int i = 0; i < list.Count; i++)
            {
                if (list[i] == elem)
                {
                    return true;
                }
            }
            return false;
        }

        public static bool CelInList(ulong elem, IReadOnlyList<ulong> list)
        {
            for (int i = 0; i < list.Count; i++)
            {
                if (list[i] == elem)
                {
                    return true;
                }
            }
            return false;
        }

        public static bool CelInList(double elem, IReadOnlyList<float> list)
        {
            for (int i = 0; i < list.Count; i++)
            {
                if ((double)list[i] == elem)
                {
                    return true;
                }
            }
            return false;
        }

        public static bool CelInList(double elem, IReadOnlyList<double> list)
        {
            for (int i = 0; i < list.Count; i++)
            {
                if (list[i] == elem)
                {
                    return true;
                }
            }
            return false;
        }

        public static bool CelInList<TElem, TItem>(TElem elem, IReadOnlyList<TItem> list)
        {
            for (int i = 0; i < list.Count; i++)
            {
                if (CelEquals(list[i], elem))
                {
                    return true;
                }
            }
            return false;
        }

        public static bool CelEquals(object? a, object? b)
        {
            if (ReferenceEquals(a, b))
            {
                return true;
            }
            if (a is null || b is null)
            {
                return false;
            }
            if (TryGetSignedInt(a, out long la) && TryGetSignedInt(b, out long lb))
            {
                return la == lb;
            }
            if (TryGetUnsignedInt(a, out ulong ua) && TryGetUnsignedInt(b, out ulong ub))
            {
                return ua == ub;
            }
            if (TryGetFloating(a, out double da) && TryGetFloating(b, out double db))
            {
                return da == db;
            }
            if (a is IList listA && b is IList listB)
            {
                if (listA.Count != listB.Count)
                {
                    return false;
                }
                for (int i = 0; i < listA.Count; i++)
                {
                    if (!CelEquals(listA[i], listB[i]))
                    {
                        return false;
                    }
                }
                return true;
            }
            if (a is IDictionary mapA && b is IDictionary mapB)
            {
                if (mapA.Count != mapB.Count)
                {
                    return false;
                }
                foreach (DictionaryEntry entry in mapA)
                {
                    if (!CelInMapObj(entry.Key, mapB))
                    {
                        return false;
                    }
                    object? otherVal = CelMapGetObj(mapB, entry.Key);
                    if (!CelEquals(entry.Value, otherVal))
                    {
                        return false;
                    }
                }
                return true;
            }
            return a.Equals(b);
        }

        private static bool TryGetSignedInt(object val, out long result)
        {
            switch (val)
            {
                case int i:
                    result = i;
                    return true;
                case long l:
                    result = l;
                    return true;
                case System.Enum e:
                    result = Convert.ToInt64(e, CultureInfo.InvariantCulture);
                    return true;
                default:
                    result = 0L;
                    return false;
            }
        }

        private static bool TryGetUnsignedInt(object val, out ulong result)
        {
            switch (val)
            {
                case uint u:
                    result = u;
                    return true;
                case ulong ul:
                    result = ul;
                    return true;
                default:
                    result = 0UL;
                    return false;
            }
        }

        private static bool TryGetFloating(object val, out double result)
        {
            switch (val)
            {
                case float f:
                    result = f;
                    return true;
                case double d:
                    result = d;
                    return true;
                default:
                    result = 0.0;
                    return false;
            }
        }

        public static List<T> CelListConcat<T>(IReadOnlyList<T> a, IReadOnlyList<T> b)
        {
            var outList = new List<T>(a.Count + b.Count);
            for (int i = 0; i < a.Count; i++)
            {
                outList.Add(a[i]);
            }
            for (int i = 0; i < b.Count; i++)
            {
                outList.Add(b[i]);
            }
            return outList;
        }

        public static bool CelAll<T>(IReadOnlyList<T> list, Func<T, bool> pred)
        {
            for (int i = 0; i < list.Count; i++)
            {
                if (!pred(list[i]))
                {
                    return false;
                }
            }
            return true;
        }

        public static bool CelAllKeys<K, V>(IDictionary<K, V> map, Func<K, bool> pred) where K : notnull
        {
            foreach (K key in map.Keys)
            {
                if (!pred(key))
                {
                    return false;
                }
            }
            return true;
        }

        public static bool CelExists<T>(IReadOnlyList<T> list, Func<T, bool> pred)
        {
            for (int i = 0; i < list.Count; i++)
            {
                if (pred(list[i]))
                {
                    return true;
                }
            }
            return false;
        }

        public static bool CelExistsKeys<K, V>(IDictionary<K, V> map, Func<K, bool> pred) where K : notnull
        {
            foreach (K key in map.Keys)
            {
                if (pred(key))
                {
                    return true;
                }
            }
            return false;
        }

        public static bool CelExistsOne<T>(IReadOnlyList<T> list, Func<T, bool> pred)
        {
            int count = 0;
            for (int i = 0; i < list.Count; i++)
            {
                if (pred(list[i]))
                {
                    count++;
                    if (count > 1)
                    {
                        return false;
                    }
                }
            }
            return count == 1;
        }

        public static bool CelExistsOneKeys<K, V>(IDictionary<K, V> map, Func<K, bool> pred) where K : notnull
        {
            int count = 0;
            foreach (K key in map.Keys)
            {
                if (pred(key))
                {
                    count++;
                    if (count > 1)
                    {
                        return false;
                    }
                }
            }
            return count == 1;
        }

        public static List<T> CelFilter<T>(IReadOnlyList<T> list, Func<T, bool> pred)
        {
            var outList = new List<T>();
            for (int i = 0; i < list.Count; i++)
            {
                T item = list[i];
                if (pred(item))
                {
                    outList.Add(item);
                }
            }
            return outList;
        }

        public static List<K> CelFilterKeys<K, V>(IDictionary<K, V> map, Func<K, bool> pred) where K : notnull
        {
            var outList = new List<K>();
            foreach (K key in map.Keys)
            {
                if (pred(key))
                {
                    outList.Add(key);
                }
            }
            return outList;
        }

        public static List<R> CelMap<T, R>(IReadOnlyList<T> list, Func<T, R> transform)
        {
            var outList = new List<R>(list.Count);
            for (int i = 0; i < list.Count; i++)
            {
                outList.Add(transform(list[i]));
            }
            return outList;
        }

        public static List<R> CelMapKeys<K, V, R>(IDictionary<K, V> map, Func<K, R> transform) where K : notnull
        {
            var outList = new List<R>(map.Count);
            foreach (K key in map.Keys)
            {
                outList.Add(transform(key));
            }
            return outList;
        }

        public static List<R> CelFilterMap<T, R>(IReadOnlyList<T> list, Func<T, bool> pred, Func<T, R> transform)
        {
            var outList = new List<R>();
            for (int i = 0; i < list.Count; i++)
            {
                T item = list[i];
                if (pred(item))
                {
                    outList.Add(transform(item));
                }
            }
            return outList;
        }

        public static List<R> CelFilterMapKeys<K, V, R>(IDictionary<K, V> map, Func<K, bool> pred, Func<K, R> transform) where K : notnull
        {
            var outList = new List<R>();
            foreach (K key in map.Keys)
            {
                if (pred(key))
                {
                    outList.Add(transform(key));
                }
            }
            return outList;
        }

        // ---------------------------------------------------------------------
        // Code-point & ASCII character utilities
        // ---------------------------------------------------------------------

        private static int DecodeCodePoint(string str, int idx, out int charLen)
        {
            char c = str[idx];
            if (char.IsHighSurrogate(c) && idx + 1 < str.Length && char.IsLowSurrogate(str[idx + 1]))
            {
                charLen = 2;
                return char.ConvertToUtf32(c, str[idx + 1]);
            }
            charLen = 1;
            return c;
        }

        private static int DecodeCodePointBefore(string str, int endIdx, out int charLen)
        {
            char c = str[endIdx - 1];
            if (char.IsLowSurrogate(c) && endIdx >= 2 && char.IsHighSurrogate(str[endIdx - 2]))
            {
                charLen = 2;
                return char.ConvertToUtf32(str[endIdx - 2], c);
            }
            charLen = 1;
            return c;
        }

        private static int OffsetByCodePoints(string str, int cpOffset)
        {
            int idx = 0;
            int count = 0;
            int len = str.Length;
            while (count < cpOffset && idx < len)
            {
                if (char.IsHighSurrogate(str[idx]) && idx + 1 < len && char.IsLowSurrogate(str[idx + 1]))
                {
                    idx += 2;
                }
                else
                {
                    idx += 1;
                }
                count++;
            }
            return idx;
        }

        private static long CodePointCountSlice(string str, int start, int end)
        {
            long count = 0L;
            for (int i = start; i < end; i++)
            {
                count++;
                if (char.IsHighSurrogate(str[i]) && i + 1 < end && char.IsLowSurrogate(str[i + 1]))
                {
                    i++;
                }
            }
            return count;
        }

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        private static bool IsAsciiAlpha(char ch) => (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z');

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        private static bool IsAsciiDigit(char ch) => ch >= '0' && ch <= '9';

        private static bool IsAllAsciiDigits(ReadOnlySpan<char> span)
        {
            for (int i = 0; i < span.Length; i++)
            {
                if (!IsAsciiDigit(span[i]))
                {
                    return false;
                }
            }
            return true;
        }

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        private static bool IsHexDigit(char ch) => IsAsciiDigit(ch) || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F');

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        private static int HexValue(char ch)
        {
            if (ch >= '0' && ch <= '9')
            {
                return ch - '0';
            }
            if (ch >= 'a' && ch <= 'f')
            {
                return ch - 'a' + 10;
            }
            return ch - 'A' + 10;
        }
    }
}
