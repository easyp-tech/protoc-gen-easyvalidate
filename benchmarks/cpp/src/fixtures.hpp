#ifndef BENCH_CPP_FIXTURES_HPP_
#define BENCH_CPP_FIXTURES_HPP_

#include <atomic>
#include <cstddef>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <new>
#include <string>

#include "bench/v1/bench.validate.pb.h"

namespace bench_cpp {

inline std::atomic<bool> g_tracking{false};
inline std::atomic<std::size_t> g_alloc_count{0};
inline std::atomic<std::size_t> g_alloc_bytes{0};

inline void RecordAlloc(std::size_t bytes) noexcept {
  if (g_tracking.load(std::memory_order_relaxed)) {
    g_alloc_count.fetch_add(1, std::memory_order_relaxed);
    g_alloc_bytes.fetch_add(bytes, std::memory_order_relaxed);
  }
}

template <typename T>
inline void DoNotOptimize(const T& value) noexcept {
#if defined(__GNUC__) || defined(__clang__)
  asm volatile("" : : "r,m"(value) : "memory");
#else
  volatile const T* p = &value;
  (void)p;
#endif
}

struct AllocStats {
  std::size_t allocs = 0;
  std::size_t bytes = 0;
};

template <typename Fn>
inline AllocStats MeasureAllocs(Fn&& fn) {
  // Warm up once so static CompiledRegex objects initialize outside measurement.
  auto warm = fn();
  DoNotOptimize(warm);
  g_alloc_count.store(0, std::memory_order_seq_cst);
  g_alloc_bytes.store(0, std::memory_order_seq_cst);
  g_tracking.store(true, std::memory_order_seq_cst);
  auto res = fn();
  DoNotOptimize(res);
  g_tracking.store(false, std::memory_order_seq_cst);
  return AllocStats{
      g_alloc_count.load(std::memory_order_seq_cst),
      g_alloc_bytes.load(std::memory_order_seq_cst),
  };
}

inline ::bench::v1::SmallUser ValidSmallUser() {
  ::bench::v1::SmallUser msg;
  msg.set_id("550e8400-e29b-41d4-a716-446655440000");
  msg.set_email("alice.smith@example.com");
  msg.set_name("Alice Smith");
  msg.set_age(34);
  msg.set_role(::bench::v1::ROLE_MEMBER);
  return msg;
}

inline ::bench::v1::SmallUser InvalidSmallUser() {
  ::bench::v1::SmallUser msg;
  msg.set_id("not-a-uuid");
  msg.set_email("bad-email");
  msg.set_name("A");
  msg.set_age(12);
  msg.set_role(::bench::v1::ROLE_UNSPECIFIED);
  return msg;
}

inline ::bench::v1::LargeBatch ValidLargeBatch() {
  ::bench::v1::LargeBatch msg;
  msg.set_batch_id("550e8400-e29b-41d4-a716-446655440000");
  msg.set_customer_email("ops@example.com");
  msg.mutable_items()->Reserve(1000);
  char id_buf[64];
  char sku_buf[32];
  for (std::uint32_t idx = 0; idx < 1000; ++idx) {
    auto* item = msg.add_items();
    std::snprintf(id_buf, sizeof(id_buf), "550e8400-e29b-41d4-a716-%012u", idx);
    std::snprintf(sku_buf, sizeof(sku_buf), "SKU-%04u", idx % 10000);
    item->set_item_id(id_buf);
    item->set_sku(sku_buf);
    item->set_price_cents(1500 + static_cast<std::int64_t>(idx));
    item->set_quantity(1 + static_cast<std::int32_t>(idx % 10));
    item->add_tags("fast");
    item->add_tags("prime");
    item->add_tags("retail");
  }
  return msg;
}

inline ::bench::v1::CustomCELOrder ValidCustomCELOrder() {
  ::bench::v1::CustomCELOrder msg;
  msg.mutable_created_at()->set_seconds(1'700'000'000);
  msg.mutable_created_at()->set_nanos(0);
  msg.mutable_deliver_by()->set_seconds(1'700'003'600);
  msg.mutable_deliver_by()->set_nanos(0);
  msg.set_subtotal_cents(25'000);
  msg.set_discount_cents(2'500);
  for (std::int32_t score = 10; score <= 100; score += 10) {
    msg.add_scores(score);
  }
  return msg;
}

inline ::bench::v1::NumericBulk ValidNumericBulk() {
  ::bench::v1::NumericBulk msg;
  msg.mutable_values()->Reserve(10'000);
  for (int idx = 0; idx < 10'000; ++idx) {
    msg.add_values(static_cast<double>(idx) * 0.25 + 1.0);
  }
  return msg;
}

}  // namespace bench_cpp

// Global allocation hooks measuring every C++ heap allocation performed during validation.
inline void* AllocChecked(std::size_t size) {
  ::bench_cpp::RecordAlloc(size);
  void* ptr = std::malloc(size == 0 ? 1 : size);
  if (ptr == nullptr) {
    std::abort();
  }
  return ptr;
}

inline void* AllocAlignedChecked(std::size_t size, std::size_t align) {
  ::bench_cpp::RecordAlloc(size);
  const std::size_t adj_align = align < sizeof(void*) ? sizeof(void*) : align;
  const std::size_t padded = ((size == 0 ? 1 : size) + adj_align - 1) & ~(adj_align - 1);
  void* ptr = std::aligned_alloc(adj_align, padded);
  if (ptr == nullptr) {
    std::abort();
  }
  return ptr;
}

void* operator new(std::size_t size) { return AllocChecked(size); }
void* operator new[](std::size_t size) { return AllocChecked(size); }
void* operator new(std::size_t size, const std::nothrow_t&) noexcept {
  ::bench_cpp::RecordAlloc(size);
  return std::malloc(size == 0 ? 1 : size);
}
void* operator new[](std::size_t size, const std::nothrow_t&) noexcept {
  ::bench_cpp::RecordAlloc(size);
  return std::malloc(size == 0 ? 1 : size);
}
void* operator new(std::size_t size, std::align_val_t align) {
  return AllocAlignedChecked(size, static_cast<std::size_t>(align));
}
void* operator new[](std::size_t size, std::align_val_t align) {
  return AllocAlignedChecked(size, static_cast<std::size_t>(align));
}
void operator delete(void* ptr) noexcept { std::free(ptr); }
void operator delete[](void* ptr) noexcept { std::free(ptr); }
void operator delete(void* ptr, std::size_t) noexcept { std::free(ptr); }
void operator delete[](void* ptr, std::size_t) noexcept { std::free(ptr); }
void operator delete(void* ptr, std::align_val_t) noexcept { std::free(ptr); }
void operator delete[](void* ptr, std::align_val_t) noexcept { std::free(ptr); }
void operator delete(void* ptr, std::size_t, std::align_val_t) noexcept { std::free(ptr); }
void operator delete[](void* ptr, std::size_t, std::align_val_t) noexcept { std::free(ptr); }

#endif  // BENCH_CPP_FIXTURES_HPP_
