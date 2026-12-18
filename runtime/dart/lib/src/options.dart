/// Runtime options passed to `msg.validateWithOptions(options)`.
final class ValidateOptions {
  /// Stop after the first violation (defaults to `true` when null).
  final bool? failFast;

  /// Restrict validation to dot-separated field paths (e.g. from `FieldMask.paths`).
  final List<String> fieldMask;

  /// Skip validation for the listed dot-separated field paths.
  final List<String> skippedFields;

  /// Activate contextual rules tagged with any of the listed context names.
  final List<String> contexts;

  /// Include rules marked `shadow = true` (default: `false`).
  final bool includeShadow;

  /// Pin the clock used by timestamp `lt_now` / `gt_now` / `within` and CEL `now`.
  final DateTime? now;

  /// Optional exact UTC epoch nanoseconds clock override (takes precedence over [now]).
  final BigInt? nowNanos;

  const ValidateOptions({
    this.failFast,
    this.fieldMask = const <String>[],
    this.skippedFields = const <String>[],
    this.contexts = const <String>[],
    this.includeShadow = false,
    this.now,
    this.nowNanos,
  });
}

/// Normalized internal validation configuration used by [ValidationState].
final class ResolvedConfig {
  bool failFast;
  bool includeShadow;
  bool hasNow;
  BigInt nowNanos;
  List<String> fieldMask;
  List<String> skippedFields;
  List<String> contexts;

  ResolvedConfig({
    required this.failFast,
    required this.includeShadow,
    required this.hasNow,
    required this.nowNanos,
    required this.fieldMask,
    required this.skippedFields,
    required this.contexts,
  });
}

final BigInt _nanosPerMicrosecond = BigInt.from(1000);
const List<String> _emptyStringList = <String>[];

/// Converts a [DateTime] into exact UTC epoch nanoseconds since 1970-01-01T00:00:00Z.
BigInt dateTimeToNanos(DateTime dt) =>
    BigInt.from(dt.microsecondsSinceEpoch) * _nanosPerMicrosecond;

/// Resolves user-supplied [ValidateOptions] into a normalized [ResolvedConfig].
ResolvedConfig resolveConfig(
  ValidateOptions? opts, {
  bool defaultFailFast = true,
}) {
  if (opts == null) {
    return ResolvedConfig(
      failFast: defaultFailFast,
      includeShadow: false,
      hasNow: false,
      nowNanos: BigInt.zero,
      fieldMask: _emptyStringList,
      skippedFields: _emptyStringList,
      contexts: _emptyStringList,
    );
  }
  final hasNow = opts.nowNanos != null || opts.now != null;
  final nowNanos = opts.nowNanos ??
      (opts.now != null ? dateTimeToNanos(opts.now!) : BigInt.zero);
  return ResolvedConfig(
    failFast: opts.failFast ?? defaultFailFast,
    includeShadow: opts.includeShadow,
    hasNow: hasNow,
    nowNanos: nowNanos,
    fieldMask: opts.fieldMask,
    skippedFields: opts.skippedFields,
    contexts: opts.contexts,
  );
}
