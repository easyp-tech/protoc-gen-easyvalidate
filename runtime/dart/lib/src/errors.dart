import 'dart:convert';

import 'package:fixnum/fixnum.dart';

/// Identifies which subscript arm is active on a [FieldPathElement].
enum SubscriptKind {
  none,
  listIndex,
  boolKey,
  intKey,
  uintKey,
  stringKey,
}

/// Represents one segment of a protobuf field path on a [Violation].
final class FieldPathElement {
  final int fieldNumber;
  final String fieldName;
  final int fieldType;
  final int keyType;
  final int valueType;
  final SubscriptKind subscript;
  final int index;
  final bool boolKey;
  final Int64 intKey;
  final Int64 uintKey;
  final String stringKey;

  const FieldPathElement({
    required this.fieldNumber,
    required this.fieldName,
    required this.fieldType,
    this.keyType = 0,
    this.valueType = 0,
    this.subscript = SubscriptKind.none,
    this.index = 0,
    this.boolKey = false,
    this.intKey = Int64.ZERO,
    this.uintKey = Int64.ZERO,
    this.stringKey = '',
  });
}

/// Flat violation detail mirroring `google.rpc.BadRequest.FieldViolation`.
final class FieldViolationDetail {
  final String field;
  final String description;
  final String reason;

  const FieldViolationDetail({
    required this.field,
    required this.description,
    required this.reason,
  });
}

/// Formats [FieldPathElement] segments into canonical protovalidate dot/bracket notation.
String formatFieldPath(List<FieldPathElement> elements) {
  if (elements.isEmpty) {
    return '';
  }
  final buf = StringBuffer();
  for (var i = 0; i < elements.length; i++) {
    final elem = elements[i];
    if (i > 0) {
      buf.write('.');
    }
    buf.write(elem.fieldName);
    switch (elem.subscript) {
      case SubscriptKind.none:
        break;
      case SubscriptKind.listIndex:
        buf
          ..write('[')
          ..write(elem.index)
          ..write(']');
      case SubscriptKind.boolKey:
        buf.write(elem.boolKey ? '[true]' : '[false]');
      case SubscriptKind.intKey:
        buf
          ..write('[')
          ..write(elem.intKey.toString())
          ..write(']');
      case SubscriptKind.uintKey:
        buf
          ..write('[')
          ..write(elem.uintKey.toStringUnsigned())
          ..write(']');
      case SubscriptKind.stringKey:
        buf
          ..write('[')
          ..write(jsonEncode(elem.stringKey))
          ..write(']');
    }
  }
  return buf.toString();
}

/// Single constraint violation carrying both protovalidate [ruleId] and machine [code].
final class Violation {
  final List<FieldPathElement> fieldPath;
  final String rulePath;
  final String ruleId;
  final String code;
  final String message;
  final bool forKey;
  final bool shadow;

  const Violation({
    required this.fieldPath,
    required this.rulePath,
    required this.ruleId,
    required this.code,
    required this.message,
    required this.forKey,
    required this.shadow,
  });

  /// Returns the formatted field path (empty string for message-level violations).
  String fieldPathString() => formatFieldPath(fieldPath);

  @override
  String toString() {
    final fp = fieldPathString();
    if (fp.isEmpty) {
      return code.isNotEmpty ? '[$code] $message' : message;
    }
    return code.isNotEmpty ? '$fp [$code]: $message' : '$fp: $message';
  }
}

/// Reports a runtime evaluation error (e.g. non-UTF-8 bytes matched against a UTF-8 regex).
final class ValidationRuntimeError implements Exception {
  final String detail;

  const ValidationRuntimeError(this.detail);

  String get message => 'validation runtime error: $detail';

  @override
  String toString() => message;
}

/// Aggregates one or more constraint violations returned by generated validators.
final class ValidationError implements Exception {
  final List<Violation> violations;

  const ValidationError(this.violations);

  /// Reports whether any violation carries the given machine-readable [code].
  bool hasCode(String code) {
    for (var i = 0; i < violations.length; i++) {
      if (violations[i].code == code) {
        return true;
      }
    }
    return false;
  }

  /// Reports whether any violation carries the given protovalidate [ruleId].
  bool hasRuleId(String ruleId) {
    for (var i = 0; i < violations.length; i++) {
      if (violations[i].ruleId == ruleId) {
        return true;
      }
    }
    return false;
  }

  /// Returns all violation codes in order.
  List<String> codes() {
    final out = <String>[];
    for (var i = 0; i < violations.length; i++) {
      out.add(violations[i].code);
    }
    return out;
  }

  /// Converts violations into a flat list suitable for BadRequest or JSON payloads.
  List<FieldViolationDetail> fieldViolations() {
    final out = <FieldViolationDetail>[];
    for (var i = 0; i < violations.length; i++) {
      final v = violations[i];
      out.add(
        FieldViolationDetail(
          field: v.fieldPathString(),
          description: v.message,
          reason: v.code,
        ),
      );
    }
    return out;
  }

  String get message => _formatValidationErrorMessage(violations);

  @override
  String toString() => message;
}

String _formatValidationErrorMessage(List<Violation> violations) {
  if (violations.isEmpty) {
    return 'validation error';
  }
  if (violations.length == 1) {
    return 'validation error: ${violations[0]}';
  }
  final buf = StringBuffer('validation error:');
  for (var i = 0; i < violations.length; i++) {
    buf
      ..write('\n - ')
      ..write(violations[i]);
  }
  return buf.toString();
}
