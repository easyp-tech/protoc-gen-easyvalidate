#include <cstdio>

#include "orders/v1/orders.validate.pb.hpp"

int main() {
  ::orders::v1::LegacyPayment pay;
  pay.set_currency("EUR");
  pay.set_amount_cents(42);
  if (!::orders::v1::Validate(pay).ok()) {
    std::fprintf(stderr, "FAIL: expected valid LegacyPayment via .hpp header\n");
    return 1;
  }
  pay.set_amount_cents(-1);
  if (::orders::v1::Validate(pay).ok()) {
    std::fprintf(stderr, "FAIL: expected invalid LegacyPayment via .hpp header\n");
    return 1;
  }
  std::printf("basic_cpp_hpp_test: PASS (cpp_header_ext=.hpp)\n");
  return 0;
}
