package tech.easyp.validate.runtime;

/**
 * Compatibility guard between generated JVM validator code and the runtime library.
 */
public final class GencodeVersion {
    /** Current generated code format version emitted by protoc-gen-easyvalidate. */
    public static final int GENCODE_VERSION = 1;
    /** Oldest generated code version supported by this runtime. */
    public static final int MIN_GENCODE_VERSION = 1;
    /** Newest generated code version supported by this runtime. */
    public static final int MAX_GENCODE_VERSION = 1;

    private GencodeVersion() {}

    /**
     * Verifies that generated validator code is compatible with this runtime version.
     *
     * @param version generated code version constant passed from generated validators
     * @throws IllegalStateException if {@code version} is outside the supported range
     */
    public static void checkVersion(int version) {
        if (version < MIN_GENCODE_VERSION || version > MAX_GENCODE_VERSION) {
            throw new IllegalStateException(
                    "easyvalidate gencode version "
                            + version
                            + " is incompatible with runtime versions ["
                            + MIN_GENCODE_VERSION
                            + ", "
                            + MAX_GENCODE_VERSION
                            + "]");
        }
    }
}
