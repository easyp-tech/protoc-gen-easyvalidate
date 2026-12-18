/** Generated code version produced by this release of protoc-gen-easyvalidate. */
export const GENCODE_VERSION = 1 as const;

/** Oldest generated code version supported by this runtime. */
export const MIN_GENCODE_VERSION = 1 as const;

/** Newest generated code version supported by this runtime. */
export const MAX_GENCODE_VERSION = 1 as const;

/** Verifies at load time that generated validators match the runtime version window. */
export function enforceGencodeVersion(version: number): void {
  if (version < MIN_GENCODE_VERSION || version > MAX_GENCODE_VERSION) {
    throw new Error(
      `incompatible protoc-gen-easyvalidate gencode version ${version} (supported: ${MIN_GENCODE_VERSION}..${MAX_GENCODE_VERSION})`,
    );
  }
}
