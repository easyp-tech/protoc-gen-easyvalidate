/** Structural view of google.protobuf.FieldMask (zero runtime dependency on @bufbuild/protobuf). */
export interface FieldMaskLike {
  readonly paths: readonly string[];
}

/** Structural view of google.protobuf.Timestamp or Duration. */
export interface ProtoTimeLike {
  readonly seconds: bigint;
  readonly nanos: number;
}

/** Clock value accepted by ValidateOptions.now: Date, exact epoch nanoseconds bigint, or protobuf Timestamp. */
export type NowInput = Date | bigint | ProtoTimeLike;

/** Runtime options passed to validate<Msg>WithOptions(msg, opts). */
export interface ValidateOptions {
  /** Stop after the first violation (default: true). */
  readonly failFast?: boolean;
  /** Restrict validation to dot-separated field paths or a protobuf FieldMask. */
  readonly fieldMask?: readonly string[] | FieldMaskLike;
  /** Skip validation for the listed dot-separated field paths. */
  readonly skippedFields?: readonly string[];
  /** Activate contextual rules tagged with any of the listed context names. */
  readonly contexts?: readonly string[];
  /** Include rules marked shadow=true (default: false). */
  readonly includeShadow?: boolean;
  /** Pin the clock used by timestamp lt_now / gt_now / within and CEL now. */
  readonly now?: NowInput;
}

/** Normalized internal validation configuration used by ValidationState. */
export interface ResolvedConfig {
  failFast: boolean;
  includeShadow: boolean;
  hasNow: boolean;
  nowNanos: bigint;
  fieldMask: readonly string[];
  skippedFields: readonly string[];
  contexts: readonly string[];
}

const NANOS_PER_MILLISECOND = 1_000_000n;
const NANOS_PER_SECOND_OPT = 1_000_000_000n;
const EMPTY_STRINGS: readonly string[] = Object.freeze([]);

/** Converts a NowInput into exact epoch nanoseconds since 1970-01-01T00:00:00Z. */
export function nowInputToNanos(input: NowInput): bigint {
  if (typeof input === "bigint") {
    return input;
  }
  if (input instanceof Date) {
    return BigInt(input.getTime()) * NANOS_PER_MILLISECOND;
  }
  return input.seconds * NANOS_PER_SECOND_OPT + BigInt(input.nanos);
}

/** Resolves user-supplied ValidateOptions into a normalized ResolvedConfig. */
export function resolveConfig(opts?: ValidateOptions, defaultFailFast = true): ResolvedConfig {
  if (opts === undefined) {
    return {
      failFast: defaultFailFast,
      includeShadow: false,
      hasNow: false,
      nowNanos: 0n,
      fieldMask: EMPTY_STRINGS,
      skippedFields: EMPTY_STRINGS,
      contexts: EMPTY_STRINGS,
    };
  }
  let fieldMask: readonly string[] = EMPTY_STRINGS;
  if (opts.fieldMask !== undefined) {
    fieldMask = Array.isArray(opts.fieldMask)
      ? opts.fieldMask
      : (opts.fieldMask as FieldMaskLike).paths;
  }
  const hasNow = opts.now !== undefined;
  return {
    failFast: opts.failFast ?? defaultFailFast,
    includeShadow: opts.includeShadow ?? false,
    hasNow,
    nowNanos: hasNow ? nowInputToNanos(opts.now as NowInput) : 0n,
    fieldMask,
    skippedFields: opts.skippedFields ?? EMPTY_STRINGS,
    contexts: opts.contexts ?? EMPTY_STRINGS,
  };
}
