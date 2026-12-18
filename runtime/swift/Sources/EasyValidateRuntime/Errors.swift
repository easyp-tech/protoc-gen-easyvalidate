import Foundation

/// Identifies which subscript arm is active on a `FieldPathElement`.
public enum FieldPathSubscript: Equatable, Hashable, Sendable {
    case none
    case index(UInt64)
    case boolKey(Bool)
    case intKey(Int64)
    case uintKey(UInt64)
    case stringKey(String)
}

/// Represents one segment of a protobuf field path on a `Violation`.
public struct FieldPathElement: Equatable, Hashable, Sendable {
    public let fieldNumber: Int32
    public let fieldName: String
    public let fieldType: Int32
    public let keyType: Int32
    public let valueType: Int32
    public var subscriptValue: FieldPathSubscript

    public init(
        fieldNumber: Int32,
        fieldName: String,
        fieldType: Int32,
        keyType: Int32 = 0,
        valueType: Int32 = 0,
        subscriptValue: FieldPathSubscript = .none
    ) {
        self.fieldNumber = fieldNumber
        self.fieldName = fieldName
        self.fieldType = fieldType
        self.keyType = keyType
        self.valueType = valueType
        self.subscriptValue = subscriptValue
    }
}

/// Flat violation detail mirroring `google.rpc.BadRequest.FieldViolation`.
public struct FieldViolationDetail: Equatable, Hashable, Sendable {
    public let field: String
    public let description: String
    public let reason: String

    public init(field: String, description: String, reason: String) {
        self.field = field
        self.description = description
        self.reason = reason
    }
}

/// Formats `FieldPathElement` segments into canonical protovalidate dot/bracket notation
/// (e.g. `items[0].tags["env"]`).
public func formatFieldPath(_ elements: [FieldPathElement]) -> String {
    guard !elements.isEmpty else {
        return ""
    }
    var out = ""
    for (idx, elem) in elements.enumerated() {
        if idx > 0 {
            out.append(".")
        }
        out.append(elem.fieldName)
        switch elem.subscriptValue {
        case .none:
            break
        case .index(let i):
            out.append("[\(i)]")
        case .boolKey(let b):
            out.append(b ? "[true]" : "[false]")
        case .intKey(let i):
            out.append("[\(i)]")
        case .uintKey(let u):
            out.append("[\(u)]")
        case .stringKey(let s):
            out.append("[")
            out.append(evQuoteStringKey(s))
            out.append("]")
        }
    }
    return out
}

private func evQuoteStringKey(_ value: String) -> String {
    var out = "\""
    for scalar in value.unicodeScalars {
        switch scalar.value {
        case 0x22: // '"'
            out.append("\\\"")
        case 0x5C: // '\\'
            out.append("\\\\")
        case 0x0A: // '\n'
            out.append("\\n")
        case 0x0D: // '\r'
            out.append("\\r")
        case 0x09: // '\t'
            out.append("\\t")
        case 0x00..<0x20, 0x7F:
            let hex = String(scalar.value, radix: 16, uppercase: false)
            if hex.count < 2 {
                out.append("\\x0\(hex)")
            } else {
                out.append("\\x\(hex)")
            }
        default:
            out.unicodeScalars.append(scalar)
        }
    }
    out.append("\"")
    return out
}

/// Represents a single constraint failure, carrying both the protovalidate-compatible
/// `ruleID` and the unique machine-readable `code`.
public struct Violation: Error, Equatable, Hashable, Sendable, CustomStringConvertible, LocalizedError {
    public let fieldPath: [FieldPathElement]
    public let rulePath: String
    public let ruleID: String
    public let code: String
    public let message: String
    public let forKey: Bool
    public let shadow: Bool

    public init(
        fieldPath: [FieldPathElement],
        rulePath: String,
        ruleID: String,
        code: String,
        message: String,
        forKey: Bool,
        shadow: Bool
    ) {
        self.fieldPath = fieldPath
        self.rulePath = rulePath
        self.ruleID = ruleID
        self.code = code
        self.message = message
        self.forKey = forKey
        self.shadow = shadow
    }

    /// Returns the formatted field path (empty string for message-level violations).
    public var fieldPathString: String {
        formatFieldPath(fieldPath)
    }

    public var description: String {
        let fp = fieldPathString
        if fp.isEmpty {
            return code.isEmpty ? message : "[\(code)] \(message)"
        }
        return code.isEmpty ? "\(fp): \(message)" : "\(fp) [\(code)]: \(message)"
    }

    public var errorDescription: String? { description }
}

/// Reports a runtime evaluation error (such as applying a UTF-8 regex to non-UTF-8 bytes
/// or division by zero in a CEL expression), distinct from constraint `ValidationError`.
public struct ValidationRuntimeError: Error, Equatable, Hashable, Sendable, CustomStringConvertible, LocalizedError {
    public let message: String

    public init(_ message: String) {
        self.message = message
    }

    public var description: String {
        "validation runtime error: \(message)"
    }

    public var errorDescription: String? { description }
}

/// Aggregates one or more constraint violations thrown by `validate()` / `validateAll()`.
public struct ValidationError: Error, Equatable, Hashable, Sendable, CustomStringConvertible, LocalizedError {
    public let violations: [Violation]

    public init(violations: [Violation]) {
        self.violations = violations
    }

    /// Reports whether any violation carries the given machine-readable `code`.
    public func hasCode(_ code: String) -> Bool {
        violations.contains { $0.code == code }
    }

    /// Reports whether any violation carries the given protovalidate `ruleID`.
    public func hasRuleID(_ ruleID: String) -> Bool {
        violations.contains { $0.ruleID == ruleID }
    }

    /// Returns all violation `code` values in order.
    public var codes: [String] {
        violations.map(\.code)
    }

    /// Converts all violations into a flat list suitable for `google.rpc.BadRequest` or JSON payloads.
    public var fieldViolations: [FieldViolationDetail] {
        violations.map {
            FieldViolationDetail(
                field: $0.fieldPathString,
                description: $0.message,
                reason: $0.code
            )
        }
    }

    public var description: String {
        if violations.isEmpty {
            return "validation error"
        }
        if violations.count == 1 {
            return "validation error: \(violations[0].description)"
        }
        var out = "validation error:"
        for v in violations {
            out.append("\n - \(v.description)")
        }
        return out
    }

    public var errorDescription: String? { description }
}
