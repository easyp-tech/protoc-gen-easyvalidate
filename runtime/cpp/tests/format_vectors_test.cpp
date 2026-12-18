#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <fstream>
#include <map>
#include <sstream>
#include <string>
#include <string_view>
#include <vector>

#include "easyvalidate/runtime.hpp"

namespace {

// Minimal, exception-free RFC 8259 JSON parser tailored for runtime/spec/format_vectors.json.
// Preserves embedded NUL bytes (\u0000) and decodes UTF-16 surrogate pairs to UTF-8.
struct JsonValue {
  enum class Kind : std::uint8_t { kNull, kBool, kNumber, kString, kArray, kObject };
  Kind kind = Kind::kNull;
  bool bool_val = false;
  std::int64_t int_val = 0;
  std::string str_val;
  std::vector<JsonValue> arr_val;
  std::map<std::string, JsonValue> obj_val;

  const JsonValue* Get(const std::string& key) const noexcept {
    if (kind != Kind::kObject) return nullptr;
    auto it = obj_val.find(key);
    return (it == obj_val.end()) ? nullptr : &it->second;
  }
};

class JsonParser {
 public:
  explicit JsonParser(std::string_view src) noexcept : src_(src) {}

  bool Parse(JsonValue& out) {
    SkipWS();
    if (!ParseValue(out)) return false;
    SkipWS();
    return pos_ == src_.size();
  }

 private:
  void SkipWS() noexcept {
    while (pos_ < src_.size()) {
      const char ch = src_[pos_];
      if (ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n') {
        ++pos_;
      } else {
        break;
      }
    }
  }

  static int HexDigit(char ch) noexcept {
    if (ch >= '0' && ch <= '9') return ch - '0';
    if (ch >= 'a' && ch <= 'f') return ch - 'a' + 10;
    if (ch >= 'A' && ch <= 'F') return ch - 'A' + 10;
    return -1;
  }

  bool ParseHex4(std::uint32_t& out) noexcept {
    if (pos_ + 4 > src_.size()) return false;
    std::uint32_t val = 0;
    for (int i = 0; i < 4; ++i) {
      const int d = HexDigit(src_[pos_++]);
      if (d < 0) return false;
      val = (val << 4) | static_cast<std::uint32_t>(d);
    }
    out = val;
    return true;
  }

  bool ParseString(std::string& out) {
    if (pos_ >= src_.size() || src_[pos_] != '"') return false;
    ++pos_;
    out.clear();
    while (pos_ < src_.size()) {
      const char ch = src_[pos_++];
      if (ch == '"') return true;
      if (ch != '\\') {
        out.push_back(ch);
        continue;
      }
      if (pos_ >= src_.size()) return false;
      const char esc = src_[pos_++];
      switch (esc) {
        case '"':
          out.push_back('"');
          break;
        case '\\':
          out.push_back('\\');
          break;
        case '/':
          out.push_back('/');
          break;
        case 'b':
          out.push_back('\b');
          break;
        case 'f':
          out.push_back('\f');
          break;
        case 'n':
          out.push_back('\n');
          break;
        case 'r':
          out.push_back('\r');
          break;
        case 't':
          out.push_back('\t');
          break;
        case 'u': {
          std::uint32_t u1 = 0;
          if (!ParseHex4(u1)) return false;
          std::uint32_t cp = u1;
          if (u1 >= 0xD800u && u1 <= 0xDBFFu) {
            if (pos_ + 2 > src_.size() || src_[pos_] != '\\' || src_[pos_ + 1] != 'u') {
              return false;
            }
            pos_ += 2;
            std::uint32_t u2 = 0;
            if (!ParseHex4(u2) || u2 < 0xDC00u || u2 > 0xDFFFu) return false;
            cp = 0x10000u + (((u1 - 0xD800u) << 10) | (u2 - 0xDC00u));
          }
          easyvalidate::detail::AppendUTF8(out, cp);
          break;
        }
        default:
          return false;
      }
    }
    return false;
  }

  bool ParseNumber(std::int64_t& out) noexcept {
    bool neg = false;
    if (pos_ < src_.size() && src_[pos_] == '-') {
      neg = true;
      ++pos_;
    }
    const std::size_t start = pos_;
    std::int64_t val = 0;
    while (pos_ < src_.size() && src_[pos_] >= '0' && src_[pos_] <= '9') {
      val = val * 10 + static_cast<std::int64_t>(src_[pos_++] - '0');
    }
    if (pos_ == start) return false;
    out = neg ? -val : val;
    return true;
  }

  bool ParseArray(JsonValue& out) {
    out.kind = JsonValue::Kind::kArray;
    ++pos_;  // '['
    SkipWS();
    if (pos_ < src_.size() && src_[pos_] == ']') {
      ++pos_;
      return true;
    }
    while (pos_ < src_.size()) {
      JsonValue elem;
      if (!ParseValue(elem)) return false;
      out.arr_val.push_back(std::move(elem));
      SkipWS();
      if (pos_ < src_.size() && src_[pos_] == ',') {
        ++pos_;
        SkipWS();
        continue;
      }
      if (pos_ < src_.size() && src_[pos_] == ']') {
        ++pos_;
        return true;
      }
      return false;
    }
    return false;
  }

  bool ParseObject(JsonValue& out) {
    out.kind = JsonValue::Kind::kObject;
    ++pos_;  // '{'
    SkipWS();
    if (pos_ < src_.size() && src_[pos_] == '}') {
      ++pos_;
      return true;
    }
    while (pos_ < src_.size()) {
      std::string key;
      if (!ParseString(key)) return false;
      SkipWS();
      if (pos_ >= src_.size() || src_[pos_] != ':') return false;
      ++pos_;
      SkipWS();
      JsonValue val;
      if (!ParseValue(val)) return false;
      out.obj_val.emplace(std::move(key), std::move(val));
      SkipWS();
      if (pos_ < src_.size() && src_[pos_] == ',') {
        ++pos_;
        SkipWS();
        continue;
      }
      if (pos_ < src_.size() && src_[pos_] == '}') {
        ++pos_;
        return true;
      }
      return false;
    }
    return false;
  }

  bool ParseValue(JsonValue& out) {
    SkipWS();
    if (pos_ >= src_.size()) return false;
    const char ch = src_[pos_];
    if (ch == '"') {
      out.kind = JsonValue::Kind::kString;
      return ParseString(out.str_val);
    }
    if (ch == '{') return ParseObject(out);
    if (ch == '[') return ParseArray(out);
    if (src_.substr(pos_).starts_with("true")) {
      pos_ += 4;
      out.kind = JsonValue::Kind::kBool;
      out.bool_val = true;
      return true;
    }
    if (src_.substr(pos_).starts_with("false")) {
      pos_ += 5;
      out.kind = JsonValue::Kind::kBool;
      out.bool_val = false;
      return true;
    }
    if (src_.substr(pos_).starts_with("null")) {
      pos_ += 4;
      out.kind = JsonValue::Kind::kNull;
      return true;
    }
    out.kind = JsonValue::Kind::kNumber;
    return ParseNumber(out.int_val);
  }

  std::string_view src_;
  std::size_t pos_ = 0;
};

using ValidatorFn = bool (*)(std::string_view);

bool CheckHostAndPortOptional(std::string_view s) { return easyvalidate::IsHostAndPort(s, false); }
bool CheckHostAndPortRequired(std::string_view s) { return easyvalidate::IsHostAndPort(s, true); }
bool CheckHTTPHeaderNameLoose(std::string_view s) { return easyvalidate::IsHTTPHeaderName(s, false); }
bool CheckHTTPHeaderNameStrict(std::string_view s) { return easyvalidate::IsHTTPHeaderName(s, true); }
bool CheckHTTPHeaderValueLoose(std::string_view s) { return easyvalidate::IsHTTPHeaderValue(s, false); }
bool CheckHTTPHeaderValueStrict(std::string_view s) { return easyvalidate::IsHTTPHeaderValue(s, true); }
bool CheckIPVer0(std::string_view s) { return easyvalidate::IsIPVersion(s, 0); }
bool CheckIPVer4(std::string_view s) { return easyvalidate::IsIPVersion(s, 4); }
bool CheckIPVer6(std::string_view s) { return easyvalidate::IsIPVersion(s, 6); }

std::string LoadSpecPath(int argc, char** argv) {
  if (argc > 1 && argv[1][0] != '\0') {
    return argv[1];
  }
#ifdef EASYVALIDATE_FORMAT_VECTORS_PATH
  return EASYVALIDATE_FORMAT_VECTORS_PATH;
#else
  return "../spec/format_vectors.json";
#endif
}

}  // namespace

int main(int argc, char** argv) {
  const std::string spec_path = LoadSpecPath(argc, argv);
  std::ifstream ifs(spec_path, std::ios::binary);
  if (!ifs) {
    std::fprintf(stderr, "FAIL: cannot open format vectors file: %s\n", spec_path.c_str());
    return 1;
  }
  std::ostringstream oss;
  oss << ifs.rdbuf();
  const std::string content = oss.str();

  JsonValue root;
  JsonParser parser(content);
  if (!parser.Parse(root)) {
    std::fprintf(stderr, "FAIL: invalid JSON in %s\n", spec_path.c_str());
    return 1;
  }

  const JsonValue* version = root.Get("version");
  if (version == nullptr || version->kind != JsonValue::Kind::kNumber || version->int_val != 1) {
    std::fprintf(stderr, "FAIL: unexpected format_vectors.json version\n");
    return 1;
  }

  const std::map<std::string, ValidatorFn> dispatch = {
      {"address", easyvalidate::IsAddress},
      {"email", easyvalidate::IsEmail},
      {"host_and_port_optional", CheckHostAndPortOptional},
      {"host_and_port_required", CheckHostAndPortRequired},
      {"hostname", easyvalidate::IsHostname},
      {"http_header_name_loose", CheckHTTPHeaderNameLoose},
      {"http_header_name_strict", CheckHTTPHeaderNameStrict},
      {"http_header_value_loose", CheckHTTPHeaderValueLoose},
      {"http_header_value_strict", CheckHTTPHeaderValueStrict},
      {"ip", easyvalidate::IsIP},
      {"ip_prefix", easyvalidate::IsIPPrefix},
      {"ip_with_prefixlen", easyvalidate::IsIPWithPrefixLen},
      {"ipv4", easyvalidate::IsIPv4},
      {"ipv4_prefix", easyvalidate::IsIPv4Prefix},
      {"ipv4_with_prefixlen", easyvalidate::IsIPv4WithPrefixLen},
      {"ipv6", easyvalidate::IsIPv6},
      {"ipv6_prefix", easyvalidate::IsIPv6Prefix},
      {"ipv6_with_prefixlen", easyvalidate::IsIPv6WithPrefixLen},
      {"protobuf_dot_fqn", easyvalidate::IsProtobufDotFQN},
      {"protobuf_fqn", easyvalidate::IsProtobufFQN},
      {"tuuid", easyvalidate::IsTUUID},
      {"ulid", easyvalidate::IsULID},
      {"uri", easyvalidate::IsURI},
      {"uri_ref", easyvalidate::IsURIRef},
      {"uuid", easyvalidate::IsUUID},
  };

  const JsonValue* validators = root.Get("validators");
  if (validators == nullptr || validators->kind != JsonValue::Kind::kObject) {
    std::fprintf(stderr, "FAIL: missing validators object\n");
    return 1;
  }
  if (validators->obj_val.size() != dispatch.size()) {
    std::fprintf(stderr, "FAIL: validator group count mismatch: spec=%zu dispatch=%zu\n",
                 validators->obj_val.size(), dispatch.size());
    return 1;
  }

  std::size_t total_vectors = 0;
  std::size_t failures = 0;

  for (const auto& [group_name, vec_list] : validators->obj_val) {
    auto fn_it = dispatch.find(group_name);
    if (fn_it == dispatch.end()) {
      std::fprintf(stderr, "FAIL: unhandled validator group: %s\n", group_name.c_str());
      ++failures;
      continue;
    }
    if (vec_list.kind != JsonValue::Kind::kArray || vec_list.arr_val.empty()) {
      std::fprintf(stderr, "FAIL: empty validator group: %s\n", group_name.c_str());
      ++failures;
      continue;
    }
    ValidatorFn fn = fn_it->second;
    for (std::size_t idx = 0; idx < vec_list.arr_val.size(); ++idx) {
      const JsonValue& item = vec_list.arr_val[idx];
      const JsonValue* input = item.Get("input");
      const JsonValue* valid = item.Get("valid");
      const JsonValue* note = item.Get("note");
      if (input == nullptr || valid == nullptr) {
        std::fprintf(stderr, "FAIL: malformed vector %s[%zu]\n", group_name.c_str(), idx);
        ++failures;
        continue;
      }
      ++total_vectors;
      const bool got = fn(input->str_val);
      if (got != valid->bool_val) {
        std::fprintf(stderr, "FAIL: %s[%zu] note=[%s] got=%d want=%d\n",
                     group_name.c_str(), idx,
                     (note != nullptr ? note->str_val.c_str() : ""),
                     got ? 1 : 0, valid->bool_val ? 1 : 0);
        ++failures;
      }
    }
  }

  // Also verify IsIPVersion helper parity on ip / ipv4 / ipv6 groups.
  const std::pair<std::string, ValidatorFn> ip_helpers[] = {
      {"ip", CheckIPVer0},
      {"ipv4", CheckIPVer4},
      {"ipv6", CheckIPVer6},
  };
  for (const auto& [name, fn] : ip_helpers) {
    const JsonValue* vec_list = validators->Get(name);
    if (vec_list == nullptr) continue;
    for (std::size_t idx = 0; idx < vec_list->arr_val.size(); ++idx) {
      const JsonValue& item = vec_list->arr_val[idx];
      const bool got = fn(item.Get("input")->str_val);
      const bool want = item.Get("valid")->bool_val;
      if (got != want) {
        std::fprintf(stderr, "FAIL: IsIPVersion helper %s[%zu] got=%d want=%d\n",
                     name.c_str(), idx, got ? 1 : 0, want ? 1 : 0);
        ++failures;
      }
    }
  }

  const JsonValue* utf8_counts = root.Get("utf8_counts");
  if (utf8_counts == nullptr || utf8_counts->kind != JsonValue::Kind::kArray || utf8_counts->arr_val.empty()) {
    std::fprintf(stderr, "FAIL: missing utf8_counts\n");
    return 1;
  }
  for (std::size_t idx = 0; idx < utf8_counts->arr_val.size(); ++idx) {
    const JsonValue& item = utf8_counts->arr_val[idx];
    const std::string& input = item.Get("input")->str_val;
    const auto want_cp = static_cast<std::uint64_t>(item.Get("code_points")->int_val);
    const auto want_bytes = static_cast<std::uint64_t>(item.Get("bytes")->int_val);
    const JsonValue* note = item.Get("note");
    ++total_vectors;
    if (!easyvalidate::IsValidUTF8(input)) {
      std::fprintf(stderr, "FAIL: utf8_counts[%zu] [%s] rejected as invalid UTF-8\n",
                   idx, note != nullptr ? note->str_val.c_str() : "");
      ++failures;
    }
    const std::uint64_t got_cp = easyvalidate::UTF8Len(input);
    const std::uint64_t got_bytes = easyvalidate::UTF8ByteLen(input);
    if (got_cp != want_cp || got_bytes != want_bytes) {
      std::fprintf(stderr, "FAIL: utf8_counts[%zu] [%s] cp=%llu(want %llu) bytes=%llu(want %llu)\n",
                   idx, note != nullptr ? note->str_val.c_str() : "",
                   static_cast<unsigned long long>(got_cp),
                   static_cast<unsigned long long>(want_cp),
                   static_cast<unsigned long long>(got_bytes),
                   static_cast<unsigned long long>(want_bytes));
      ++failures;
    }
  }

  if (failures > 0) {
    std::fprintf(stderr, "FAILED: %zu / %zu format vectors failed\n", failures, total_vectors);
    return 1;
  }
  std::printf("PASS: %zu / %zu format vectors passed\n", total_vectors, total_vectors);
  return 0;
}
