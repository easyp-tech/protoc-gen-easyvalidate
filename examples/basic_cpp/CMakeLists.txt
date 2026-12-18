cmake_minimum_required(VERSION 3.20)
project(easyvalidate_basic_cpp LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

option(BASIC_CPP_ENABLE_SANITIZERS "Enable ASan+UBSan on example tests" OFF)

find_package(PkgConfig REQUIRED)
pkg_check_modules(PROTOBUF REQUIRED IMPORTED_TARGET protobuf)
find_program(PROTOC_EXECUTABLE protoc REQUIRED)

set(EASYVALIDATE_BUILD_TESTS OFF CACHE BOOL "" FORCE)
add_subdirectory("${CMAKE_CURRENT_SOURCE_DIR}/../../runtime/cpp" runtime_cpp_build)

# Compile protobuf C++ messages matching the host's installed protoc/libprotobuf.
set(PB_GEN_DIR "${CMAKE_CURRENT_BINARY_DIR}/pb")
file(MAKE_DIRECTORY "${PB_GEN_DIR}")

set(ORDERS_PROTO "${CMAKE_CURRENT_SOURCE_DIR}/proto/orders/v1/orders.proto")
set(REPO_PROTO_ROOT "${CMAKE_CURRENT_SOURCE_DIR}/../../proto")

set(PB_OUTPUTS
  "${PB_GEN_DIR}/orders/v1/orders.pb.h"
  "${PB_GEN_DIR}/orders/v1/orders.pb.cc"
  "${PB_GEN_DIR}/val/v1/val.pb.h"
  "${PB_GEN_DIR}/val/v1/val.pb.cc"
  "${PB_GEN_DIR}/buf/validate/validate.pb.h"
  "${PB_GEN_DIR}/buf/validate/validate.pb.cc"
  "${PB_GEN_DIR}/validate/validate.pb.h"
  "${PB_GEN_DIR}/validate/validate.pb.cc"
)

add_custom_command(
  OUTPUT ${PB_OUTPUTS}
  COMMAND "${PROTOC_EXECUTABLE}"
    -I "${CMAKE_CURRENT_SOURCE_DIR}/proto"
    -I "${REPO_PROTO_ROOT}"
    "--cpp_out=${PB_GEN_DIR}"
    orders/v1/orders.proto
    val/v1/val.proto
    buf/validate/validate.proto
    validate/validate.proto
  DEPENDS
    "${ORDERS_PROTO}"
    "${REPO_PROTO_ROOT}/val/v1/val.proto"
    "${REPO_PROTO_ROOT}/buf/validate/validate.proto"
    "${REPO_PROTO_ROOT}/validate/validate.proto"
  COMMENT "Generating protobuf C++ sources for basic_cpp"
  VERBATIM
)

add_library(basic_cpp_protos STATIC
  "${PB_GEN_DIR}/orders/v1/orders.pb.cc"
  "${PB_GEN_DIR}/val/v1/val.pb.cc"
  "${PB_GEN_DIR}/buf/validate/validate.pb.cc"
  "${PB_GEN_DIR}/validate/validate.pb.cc"
)
target_include_directories(basic_cpp_protos PUBLIC "${PB_GEN_DIR}")
target_link_libraries(basic_cpp_protos PUBLIC PkgConfig::PROTOBUF)

set(STRICT_FLAGS -Wall -Wextra -Werror)
if(BASIC_CPP_ENABLE_SANITIZERS)
  list(APPEND STRICT_FLAGS -fsanitize=address,undefined -fno-omit-frame-pointer)
  set(SANITIZER_LINK_FLAGS -fsanitize=address,undefined)
else()
  set(SANITIZER_LINK_FLAGS)
endif()

# Target 1: runtime=package (links easyvalidate::runtime with RE2).
add_executable(basic_cpp_package_test
  tests/package_mode_test.cpp
  gen_pkg/orders/v1/orders.validate.pb.cc
)
target_include_directories(basic_cpp_package_test PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}/gen_pkg")
target_compile_definitions(basic_cpp_package_test PRIVATE
  BASIC_CPP_NO_EMPTY_HEADER="${CMAKE_CURRENT_SOURCE_DIR}/gen_no_empty/orders/v1/orders.validate.pb.h"
  BASIC_CPP_PKG_HEADER="${CMAKE_CURRENT_SOURCE_DIR}/gen_pkg/orders/v1/orders.validate.pb.h"
)
target_compile_options(basic_cpp_package_test PRIVATE ${STRICT_FLAGS})
target_link_options(basic_cpp_package_test PRIVATE ${SANITIZER_LINK_FLAGS})
target_link_libraries(basic_cpp_package_test PRIVATE basic_cpp_protos easyvalidate::runtime)

# Target 2: runtime=inline with -DEASYVALIDATE_NO_RE2 -fno-exceptions -fno-rtti
# and ZERO dependency on easyvalidate::runtime or RE2!
add_executable(basic_cpp_inline_test
  tests/inline_mode_test.cpp
  gen_inline/orders/v1/orders.validate.pb.cc
)
target_include_directories(basic_cpp_inline_test PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}/gen_inline")
target_compile_definitions(basic_cpp_inline_test PRIVATE EASYVALIDATE_NO_RE2)
target_compile_options(basic_cpp_inline_test PRIVATE ${STRICT_FLAGS} -fno-exceptions -fno-rtti)
target_link_options(basic_cpp_inline_test PRIVATE ${SANITIZER_LINK_FLAGS})
target_link_libraries(basic_cpp_inline_test PRIVATE basic_cpp_protos)

# Target 3: cpp_header_ext=.hpp compile & smoke test.
add_executable(basic_cpp_hpp_test
  tests/hpp_ext_test.cpp
  gen_hpp/orders/v1/orders.validate.pb.cc
)
target_include_directories(basic_cpp_hpp_test PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}/gen_hpp")
target_compile_options(basic_cpp_hpp_test PRIVATE ${STRICT_FLAGS})
target_link_options(basic_cpp_hpp_test PRIVATE ${SANITIZER_LINK_FLAGS})
target_link_libraries(basic_cpp_hpp_test PRIVATE basic_cpp_protos easyvalidate::runtime)

enable_testing()
add_test(NAME basic_cpp_package_test COMMAND basic_cpp_package_test)
add_test(NAME basic_cpp_inline_test COMMAND basic_cpp_inline_test)
add_test(NAME basic_cpp_hpp_test COMMAND basic_cpp_hpp_test)
