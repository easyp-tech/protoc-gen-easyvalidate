#ifndef EASYVALIDATE_ERROR_HPP_
#define EASYVALIDATE_ERROR_HPP_

#include <cstdint>
#include <string>
#include <string_view>
#include <utility>
#include <vector>

namespace easyvalidate {

// Active subscript arm on a FieldPathElement.
enum class SubscriptKind : std::uint8_t {
  kNone = 0,
  kIndex = 1,
  kBoolKey = 2,
  kIntKey = 3,
  kUintKey = 4,
  kStringKey = 5,
};

// Tagged subscript value compatible with -fno-exceptions and -fno-rtti.
struct Subscript {
  SubscriptKind kind = SubscriptKind::kNone;
  std::uint64_t index_val = 0;
  bool bool_val = false;
  std::int64_t int_val = 0;
  std::uint64_t uint_val = 0;
  std::string string_val;

  static Subscript None() noexcept { return Subscript{}; }

  static Subscript Index(std::uint64_t idx) noexcept {
    Subscript s;
    s.kind = SubscriptKind::kIndex;
    s.index_val = idx;
    return s;
  }

  static Subscript BoolKey(bool val) noexcept {
    Subscript s;
    s.kind = SubscriptKind::kBoolKey;
    s.bool_val = val;
    return s;
  }

  static Subscript IntKey(std::int64_t val) noexcept {
    Subscript s;
    s.kind = SubscriptKind::kIntKey;
    s.int_val = val;
    return s;
  }

  static Subscript UintKey(std::uint64_t val) noexcept {
    Subscript s;
    s.kind = SubscriptKind::kUintKey;
    s.uint_val = val;
    return s;
  }

  static Subscript StringKey(std::string val) {
    Subscript s;
    s.kind = SubscriptKind::kStringKey;
    s.string_val = std::move(val);
    return s;
  }

  bool operator==(const Subscript& other) const noexcept = default;
};

// One segment of a structured protobuf field path.
struct FieldPathElement {
  std::int32_t field_number = 0;
  std::string field_name;
  std::int32_t field_type = 0;
  std::int32_t key_type = 0;
  std::int32_t value_type = 0;
  Subscript subscript;

  bool operator==(const FieldPathElement& other) const noexcept = default;
};

namespace detail {

inline void AppendQuotedString(std::string& out, std::string_view input) {
  static constexpr char kHex[] = "0123456789abcdef";
  out.push_back('"');
  for (unsigned char ch : input) {
    switch (ch) {
      case '\\':
        out.append("\\\\");
        break;
      case '"':
        out.append("\\\"");
        break;
      case '\n':
        out.append("\\n");
        break;
      case '\r':
        out.append("\\r");
        break;
      case '\t':
        out.append("\\t");
        break;
      default:
        if (ch >= 0x20 && ch <= 0x7e) {
          out.push_back(static_cast<char>(ch));
        } else {
          out.append("\\x");
          out.push_back(kHex[(ch >> 4) & 0x0f]);
          out.push_back(kHex[ch & 0x0f]);
        }
        break;
    }
  }
  out.push_back('"');
}

inline void AppendUint64(std::string& out, std::uint64_t value) {
  char buf[24];
  std::size_t pos = sizeof(buf);
  do {
    buf[--pos] = static_cast<char>('0' + (value % 10));
    value /= 10;
  } while (value != 0);
  out.append(buf + pos, sizeof(buf) - pos);
}

inline void AppendInt64(std::string& out, std::int64_t value) {
  std::uint64_t mag = 0;
  if (value < 0) {
    out.push_back('-');
    mag = static_cast<std::uint64_t>(-(value + 1)) + 1ULL;
  } else {
    mag = static_cast<std::uint64_t>(value);
  }
  AppendUint64(out, mag);
}

}  // namespace detail

// Formats field path elements into canonical protovalidate dot/bracket notation
// (for example `items[0].tags["env"]`).
inline std::string FormatFieldPath(const std::vector<FieldPathElement>& elems) {
  if (elems.empty()) {
    return {};
  }
  std::string out;
  for (std::size_t idx = 0; idx < elems.size(); ++idx) {
    if (idx > 0) {
      out.push_back('.');
    }
    const auto& elem = elems[idx];
    out.append(elem.field_name);
    switch (elem.subscript.kind) {
      case SubscriptKind::kNone:
        break;
      case SubscriptKind::kIndex:
        out.push_back('[');
        detail::AppendUint64(out, elem.subscript.index_val);
        out.push_back(']');
        break;
      case SubscriptKind::kBoolKey:
        out.append(elem.subscript.bool_val ? "[true]" : "[false]");
        break;
      case SubscriptKind::kIntKey:
        out.push_back('[');
        detail::AppendInt64(out, elem.subscript.int_val);
        out.push_back(']');
        break;
      case SubscriptKind::kUintKey:
        out.push_back('[');
        detail::AppendUint64(out, elem.subscript.uint_val);
        out.push_back(']');
        break;
      case SubscriptKind::kStringKey:
        out.push_back('[');
        detail::AppendQuotedString(out, elem.subscript.string_val);
        out.push_back(']');
        break;
    }
  }
  return out;
}

// Single constraint failure carrying both protovalidate rule_id and unique code.
struct Violation {
  std::vector<FieldPathElement> field_path;
  std::string rule_path;
  std::string rule_id;
  std::string code;
  std::string message;
  bool for_key = false;
  bool shadow = false;

  std::string FieldPathString() const { return FormatFieldPath(field_path); }

  std::string ToString() const {
    const std::string fp = FieldPathString();
    std::string out;
    if (fp.empty()) {
      if (!code.empty()) {
        out.reserve(code.size() + message.size() + 3);
        out.push_back('[');
        out.append(code);
        out.append("] ");
        out.append(message);
      } else {
        out = message;
      }
      return out;
    }
    if (!code.empty()) {
      out.reserve(fp.size() + code.size() + message.size() + 5);
      out.append(fp);
      out.append(" [");
      out.append(code);
      out.append("]: ");
      out.append(message);
      return out;
    }
    out.reserve(fp.size() + message.size() + 2);
    out.append(fp);
    out.append(": ");
    out.append(message);
    return out;
  }

  bool operator==(const Violation& other) const noexcept = default;
};

// Runtime evaluation error (e.g. non-UTF-8 bytes matched against regex, or CEL
// division by zero), distinct from schema constraint violations.
struct RuntimeError {
  std::string message;

  std::string ToString() const { return "validation runtime error: " + message; }

  bool operator==(const RuntimeError& other) const noexcept = default;
};

// Flat field violation detail suitable for google.rpc.BadRequest or JSON responses.
struct FieldViolationDetail {
  std::string field;
  std::string description;
  std::string reason;

  bool operator==(const FieldViolationDetail& other) const noexcept = default;
};

// Aggregated constraint violations returned inside ValidationResult.
struct ValidationError {
  std::vector<Violation> violations;

  bool HasCode(std::string_view code) const noexcept {
    for (const auto& v : violations) {
      if (v.code == code) {
        return true;
      }
    }
    return false;
  }

  bool HasRuleID(std::string_view rule_id) const noexcept {
    for (const auto& v : violations) {
      if (v.rule_id == rule_id) {
        return true;
      }
    }
    return false;
  }

  std::vector<std::string_view> Codes() const {
    std::vector<std::string_view> out;
    out.reserve(violations.size());
    for (const auto& v : violations) {
      out.emplace_back(v.code);
    }
    return out;
  }

  std::vector<FieldViolationDetail> FieldViolations() const {
    std::vector<FieldViolationDetail> out;
    out.reserve(violations.size());
    for (const auto& v : violations) {
      out.push_back(FieldViolationDetail{v.FieldPathString(), v.message, v.code});
    }
    return out;
  }

  std::string ToString() const {
    if (violations.empty()) {
      return "validation error";
    }
    if (violations.size() == 1) {
      return "validation error: " + violations[0].ToString();
    }
    std::string out = "validation error:";
    for (const auto& v : violations) {
      out.append("\n - ");
      out.append(v.ToString());
    }
    return out;
  }

  bool operator==(const ValidationError& other) const noexcept = default;
};

// Exception-free validation outcome holding OK, ValidationError, or RuntimeError.
// Default-constructed / Ok() performs zero heap allocations.
class ValidationResult {
 public:
  enum class Status : std::uint8_t {
    kOk = 0,
    kValidationError = 1,
    kRuntimeError = 2,
  };

  ValidationResult() noexcept = default;

  static ValidationResult Ok() noexcept { return ValidationResult{}; }

  static ValidationResult FromViolations(std::vector<Violation> violations) noexcept {
    ValidationResult res;
    res.status_ = Status::kValidationError;
    res.validation_error_.violations = std::move(violations);
    return res;
  }

  static ValidationResult FromRuntimeError(RuntimeError err) noexcept {
    ValidationResult res;
    res.status_ = Status::kRuntimeError;
    res.runtime_error_ = std::move(err);
    return res;
  }

  [[nodiscard]] bool ok() const noexcept { return status_ == Status::kOk; }
  [[nodiscard]] explicit operator bool() const noexcept { return ok(); }
  [[nodiscard]] Status status() const noexcept { return status_; }
  [[nodiscard]] bool is_validation_error() const noexcept { return status_ == Status::kValidationError; }
  [[nodiscard]] bool is_runtime_error() const noexcept { return status_ == Status::kRuntimeError; }

  [[nodiscard]] const ValidationError& validation_error() const noexcept { return validation_error_; }
  [[nodiscard]] const std::vector<Violation>& violations() const noexcept { return validation_error_.violations; }
  [[nodiscard]] const RuntimeError& runtime_error() const noexcept { return runtime_error_; }

  [[nodiscard]] bool HasCode(std::string_view code) const noexcept {
    return is_validation_error() && validation_error_.HasCode(code);
  }

  [[nodiscard]] bool HasRuleID(std::string_view rule_id) const noexcept {
    return is_validation_error() && validation_error_.HasRuleID(rule_id);
  }

  [[nodiscard]] std::string ToString() const {
    switch (status_) {
      case Status::kOk:
        return "ok";
      case Status::kValidationError:
        return validation_error_.ToString();
      case Status::kRuntimeError:
        return runtime_error_.ToString();
    }
    return "ok";
  }

 private:
  Status status_ = Status::kOk;
  ValidationError validation_error_;
  RuntimeError runtime_error_;
};

}  // namespace easyvalidate

#endif  // EASYVALIDATE_ERROR_HPP_
