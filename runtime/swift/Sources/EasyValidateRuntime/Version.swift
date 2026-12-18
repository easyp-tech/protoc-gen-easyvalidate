/// Generated-code compatibility version enforced at compile time by generated Swift validators.
public let easyValidateGencodeVersion: Int = 1

/// Marker protocol representing EasyValidate Swift gencode ABI version 1.
public protocol EasyValidateGencodeVersion1 {}

/// Compile-time ABI compatibility check implemented by generated Swift validator files.
public protocol EasyValidateGencodeVersionCheck {
    associatedtype Version: EasyValidateGencodeVersion1
}

/// Runtime compatibility check for callers that explicitly assert gencode version parity.
public func enforceGencodeVersion(_ version: Int) {
    precondition(
        version == easyValidateGencodeVersion,
        "EasyValidateRuntime version mismatch: generated code requires version \(version), runtime provides \(easyValidateGencodeVersion)"
    )
}
