cmake_minimum_required(VERSION 3.20)
project(easyvalidate_benchmarks_cpp LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

find_package(PkgConfig REQUIRED)
pkg_check_modules(PROTOBUF REQUIRED IMPORTED_TARGET protobuf)
find_program(PROTOC_EXECUTABLE protoc REQUIRED)

set(EASYVALIDATE_BUILD_TESTS OFF CACHE BOOL "" FORCE)
add_subdirectory("${CMAKE_CURRENT_SOURCE_DIR}/../../runtime/cpp" runtime_cpp_build)

set(PB_GEN_DIR "${CMAKE_CURRENT_BINARY_DIR}/pb")
file(MAKE_DIRECTORY "${PB_GEN_DIR}")

set(BENCH_PROTO_ROOT "${CMAKE_CURRENT_SOURCE_DIR}/../proto")
set(REPO_PROTO_ROOT "${CMAKE_CURRENT_SOURCE_DIR}/../../proto")

set(PB_OUTPUTS
  "${PB_GEN_DIR}/bench/v1/bench.pb.h"
  "${PB_GEN_DIR}/bench/v1/bench.pb.cc"
  "${PB_GEN_DIR}/buf/validate/validate.pb.h"
  "${PB_GEN_DIR}/buf/validate/validate.pb.cc"
)

add_custom_command(
  OUTPUT ${PB_OUTPUTS}
  COMMAND "${PROTOC_EXECUTABLE}"
    -I "${BENCH_PROTO_ROOT}"
    -I "${REPO_PROTO_ROOT}"
    "--cpp_out=${PB_GEN_DIR}"
    bench/v1/bench.proto
    buf/validate/validate.proto
  DEPENDS
    "${BENCH_PROTO_ROOT}/bench/v1/bench.proto"
    "${REPO_PROTO_ROOT}/buf/validate/validate.proto"
  COMMENT "Generating protobuf C++ sources for benchmarks/cpp"
  VERBATIM
)

add_library(bench_cpp_protos STATIC
  "${PB_GEN_DIR}/bench/v1/bench.pb.cc"
  "${PB_GEN_DIR}/buf/validate/validate.pb.cc"
)
target_compile_options(bench_cpp_protos PRIVATE -O3 -DNDEBUG)
target_include_directories(bench_cpp_protos PUBLIC "${PB_GEN_DIR}")
target_link_libraries(bench_cpp_protos PUBLIC PkgConfig::PROTOBUF)

add_library(bench_cpp_validators STATIC
  gen/bench/v1/bench.validate.pb.cc
)
target_compile_options(bench_cpp_validators PRIVATE -O3 -DNDEBUG -Wall -Wextra -Werror)
target_include_directories(bench_cpp_validators PUBLIC "${CMAKE_CURRENT_SOURCE_DIR}/gen")
target_link_libraries(bench_cpp_validators PUBLIC bench_cpp_protos easyvalidate::runtime)

add_executable(bench_cpp src/bench_cpp.cpp)
target_compile_options(bench_cpp PRIVATE -O3 -DNDEBUG -Wall -Wextra -Werror)
target_link_libraries(bench_cpp PRIVATE bench_cpp_validators)

add_executable(bench_cpp_zero_alloc_test tests/zero_alloc_test.cpp)
target_include_directories(bench_cpp_zero_alloc_test PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}/src")
target_compile_options(bench_cpp_zero_alloc_test PRIVATE -O3 -DNDEBUG -Wall -Wextra -Werror)
target_link_libraries(bench_cpp_zero_alloc_test PRIVATE bench_cpp_validators)

enable_testing()
add_test(NAME bench_cpp_zero_alloc_test COMMAND bench_cpp_zero_alloc_test)
