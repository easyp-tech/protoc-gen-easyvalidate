/// Generated code version produced by this release of `protoc-gen-easyvalidate`.
const int gencodeVersion = 1;

/// Oldest generated code version supported by this runtime.
const int minGencodeVersion = 1;

/// Newest generated code version supported by this runtime.
const int maxGencodeVersion = 1;

/// Verifies that generated validator code matches the supported runtime window.
void enforceGencodeVersion(int version) {
  if (version < minGencodeVersion || version > maxGencodeVersion) {
    throw StateError(
      'incompatible protoc-gen-easyvalidate gencode version $version '
      '(supported: $minGencodeVersion..$maxGencodeVersion)',
    );
  }
}
