/// Conformance protocol implemented by generated Swift protobuf message extensions.
public protocol Validatable {
    /// Validates the message, stopping on the first constraint violation.
    func validate() throws
    /// Validates the message, collecting all constraint violations.
    func validateAll() throws
    /// Validates the message with custom runtime options (field mask, contexts, clock, etc.).
    func validate(options: ValidateOptions) throws
    /// Internal state-passing hook used for zero-overhead nested message validation.
    func _evValidate(into state: inout ValidationState)
}

extension Validatable {
    public func validate() throws {
        var state = ValidationState(options: ValidateOptions(failFast: true))
        _evValidate(into: &state)
        try state.throwIfError()
    }

    public func validateAll() throws {
        var state = ValidationState(options: ValidateOptions(failFast: false))
        _evValidate(into: &state)
        try state.throwIfError()
    }

    public func validate(options: ValidateOptions) throws {
        var state = ValidationState(options: options)
        _evValidate(into: &state)
        try state.throwIfError()
    }
}

/// Validates `value` if it conforms to `Validatable` (used for externally imported protobuf messages
/// without triggering Swift static conditional-cast warnings).
@inline(__always)
public func validateIfValidatable<T>(_ value: T, into state: inout ValidationState) {
    if let validatable = value as? any Validatable {
        validatable._evValidate(into: &state)
    }
}
