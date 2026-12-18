#include <array>
#include <atomic>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <limits>
#include <new>
#include <span>
#include <string>
#include <string_view>
#include <unordered_map>
#include <vector>

#include "easyvalidate/runtime.hpp"

namespace {

std::size_t g_failures = 0;

void Check(bool cond, const char* expr, int line) {
  if (!cond) {
    std::fprintf(stderr, "FAIL line %d: %s\n", line, expr);
    ++g_failures;
  }
}

#define EV_CHECK(cond) Check((cond), #cond, __LINE__)

void TestVersionGuard() {
  static_assert(easyvalidate::EnforceGencodeVersion<easyvalidate::kGencodeVersion>::kOk);
  EV_CHECK(easyvalidate::kGencodeVersion == 1);
}

void TestValidationResultAndErrors() {
  auto ok = easyvalidate::ValidationResult::Ok();
  EV_CHECK(ok.ok());
  EV_CHECK(static_cast<bool>(ok));
  EV_CHECK(!ok.is_validation_error());
  EV_CHECK(!ok.is_runtime_error());
  EV_CHECK(!ok.HasCode("ANY"));
  EV_CHECK(ok.ToString() == "ok");

  auto st = easyvalidate::ValidationState::CollectAll();
  st.PushField(1, "items", 11, 0, 0);
  st.SetTopIndex(2);
  st.PushField(3, "tags", 11, 9, 9);
  st.SetTopStringKey("env");
  EV_CHECK(!st.AddViolation("string.min_len", "map.values.string.min_len", "TAG_SHORT", "too short", false, false));
  st.PopField();
  st.PopField();

  auto res = st.IntoResult();
  EV_CHECK(!res.ok());
  EV_CHECK(res.is_validation_error());
  EV_CHECK(res.HasCode("TAG_SHORT"));
  EV_CHECK(res.HasRuleID("string.min_len"));
  EV_CHECK(res.violations().size() == 1);
  EV_CHECK(res.violations()[0].FieldPathString() == "items[2].tags[\"env\"]");
  EV_CHECK(res.violations()[0].ToString() == "items[2].tags[\"env\"] [TAG_SHORT]: too short");

  auto details = res.validation_error().FieldViolations();
  EV_CHECK(details.size() == 1);
  EV_CHECK(details[0].field == "items[2].tags[\"env\"]");
  EV_CHECK(details[0].reason == "TAG_SHORT");
  EV_CHECK(details[0].description == "too short");
}

void TestDeepPathOverflowAndSkipsAndMask() {
  auto opts = easyvalidate::ValidateOptions::All();
  opts.WithFieldMask({"a.b.c", "keep"})
      .WithSkippedFields({"a.b.c.skip_me"});
  easyvalidate::ValidationState st(opts);

  EV_CHECK(!st.ShouldSkipField("a"));
  EV_CHECK(!st.ShouldSkipField("keep"));
  EV_CHECK(st.ShouldSkipField("other"));

  // Push > 8 nested fields to exercise overflow path without leaks/UB.
  static constexpr std::string_view kSegs[] = {"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"};
  for (std::size_t i = 0; i < 10; ++i) {
    st.PushField(static_cast<std::int32_t>(i + 1), kSegs[i], 11);
  }
  static constexpr std::array<std::string_view, 1> kScopedSkip = {"leaf"};
  st.PushSkips(kScopedSkip);
  EV_CHECK(st.ShouldSkipField("leaf"));
  EV_CHECK(!st.ShouldSkipField("other_leaf"));
  st.PopSkips();

  st.AddViolation("custom", "custom", "DEEP_ERR", "deep", false, false);
  for (std::size_t i = 0; i < 10; ++i) {
    st.PopField();
  }
  auto res = st.IntoResult();
  EV_CHECK(res.is_validation_error());
  EV_CHECK(res.violations()[0].FieldPathString() == "a.b.c.d.e.f.g.h.i.j");
}

void TestContexts() {
  static constexpr std::array<std::string_view, 3> kKnown = {"create", "patch", "admin"};
  static constexpr std::array<std::string_view, 1> kDef = {"create"};

  auto empty_opts = easyvalidate::ValidateOptions::FailFast();
  easyvalidate::ValidationState st_def(empty_opts);
  const std::uint64_t def_mask = easyvalidate::ResolveContextMask(st_def.contexts(), kDef, kKnown);
  EV_CHECK(def_mask == 0x1ULL);
  EV_CHECK(easyvalidate::ContextAllows(def_mask, 0x1ULL, 0));
  EV_CHECK(!easyvalidate::ContextAllows(def_mask, 0x2ULL, 0));
  EV_CHECK(!easyvalidate::ContextAllows(def_mask, 0, 0x1ULL));

  auto patch_opts = easyvalidate::ValidateOptions::FailFast();
  patch_opts.WithContexts({"patch"});
  easyvalidate::ValidationState st_patch(patch_opts);
  const std::uint64_t patch_mask = easyvalidate::ResolveContextMask(st_patch.contexts(), kDef, kKnown);
  EV_CHECK(patch_mask == 0x2ULL);
  EV_CHECK(easyvalidate::ContextAllows(patch_mask, 0x2ULL, 0x1ULL));
}

void TestNanoTimeAndCivilCalendar() {
  // 2024-02-29T23:59:59.123456789Z (leap day, Thursday = 4)
  const auto leap = easyvalidate::NanoTime::Normalize(1709251199LL, 123456789LL);
  EV_CHECK(easyvalidate::TsFullYear(leap) == 2024);
  EV_CHECK(easyvalidate::TsMonth(leap) == 1);  // 0-based February
  EV_CHECK(easyvalidate::TsDate(leap) == 29);
  EV_CHECK(easyvalidate::TsDayOfWeek(leap) == 4);
  EV_CHECK(easyvalidate::TsHours(leap) == 23);
  EV_CHECK(easyvalidate::TsMinutes(leap) == 59);
  EV_CHECK(easyvalidate::TsSeconds(leap) == 59);
  EV_CHECK(easyvalidate::TsMilliseconds(leap) == 123);
  EV_CHECK(easyvalidate::TsUnixSeconds(leap) == 1709251199LL);

  // Far-past & far-future protobuf timestamps (no 64-bit ns overflow).
  const auto min_ts = easyvalidate::NanoTime::Normalize(-62135596800LL, 0);
  const auto max_ts = easyvalidate::NanoTime::Normalize(253402300799LL, 999999999LL);
  EV_CHECK(min_ts < max_ts);
  EV_CHECK(easyvalidate::TsFullYear(min_ts) == 1);
  EV_CHECK(easyvalidate::TsMonth(min_ts) == 0);
  EV_CHECK(easyvalidate::TsDate(min_ts) == 1);
  EV_CHECK(easyvalidate::TsFullYear(max_ts) == 9999);
  EV_CHECK(easyvalidate::TsMonth(max_ts) == 11);
  EV_CHECK(easyvalidate::TsDate(max_ts) == 31);

  // Negative duration truncation toward zero (-1.5s => sec=-1, ms=-1500).
  const auto neg_dur = easyvalidate::NanoTime::Normalize(-1LL, -500'000'000LL);
  EV_CHECK(neg_dur.sec == -2 && neg_dur.nsec == 500'000'000);
  EV_CHECK(easyvalidate::DurSeconds(neg_dur) == -1);
  EV_CHECK(easyvalidate::DurMilliseconds(neg_dur) == -1500);
}

void TestRegexEngine() {
  {
    const easyvalidate::CompiledRegex re("^[0-9]{5}$");
    EV_CHECK(re.ok());
    EV_CHECK(re.Match("12345"));
    EV_CHECK(!re.Match("1234"));
    EV_CHECK(!re.Match("123456"));
    EV_CHECK(!re.Match("1234a"));
  }
  {
    const easyvalidate::CompiledRegex re("^PROMO-[0-9]{4}$");
    EV_CHECK(re.ok());
    EV_CHECK(re.Match("PROMO-2026"));
    EV_CHECK(!re.Match("promo-2026"));
    EV_CHECK(!re.Match("PROMO-202"));
  }
  {
    const easyvalidate::CompiledRegex re("(?i)^hello\\s+(world|cpp)$");
    EV_CHECK(re.ok());
    EV_CHECK(re.Match("Hello   CPP"));
    EV_CHECK(re.Match("HELLO\tworld"));
    EV_CHECK(!re.Match("hello rust"));
  }
  {
    const easyvalidate::CompiledRegex re("(?m)^bar$");
    EV_CHECK(re.ok());
    EV_CHECK(re.Match("foo\nbar\nbaz"));
    EV_CHECK(!re.Match("foobar"));
  }
  {
    const easyvalidate::CompiledRegex re("(?s)a.b");
    EV_CHECK(re.ok());
    EV_CHECK(re.Match("a\nb"));
  }
  {
    const easyvalidate::CompiledRegex re("\\A[[:alpha:]_][[:alnum:]_]{2,7}\\z");
    EV_CHECK(re.ok());
    EV_CHECK(re.Match("foo_123"));
    EV_CHECK(!re.Match("1foo"));
    EV_CHECK(!re.Match("ab"));
  }
  {
    const easyvalidate::CompiledRegex re("foo");
    EV_CHECK(re.ok());
    EV_CHECK(re.Match("xxfooyy"));  // partial match semantics
    EV_CHECK(!re.Match("xxfoyy"));
  }
  {
    // UTF-8 multibyte literal and character range.
    const easyvalidate::CompiledRegex re("^Привет, .+!$");
    EV_CHECK(re.ok());
    EV_CHECK(re.Match("Привет, 🌍!"));
    EV_CHECK(!re.Match("Привет, !"));
  }
  {
    // Invalid UTF-8 check helper (used by bytes.pattern).
    EV_CHECK(easyvalidate::IsValidUTF8("hello 🌍"));
    EV_CHECK(!easyvalidate::IsValidUTF8(std::string_view("\xff\xfe", 2)));
    EV_CHECK(!easyvalidate::IsValidUTF8(std::string_view("\xed\xa0\x80", 3)));  // surrogate
    EV_CHECK(!easyvalidate::IsValidUTF8(std::string_view("\xc0\xaf", 2)));      // overlong
  }
}

void TestCELHelpersAndUniqueness() {
  auto st = easyvalidate::ValidationState::FailFast();
  EV_CHECK(easyvalidate::CelDivI64(st, 10, 3) == 3);
  EV_CHECK(!st.HasRuntimeError());
  EV_CHECK(easyvalidate::CelDivI64(st, 10, 0) == 0);
  EV_CHECK(st.HasRuntimeError());
  auto res = st.IntoResult();
  EV_CHECK(res.is_runtime_error());
  EV_CHECK(res.runtime_error().message == "division by zero");

  auto st2 = easyvalidate::ValidationState::FailFast();
  EV_CHECK(easyvalidate::CelNegI64(st2, std::numeric_limits<std::int64_t>::min()) == 0);
  EV_CHECK(st2.HasRuntimeError());

  // CEL string helpers with Unicode code points.
  EV_CHECK(easyvalidate::CelLowerAscii("AbC-123") == "abc-123");
  EV_CHECK(easyvalidate::CelUpperAscii("AbC-123") == "ABC-123");
  EV_CHECK(easyvalidate::CelTrim(" \t\nhello\r\n ") == "hello");
  EV_CHECK(easyvalidate::CelReverse("a🌍b") == "b🌍a");
  EV_CHECK(easyvalidate::CelCharAt("a🌍b", 1) == "🌍");
  EV_CHECK(easyvalidate::CelSubstring("a🌍bc", 1, 3) == "🌍b");
  EV_CHECK(easyvalidate::CelIndexOf("a🌍b🌍c", "🌍", 0) == 1);
  EV_CHECK(easyvalidate::CelIndexOf("a🌍b🌍c", "🌍", 2) == 3);
  EV_CHECK(easyvalidate::CelLastIndexOf("a🌍b🌍c", "🌍") == 3);
  EV_CHECK(easyvalidate::CelReplace("a-b-c", "-", ":", 1) == "a:b-c");

  auto parts = easyvalidate::CelSplit("a,b,c", ",", 2);
  EV_CHECK(parts.size() == 2 && parts[0] == "a" && parts[1] == "b,c");

  const std::array<easyvalidate::CelFormatArg, 3> fmt_args = {
      easyvalidate::CelFormatArg::Str("user"),
      easyvalidate::CelFormatArg::Int(42),
      easyvalidate::CelFormatArg::Bool(true),
  };
  EV_CHECK(easyvalidate::CelFormat("%s #%d (%s) %%", fmt_args) == "user #42 (true) %");

  // Unique helpers including IEEE-754 NaN and -0.0 == 0.0.
  const std::vector<double> d_nan = {std::numeric_limits<double>::quiet_NaN(),
                                     std::numeric_limits<double>::quiet_NaN(), 1.0};
  EV_CHECK(easyvalidate::UniqueFloat64(d_nan));
  const std::vector<double> d_zero = {0.0, -0.0};
  EV_CHECK(!easyvalidate::UniqueFloat64(d_zero));
  std::vector<int> big_unique;
  for (int i = 0; i < 32; ++i) big_unique.push_back(i);
  EV_CHECK(easyvalidate::UniqueComparable(big_unique));
  big_unique.push_back(15);
  EV_CHECK(!easyvalidate::UniqueComparable(big_unique));
}

}  // namespace

int main() {
  TestVersionGuard();
  TestValidationResultAndErrors();
  TestDeepPathOverflowAndSkipsAndMask();
  TestContexts();
  TestNanoTimeAndCivilCalendar();
  TestRegexEngine();
  TestCELHelpersAndUniqueness();

  if (g_failures > 0) {
    std::fprintf(stderr, "FAILED: %zu checks failed\n", g_failures);
    return 1;
  }
  std::printf("PASS: all easyvalidate C++20 runtime tests passed\n");
  return 0;
}
