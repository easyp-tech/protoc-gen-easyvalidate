cmake_minimum_required(VERSION 3.20)
project(easyvalidate_runtime VERSION 0.2.0 LANGUAGES CXX)

option(EASYVALIDATE_NO_RE2 "Disable RE2 dependency and use built-in Thompson NFA regex engine" OFF)
option(EASYVALIDATE_BUILD_TESTS "Build easyvalidate C++20 runtime unit tests" ON)
option(EASYVALIDATE_ENABLE_SANITIZERS "Enable ASan + UBSan on runtime tests" OFF)
option(EASYVALIDATE_NO_EXCEPTIONS "Build runtime tests with -fno-exceptions -fno-rtti" OFF)

add_library(easyvalidate_runtime INTERFACE)
add_library(easyvalidate::runtime ALIAS easyvalidate_runtime)

target_compile_features(easyvalidate_runtime INTERFACE cxx_std_20)
target_include_directories(easyvalidate_runtime INTERFACE
  $<BUILD_INTERFACE:${CMAKE_CURRENT_SOURCE_DIR}/include>
  $<INSTALL_INTERFACE:include>
)

if(EASYVALIDATE_NO_RE2)
  target_compile_definitions(easyvalidate_runtime INTERFACE EASYVALIDATE_NO_RE2)
else()
  find_package(re2 CONFIG QUIET)
  if(TARGET re2::re2)
    target_link_libraries(easyvalidate_runtime INTERFACE re2::re2)
  else()
    find_package(PkgConfig REQUIRED)
    pkg_check_modules(RE2 REQUIRED IMPORTED_TARGET re2)
    target_link_libraries(easyvalidate_runtime INTERFACE PkgConfig::RE2)
  endif()
endif()

if(EASYVALIDATE_BUILD_TESTS)
  enable_testing()

  function(easyvalidate_add_test_target name source)
    add_executable(${name} ${source})
    target_link_libraries(${name} PRIVATE easyvalidate::runtime)
    target_compile_features(${name} PRIVATE cxx_std_20)
    target_compile_options(${name} PRIVATE -Wall -Wextra -Werror)
    if(EASYVALIDATE_NO_EXCEPTIONS)
      target_compile_options(${name} PRIVATE -fno-exceptions -fno-rtti)
    endif()
    if(EASYVALIDATE_ENABLE_SANITIZERS)
      target_compile_options(${name} PRIVATE -fsanitize=address,undefined -fno-omit-frame-pointer)
      target_link_options(${name} PRIVATE -fsanitize=address,undefined)
    endif()
    add_test(NAME ${name} COMMAND ${name})
  endfunction()

  easyvalidate_add_test_target(format_vectors_test tests/format_vectors_test.cpp)
  target_compile_definitions(format_vectors_test PRIVATE
    EASYVALIDATE_FORMAT_VECTORS_PATH="${CMAKE_CURRENT_SOURCE_DIR}/../spec/format_vectors.json"
  )

  easyvalidate_add_test_target(runtime_test tests/runtime_test.cpp)
endif()
