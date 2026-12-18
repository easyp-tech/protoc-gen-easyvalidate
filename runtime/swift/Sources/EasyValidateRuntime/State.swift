import Foundation

private struct EVSkipScope: Sendable {
    var depth: Int
    var fields: [String]
}

/// Stack-friendly mutable validation cursor shared across nested message calls so
/// valid messages with nesting depth <= 8 incur zero heap allocations for path tracking.
public struct ValidationState: Sendable {
    public var options: ValidateOptions
    private var nowCached: EVTimestamp?

    // Inline 8-slot field path stack (overflows to `pathOverflow` only past depth 8).
    private var p0: FieldPathElement?
    private var p1: FieldPathElement?
    private var p2: FieldPathElement?
    private var p3: FieldPathElement?
    private var p4: FieldPathElement?
    private var p5: FieldPathElement?
    private var p6: FieldPathElement?
    private var p7: FieldPathElement?
    private var pathOverflow: [FieldPathElement] = []
    private var pathLen: Int = 0

    // Inline 4-slot static skip scope stack.
    private var s0: EVSkipScope?
    private var s1: EVSkipScope?
    private var s2: EVSkipScope?
    private var s3: EVSkipScope?
    private var skipOverflow: [EVSkipScope] = []
    private var skipLen: Int = 0

    private var violations: [Violation] = []
    private var runtimeErr: ValidationRuntimeError?

    public init(options: ValidateOptions = ValidateOptions()) {
        self.options = options
        self.nowCached = options.now
    }

    /// Returns a consistent UTC timestamp for the duration of a single validation call.
    public mutating func now() -> EVTimestamp {
        if let cached = nowCached {
            return cached
        }
        let current = EVTimestamp.now()
        nowCached = current
        return current
    }

    /// Pushes a field path segment onto the inline stack buffer.
    public mutating func pushField(
        number: Int32,
        name: String,
        type: Int32,
        keyType: Int32 = 0,
        valueType: Int32 = 0
    ) {
        let elem = FieldPathElement(
            fieldNumber: number,
            fieldName: name,
            fieldType: type,
            keyType: keyType,
            valueType: valueType,
            subscriptValue: .none
        )
        switch pathLen {
        case 0: p0 = elem
        case 1: p1 = elem
        case 2: p2 = elem
        case 3: p3 = elem
        case 4: p4 = elem
        case 5: p5 = elem
        case 6: p6 = elem
        case 7: p7 = elem
        default: pathOverflow.append(elem)
        }
        pathLen += 1
    }

    /// Updates the topmost path segment subscript in-place.
    @inline(__always)
    private mutating func setTopSubscript(_ sub: FieldPathSubscript) {
        guard pathLen > 0 else { return }
        let top = pathLen - 1
        switch top {
        case 0: p0?.subscriptValue = sub
        case 1: p1?.subscriptValue = sub
        case 2: p2?.subscriptValue = sub
        case 3: p3?.subscriptValue = sub
        case 4: p4?.subscriptValue = sub
        case 5: p5?.subscriptValue = sub
        case 6: p6?.subscriptValue = sub
        case 7: p7?.subscriptValue = sub
        default: pathOverflow[top - 8].subscriptValue = sub
        }
    }

    public mutating func setTopIndex(_ index: UInt64) {
        setTopSubscript(.index(index))
    }

    public mutating func setTopStringKey(_ key: String) {
        setTopSubscript(.stringKey(key))
    }

    public mutating func setTopIntKey(_ key: Int64) {
        setTopSubscript(.intKey(key))
    }

    public mutating func setTopUintKey(_ key: UInt64) {
        setTopSubscript(.uintKey(key))
    }

    public mutating func setTopBoolKey(_ key: Bool) {
        setTopSubscript(.boolKey(key))
    }

    public mutating func clearTopSubscript() {
        setTopSubscript(.none)
    }

    /// Pops the topmost field path segment.
    public mutating func popField() {
        guard pathLen > 0 else { return }
        pathLen -= 1
        switch pathLen {
        case 0: p0 = nil
        case 1: p1 = nil
        case 2: p2 = nil
        case 3: p3 = nil
        case 4: p4 = nil
        case 5: p5 = nil
        case 6: p6 = nil
        case 7: p7 = nil
        default: _ = pathOverflow.popLast()
        }
    }

    /// Reports whether fail-fast or a runtime evaluation error requires immediate exit.
    @inline(__always)
    public var shouldStop: Bool {
        runtimeErr != nil || (options.failFast && !violations.isEmpty)
    }

    /// Records a runtime evaluation error and halts validation.
    @discardableResult
    public mutating func setRuntimeError(_ message: String) -> Bool {
        if runtimeErr == nil {
            runtimeErr = ValidationRuntimeError(message)
        }
        return true
    }

    /// Records a constraint violation (snapshotting `fieldPath` only on failure)
    /// and returns `true` if fail-fast demands an immediate return.
    @discardableResult
    public mutating func addViolation(
        ruleID: String,
        rulePath: String,
        code: String,
        message: String,
        forKey: Bool,
        shadow: Bool
    ) -> Bool {
        var fp: [FieldPathElement] = []
        if pathLen > 0 {
            fp.reserveCapacity(pathLen)
            for idx in 0..<pathLen {
                if let elem = pathElemAt(idx) {
                    fp.append(elem)
                }
            }
        }
        violations.append(
            Violation(
                fieldPath: fp,
                rulePath: rulePath,
                ruleID: ruleID,
                code: code,
                message: message,
                forKey: forKey,
                shadow: shadow
            )
        )
        return options.failFast
    }

    /// Throws `ValidationRuntimeError` or `ValidationError` if any error was recorded.
    public func throwIfError() throws {
        if let err = runtimeErr {
            throw err
        }
        if !violations.isEmpty {
            throw ValidationError(violations: violations)
        }
    }

    /// Returns the recorded error, or `nil` if validation succeeded.
    public var error: (any Error)? {
        if let err = runtimeErr {
            return err
        }
        if !violations.isEmpty {
            return ValidationError(violations: violations)
        }
        return nil
    }

    /// Checks `fieldMask`, `skippedFields`, and scoped static skips against
    /// the current path + `fieldName` without allocating concatenated path strings.
    public func shouldSkipField(_ fieldName: String) -> Bool {
        if !options.skippedFields.isEmpty {
            for skip in options.skippedFields {
                if pathMatchesRelative(startDepth: 0, fieldName: fieldName, target: skip) {
                    return true
                }
            }
        }
        if skipLen > 0 {
            for idx in 0..<skipLen {
                guard let scope = skipScopeAt(idx), pathLen >= scope.depth else {
                    continue
                }
                for skip in scope.fields {
                    if pathMatchesRelative(startDepth: scope.depth, fieldName: fieldName, target: skip) {
                        return true
                    }
                }
            }
        }
        if !options.fieldMask.isEmpty {
            for mask in options.fieldMask {
                if pathIntersectsMask(fieldName: fieldName, mask: mask) {
                    return false
                }
            }
            return true
        }
        return false
    }

    /// Pushes a static list of relative field paths to skip inside the current nested field scope.
    public mutating func pushSkips(_ fields: [String]) {
        guard !fields.isEmpty else { return }
        let scope = EVSkipScope(depth: pathLen, fields: fields)
        switch skipLen {
        case 0: s0 = scope
        case 1: s1 = scope
        case 2: s2 = scope
        case 3: s3 = scope
        default: skipOverflow.append(scope)
        }
        skipLen += 1
    }

    /// Pops the most recently pushed static skip scope.
    public mutating func popSkips() {
        guard skipLen > 0 else { return }
        skipLen -= 1
        switch skipLen {
        case 0: s0 = nil
        case 1: s1 = nil
        case 2: s2 = nil
        case 3: s3 = nil
        default: _ = skipOverflow.popLast()
        }
    }

    private func pathElemAt(_ idx: Int) -> FieldPathElement? {
        switch idx {
        case 0: return p0
        case 1: return p1
        case 2: return p2
        case 3: return p3
        case 4: return p4
        case 5: return p5
        case 6: return p6
        case 7: return p7
        default:
            let off = idx - 8
            return off >= 0 && off < pathOverflow.count ? pathOverflow[off] : nil
        }
    }

    private func skipScopeAt(_ idx: Int) -> EVSkipScope? {
        switch idx {
        case 0: return s0
        case 1: return s1
        case 2: return s2
        case 3: return s3
        default:
            let off = idx - 4
            return off >= 0 && off < skipOverflow.count ? skipOverflow[off] : nil
        }
    }

    private func pathMatchesRelative(startDepth: Int, fieldName: String, target: String) -> Bool {
        let targetUTF8 = target.utf8
        var cursor = targetUTF8.startIndex
        let end = targetUTF8.endIndex

        for idx in startDepth..<pathLen {
            guard let seg = pathElemAt(idx)?.fieldName else {
                return false
            }
            guard let afterSeg = evConsumeUTF8Prefix(targetUTF8, from: cursor, end: end, prefix: seg.utf8) else {
                return false
            }
            if afterSeg == end {
                return true
            }
            if targetUTF8[afterSeg] != 0x2E { // '.'
                return false
            }
            cursor = targetUTF8.index(after: afterSeg)
        }

        let fieldUTF8 = fieldName.utf8
        guard let afterField = evConsumeUTF8Prefix(targetUTF8, from: cursor, end: end, prefix: fieldUTF8) else {
            return false
        }
        return afterField == end
    }

    private func pathIntersectsMask(fieldName: String, mask: String) -> Bool {
        let maskUTF8 = mask.utf8
        var cursor = maskUTF8.startIndex
        let end = maskUTF8.endIndex

        for idx in 0..<pathLen {
            guard let seg = pathElemAt(idx)?.fieldName else {
                return false
            }
            guard let afterSeg = evConsumeUTF8Prefix(maskUTF8, from: cursor, end: end, prefix: seg.utf8) else {
                return false
            }
            if afterSeg == end {
                return true
            }
            if maskUTF8[afterSeg] != 0x2E { // '.'
                return false
            }
            cursor = maskUTF8.index(after: afterSeg)
        }

        guard let afterField = evConsumeUTF8Prefix(maskUTF8, from: cursor, end: end, prefix: fieldName.utf8) else {
            return false
        }
        return afterField == end || maskUTF8[afterField] == 0x2E // '.'
    }
}

@inline(__always)
private func evConsumeUTF8Prefix(
    _ haystack: String.UTF8View,
    from start: String.UTF8View.Index,
    end: String.UTF8View.Index,
    prefix: String.UTF8View
) -> String.UTF8View.Index? {
    var hIdx = start
    var pIdx = prefix.startIndex
    let pEnd = prefix.endIndex
    while pIdx < pEnd {
        if hIdx == end || haystack[hIdx] != prefix[pIdx] {
            return nil
        }
        hIdx = haystack.index(after: hIdx)
        pIdx = prefix.index(after: pIdx)
    }
    return hIdx
}

/// Maps active contexts (or message defaults when active is empty) onto a 64-bit bitmask
/// corresponding to the message's sorted context names.
public func resolveContextMask(active: [String], defaults: [String]?, known: [String]) -> UInt64 {
    let src: [String]
    if !active.isEmpty {
        src = active
    } else if let defs = defaults, !defs.isEmpty {
        src = defs
    } else {
        return 0
    }
    guard !known.isEmpty else { return 0 }
    var mask: UInt64 = 0
    for name in src {
        for (idx, item) in known.enumerated() where idx < 64 {
            if item == name {
                mask |= UInt64(1) << UInt64(idx)
                break
            }
        }
    }
    return mask
}

/// Evaluates include/skip context bitmasks without allocations.
@inline(__always)
public func contextAllows(activeMask: UInt64, requiredMask: UInt64, skipMask: UInt64) -> Bool {
    if skipMask != 0 && (activeMask & skipMask) != 0 {
        return false
    }
    if requiredMask != 0 && (activeMask & requiredMask) == 0 {
        return false
    }
    return true
}
