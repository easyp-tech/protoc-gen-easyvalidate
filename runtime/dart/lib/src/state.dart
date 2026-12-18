import 'package:fixnum/fixnum.dart';

import 'errors.dart';
import 'options.dart';

final class _MutablePathElem {
  int fieldNumber;
  String fieldName;
  int fieldType;
  int keyType;
  int valueType;
  SubscriptKind subscript;
  int index;
  bool boolKey;
  Int64 intKey;
  Int64 uintKey;
  String stringKey;

  _MutablePathElem({
    required this.fieldNumber,
    required this.fieldName,
    required this.fieldType,
    required this.keyType,
    required this.valueType,
  })  : subscript = SubscriptKind.none,
        index = 0,
        boolKey = false,
        intKey = Int64.ZERO,
        uintKey = Int64.ZERO,
        stringKey = '';
}

final class _SkipScope {
  int depth;
  List<String> fields;

  _SkipScope(this.depth, this.fields);
}

/// Mutable validation cursor shared across nested message calls.
final class ValidationState {
  final ResolvedConfig cfg;
  bool _nowLoaded;
  BigInt _nowCached;
  final List<_MutablePathElem> _pathStack = <_MutablePathElem>[];
  int _pathLen = 0;
  final List<_SkipScope> _skipStack = <_SkipScope>[];
  int _skipLen = 0;
  List<Violation>? _violations;
  ValidationRuntimeError? _runtimeErr;

  ValidationState(this.cfg)
      : _nowLoaded = cfg.hasNow,
        _nowCached = cfg.nowNanos;

  /// Creates a new [ValidationState] from optional [ValidateOptions].
  factory ValidationState.fromOptions(
    ValidateOptions? opts, {
    bool defaultFailFast = true,
  }) =>
      ValidationState(resolveConfig(opts, defaultFailFast: defaultFailFast));

  /// Returns a consistent UTC epoch nanosecond timestamp for this validation call.
  BigInt nowNanos() {
    if (!_nowLoaded) {
      _nowCached = dateTimeToNanos(DateTime.now().toUtc());
      _nowLoaded = true;
    }
    return _nowCached;
  }

  /// Pushes a field segment onto the reusable path stack.
  void pushField(
    int fieldNumber,
    String fieldName,
    int fieldType, [
    int keyType = 0,
    int valueType = 0,
  ]) {
    final idx = _pathLen;
    if (idx < _pathStack.length) {
      final slot = _pathStack[idx];
      slot.fieldNumber = fieldNumber;
      slot.fieldName = fieldName;
      slot.fieldType = fieldType;
      slot.keyType = keyType;
      slot.valueType = valueType;
      slot.subscript = SubscriptKind.none;
      slot.index = 0;
      slot.boolKey = false;
      slot.intKey = Int64.ZERO;
      slot.uintKey = Int64.ZERO;
      slot.stringKey = '';
    } else {
      _pathStack.add(
        _MutablePathElem(
          fieldNumber: fieldNumber,
          fieldName: fieldName,
          fieldType: fieldType,
          keyType: keyType,
          valueType: valueType,
        ),
      );
    }
    _pathLen = idx + 1;
  }

  /// Updates the topmost path segment subscript to a repeated index in-place.
  void setTopIndex(int index) {
    final elem = _pathStack[_pathLen - 1];
    elem.subscript = SubscriptKind.listIndex;
    elem.index = index;
  }

  /// Updates the topmost path segment subscript to a string map key in-place.
  void setTopStringKey(String key) {
    final elem = _pathStack[_pathLen - 1];
    elem.subscript = SubscriptKind.stringKey;
    elem.stringKey = key;
  }

  /// Updates the topmost path segment subscript to a signed int64 map key in-place.
  void setTopIntKey(Int64 key) {
    final elem = _pathStack[_pathLen - 1];
    elem.subscript = SubscriptKind.intKey;
    elem.intKey = key;
  }

  /// Updates the topmost path segment subscript to an unsigned uint64 map key in-place.
  void setTopUintKey(Int64 key) {
    final elem = _pathStack[_pathLen - 1];
    elem.subscript = SubscriptKind.uintKey;
    elem.uintKey = key;
  }

  /// Updates the topmost path segment subscript to a boolean map key in-place.
  void setTopBoolKey(bool key) {
    final elem = _pathStack[_pathLen - 1];
    elem.subscript = SubscriptKind.boolKey;
    elem.boolKey = key;
  }

  /// Clears any subscript on the topmost path segment.
  void clearTopSubscript() {
    final elem = _pathStack[_pathLen - 1];
    elem.subscript = SubscriptKind.none;
  }

  /// Pops the topmost field path segment.
  void popField() {
    if (_pathLen > 0) {
      _pathLen--;
    }
  }

  /// Reports whether fail-fast or a runtime error requires immediate exit.
  bool stop() =>
      _runtimeErr != null ||
      (cfg.failFast && _violations != null && _violations!.isNotEmpty);

  /// Records a runtime evaluation error and halts validation.
  bool setRuntimeError(String message) {
    _runtimeErr ??= ValidationRuntimeError(message);
    return true;
  }

  /// Records a violation (snapshotting field path only on failure) and returns
  /// `true` if fail-fast demands immediate exit.
  bool addViolation(
    String ruleId,
    String rulePath,
    String code,
    String message,
    bool forKey,
    bool shadow,
  ) {
    final List<FieldPathElement> fieldPath;
    if (_pathLen == 0) {
      fieldPath = const <FieldPathElement>[];
    } else {
      fieldPath = List<FieldPathElement>.generate(
        _pathLen,
        (i) => _snapshotPathElem(_pathStack[i]),
        growable: false,
      );
    }
    final violation = Violation(
      fieldPath: fieldPath,
      rulePath: rulePath,
      ruleId: ruleId,
      code: code,
      message: message,
      forKey: forKey,
      shadow: shadow,
    );
    final list = _violations;
    if (list == null) {
      _violations = <Violation>[violation];
    } else {
      list.add(violation);
    }
    return cfg.failFast;
  }

  /// Returns the recorded exception, or `null` if validation succeeded.
  Exception? error() {
    if (_runtimeErr != null) {
      return _runtimeErr;
    }
    final list = _violations;
    if (list == null || list.isEmpty) {
      return null;
    }
    return ValidationError(List<Violation>.unmodifiable(list));
  }

  /// Throws [ValidationRuntimeError] or [ValidationError] if any error was recorded.
  void throwIfError() {
    final err = error();
    if (err != null) {
      throw err;
    }
  }

  /// Checks `fieldMask`, `skippedFields`, and scoped static skips without allocating path strings.
  bool shouldSkipField(String fieldName) {
    if (_matchesConfiguredSkip(fieldName) || _matchesScopedSkip(fieldName)) {
      return true;
    }
    return cfg.fieldMask.isNotEmpty && !_matchesAnyFieldMask(fieldName);
  }

  /// Pushes a scoped list of relative field paths to skip inside the current nested field.
  void pushSkips(List<String> fields) {
    if (fields.isEmpty) {
      return;
    }
    final idx = _skipLen;
    if (idx < _skipStack.length) {
      final scope = _skipStack[idx];
      scope.depth = _pathLen;
      scope.fields = fields;
    } else {
      _skipStack.add(_SkipScope(_pathLen, fields));
    }
    _skipLen = idx + 1;
  }

  /// Pops the most recently pushed static skip scope.
  void popSkips() {
    if (_skipLen > 0) {
      _skipLen--;
    }
  }

  bool _matchesConfiguredSkip(String fieldName) {
    final skips = cfg.skippedFields;
    for (var i = 0; i < skips.length; i++) {
      if (_pathMatchesRelative(0, fieldName, skips[i])) {
        return true;
      }
    }
    return false;
  }

  bool _matchesScopedSkip(String fieldName) {
    for (var i = 0; i < _skipLen; i++) {
      final scope = _skipStack[i];
      if (_pathLen < scope.depth) {
        continue;
      }
      final fields = scope.fields;
      for (var j = 0; j < fields.length; j++) {
        if (_pathMatchesRelative(scope.depth, fieldName, fields[j])) {
          return true;
        }
      }
    }
    return false;
  }

  bool _matchesAnyFieldMask(String fieldName) {
    final masks = cfg.fieldMask;
    for (var i = 0; i < masks.length; i++) {
      if (_pathIntersectsMask(fieldName, masks[i])) {
        return true;
      }
    }
    return false;
  }

  bool _pathMatchesRelative(int startDepth, String fieldName, String target) {
    var offset = 0;
    final targetLen = target.length;
    for (var idx = startDepth; idx < _pathLen; idx++) {
      final seg = _pathStack[idx].fieldName;
      if (!target.startsWith(seg, offset)) {
        return false;
      }
      offset += seg.length;
      if (offset == targetLen) {
        return true;
      }
      if (target.codeUnitAt(offset) != 0x2e /* '.' */) {
        return false;
      }
      offset++;
    }
    return targetLen - offset == fieldName.length &&
        target.startsWith(fieldName, offset);
  }

  bool _pathIntersectsMask(String fieldName, String mask) {
    var offset = 0;
    final maskLen = mask.length;
    for (var idx = 0; idx < _pathLen; idx++) {
      final seg = _pathStack[idx].fieldName;
      if (!mask.startsWith(seg, offset)) {
        return false;
      }
      offset += seg.length;
      if (offset == maskLen) {
        return true;
      }
      if (mask.codeUnitAt(offset) != 0x2e /* '.' */) {
        return false;
      }
      offset++;
    }
    if (!mask.startsWith(fieldName, offset)) {
      return false;
    }
    offset += fieldName.length;
    return offset == maskLen || mask.codeUnitAt(offset) == 0x2e /* '.' */;
  }
}

FieldPathElement _snapshotPathElem(_MutablePathElem src) => FieldPathElement(
      fieldNumber: src.fieldNumber,
      fieldName: src.fieldName,
      fieldType: src.fieldType,
      keyType: src.keyType,
      valueType: src.valueType,
      subscript: src.subscript,
      index: src.index,
      boolKey: src.boolKey,
      intKey: src.intKey,
      uintKey: src.uintKey,
      stringKey: src.stringKey,
    );

/// Maps active contexts (or message defaults when active is empty) onto a 64-bit [Int64] bitmask.
Int64 resolveContextMask(
  List<String> active,
  List<String>? defaults,
  List<String> known,
) {
  final src = active.isNotEmpty ? active : (defaults ?? active);
  if (src.isEmpty || known.isEmpty) {
    return Int64.ZERO;
  }
  var mask = Int64.ZERO;
  for (var i = 0; i < src.length; i++) {
    final name = src[i];
    for (var idx = 0; idx < known.length; idx++) {
      if (known[idx] == name) {
        mask |= Int64.ONE << idx;
        break;
      }
    }
  }
  return mask;
}

/// Evaluates include/skip context bitmasks with exact 64-bit precision across VM, Web, and Wasm.
bool contextAllows(Int64 activeMask, Int64 requiredMask, Int64 skipMask) {
  if (!skipMask.isZero && !(activeMask & skipMask).isZero) {
    return false;
  }
  if (!requiredMask.isZero && (activeMask & requiredMask).isZero) {
    return false;
  }
  return true;
}
