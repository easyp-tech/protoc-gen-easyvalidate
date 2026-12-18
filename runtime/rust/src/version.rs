/// Current generated-code ABI version emitted by `protoc-gen-easyvalidate`.
pub const GENCODE_VERSION: u32 = 1;

/// Minimum generated-code ABI version supported by this runtime.
pub const MIN_GENCODE_VERSION: u32 = 1;

/// Maximum generated-code ABI version supported by this runtime.
pub const MAX_GENCODE_VERSION: u32 = 1;

/// Compile-time guard verifying that generated validator code is compatible with
/// this runtime version.
#[inline(always)]
pub const fn enforce_gencode_version(version: u32) {
    assert!(
        version >= MIN_GENCODE_VERSION && version <= MAX_GENCODE_VERSION,
        "easyvalidate-runtime gencode version mismatch; regenerate protobuf validators"
    );
}
