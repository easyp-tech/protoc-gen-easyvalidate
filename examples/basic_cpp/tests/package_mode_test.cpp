#include <cstdio>
#include <fstream>
#include <sstream>
#include <string>

#include "orders/v1/orders.validate.pb.h"
#include "orders_suite.hpp"

namespace {

std::string ReadWholeFile(const char* path) {
  std::ifstream in(path, std::ios::binary);
  std::ostringstream ss;
  ss << in.rdbuf();
  return ss.str();
}

}  // namespace

int main() {
  int failures = ::basic_cpp_tests::RunFullOrdersSuite();

  // Verify emit_empty=true emitted AuditMarker while emit_empty=false omitted it.
  const std::string pkg_hdr = ReadWholeFile(BASIC_CPP_PKG_HEADER);
  const std::string no_empty_hdr = ReadWholeFile(BASIC_CPP_NO_EMPTY_HEADER);
  if (pkg_hdr.find("Validate(const AuditMarker&") == std::string::npos) {
    std::fprintf(stderr, "FAIL: gen_pkg header missing AuditMarker validator\n");
    ++failures;
  }
  if (no_empty_hdr.find("AuditMarker") != std::string::npos) {
    std::fprintf(stderr, "FAIL: gen_no_empty header unexpectedly contains AuditMarker\n");
    ++failures;
  }

  if (failures != 0) {
    std::fprintf(stderr, "basic_cpp_package_test: %d failure(s)\n", failures);
    return 1;
  }
  std::printf("basic_cpp_package_test: PASS (RE2 package mode + emit_empty check)\n");
  return 0;
}
