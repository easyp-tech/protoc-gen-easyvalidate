#ifndef EASYVALIDATE_OPTIONS_HPP_
#define EASYVALIDATE_OPTIONS_HPP_

#include <chrono>
#include <compare>
#include <cstdint>
#include <optional>
#include <string>
#include <utility>
#include <vector>

namespace easyvalidate {

inline constexpr std::int64_t kNanosPerSecond = 1'000'000'000LL;
inline constexpr std::int64_t kNanosPerMillisecond = 1'000'000LL;

// Exact signed timestamp/duration representation normalized so nsec is always in
// [0, 999'999'999]. Covers the full protobuf Timestamp and Duration ranges
// (+/- 10,000 years) without 64-bit nanosecond overflow or non-standard __int128.
struct NanoTime {
  std::int64_t sec = 0;
  std::int32_t nsec = 0;

  static constexpr NanoTime Normalize(std::int64_t seconds, std::int64_t nanos) noexcept {
    std::int64_t q = nanos / kNanosPerSecond;
    std::int64_t r = nanos % kNanosPerSecond;
    if (r < 0) {
      r += kNanosPerSecond;
      q -= 1;
    }
    return NanoTime{seconds + q, static_cast<std::int32_t>(r)};
  }

  static constexpr NanoTime FromNanos(std::int64_t total_nanos) noexcept {
    return Normalize(0, total_nanos);
  }

  constexpr auto operator<=>(const NanoTime&) const noexcept = default;

  constexpr NanoTime operator+(const NanoTime& rhs) const noexcept {
    return Normalize(sec + rhs.sec, static_cast<std::int64_t>(nsec) + static_cast<std::int64_t>(rhs.nsec));
  }

  constexpr NanoTime operator-(const NanoTime& rhs) const noexcept {
    return Normalize(sec - rhs.sec, static_cast<std::int64_t>(nsec) - static_cast<std::int64_t>(rhs.nsec));
  }

  constexpr NanoTime operator-() const noexcept {
    return Normalize(-sec, -static_cast<std::int64_t>(nsec));
  }
};

// Converts std::chrono::system_clock::time_point into exact NanoTime.
inline NanoTime TimePointToNanoTime(std::chrono::system_clock::time_point tp) noexcept {
  const auto since_epoch = tp.time_since_epoch();
  const auto secs = std::chrono::floor<std::chrono::seconds>(since_epoch);
  const auto rem_ns = std::chrono::duration_cast<std::chrono::nanoseconds>(since_epoch - secs);
  return NanoTime::Normalize(secs.count(), rem_ns.count());
}

// Runtime configuration for Validate(msg, opts).
struct ValidateOptions {
  bool fail_fast = true;
  bool include_shadow = false;
  std::optional<NanoTime> now;
  std::vector<std::string> field_mask;
  std::vector<std::string> skipped_fields;
  std::vector<std::string> contexts;

  static ValidateOptions FailFast() noexcept { return ValidateOptions{}; }

  static ValidateOptions All() noexcept {
    ValidateOptions opts;
    opts.fail_fast = false;
    return opts;
  }

  ValidateOptions& WithFailFast(bool value) noexcept {
    fail_fast = value;
    return *this;
  }

  ValidateOptions& WithShadowRules(bool value) noexcept {
    include_shadow = value;
    return *this;
  }

  ValidateOptions& WithNow(std::chrono::system_clock::time_point tp) noexcept {
    now = TimePointToNanoTime(tp);
    return *this;
  }

  ValidateOptions& WithNow(NanoTime value) noexcept {
    now = value;
    return *this;
  }

  ValidateOptions& WithNowUnix(std::int64_t seconds, std::int32_t nanos = 0) noexcept {
    now = NanoTime::Normalize(seconds, nanos);
    return *this;
  }

  template <typename TimestampProto>
  ValidateOptions& WithNowTimestamp(const TimestampProto& ts) noexcept {
    now = NanoTime::Normalize(static_cast<std::int64_t>(ts.seconds()),
                              static_cast<std::int64_t>(ts.nanos()));
    return *this;
  }

  ValidateOptions& WithFieldMask(std::vector<std::string> paths) {
    field_mask = std::move(paths);
    return *this;
  }

  template <typename FieldMaskProto>
  ValidateOptions& WithProtoFieldMask(const FieldMaskProto& mask) {
    field_mask.clear();
    field_mask.reserve(static_cast<std::size_t>(mask.paths_size()));
    for (const auto& path : mask.paths()) {
      field_mask.emplace_back(path);
    }
    return *this;
  }

  ValidateOptions& WithSkippedFields(std::vector<std::string> paths) {
    skipped_fields = std::move(paths);
    return *this;
  }

  ValidateOptions& WithContexts(std::vector<std::string> names) {
    contexts = std::move(names);
    return *this;
  }
};

}  // namespace easyvalidate

#endif  // EASYVALIDATE_OPTIONS_HPP_
