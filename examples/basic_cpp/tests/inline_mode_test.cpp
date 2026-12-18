#include <cstdio>

#ifndef EASYVALIDATE_NO_RE2
#error "inline_mode_test must be built with -DEASYVALIDATE_NO_RE2 (zero RE2 dependency)"
#endif

#if defined(__EXCEPTIONS) || defined(__cpp_exceptions)
#error "inline_mode_test must be built with -fno-exceptions"
#endif

#if defined(__GXX_RTTI) || defined(__cpp_rtti)
#error "inline_mode_test must be built with -fno-rtti"
#endif

#include "orders/v1/orders.validate.pb.h"
#include "orders_suite.hpp"

int main() {
  const int failures = ::basic_cpp_tests::RunFullOrdersSuite();
  if (failures != 0) {
    std::fprintf(stderr, "basic_cpp_inline_test: %d failure(s)\n", failures);
    return 1;
  }
  std::printf("basic_cpp_inline_test: PASS (inline zero-dep Thompson NFA, -fno-exceptions -fno-rtti)\n");
  return 0;
}
