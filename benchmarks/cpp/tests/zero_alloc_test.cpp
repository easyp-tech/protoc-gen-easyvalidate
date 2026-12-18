#include <cstdio>

#include "fixtures.hpp"

namespace {

int g_failures = 0;

template <typename Fn>
void AssertZeroAlloc(const char* label, Fn&& fn) {
  const auto stats = ::bench_cpp::MeasureAllocs(fn);
  if (stats.allocs != 0 || stats.bytes != 0) {
    std::fprintf(stderr, "FAIL: %s performed heap allocations: %zu allocs, %zu bytes\n",
                 label, stats.allocs, stats.bytes);
    ++g_failures;
  } else {
    std::printf("PASS: %s -> 0 allocs/op, 0 B/op\n", label);
  }
}

}  // namespace

int main() {
  const auto small = ::bench_cpp::ValidSmallUser();
  const auto batch = ::bench_cpp::ValidLargeBatch();
  const auto cel = ::bench_cpp::ValidCustomCELOrder();
  const auto bulk = ::bench_cpp::ValidNumericBulk();

  AssertZeroAlloc("SmallUser(valid)", [&] {
    auto res = ::bench::v1::Validate(small);
    if (!res.ok()) {
      ++g_failures;
    }
    return res.ok();
  });
  AssertZeroAlloc("LargeBatch(1000, valid)", [&] {
    auto res = ::bench::v1::Validate(batch);
    if (!res.ok()) {
      ++g_failures;
    }
    return res.ok();
  });
  AssertZeroAlloc("CustomCELOrder(3 CEL, valid)", [&] {
    auto res = ::bench::v1::Validate(cel);
    if (!res.ok()) {
      ++g_failures;
    }
    return res.ok();
  });
  AssertZeroAlloc("NumericBulk(10000, valid)", [&] {
    auto res = ::bench::v1::Validate(bulk);
    if (!res.ok()) {
      ++g_failures;
    }
    return res.ok();
  });

  // Also verify invalid SmallUser fails with 5 violations in ValidateAll and 1 in Validate.
  const auto bad = ::bench_cpp::InvalidSmallUser();
  const auto ff = ::bench::v1::Validate(bad);
  const auto all = ::bench::v1::ValidateAll(bad);
  if (!ff.is_validation_error() || ff.validation_error().violations.size() != 1) {
    std::fprintf(stderr, "FAIL: expected 1 fail-fast violation on InvalidSmallUser\n");
    ++g_failures;
  }
  if (!all.is_validation_error() || all.validation_error().violations.size() != 5) {
    std::fprintf(stderr, "FAIL: expected 5 ValidateAll violations on InvalidSmallUser\n");
    ++g_failures;
  }

  return g_failures == 0 ? 0 : 1;
}
