import Foundation
import SwiftProtobuf

/// Runtime options passed to `validate(options:)`.
public struct ValidateOptions: Equatable, Hashable, Sendable {
    /// Stop after the first violation (default: `true`).
    public var failFast: Bool
    /// Restrict validation to the listed dot-separated field paths (and their descendants).
    public var fieldMask: [String]
    /// Skip validation for the listed dot-separated field paths.
    public var skippedFields: [String]
    /// Activate contextual rules tagged with any of the listed context names (e.g. `"create"`, `"patch"`).
    public var contexts: [String]
    /// Include rules marked `shadow = true` (default: `false`).
    public var includeShadow: Bool
    /// Optional pinned clock used by timestamp `lt_now` / `gt_now` / `within` and CEL `now`.
    public var now: EVTimestamp?

    public init(
        failFast: Bool = true,
        fieldMask: [String] = [],
        skippedFields: [String] = [],
        contexts: [String] = [],
        includeShadow: Bool = false,
        now: EVTimestamp? = nil
    ) {
        self.failFast = failFast
        self.fieldMask = fieldMask
        self.skippedFields = skippedFields
        self.contexts = contexts
        self.includeShadow = includeShadow
        self.now = now
    }

    /// Convenience factory restricting validation to paths inside a `google.protobuf.FieldMask`.
    public static func withProtoFieldMask(
        _ mask: SwiftProtobuf.Google_Protobuf_FieldMask,
        failFast: Bool = true,
        skippedFields: [String] = [],
        contexts: [String] = [],
        includeShadow: Bool = false,
        now: EVTimestamp? = nil
    ) -> ValidateOptions {
        ValidateOptions(
            failFast: failFast,
            fieldMask: mask.paths,
            skippedFields: skippedFields,
            contexts: contexts,
            includeShadow: includeShadow,
            now: now
        )
    }

    /// Sets `fieldMask` from a `google.protobuf.FieldMask`.
    public mutating func setFieldMask(_ mask: SwiftProtobuf.Google_Protobuf_FieldMask) {
        self.fieldMask = mask.paths
    }

    /// Pins the validation clock to a Foundation `Date`.
    public mutating func setNow(_ date: Date) {
        self.now = EVTimestamp(date: date)
    }

    /// Pins the validation clock to a `google.protobuf.Timestamp`.
    public mutating func setNow(_ timestamp: SwiftProtobuf.Google_Protobuf_Timestamp) {
        self.now = EVTimestamp(proto: timestamp)
    }
}
