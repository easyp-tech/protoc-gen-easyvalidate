#include <algorithm>
#include <chrono>
#include <cstdint>
#include <cstdio>
#include <string_view>
#include <vector>

#include "fixtures.hpp"

namespace {

template <typename Fn>
void RunBench(const char* name, std::uint64_t iters, std::size_t rounds, Fn&& fn) {
  const auto stats = ::bench_cpp::MeasureAllocs(fn);

  const std::uint64_t warmup = std::max<std::uint64_t>(iters / 10, 10);
  for (std::uint64_t i = 0; i < warmup; ++i) {
    auto r = fn();
    ::bench_cpp::DoNotOptimize(r);
  }

  std::vector<double> samples;
  samples.reserve(rounds);
  for (std::size_t r = 0; r < rounds; ++r) {
    const auto start = std::chrono::steady_clock::now();
    for (std::uint64_t i = 0; i < iters; ++i) {
      auto out = fn();
      ::bench_cpp::DoNotOptimize(out);
    }
    const auto end = std::chrono::steady_clock::now();
    const double ns =
        std::chrono::duration<double, std::nano>(end - start).count() / static_cast<double>(iters);
    samples.push_back(ns);
  }
  std::sort(samples.begin(), samples.end());
  const double median_ns = samples[rounds / 2];
  const double ops_per_sec = 1e9 / median_ns;
  std::printf("%-32s %10.2f ns/op  %13.0f ops/s  %4zu allocs/op  %6zu B/op\n",
              name, median_ns, ops_per_sec, stats.allocs, stats.bytes);
}

}  // namespace

int main() {
  const auto small_ok = ::bench_cpp::ValidSmallUser();
  const auto small_bad = ::bench_cpp::InvalidSmallUser();
  const auto batch_ok = ::bench_cpp::ValidLargeBatch();
  const auto cel_ok = ::bench_cpp::ValidCustomCELOrder();
  const auto bulk_ok = ::bench_cpp::ValidNumericBulk();

  const std::string_view sample_uuid = "550e8400-e29b-41d4-a716-446655440000";
  const std::string_view sample_email = "alice.smith@example.com";
  const std::string_view sample_ipv6 = "2001:0db8:85a3:0000:0000:8a2e:0370:7334";
  const std::string_view sample_utf8 = "Привет, 🌍 EasyValidate C++20!";

  std::printf("%-32s %16s  %19s  %14s  %11s\n",
              "Benchmark", "Median", "Throughput", "Allocs", "Bytes");
  std::printf("----------------------------------------------------------------------------------------------------\n");

  RunBench("SmallUser(valid)", 1'000'000, 5, [&] {
    return ::bench::v1::Validate(small_ok).ok();
  });
  RunBench("SmallUser(invalid fail-fast)", 200'000, 5, [&] {
    return !::bench::v1::Validate(small_bad).ok();
  });
  RunBench("SmallUser(invalid all)", 100'000, 5, [&] {
    return !::bench::v1::ValidateAll(small_bad).ok();
  });
  RunBench("LargeBatch(1000, valid)", 2'000, 5, [&] {
    return ::bench::v1::Validate(batch_ok).ok();
  });
  RunBench("CustomCELOrder(3 CEL, valid)", 1'000'000, 5, [&] {
    return ::bench::v1::Validate(cel_ok).ok();
  });
  RunBench("NumericBulk(10000, valid)", 50'000, 5, [&] {
    return ::bench::v1::Validate(bulk_ok).ok();
  });

  std::printf("----------------------------------------------------------------------------------------------------\n");
  RunBench("micro/IsUUID", 2'000'000, 5, [&] {
    ::bench_cpp::DoNotOptimize(sample_uuid);
    return ::easyvalidate::IsUUID(sample_uuid);
  });
  RunBench("micro/IsEmail", 2'000'000, 5, [&] {
    ::bench_cpp::DoNotOptimize(sample_email);
    return ::easyvalidate::IsEmail(sample_email);
  });
  RunBench("micro/IsIPv6", 2'000'000, 5, [&] {
    ::bench_cpp::DoNotOptimize(sample_ipv6);
    return ::easyvalidate::IsIPv6(sample_ipv6);
  });
  RunBench("micro/UTF8Len", 2'000'000, 5, [&] {
    ::bench_cpp::DoNotOptimize(sample_utf8);
    return ::easyvalidate::UTF8Len(sample_utf8);
  });
  RunBench("micro/UTF8ByteLen", 2'000'000, 5, [&] {
    ::bench_cpp::DoNotOptimize(sample_utf8);
    return sample_utf8.size();
  });

  return 0;
}
