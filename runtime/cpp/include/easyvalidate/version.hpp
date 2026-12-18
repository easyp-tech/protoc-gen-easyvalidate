#ifndef EASYVALIDATE_VERSION_HPP_
#define EASYVALIDATE_VERSION_HPP_

#include <cstdint>

namespace easyvalidate {

// Canonical gencode/runtime ABI version constants.
inline constexpr std::uint32_t kGencodeVersion = 1;
inline constexpr std::uint32_t kMinGencodeVersion = 1;
inline constexpr std::uint32_t kMaxGencodeVersion = 1;

// Compile-time guard instantiated by generated validators to ensure ABI compatibility.
template <std::uint32_t Version>
struct EnforceGencodeVersion {
  static_assert(Version >= kMinGencodeVersion && Version <= kMaxGencodeVersion,
                "generated easyvalidate C++ code version is incompatible with easyvalidate::runtime");
  static constexpr bool kOk = true;
};

}  // namespace easyvalidate

#endif  // EASYVALIDATE_VERSION_HPP_
