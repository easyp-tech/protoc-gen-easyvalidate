#ifndef EASYVALIDATE_FORMATS_HPP_
#define EASYVALIDATE_FORMATS_HPP_

#include <algorithm>
#include <array>
#include <bit>
#include <charconv>
#include <cmath>
#include <cstddef>
#include <cstdint>
#include <cstdio>
#include <limits>
#include <span>
#include <string>
#include <string_view>
#include <type_traits>
#include <unordered_set>
#include <vector>

#include "easyvalidate/options.hpp"
#include "easyvalidate/state.hpp"

namespace easyvalidate {

namespace detail {

inline constexpr bool IsASCIIAlpha(unsigned char ch) noexcept {
  return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z');
}

inline constexpr bool IsASCIIDigit(unsigned char ch) noexcept {
  return ch >= '0' && ch <= '9';
}

inline constexpr bool IsASCIIAlnum(unsigned char ch) noexcept {
  return IsASCIIAlpha(ch) || IsASCIIDigit(ch);
}

inline constexpr bool IsHexDigit(unsigned char ch) noexcept {
  return IsASCIIDigit(ch) || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F');
}

inline constexpr int HexNibble(unsigned char ch) noexcept {
  if (ch >= '0' && ch <= '9') return static_cast<int>(ch - '0');
  if (ch >= 'a' && ch <= 'f') return static_cast<int>(ch - 'a' + 10);
  if (ch >= 'A' && ch <= 'F') return static_cast<int>(ch - 'A' + 10);
  return -1;
}

inline constexpr bool IsCrockfordBase32(unsigned char ch) noexcept {
  if (IsASCIIDigit(ch)) return true;
  if (ch >= 'a' && ch <= 'z') {
    ch = static_cast<unsigned char>(ch - 'a' + 'A');
  }
  if (ch < 'A' || ch > 'Z') return false;
  return ch != 'I' && ch != 'L' && ch != 'O' && ch != 'U';
}

// Decodes one UTF-8 scalar value starting at bytes[pos].
// Returns {codepoint, byte_len, valid}. On invalid byte, advances by 1 with valid=false.
struct UTF8DecodeResult {
  std::uint32_t cp = 0;
  std::size_t len = 1;
  bool valid = false;
};

inline UTF8DecodeResult DecodeUTF8At(std::string_view s, std::size_t pos) noexcept {
  const std::size_t rem = s.size() - pos;
  const auto b0 = static_cast<unsigned char>(s[pos]);
  if (b0 < 0x80) {
    return UTF8DecodeResult{b0, 1, true};
  }
  if (b0 < 0xC2 || b0 > 0xF4) {
    return UTF8DecodeResult{0xFFFD, 1, false};
  }
  if (b0 < 0xE0) {
    if (rem < 2) return UTF8DecodeResult{0xFFFD, 1, false};
    const auto b1 = static_cast<unsigned char>(s[pos + 1]);
    if ((b1 & 0xC0) != 0x80) return UTF8DecodeResult{0xFFFD, 1, false};
    const std::uint32_t cp = (static_cast<std::uint32_t>(b0 & 0x1F) << 6) |
                             static_cast<std::uint32_t>(b1 & 0x3F);
    return UTF8DecodeResult{cp, 2, true};
  }
  if (b0 < 0xF0) {
    if (rem < 3) return UTF8DecodeResult{0xFFFD, 1, false};
    const auto b1 = static_cast<unsigned char>(s[pos + 1]);
    const auto b2 = static_cast<unsigned char>(s[pos + 2]);
    if ((b1 & 0xC0) != 0x80 || (b2 & 0xC0) != 0x80) return UTF8DecodeResult{0xFFFD, 1, false};
    if (b0 == 0xE0 && b1 < 0xA0) return UTF8DecodeResult{0xFFFD, 1, false};
    if (b0 == 0xED && b1 >= 0xA0) return UTF8DecodeResult{0xFFFD, 1, false};  // UTF-16 surrogates
    const std::uint32_t cp = (static_cast<std::uint32_t>(b0 & 0x0F) << 12) |
                             (static_cast<std::uint32_t>(b1 & 0x3F) << 6) |
                             static_cast<std::uint32_t>(b2 & 0x3F);
    return UTF8DecodeResult{cp, 3, true};
  }
  if (rem < 4) return UTF8DecodeResult{0xFFFD, 1, false};
  const auto b1 = static_cast<unsigned char>(s[pos + 1]);
  const auto b2 = static_cast<unsigned char>(s[pos + 2]);
  const auto b3 = static_cast<unsigned char>(s[pos + 3]);
  if ((b1 & 0xC0) != 0x80 || (b2 & 0xC0) != 0x80 || (b3 & 0xC0) != 0x80) {
    return UTF8DecodeResult{0xFFFD, 1, false};
  }
  if (b0 == 0xF0 && b1 < 0x90) return UTF8DecodeResult{0xFFFD, 1, false};
  if (b0 == 0xF4 && b1 > 0x8F) return UTF8DecodeResult{0xFFFD, 1, false};
  const std::uint32_t cp = (static_cast<std::uint32_t>(b0 & 0x07) << 18) |
                           (static_cast<std::uint32_t>(b1 & 0x3F) << 12) |
                           (static_cast<std::uint32_t>(b2 & 0x3F) << 6) |
                           static_cast<std::uint32_t>(b3 & 0x3F);
  return UTF8DecodeResult{cp, 4, true};
}

inline void AppendUTF8(std::string& out, std::uint32_t cp) {
  if (cp < 0x80) {
    out.push_back(static_cast<char>(cp));
  } else if (cp < 0x800) {
    out.push_back(static_cast<char>(0xC0 | (cp >> 6)));
    out.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
  } else if (cp < 0x10000) {
    out.push_back(static_cast<char>(0xE0 | (cp >> 12)));
    out.push_back(static_cast<char>(0x80 | ((cp >> 6) & 0x3F)));
    out.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
  } else {
    out.push_back(static_cast<char>(0xF0 | (cp >> 18)));
    out.push_back(static_cast<char>(0x80 | ((cp >> 12) & 0x3F)));
    out.push_back(static_cast<char>(0x80 | ((cp >> 6) & 0x3F)));
    out.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
  }
}

struct IPv6Addr {
  std::uint64_t hi = 0;
  std::uint64_t lo = 0;
};

inline bool ParseIPv4(std::string_view s, std::uint32_t& out) noexcept {
  if (s.size() < 7 || s.size() > 15) {
    return false;
  }
  std::uint32_t addr = 0;
  std::uint8_t octets = 0;
  std::size_t idx = 0;
  const std::size_t end = s.size();
  while (idx < end) {
    if (octets == 4) {
      return false;
    }
    const std::size_t digit_start = idx;
    std::uint32_t val = 0;
    while (idx < end && s[idx] != '.') {
      const auto ch = static_cast<unsigned char>(s[idx]);
      if (!IsASCIIDigit(ch)) {
        return false;
      }
      val = val * 10u + static_cast<std::uint32_t>(ch - '0');
      if (val > 255u) {
        return false;
      }
      ++idx;
    }
    const std::size_t digits = idx - digit_start;
    if (digits == 0 || (digits > 1 && s[digit_start] == '0')) {
      return false;
    }
    addr = (addr << 8) | val;
    ++octets;
    if (idx < end) {
      ++idx;
      if (idx == end) {
        return false;
      }
    }
  }
  if (octets != 4) {
    return false;
  }
  out = addr;
  return true;
}

inline bool ParseIPv6(std::string_view s, bool allow_zone, IPv6Addr& out) noexcept {
  if (s.empty()) {
    return false;
  }
  std::size_t end = s.size();
  const std::size_t pct = s.find('%');
  if (pct != std::string_view::npos) {
    if (!allow_zone || pct == s.size() - 1) {
      return false;
    }
    for (std::size_t i = pct + 1; i < s.size(); ++i) {
      if (s[i] == '\0') {
        return false;
      }
    }
    end = pct;
  }
  if (end < 2) {
    return false;
  }

  std::array<std::uint16_t, 8> groups{};
  std::size_t group_len = 0;
  int ellipsis_pos = -1;
  std::size_t idx = 0;

  if (s[0] == ':') {
    if (s[1] != ':') {
      return false;
    }
    ellipsis_pos = 0;
    idx = 2;
    if (idx == end) {
      out = IPv6Addr{0, 0};
      return true;
    }
  }

  while (idx < end) {
    if (group_len >= 8) {
      return false;
    }
    const std::size_t group_start = idx;
    std::uint16_t val = 0;
    std::uint8_t digits = 0;
    bool saw_dot = false;
    while (idx < end) {
      const auto ch = static_cast<unsigned char>(s[idx]);
      if (ch == ':') {
        break;
      }
      if (ch == '.') {
        saw_dot = true;
        break;
      }
      const int nib = HexNibble(ch);
      if (nib < 0 || digits == 4) {
        return false;
      }
      val = static_cast<std::uint16_t>((val << 4) | static_cast<std::uint16_t>(nib));
      ++digits;
      ++idx;
    }
    if (saw_dot) {
      if (group_len > 6) {
        return false;
      }
      std::uint32_t v4 = 0;
      if (!ParseIPv4(s.substr(group_start, end - group_start), v4)) {
        return false;
      }
      groups[group_len] = static_cast<std::uint16_t>((v4 >> 16) & 0xFFFFu);
      groups[group_len + 1] = static_cast<std::uint16_t>(v4 & 0xFFFFu);
      group_len += 2;
      break;
    }
    if (digits == 0) {
      return false;
    }
    groups[group_len++] = val;
    if (idx == end) {
      break;
    }
    ++idx;  // consume ':'
    if (idx == end) {
      return false;
    }
    if (s[idx] == ':') {
      if (ellipsis_pos >= 0) {
        return false;
      }
      ellipsis_pos = static_cast<int>(group_len);
      ++idx;
      if (idx == end) {
        break;
      }
      if (s[idx] == ':') {
        return false;
      }
    }
  }

  if (ellipsis_pos < 0) {
    if (group_len != 8) {
      return false;
    }
  } else {
    if (group_len >= 8) {
      return false;
    }
  }

  std::array<std::uint16_t, 8> full{};
  const std::size_t zeros = 8 - group_len;
  std::size_t dst = 0;
  for (std::size_t pos = 0; pos < group_len; ++pos) {
    if (ellipsis_pos == static_cast<int>(pos)) {
      dst += zeros;
    }
    full[dst++] = groups[pos];
  }
  out.hi = (static_cast<std::uint64_t>(full[0]) << 48) |
           (static_cast<std::uint64_t>(full[1]) << 32) |
           (static_cast<std::uint64_t>(full[2]) << 16) |
           static_cast<std::uint64_t>(full[3]);
  out.lo = (static_cast<std::uint64_t>(full[4]) << 48) |
           (static_cast<std::uint64_t>(full[5]) << 32) |
           (static_cast<std::uint64_t>(full[6]) << 16) |
           static_cast<std::uint64_t>(full[7]);
  return true;
}

inline bool ParsePrefixLen(std::string_view s, std::uint32_t& out) noexcept {
  if (s.empty() || s.size() > 3) {
    return false;
  }
  if (s.size() > 1 && s[0] == '0') {
    return false;
  }
  std::uint32_t val = 0;
  for (char c : s) {
    const auto ch = static_cast<unsigned char>(c);
    if (!IsASCIIDigit(ch)) {
      return false;
    }
    val = val * 10u + static_cast<std::uint32_t>(ch - '0');
  }
  out = val;
  return true;
}

inline bool ValidateDomainLabels(std::string_view s, bool reject_all_digits_last) noexcept {
  bool all_digits_last = true;
  std::size_t label_len = 0;
  for (std::size_t idx = 0; idx < s.size(); ++idx) {
    const auto ch = static_cast<unsigned char>(s[idx]);
    if (ch == '.') {
      if (label_len == 0 || label_len > 63 || s[idx - 1] == '-') {
        return false;
      }
      label_len = 0;
      all_digits_last = true;
      continue;
    }
    if (label_len == 0 && ch == '-') {
      return false;
    }
    if (!IsASCIIAlnum(ch) && ch != '-') {
      return false;
    }
    if (!IsASCIIDigit(ch)) {
      all_digits_last = false;
    }
    ++label_len;
  }
  if (label_len == 0 || label_len > 63 || s.back() == '-') {
    return false;
  }
  return !reject_all_digits_last || !all_digits_last;
}

inline bool IsValidPortNumber(std::string_view s) noexcept {
  if (s.empty() || s.size() > 5) {
    return false;
  }
  if (s.size() > 1 && s[0] == '0') {
    return false;
  }
  std::uint32_t val = 0;
  for (char c : s) {
    const auto ch = static_cast<unsigned char>(c);
    if (!IsASCIIDigit(ch)) {
      return false;
    }
    val = val * 10u + static_cast<std::uint32_t>(ch - '0');
  }
  return val <= 65535u;
}

inline constexpr bool IsEmailAText(unsigned char ch) noexcept {
  if (IsASCIIAlnum(ch)) return true;
  switch (ch) {
    case '!':
    case '#':
    case '$':
    case '%':
    case '&':
    case '\'':
    case '*':
    case '+':
    case '-':
    case '/':
    case '=':
    case '?':
    case '^':
    case '_':
    case '`':
    case '{':
    case '|':
    case '}':
    case '~':
      return true;
    default:
      return false;
  }
}

inline constexpr bool IsURIUnreserved(unsigned char ch) noexcept {
  return IsASCIIAlnum(ch) || ch == '-' || ch == '.' || ch == '_' || ch == '~';
}

inline constexpr bool IsURISubDelim(unsigned char ch) noexcept {
  switch (ch) {
    case '!':
    case '$':
    case '&':
    case '\'':
    case '(':
    case ')':
    case '*':
    case '+':
    case ',':
    case ';':
    case '=':
      return true;
    default:
      return false;
  }
}

inline constexpr bool IsURIPChar(unsigned char ch) noexcept {
  return IsURIUnreserved(ch) || IsURISubDelim(ch) || ch == ':' || ch == '@';
}

inline constexpr bool IsRegNameChar(unsigned char ch) noexcept {
  return IsURIUnreserved(ch) || IsURISubDelim(ch);
}

inline bool HasValidPctHex(std::string_view s, std::size_t idx) noexcept {
  return idx + 2 < s.size() &&
         IsHexDigit(static_cast<unsigned char>(s[idx + 1])) &&
         IsHexDigit(static_cast<unsigned char>(s[idx + 2]));
}

inline bool DecodePctByte(std::string_view s, std::size_t idx, unsigned char& out) noexcept {
  if (idx + 2 >= s.size()) return false;
  const int hi = HexNibble(static_cast<unsigned char>(s[idx + 1]));
  const int lo = HexNibble(static_cast<unsigned char>(s[idx + 2]));
  if (hi < 0 || lo < 0) return false;
  out = static_cast<unsigned char>((hi << 4) | lo);
  return true;
}

inline bool FeedUTF8Byte(std::array<unsigned char, 4>& buf, std::size_t& count, unsigned char raw) noexcept {
  if (count == 0) {
    if (raw < 0x80) return true;
    if (raw < 0xC2 || raw > 0xF4) return false;
    buf[0] = raw;
    count = 1;
    return true;
  }
  if ((raw & 0xC0) != 0x80) return false;
  buf[count++] = raw;
  const std::size_t want = (buf[0] < 0xE0) ? 2 : (buf[0] < 0xF0 ? 3 : 4);
  if (count < want) return true;
  const std::string_view seq(reinterpret_cast<const char*>(buf.data()), want);
  const UTF8DecodeResult dec = DecodeUTF8At(seq, 0);
  count = 0;
  return dec.valid && dec.len == want;
}

inline bool ValidatePctEncodedUTF8(std::string_view s, bool (*allow_raw)(unsigned char)) noexcept {
  std::array<unsigned char, 4> utf8_buf{};
  std::size_t utf8_len = 0;
  for (std::size_t idx = 0; idx < s.size();) {
    const auto ch = static_cast<unsigned char>(s[idx]);
    unsigned char decoded = 0;
    if (ch == '%') {
      if (!DecodePctByte(s, idx, decoded)) return false;
      idx += 3;
    } else if (allow_raw(ch)) {
      decoded = ch;
      ++idx;
    } else {
      return false;
    }
    if (!FeedUTF8Byte(utf8_buf, utf8_len, decoded)) {
      return false;
    }
  }
  return utf8_len == 0;
}

inline bool IsValidIPvFuture(std::string_view s) noexcept {
  const std::size_t dot = s.find('.');
  if (dot == std::string_view::npos || dot <= 1 || dot == s.size() - 1) {
    return false;
  }
  for (std::size_t i = 1; i < dot; ++i) {
    if (!IsHexDigit(static_cast<unsigned char>(s[i]))) return false;
  }
  for (std::size_t i = dot + 1; i < s.size(); ++i) {
    const auto ch = static_cast<unsigned char>(s[i]);
    if (!IsURIUnreserved(ch) && !IsURISubDelim(ch) && ch != ':') return false;
  }
  return true;
}

inline bool IsValidIPLiteral(std::string_view s) noexcept {
  if (s.empty()) return false;
  if (s[0] == 'v' || s[0] == 'V') {
    return IsValidIPvFuture(s);
  }
  const std::size_t pct = s.find('%');
  if (pct != std::string_view::npos) {
    if (!s.substr(pct).starts_with("%25")) {
      return false;
    }
    const std::string_view zone = s.substr(pct + 3);
    if (zone.empty() || !ValidatePctEncodedUTF8(zone, IsURIUnreserved)) {
      return false;
    }
    s = s.substr(0, pct);
  }
  IPv6Addr addr{};
  return ParseIPv6(s, false, addr);
}

inline bool IsValidUserInfo(std::string_view s) noexcept {
  for (std::size_t i = 0; i < s.size();) {
    const auto ch = static_cast<unsigned char>(s[i]);
    if (ch == '%') {
      if (!HasValidPctHex(s, i)) return false;
      i += 3;
      continue;
    }
    if (!IsURIUnreserved(ch) && !IsURISubDelim(ch) && ch != ':') {
      return false;
    }
    ++i;
  }
  return true;
}

inline bool IsAllASCIIDigits(std::string_view s) noexcept {
  for (char c : s) {
    if (!IsASCIIDigit(static_cast<unsigned char>(c))) return false;
  }
  return true;
}

inline bool IsValidURIAuthority(std::string_view auth) noexcept {
  const std::size_t at = auth.find('@');
  if (at != std::string_view::npos) {
    if (!IsValidUserInfo(auth.substr(0, at))) return false;
    auth.remove_prefix(at + 1);
  }
  if (auth.empty()) return true;
  if (auth[0] == '[') {
    const std::size_t close_idx = auth.find(']');
    if (close_idx == std::string_view::npos) return false;
    if (!IsValidIPLiteral(auth.substr(1, close_idx - 1))) return false;
    const std::string_view rem = auth.substr(close_idx + 1);
    if (rem.empty()) return true;
    if (rem[0] != ':') return false;
    return IsAllASCIIDigits(rem.substr(1));
  }
  const std::size_t colon = auth.rfind(':');
  std::string_view host = auth;
  std::string_view port;
  if (colon != std::string_view::npos) {
    host = auth.substr(0, colon);
    port = auth.substr(colon + 1);
  }
  return ValidatePctEncodedUTF8(host, IsRegNameChar) && IsAllASCIIDigits(port);
}

inline bool IsValidURIPath(std::string_view s) noexcept {
  for (std::size_t i = 0; i < s.size();) {
    const auto ch = static_cast<unsigned char>(s[i]);
    if (ch == '%') {
      if (!HasValidPctHex(s, i)) return false;
      i += 3;
      continue;
    }
    if (!IsURIPChar(ch) && ch != '/') return false;
    ++i;
  }
  return true;
}

inline bool IsValidQueryOrFrag(std::string_view s) noexcept {
  for (std::size_t i = 0; i < s.size();) {
    const auto ch = static_cast<unsigned char>(s[i]);
    if (ch == '%') {
      if (!HasValidPctHex(s, i)) return false;
      i += 3;
      continue;
    }
    if (!IsURIPChar(ch) && ch != '/' && ch != '?') return false;
    ++i;
  }
  return true;
}

inline bool IsURIScheme(std::string_view s) noexcept {
  if (s.empty() || !IsASCIIAlpha(static_cast<unsigned char>(s[0]))) return false;
  for (std::size_t i = 1; i < s.size(); ++i) {
    const auto ch = static_cast<unsigned char>(s[i]);
    if (!IsASCIIAlnum(ch) && ch != '+' && ch != '-' && ch != '.') return false;
  }
  return true;
}

inline bool ValidateURIRemainder(std::string_view rest) noexcept {
  const std::size_t hash = rest.find('#');
  if (hash != std::string_view::npos) {
    if (!IsValidQueryOrFrag(rest.substr(hash + 1))) return false;
    rest = rest.substr(0, hash);
  }
  const std::size_t qmark = rest.find('?');
  if (qmark != std::string_view::npos) {
    if (!IsValidQueryOrFrag(rest.substr(qmark + 1))) return false;
    rest = rest.substr(0, qmark);
  }
  if (rest.starts_with("//")) {
    rest.remove_prefix(2);
    const std::size_t slash = rest.find('/');
    const std::string_view auth = (slash == std::string_view::npos) ? rest : rest.substr(0, slash);
    const std::string_view path = (slash == std::string_view::npos) ? std::string_view{} : rest.substr(slash);
    return IsValidURIAuthority(auth) && IsValidURIPath(path);
  }
  return IsValidURIPath(rest);
}

inline bool IsProtoIdentChain(std::string_view s) noexcept {
  bool at_start = true;
  for (char c : s) {
    const auto ch = static_cast<unsigned char>(c);
    if (ch == '.') {
      if (at_start) return false;
      at_start = true;
      continue;
    }
    if (!(IsASCIIAlpha(ch) || ch == '_' || (!at_start && IsASCIIDigit(ch)))) {
      return false;
    }
    at_start = false;
  }
  return !at_start;
}

inline bool HasNoNulOrCRLF(std::string_view s) noexcept {
  for (char c : s) {
    if (c == '\0' || c == '\r' || c == '\n') return false;
  }
  return true;
}

inline constexpr bool IsHTTPTChar(unsigned char ch) noexcept {
  if (IsASCIIAlnum(ch)) return true;
  switch (ch) {
    case '!':
    case '#':
    case '$':
    case '%':
    case '&':
    case '\'':
    case '*':
    case '+':
    case '-':
    case '.':
    case '^':
    case '_':
    case '`':
    case '|':
    case '~':
      return true;
    default:
      return false;
  }
}

inline constexpr std::int64_t FloorDiv(std::int64_t a, std::int64_t b) noexcept {
  const std::int64_t q = a / b;
  const std::int64_t r = a % b;
  return (r < 0) ? (q - 1) : q;
}

inline constexpr std::int64_t FloorMod(std::int64_t a, std::int64_t b) noexcept {
  const std::int64_t r = a % b;
  return (r < 0) ? (r + b) : r;
}

struct CivilDateTime {
  std::int64_t year = 0;
  std::int64_t month0 = 0;
  std::int64_t day = 0;
  std::int64_t dow = 0;
  std::int64_t hour = 0;
  std::int64_t minute = 0;
  std::int64_t second = 0;
  std::int64_t millisecond = 0;
};

inline constexpr CivilDateTime CivilFromNanoTime(NanoTime nt) noexcept {
  const std::int64_t days = FloorDiv(nt.sec, 86400LL);
  const std::int64_t day_secs = FloorMod(nt.sec, 86400LL);

  const std::int64_t z = days + 719468LL;
  const std::int64_t era = FloorDiv(z, 146097LL);
  const auto doe = static_cast<std::uint64_t>(z - era * 146097LL);
  const std::uint64_t yoe = (doe - doe / 1460ULL + doe / 36524ULL - doe / 146096ULL) / 365ULL;
  const std::int64_t y = static_cast<std::int64_t>(yoe) + era * 400LL;
  const std::uint64_t doy = doe - (365ULL * yoe + yoe / 4ULL - yoe / 100ULL);
  const std::uint64_t mp = (5ULL * doy + 2ULL) / 153ULL;
  const auto day = static_cast<std::int64_t>(doy - (153ULL * mp + 2ULL) / 5ULL + 1ULL);
  const std::uint64_t month1 = (mp < 10ULL) ? (mp + 3ULL) : (mp - 9ULL);
  const std::int64_t year = y + (month1 <= 2ULL ? 1LL : 0LL);
  const auto month0 = static_cast<std::int64_t>(month1 - 1ULL);
  const std::int64_t dow = FloorMod(days + 4LL, 7LL);

  return CivilDateTime{
      year,
      month0,
      day,
      dow,
      day_secs / 3600LL,
      (day_secs % 3600LL) / 60LL,
      day_secs % 60LL,
      static_cast<std::int64_t>(nt.nsec / 1'000'000),
  };
}

inline constexpr bool IsUnicodeWhitespace(std::uint32_t cp) noexcept {
  if (cp <= 0x20) {
    return cp == 0x20 || (cp >= 0x09 && cp <= 0x0D);
  }
  return cp == 0x0085 || cp == 0x00A0 || cp == 0x1680 ||
         (cp >= 0x2000 && cp <= 0x200A) ||
         cp == 0x2028 || cp == 0x2029 || cp == 0x202F ||
         cp == 0x205F || cp == 0x3000;
}

inline bool CodePointToByteOffset(std::string_view s, std::size_t cp_offset, std::size_t& byte_out) noexcept {
  if (cp_offset == 0) {
    byte_out = 0;
    return true;
  }
  std::size_t count = 0;
  std::size_t pos = 0;
  while (pos < s.size()) {
    if (count == cp_offset) {
      byte_out = pos;
      return true;
    }
    const UTF8DecodeResult dec = DecodeUTF8At(s, pos);
    pos += dec.len;
    ++count;
  }
  if (count == cp_offset) {
    byte_out = s.size();
    return true;
  }
  return false;
}

}  // namespace detail

// Returns the number of Unicode code points in s (0 allocs).
inline std::uint64_t UTF8Len(std::string_view s) noexcept {
  std::uint64_t count = 0;
  std::size_t pos = 0;
  while (pos < s.size()) {
    const auto b = static_cast<unsigned char>(s[pos]);
    if (b < 0x80) {
      ++pos;
      ++count;
      continue;
    }
    const detail::UTF8DecodeResult dec = detail::DecodeUTF8At(s, pos);
    pos += dec.len;
    ++count;
  }
  return count;
}

// Returns UTF-8 encoded byte length of s (0 allocs).
inline constexpr std::uint64_t UTF8ByteLen(std::string_view s) noexcept {
  return static_cast<std::uint64_t>(s.size());
}

// Reports whether raw consists entirely of valid UTF-8 byte sequences (0 allocs).
inline bool IsValidUTF8(std::string_view raw) noexcept {
  std::size_t pos = 0;
  while (pos < raw.size()) {
    const auto b = static_cast<unsigned char>(raw[pos]);
    if (b < 0x80) {
      ++pos;
      continue;
    }
    const detail::UTF8DecodeResult dec = detail::DecodeUTF8At(raw, pos);
    if (!dec.valid) {
      return false;
    }
    pos += dec.len;
  }
  return true;
}

// Validates canonical 36-byte hyphenated UUID (8-4-4-4-12 hex, 0 allocs).
inline bool IsUUID(std::string_view s) noexcept {
  if (s.size() != 36) return false;
  for (std::size_t i = 0; i < 36; ++i) {
    const auto ch = static_cast<unsigned char>(s[i]);
    if (i == 8 || i == 13 || i == 18 || i == 23) {
      if (ch != '-') return false;
    } else if (!detail::IsHexDigit(ch)) {
      return false;
    }
  }
  return true;
}

// Validates trimmed 32-char hexadecimal UUID without hyphens (0 allocs).
inline bool IsTUUID(std::string_view s) noexcept {
  if (s.size() != 32) return false;
  for (char c : s) {
    if (!detail::IsHexDigit(static_cast<unsigned char>(c))) return false;
  }
  return true;
}

// Validates raw 16-byte binary UUID (0 allocs).
inline constexpr bool IsUUIDBytes(std::string_view raw) noexcept {
  return raw.size() == 16;
}

// Validates 26-char Crockford Base32 ULID with timestamp <= 7ZZZZZZZZZ (0 allocs).
inline bool IsULID(std::string_view s) noexcept {
  if (s.size() != 26) return false;
  if (s[0] < '0' || s[0] > '7') return false;
  for (char c : s) {
    if (!detail::IsCrockfordBase32(static_cast<unsigned char>(c))) return false;
  }
  return true;
}

// Validates dotted-quad IPv4 address without leading zeros or zone IDs (0 allocs).
inline bool IsIPv4(std::string_view s) noexcept {
  std::uint32_t out = 0;
  return detail::ParseIPv4(s, out);
}

// Validates IPv6 address (allowing standard forms and non-empty non-NUL zone IDs, 0 allocs).
inline bool IsIPv6(std::string_view s) noexcept {
  detail::IPv6Addr out{};
  return detail::ParseIPv6(s, true, out);
}

// Validates IPv4 or IPv6 address (0 allocs).
inline bool IsIP(std::string_view s) noexcept {
  return IsIPv4(s) || IsIPv6(s);
}

// Validates IP string with version (0 = any, 4 = IPv4, 6 = IPv6).
inline bool IsIPVersion(std::string_view s, std::int64_t ver) noexcept {
  switch (ver) {
    case 0:
      return IsIP(s);
    case 4:
      return IsIPv4(s);
    case 6:
      return IsIPv6(s);
    default:
      return false;
  }
}

inline constexpr bool IsIPBytes(std::string_view raw) noexcept {
  return raw.size() == 4 || raw.size() == 16;
}

inline constexpr bool IsIPv4Bytes(std::string_view raw) noexcept {
  return raw.size() == 4;
}

inline constexpr bool IsIPv6Bytes(std::string_view raw) noexcept {
  return raw.size() == 16;
}

// Implements protovalidate's isIpPrefix(version, strict) semantics (0 allocs).
inline bool IsIPPrefixCheck(std::string_view s, std::int64_t ver, bool strict) noexcept {
  if (s.find('%') != std::string_view::npos) {
    return false;
  }
  const std::size_t slash = s.find('/');
  if (slash == std::string_view::npos || slash == 0 || slash == s.size() - 1) {
    return false;
  }
  std::uint32_t pfx_len = 0;
  if (!detail::ParsePrefixLen(s.substr(slash + 1), pfx_len)) {
    return false;
  }
  if (ver != 0 && ver != 4 && ver != 6) {
    return false;
  }
  const std::string_view ip_part = s.substr(0, slash);
  if (ver == 0 || ver == 4) {
    std::uint32_t v4 = 0;
    if (detail::ParseIPv4(ip_part, v4)) {
      if (pfx_len > 32u) return false;
      if (!strict || pfx_len == 32u) return true;
      if (pfx_len == 0u) return v4 == 0u;
      const std::uint32_t host_mask = std::uint32_t{0xFFFFFFFFu} >> pfx_len;
      return (v4 & host_mask) == 0u;
    }
    if (ver == 4) return false;
  }
  detail::IPv6Addr v6{};
  if (!detail::ParseIPv6(ip_part, false, v6)) {
    return false;
  }
  if (pfx_len > 128u) return false;
  if (!strict || pfx_len == 128u) return true;
  if (pfx_len == 0u) return v6.hi == 0ULL && v6.lo == 0ULL;
  if (pfx_len < 64u) {
    const std::uint64_t hi_host_mask = (~std::uint64_t{0}) >> pfx_len;
    return (v6.hi & hi_host_mask) == 0ULL && v6.lo == 0ULL;
  }
  if (pfx_len == 64u) {
    return v6.lo == 0ULL;
  }
  const std::uint64_t lo_host_mask = (~std::uint64_t{0}) >> (pfx_len - 64u);
  return (v6.lo & lo_host_mask) == 0ULL;
}

inline bool IsIPWithPrefixLen(std::string_view s) noexcept { return IsIPPrefixCheck(s, 0, false); }
inline bool IsIPv4WithPrefixLen(std::string_view s) noexcept { return IsIPPrefixCheck(s, 4, false); }
inline bool IsIPv6WithPrefixLen(std::string_view s) noexcept { return IsIPPrefixCheck(s, 6, false); }
inline bool IsIPPrefix(std::string_view s) noexcept { return IsIPPrefixCheck(s, 0, true); }
inline bool IsIPv4Prefix(std::string_view s) noexcept { return IsIPPrefixCheck(s, 4, true); }
inline bool IsIPv6Prefix(std::string_view s) noexcept { return IsIPPrefixCheck(s, 6, true); }

// Validates RFC 1034 / protovalidate hostnames (0 allocs).
inline bool IsHostname(std::string_view s) noexcept {
  if (s.empty()) return false;
  if (s.back() == '.') {
    s.remove_suffix(1);
  }
  if (s.empty() || s.size() > 253) return false;
  return detail::ValidateDomainLabels(s, true);
}

// Validates either a valid hostname or a valid IP address (0 allocs).
inline bool IsAddress(std::string_view s) noexcept {
  return IsIP(s) || IsHostname(s);
}

// Validates host:port or host (when port_required is false) per protovalidate (0 allocs).
inline bool IsHostAndPort(std::string_view s, bool port_required) noexcept {
  if (s.empty()) return false;
  if (s[0] == '[') {
    const std::size_t close_idx = s.rfind(']');
    if (close_idx == std::string_view::npos) return false;
    detail::IPv6Addr v6{};
    if (!detail::ParseIPv6(s.substr(1, close_idx - 1), true, v6)) return false;
    const std::string_view rest = s.substr(close_idx + 1);
    if (rest.empty()) return !port_required;
    if (rest[0] != ':') return false;
    return detail::IsValidPortNumber(rest.substr(1));
  }
  const std::size_t colon = s.rfind(':');
  if (colon == std::string_view::npos) {
    return !port_required && (IsHostname(s) || IsIPv4(s));
  }
  const std::string_view host = s.substr(0, colon);
  return (IsHostname(host) || IsIPv4(host)) && detail::IsValidPortNumber(s.substr(colon + 1));
}

// Validates an email address per WHATWG HTML5 / protovalidate rules (0 allocs).
inline bool IsEmail(std::string_view s) noexcept {
  if (s.empty()) return false;
  const std::size_t at = s.find('@');
  if (at == std::string_view::npos || at == 0 || at == s.size() - 1) return false;
  if (s.find('@', at + 1) != std::string_view::npos) return false;
  for (std::size_t i = 0; i < at; ++i) {
    const auto ch = static_cast<unsigned char>(s[i]);
    if (ch != '.' && !detail::IsEmailAText(ch)) return false;
  }
  const std::string_view domain = s.substr(at + 1);
  if (domain.empty() || domain.back() == '.') return false;
  return detail::ValidateDomainLabels(domain, false);
}

// Validates an RFC 3986 absolute URI (0 allocs).
inline bool IsURI(std::string_view s) noexcept {
  if (s.empty()) return false;
  const std::size_t colon = s.find(':');
  if (colon == std::string_view::npos || colon == 0) return false;
  if (!detail::IsURIScheme(s.substr(0, colon))) return false;
  return detail::ValidateURIRemainder(s.substr(colon + 1));
}

// Validates an RFC 3986 URI reference (absolute URI or relative reference, 0 allocs).
inline bool IsURIRef(std::string_view s) noexcept {
  if (s.empty()) return true;
  const std::size_t colon = s.find(':');
  if (colon != std::string_view::npos) {
    bool before_delim = true;
    for (std::size_t i = 0; i < colon; ++i) {
      if (s[i] == '/' || s[i] == '?' || s[i] == '#') {
        before_delim = false;
        break;
      }
    }
    if (before_delim) {
      if (colon == 0 || !detail::IsURIScheme(s.substr(0, colon))) return false;
      return detail::ValidateURIRemainder(s.substr(colon + 1));
    }
  }
  return detail::ValidateURIRemainder(s);
}

// Validates a protobuf fully qualified identifier without leading dot (0 allocs).
inline bool IsProtobufFQN(std::string_view s) noexcept {
  if (s.empty() || s.front() == '.' || s.back() == '.') return false;
  return detail::IsProtoIdentChain(s);
}

// Validates a protobuf FQN with a required leading dot (0 allocs).
inline bool IsProtobufDotFQN(std::string_view s) noexcept {
  if (s.size() < 2 || s.front() != '.' || s.back() == '.') return false;
  return detail::IsProtoIdentChain(s.substr(1));
}

// Validates HTTP header names (strict RFC 9110 tchar or non-strict no NUL/CR/LF, 0 allocs).
inline bool IsHTTPHeaderName(std::string_view s, bool strict) noexcept {
  if (s.empty()) return false;
  if (!strict) return detail::HasNoNulOrCRLF(s);
  std::size_t start = 0;
  if (s[0] == ':') {
    if (s.size() == 1) return false;
    start = 1;
  }
  for (std::size_t i = start; i < s.size(); ++i) {
    if (!detail::IsHTTPTChar(static_cast<unsigned char>(s[i]))) return false;
  }
  return true;
}

// Validates HTTP header field values (strict RFC 9110 or non-strict no NUL/CR/LF, 0 allocs).
inline bool IsHTTPHeaderValue(std::string_view s, bool strict) noexcept {
  if (!strict) return detail::HasNoNulOrCRLF(s);
  for (char c : s) {
    const auto ch = static_cast<unsigned char>(c);
    if (ch != '\t' && (ch < 0x20 || ch == 0x7f)) return false;
  }
  return true;
}

inline bool IsFinite32(float val) noexcept { return std::isfinite(val); }
inline bool IsFinite64(double val) noexcept { return std::isfinite(val); }

inline bool IsInfFloat64(double val, std::int64_t sign) noexcept {
  if (sign > 0) return std::isinf(val) && !std::signbit(val);
  if (sign < 0) return std::isinf(val) && std::signbit(val);
  return std::isinf(val);
}

inline bool BytesContains(std::string_view haystack, std::string_view needle) noexcept {
  return haystack.find(needle) != std::string_view::npos;
}

// Checks uniqueness for containers of hashable scalars/strings/bytes
// (0 allocs for <= 16 items; hash-set fallback for larger containers).
template <typename Container>
inline bool UniqueComparable(const Container& items) {
  const auto n = static_cast<std::size_t>(items.size());
  if (n <= 1) return true;
  using SizeType = decltype(items.size());
  if (n <= 16) {
    for (std::size_t i = 0; i < n; ++i) {
      const auto& left = items[static_cast<SizeType>(i)];
      for (std::size_t j = i + 1; j < n; ++j) {
        if (left == items[static_cast<SizeType>(j)]) {
          return false;
        }
      }
    }
    return true;
  }
  using Elem = std::remove_cvref_t<decltype(items[static_cast<SizeType>(0)])>;
  if constexpr (std::is_same_v<Elem, std::string>) {
    std::unordered_set<std::string_view> seen;
    seen.reserve(n);
    for (std::size_t i = 0; i < n; ++i) {
      const auto& s = items[static_cast<SizeType>(i)];
      if (!seen.emplace(s.data(), s.size()).second) {
        return false;
      }
    }
    return true;
  } else {
    std::unordered_set<Elem> seen;
    seen.reserve(n);
    for (std::size_t i = 0; i < n; ++i) {
      if (!seen.insert(items[static_cast<SizeType>(i)]).second) {
        return false;
      }
    }
    return true;
  }
}

// Checks uniqueness for float containers (IEEE-754: NaN != NaN, -0.0 == 0.0; 0 allocs <= 16).
template <typename Container>
inline bool UniqueFloat32(const Container& items) {
  const auto n = static_cast<std::size_t>(items.size());
  if (n <= 1) return true;
  using SizeType = decltype(items.size());
  if (n <= 16) {
    for (std::size_t i = 0; i < n; ++i) {
      const float left = items[static_cast<SizeType>(i)];
      for (std::size_t j = i + 1; j < n; ++j) {
        if (left == items[static_cast<SizeType>(j)]) {
          return false;
        }
      }
    }
    return true;
  }
  std::unordered_set<std::uint32_t> seen;
  seen.reserve(n);
  for (std::size_t i = 0; i < n; ++i) {
    const float v = items[static_cast<SizeType>(i)];
    if (std::isnan(v)) continue;
    const float norm = (v == 0.0f) ? 0.0f : v;
    const auto bits = std::bit_cast<std::uint32_t>(norm);
    if (!seen.insert(bits).second) return false;
  }
  return true;
}

// Checks uniqueness for double containers (IEEE-754: NaN != NaN, -0.0 == 0.0; 0 allocs <= 16).
template <typename Container>
inline bool UniqueFloat64(const Container& items) {
  const auto n = static_cast<std::size_t>(items.size());
  if (n <= 1) return true;
  using SizeType = decltype(items.size());
  if (n <= 16) {
    for (std::size_t i = 0; i < n; ++i) {
      const double left = items[static_cast<SizeType>(i)];
      for (std::size_t j = i + 1; j < n; ++j) {
        if (left == items[static_cast<SizeType>(j)]) {
          return false;
        }
      }
    }
    return true;
  }
  std::unordered_set<std::uint64_t> seen;
  seen.reserve(n);
  for (std::size_t i = 0; i < n; ++i) {
    const double v = items[static_cast<SizeType>(i)];
    if (std::isnan(v)) continue;
    const double norm = (v == 0.0) ? 0.0 : v;
    const auto bits = std::bit_cast<std::uint64_t>(norm);
    if (!seen.insert(bits).second) return false;
  }
  return true;
}

// Converts google::protobuf::Timestamp (or compatible struct) to NanoTime.
template <typename TimestampProto>
inline constexpr NanoTime TimestampToNanoTime(const TimestampProto& ts) noexcept {
  return NanoTime::Normalize(static_cast<std::int64_t>(ts.seconds()),
                             static_cast<std::int64_t>(ts.nanos()));
}

// Converts google::protobuf::Duration (or compatible struct) to NanoTime.
template <typename DurationProto>
inline constexpr NanoTime DurationToNanoTime(const DurationProto& dur) noexcept {
  return NanoTime::Normalize(static_cast<std::int64_t>(dur.seconds()),
                             static_cast<std::int64_t>(dur.nanos()));
}

// Implements protovalidate's FieldMask in/not_in prefix matching (0 allocs).
inline bool FieldMaskMatchesAny(std::string_view path,
                                std::span<const std::string_view> list) noexcept {
  for (std::string_view entry : list) {
    if (path == entry ||
        (path.size() > entry.size() && path[entry.size()] == '.' && path.starts_with(entry))) {
      return true;
    }
  }
  return false;
}

// Compares a FieldMask.paths container element-for-element against static paths (0 allocs).
template <typename PathsContainer>
inline bool FieldMaskEqual(const PathsContainer& left,
                           std::span<const std::string_view> right) noexcept {
  if (static_cast<std::size_t>(left.size()) != right.size()) {
    return false;
  }
  using SizeType = decltype(left.size());
  for (std::size_t i = 0; i < right.size(); ++i) {
    const auto& lhs = left[static_cast<SizeType>(i)];
    if (std::string_view(lhs.data(), lhs.size()) != right[i]) {
      return false;
    }
  }
  return true;
}

// Timestamp UTC component accessors for CEL.
inline constexpr std::int64_t TsFullYear(NanoTime nt) noexcept { return detail::CivilFromNanoTime(nt).year; }
inline constexpr std::int64_t TsMonth(NanoTime nt) noexcept { return detail::CivilFromNanoTime(nt).month0; }
inline constexpr std::int64_t TsDate(NanoTime nt) noexcept { return detail::CivilFromNanoTime(nt).day; }
inline constexpr std::int64_t TsDayOfWeek(NanoTime nt) noexcept { return detail::CivilFromNanoTime(nt).dow; }
inline constexpr std::int64_t TsHours(NanoTime nt) noexcept { return detail::CivilFromNanoTime(nt).hour; }
inline constexpr std::int64_t TsMinutes(NanoTime nt) noexcept { return detail::CivilFromNanoTime(nt).minute; }
inline constexpr std::int64_t TsSeconds(NanoTime nt) noexcept { return detail::CivilFromNanoTime(nt).second; }
inline constexpr std::int64_t TsMilliseconds(NanoTime nt) noexcept { return detail::CivilFromNanoTime(nt).millisecond; }
inline constexpr std::int64_t TsUnixSeconds(NanoTime nt) noexcept { return nt.sec; }

// Duration component accessors (truncation toward zero) for CEL.
inline constexpr std::int64_t DurSeconds(NanoTime nt) noexcept {
  return (nt.sec < 0 && nt.nsec > 0) ? (nt.sec + 1) : nt.sec;
}

inline constexpr std::int64_t DurMinutes(NanoTime nt) noexcept {
  return DurSeconds(nt) / 60LL;
}

inline constexpr std::int64_t DurHours(NanoTime nt) noexcept {
  return DurSeconds(nt) / 3600LL;
}

inline constexpr std::int64_t DurMilliseconds(NanoTime nt) noexcept {
  std::int64_t s = nt.sec;
  std::int64_t ns = nt.nsec;
  if (s < 0 && ns > 0) {
    s += 1;
    ns -= kNanosPerSecond;
  }
  return s * 1000LL + ns / kNanosPerMillisecond;
}

// Exception-free checked CEL arithmetic helpers recording errors onto ValidationState.
inline std::int64_t CelNegI64(ValidationState& st, std::int64_t val) {
  if (st.HasRuntimeError()) return 0;
  if (val == std::numeric_limits<std::int64_t>::min()) {
    st.SetRuntimeError("int64 overflow");
    return 0;
  }
  return -val;
}

inline std::int64_t CelDivI64(ValidationState& st, std::int64_t lhs, std::int64_t rhs) {
  if (st.HasRuntimeError()) return 0;
  if (rhs == 0) {
    st.SetRuntimeError("division by zero");
    return 0;
  }
  if (lhs == std::numeric_limits<std::int64_t>::min() && rhs == -1) {
    st.SetRuntimeError("int64 overflow");
    return 0;
  }
  return lhs / rhs;
}

inline std::int64_t CelRemI64(ValidationState& st, std::int64_t lhs, std::int64_t rhs) {
  if (st.HasRuntimeError()) return 0;
  if (rhs == 0) {
    st.SetRuntimeError("modulo by zero");
    return 0;
  }
  if (lhs == std::numeric_limits<std::int64_t>::min() && rhs == -1) {
    st.SetRuntimeError("int64 overflow");
    return 0;
  }
  return lhs % rhs;
}

inline std::uint64_t CelDivU64(ValidationState& st, std::uint64_t lhs, std::uint64_t rhs) {
  if (st.HasRuntimeError()) return 0;
  if (rhs == 0) {
    st.SetRuntimeError("division by zero");
    return 0;
  }
  return lhs / rhs;
}

inline std::uint64_t CelRemU64(ValidationState& st, std::uint64_t lhs, std::uint64_t rhs) {
  if (st.HasRuntimeError()) return 0;
  if (rhs == 0) {
    st.SetRuntimeError("modulo by zero");
    return 0;
  }
  return lhs % rhs;
}

// Exception-free checked list indexing for CEL (returns value copy or default on error).
template <typename Container>
inline auto CelIndexList(ValidationState& st, const Container& list, std::int64_t idx)
    -> std::remove_cvref_t<decltype(list[0])> {
  using Elem = std::remove_cvref_t<decltype(list[0])>;
  if (st.HasRuntimeError()) return Elem{};
  const auto n = static_cast<std::int64_t>(list.size());
  if (idx < 0 || idx >= n) {
    st.SetRuntimeError("index out of range");
    return Elem{};
  }
  using SizeType = decltype(list.size());
  return list[static_cast<SizeType>(idx)];
}

// Exception-free checked list indexing returning pointer (for protobuf messages or pointer vectors).
template <typename Container>
inline auto CelIndexListPtr(ValidationState& st, const Container& list, std::int64_t idx) {
  using Elem = std::remove_cvref_t<decltype(list[0])>;
  if constexpr (std::is_pointer_v<Elem>) {
    if (st.HasRuntimeError()) return static_cast<Elem>(nullptr);
    const auto n = static_cast<std::int64_t>(list.size());
    if (idx < 0 || idx >= n) {
      st.SetRuntimeError("index out of range");
      return static_cast<Elem>(nullptr);
    }
    using SizeType = decltype(list.size());
    return list[static_cast<SizeType>(idx)];
  } else {
    if (st.HasRuntimeError()) return static_cast<const Elem*>(nullptr);
    const auto n = static_cast<std::int64_t>(list.size());
    if (idx < 0 || idx >= n) {
      st.SetRuntimeError("index out of range");
      return static_cast<const Elem*>(nullptr);
    }
    using SizeType = decltype(list.size());
    return &list[static_cast<SizeType>(idx)];
  }
}

// Exception-free checked map lookup for CEL (works with google::protobuf::Map and std::unordered_map / std::map).
template <typename MapType, typename KeyType>
inline bool CelMapContains(const MapType& map, const KeyType& key) {
  return map.find(key) != map.end();
}

template <typename MapType, typename KeyType>
inline auto CelIndexMap(ValidationState& st, const MapType& map, const KeyType& key)
    -> typename MapType::mapped_type {
  using Val = typename MapType::mapped_type;
  if (st.HasRuntimeError()) return Val{};
  const auto it = map.find(key);
  if (it == map.end()) {
    st.SetRuntimeError("no such key");
    return Val{};
  }
  return it->second;
}

template <typename MapType, typename KeyType>
inline auto CelIndexMapPtr(ValidationState& st, const MapType& map, const KeyType& key) {
  using Val = typename MapType::mapped_type;
  if constexpr (std::is_pointer_v<Val>) {
    if (st.HasRuntimeError()) return static_cast<Val>(nullptr);
    const auto it = map.find(key);
    if (it == map.end()) {
      st.SetRuntimeError("no such key");
      return static_cast<Val>(nullptr);
    }
    return it->second;
  } else {
    if (st.HasRuntimeError()) return static_cast<const Val*>(nullptr);
    const auto it = map.find(key);
    if (it == map.end()) {
      st.SetRuntimeError("no such key");
      return static_cast<const Val*>(nullptr);
    }
    return &it->second;
  }
}

// CEL string extension helpers.
inline std::string CelLowerAscii(std::string_view s) {
  std::string out(s.size(), '\0');
  for (std::size_t i = 0; i < s.size(); ++i) {
    const auto ch = static_cast<unsigned char>(s[i]);
    out[i] = (ch >= 'A' && ch <= 'Z') ? static_cast<char>(ch + ('a' - 'A')) : static_cast<char>(ch);
  }
  return out;
}

inline std::string CelUpperAscii(std::string_view s) {
  std::string out(s.size(), '\0');
  for (std::size_t i = 0; i < s.size(); ++i) {
    const auto ch = static_cast<unsigned char>(s[i]);
    out[i] = (ch >= 'a' && ch <= 'z') ? static_cast<char>(ch - ('a' - 'A')) : static_cast<char>(ch);
  }
  return out;
}

inline std::string CelTrim(std::string_view s) {
  std::size_t start = 0;
  while (start < s.size()) {
    const detail::UTF8DecodeResult dec = detail::DecodeUTF8At(s, start);
    if (!dec.valid || !detail::IsUnicodeWhitespace(dec.cp)) break;
    start += dec.len;
  }
  std::size_t end = s.size();
  while (end > start) {
    std::size_t prev = end - 1;
    while (prev > start && (static_cast<unsigned char>(s[prev]) & 0xC0) == 0x80) {
      --prev;
    }
    const detail::UTF8DecodeResult dec = detail::DecodeUTF8At(s, prev);
    if (!dec.valid || prev + dec.len != end || !detail::IsUnicodeWhitespace(dec.cp)) break;
    end = prev;
  }
  return std::string(s.substr(start, end - start));
}

inline std::vector<std::string> CelSplit(std::string_view s,
                                         std::string_view sep,
                                         std::int64_t limit = -1) {
  std::vector<std::string> out;
  if (limit == 0) return out;
  if (limit == 1) {
    out.emplace_back(s);
    return out;
  }
  if (sep.empty()) {
    std::size_t pos = 0;
    if (limit < 0) {
      while (pos < s.size()) {
        const detail::UTF8DecodeResult dec = detail::DecodeUTF8At(s, pos);
        out.emplace_back(s.substr(pos, dec.len));
        pos += dec.len;
      }
      return out;
    }
    const auto max_parts = static_cast<std::size_t>(limit);
    while (pos < s.size() && out.size() + 1 < max_parts) {
      const detail::UTF8DecodeResult dec = detail::DecodeUTF8At(s, pos);
      out.emplace_back(s.substr(pos, dec.len));
      pos += dec.len;
    }
    if (pos < s.size() || out.empty()) {
      out.emplace_back(s.substr(pos));
    }
    return out;
  }
  std::size_t start = 0;
  while (true) {
    if (limit > 0 && static_cast<std::int64_t>(out.size() + 1) >= limit) {
      out.emplace_back(s.substr(start));
      break;
    }
    const std::size_t found = s.find(sep, start);
    if (found == std::string_view::npos) {
      out.emplace_back(s.substr(start));
      break;
    }
    out.emplace_back(s.substr(start, found - start));
    start = found + sep.size();
  }
  return out;
}

inline std::string CelReplace(std::string_view s,
                              std::string_view old_sub,
                              std::string_view new_sub,
                              std::int64_t limit = -1) {
  if (limit == 0) return std::string(s);
  std::string out;
  if (old_sub.empty()) {
    std::int64_t count = 0;
    std::size_t pos = 0;
    while (pos <= s.size()) {
      if (limit < 0 || count < limit) {
        out.append(new_sub);
        ++count;
      }
      if (pos == s.size()) break;
      const detail::UTF8DecodeResult dec = detail::DecodeUTF8At(s, pos);
      out.append(s.substr(pos, dec.len));
      pos += dec.len;
    }
    return out;
  }
  std::size_t start = 0;
  std::int64_t count = 0;
  while (limit < 0 || count < limit) {
    const std::size_t found = s.find(old_sub, start);
    if (found == std::string_view::npos) break;
    out.append(s.substr(start, found - start));
    out.append(new_sub);
    start = found + old_sub.size();
    ++count;
  }
  out.append(s.substr(start));
  return out;
}

inline std::int64_t CelIndexOf(std::string_view s,
                               std::string_view sub,
                               std::int64_t offset = 0) noexcept {
  if (offset < 0) return -1;
  std::size_t start_byte = 0;
  if (!detail::CodePointToByteOffset(s, static_cast<std::size_t>(offset), start_byte)) {
    return -1;
  }
  const std::size_t rel = s.substr(start_byte).find(sub);
  if (rel == std::string_view::npos) return -1;
  return static_cast<std::int64_t>(UTF8Len(s.substr(0, start_byte + rel)));
}

inline std::int64_t CelLastIndexOf(std::string_view s,
                                   std::string_view sub,
                                   std::int64_t offset = -1) noexcept {
  std::size_t found = std::string_view::npos;
  if (offset < 0) {
    found = s.rfind(sub);
  } else {
    std::size_t max_byte = 0;
    if (!detail::CodePointToByteOffset(s, static_cast<std::size_t>(offset), max_byte)) {
      return -1;
    }
    found = s.rfind(sub, max_byte);
  }
  if (found == std::string_view::npos) return -1;
  return static_cast<std::int64_t>(UTF8Len(s.substr(0, found)));
}

inline std::string CelSubstring(std::string_view s,
                                std::int64_t start,
                                std::int64_t end = -1) {
  const std::size_t start_cp = (start < 0) ? 0 : static_cast<std::size_t>(start);
  std::size_t start_byte = s.size();
  if (!detail::CodePointToByteOffset(s, start_cp, start_byte)) {
    return {};
  }
  if (end < 0) {
    return std::string(s.substr(start_byte));
  }
  if (end <= start) return {};
  std::size_t end_byte = s.size();
  if (!detail::CodePointToByteOffset(s, static_cast<std::size_t>(end), end_byte)) {
    end_byte = s.size();
  }
  if (end_byte <= start_byte) return {};
  return std::string(s.substr(start_byte, end_byte - start_byte));
}

inline std::string CelCharAt(std::string_view s, std::int64_t index) {
  if (index < 0) return {};
  std::size_t byte_pos = 0;
  if (!detail::CodePointToByteOffset(s, static_cast<std::size_t>(index), byte_pos) ||
      byte_pos >= s.size()) {
    return {};
  }
  const detail::UTF8DecodeResult dec = detail::DecodeUTF8At(s, byte_pos);
  return std::string(s.substr(byte_pos, dec.len));
}

inline std::string CelReverse(std::string_view s) {
  std::vector<std::string_view> chars;
  std::size_t pos = 0;
  while (pos < s.size()) {
    const detail::UTF8DecodeResult dec = detail::DecodeUTF8At(s, pos);
    chars.push_back(s.substr(pos, dec.len));
    pos += dec.len;
  }
  std::string out;
  out.reserve(s.size());
  for (auto it = chars.rbegin(); it != chars.rend(); ++it) {
    out.append(*it);
  }
  return out;
}

template <typename Container>
inline std::string CelJoin(const Container& items, std::string_view sep = "") {
  std::string out;
  const auto n = static_cast<std::size_t>(items.size());
  using SizeType = decltype(items.size());
  for (std::size_t i = 0; i < n; ++i) {
    if (i > 0) out.append(sep);
    const auto& elem = items[static_cast<SizeType>(i)];
    out.append(elem.data(), elem.size());
  }
  return out;
}

// Typed argument for CEL strings.format("%s %d", [...]) compatible with -fno-exceptions -fno-rtti.
struct CelFormatArg {
  enum class Kind : std::uint8_t { kStr, kInt, kUint, kFloat, kBool, kBytes };
  Kind kind = Kind::kInt;
  std::string_view str_val;
  std::int64_t int_val = 0;
  std::uint64_t uint_val = 0;
  double float_val = 0.0;
  bool bool_val = false;

  static CelFormatArg Str(std::string_view v) noexcept {
    CelFormatArg a;
    a.kind = Kind::kStr;
    a.str_val = v;
    return a;
  }
  static CelFormatArg Int(std::int64_t v) noexcept {
    CelFormatArg a;
    a.kind = Kind::kInt;
    a.int_val = v;
    return a;
  }
  static CelFormatArg Uint(std::uint64_t v) noexcept {
    CelFormatArg a;
    a.kind = Kind::kUint;
    a.uint_val = v;
    return a;
  }
  static CelFormatArg Float(double v) noexcept {
    CelFormatArg a;
    a.kind = Kind::kFloat;
    a.float_val = v;
    return a;
  }
  static CelFormatArg Bool(bool v) noexcept {
    CelFormatArg a;
    a.kind = Kind::kBool;
    a.bool_val = v;
    return a;
  }
  static CelFormatArg Bytes(std::string_view v) noexcept {
    CelFormatArg a;
    a.kind = Kind::kBytes;
    a.str_val = v;
    return a;
  }
};

namespace detail {

inline void AppendHexBytes(std::string& out, std::string_view raw, bool upper) {
  const char* digits = upper ? "0123456789ABCDEF" : "0123456789abcdef";
  for (unsigned char ch : raw) {
    out.push_back(digits[(ch >> 4) & 0x0F]);
    out.push_back(digits[ch & 0x0F]);
  }
}

inline void AppendHexUint(std::string& out, std::uint64_t v, bool upper) {
  const char* digits = upper ? "0123456789ABCDEF" : "0123456789abcdef";
  char buf[20];
  std::size_t pos = sizeof(buf);
  do {
    buf[--pos] = digits[v & 0x0FULL];
    v >>= 4;
  } while (v != 0);
  out.append(buf + pos, sizeof(buf) - pos);
}

inline void AppendFloat(std::string& out, double v, const char* fmt) {
  char buf[64];
  const int n = std::snprintf(buf, sizeof(buf), fmt, v);
  if (n > 0) {
    const auto len = std::min<std::size_t>(static_cast<std::size_t>(n), sizeof(buf) - 1);
    out.append(buf, len);
  }
}

inline void AppendFormatArgDefault(std::string& out, const CelFormatArg& arg) {
  switch (arg.kind) {
    case CelFormatArg::Kind::kStr:
    case CelFormatArg::Kind::kBytes:
      out.append(arg.str_val);
      break;
    case CelFormatArg::Kind::kInt:
      AppendInt64(out, arg.int_val);
      break;
    case CelFormatArg::Kind::kUint:
      AppendUint64(out, arg.uint_val);
      break;
    case CelFormatArg::Kind::kFloat:
      AppendFloat(out, arg.float_val, "%.15g");
      break;
    case CelFormatArg::Kind::kBool:
      out.append(arg.bool_val ? "true" : "false");
      break;
  }
}

}  // namespace detail

inline std::string CelFormat(std::string_view tmpl, std::span<const CelFormatArg> args) {
  std::string out;
  out.reserve(tmpl.size());
  std::size_t arg_idx = 0;
  for (std::size_t i = 0; i < tmpl.size(); ++i) {
    if (tmpl[i] != '%' || i + 1 >= tmpl.size()) {
      out.push_back(tmpl[i]);
      continue;
    }
    ++i;
    const char verb = tmpl[i];
    if (verb == '%') {
      out.push_back('%');
      continue;
    }
    if (arg_idx >= args.size()) {
      out.push_back('%');
      out.push_back(verb);
      continue;
    }
    const CelFormatArg& arg = args[arg_idx++];
    switch (verb) {
      case 's':
        detail::AppendFormatArgDefault(out, arg);
        break;
      case 'd':
        switch (arg.kind) {
          case CelFormatArg::Kind::kInt:
            detail::AppendInt64(out, arg.int_val);
            break;
          case CelFormatArg::Kind::kUint:
            detail::AppendUint64(out, arg.uint_val);
            break;
          case CelFormatArg::Kind::kFloat:
            detail::AppendInt64(out, static_cast<std::int64_t>(arg.float_val));
            break;
          case CelFormatArg::Kind::kBool:
            out.push_back(arg.bool_val ? '1' : '0');
            break;
          case CelFormatArg::Kind::kStr:
          case CelFormatArg::Kind::kBytes:
            out.append(arg.str_val);
            break;
        }
        break;
      case 'f':
        switch (arg.kind) {
          case CelFormatArg::Kind::kFloat:
            detail::AppendFloat(out, arg.float_val, "%.6f");
            break;
          case CelFormatArg::Kind::kInt:
            detail::AppendFloat(out, static_cast<double>(arg.int_val), "%.6f");
            break;
          case CelFormatArg::Kind::kUint:
            detail::AppendFloat(out, static_cast<double>(arg.uint_val), "%.6f");
            break;
          default:
            detail::AppendFormatArgDefault(out, arg);
            break;
        }
        break;
      case 'x':
      case 'X': {
        const bool upper = (verb == 'X');
        switch (arg.kind) {
          case CelFormatArg::Kind::kInt:
            if (arg.int_val < 0) {
              out.push_back('-');
              const auto mag = static_cast<std::uint64_t>(-(arg.int_val + 1)) + 1ULL;
              detail::AppendHexUint(out, mag, upper);
            } else {
              detail::AppendHexUint(out, static_cast<std::uint64_t>(arg.int_val), upper);
            }
            break;
          case CelFormatArg::Kind::kUint:
            detail::AppendHexUint(out, arg.uint_val, upper);
            break;
          case CelFormatArg::Kind::kStr:
          case CelFormatArg::Kind::kBytes:
            detail::AppendHexBytes(out, arg.str_val, upper);
            break;
          default:
            detail::AppendFormatArgDefault(out, arg);
            break;
        }
        break;
      }
      default:
        detail::AppendFormatArgDefault(out, arg);
        break;
    }
  }
  return out;
}

inline std::string CelBytesToString(ValidationState& st, std::string_view raw) {
  if (st.HasRuntimeError()) return {};
  if (!IsValidUTF8(raw)) {
    st.SetRuntimeError("invalid UTF-8 in bytes to string conversion");
    return {};
  }
  return std::string(raw);
}

inline std::int64_t CelStrToI64(ValidationState& st, std::string_view s) {
  if (st.HasRuntimeError()) return 0;
  std::int64_t val = 0;
  const char* begin = s.data();
  const char* end = s.data() + s.size();
  const auto res = std::from_chars(begin, end, val, 10);
  if (res.ec != std::errc{} || res.ptr != end) {
    st.SetRuntimeError("invalid int conversion");
    return 0;
  }
  return val;
}

inline std::uint64_t CelStrToU64(ValidationState& st, std::string_view s) {
  if (st.HasRuntimeError()) return 0;
  std::uint64_t val = 0;
  const char* begin = s.data();
  const char* end = s.data() + s.size();
  const auto res = std::from_chars(begin, end, val, 10);
  if (res.ec != std::errc{} || res.ptr != end) {
    st.SetRuntimeError("invalid uint conversion");
    return 0;
  }
  return val;
}

inline double CelStrToF64(ValidationState& st, std::string_view s) {
  if (st.HasRuntimeError()) return 0.0;
  if (s.empty()) {
    st.SetRuntimeError("invalid double conversion");
    return 0.0;
  }
  std::string tmp(s);
  char* end_ptr = nullptr;
  const double val = std::strtod(tmp.c_str(), &end_ptr);
  if (end_ptr != tmp.c_str() + tmp.size()) {
    st.SetRuntimeError("invalid double conversion");
    return 0.0;
  }
  return val;
}

inline bool CelStrToBool(ValidationState& st, std::string_view s) {
  if (st.HasRuntimeError()) return false;
  if (s == "1" || s == "t" || s == "T" || s == "true" || s == "TRUE" || s == "True") {
    return true;
  }
  if (s == "0" || s == "f" || s == "F" || s == "false" || s == "FALSE" || s == "False") {
    return false;
  }
  st.SetRuntimeError("invalid bool conversion");
  return false;
}

inline std::string CelToString(bool v) { return v ? "true" : "false"; }
inline std::string CelToString(std::int64_t v) {
  std::string out;
  detail::AppendInt64(out, v);
  return out;
}
inline std::string CelToString(std::uint64_t v) {
  std::string out;
  detail::AppendUint64(out, v);
  return out;
}
inline std::string CelToString(double v) {
  std::string out;
  detail::AppendFloat(out, v, "%.15g");
  return out;
}
inline std::string CelToString(std::string_view v) { return std::string(v); }

}  // namespace easyvalidate

#endif  // EASYVALIDATE_FORMATS_HPP_
