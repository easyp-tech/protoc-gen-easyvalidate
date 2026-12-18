import Foundation
import SwiftProtobuf
import XCTest
@testable import EasyValidateRuntime

final class RuntimeTests: XCTestCase {
    func testGraphemeClusterVsUnicodeScalarSemantics() {
        // "e\u{0301}" has 1 grapheme cluster in Swift String.count, but 2 Unicode code points and 3 UTF-8 bytes.
        let decomposed = "e\u{0301}"
        let precomposed = "\u{00E9}"
        XCTAssertEqual(decomposed.count, 1)
        XCTAssertEqual(EVFormats.utf8Len(decomposed), 2)
        XCTAssertEqual(EVFormats.utf8ByteLen(decomposed), 3)
        XCTAssertEqual(EVFormats.utf8Len(precomposed), 1)
        XCTAssertEqual(EVFormats.utf8ByteLen(precomposed), 2)

        // Exact UTF-8 comparison must NOT treat canonically equivalent strings as equal.
        XCTAssertFalse(EVFormats.stringEqual(decomposed, precomposed))
        XCTAssertTrue(EVFormats.stringHasPrefix(decomposed, "e"))
        XCTAssertTrue(EVFormats.stringContains(decomposed, "e"))
        XCTAssertTrue(EVFormats.uniqueStrings([decomposed, precomposed]))
        XCTAssertFalse(EVFormats.uniqueStrings([decomposed, decomposed]))

        // CRLF is 1 grapheme cluster in Swift, but 2 code points and must match "\r" prefix / "\n" suffix.
        let crlf = "\r\n"
        XCTAssertEqual(crlf.count, 1)
        XCTAssertEqual(EVFormats.utf8Len(crlf), 2)
        XCTAssertTrue(EVFormats.stringHasPrefix(crlf, "\r"))
        XCTAssertTrue(EVFormats.stringHasSuffix(crlf, "\n"))
        XCTAssertTrue(EVFormats.stringContains(crlf, "\n"))
    }

    func testStrictUTF8Validation() {
        XCTAssertTrue(EVFormats.isValidUTF8(Data("hello 🌍".utf8)))
        XCTAssertEqual(EVFormats.decodeUTF8Strict(Data("abc".utf8)), "abc")
        // Overlong NUL, lone continuation, UTF-16 surrogate, > U+10FFFF.
        XCTAssertFalse(EVFormats.isValidUTF8(Data([0xC0, 0x80])))
        XCTAssertFalse(EVFormats.isValidUTF8(Data([0x80])))
        XCTAssertFalse(EVFormats.isValidUTF8(Data([0xED, 0xA0, 0x80])))
        XCTAssertFalse(EVFormats.isValidUTF8(Data([0xF4, 0x90, 0x80, 0x80])))
        XCTAssertNil(EVFormats.decodeUTF8Strict(Data([0xFF, 0xFE])))
    }

    func testValidationStateDeepPathAndSkipScopes() {
        var state = ValidationState(options: ValidateOptions(
            failFast: false,
            fieldMask: ["a.b.c"],
            skippedFields: ["a.b.c.skip_me"]
        ))
        // Push 10 nested fields to exercise both inline slots (0..7) and overflow (8..9).
        for idx in 0..<10 {
            let name = idx == 0 ? "a" : (idx == 1 ? "b" : (idx == 2 ? "c" : "d\(idx)"))
            state.pushField(number: Int32(idx + 1), name: name, type: 11)
        }
        state.setTopIndex(4)
        XCTAssertFalse(state.addViolation(
            ruleID: "string.min_len",
            rulePath: "string.min_len",
            code: "TOO_SHORT",
            message: "too short",
            forKey: false,
            shadow: false
        ))
        state.popField()
        for _ in 0..<9 {
            state.popField()
        }

        // FieldMask & skippedFields checks
        XCTAssertFalse(state.shouldSkipField("a"))
        XCTAssertTrue(state.shouldSkipField("other"))
        state.pushField(number: 1, name: "a", type: 11)
        state.pushField(number: 2, name: "b", type: 11)
        state.pushField(number: 3, name: "c", type: 11)
        XCTAssertTrue(state.shouldSkipField("skip_me"))
        XCTAssertFalse(state.shouldSkipField("keep_me"))

        // Scoped skip stack (5 levels to exercise inline 0..3 + overflow)
        for i in 0..<5 {
            state.pushSkips(["nested_\(i)"])
        }
        XCTAssertTrue(state.shouldSkipField("nested_4"))
        for _ in 0..<5 {
            state.popSkips()
        }
        XCTAssertFalse(state.shouldSkipField("nested_4"))

        guard let err = state.error as? ValidationError else {
            XCTFail("expected ValidationError")
            return
        }
        XCTAssertTrue(err.hasCode("TOO_SHORT"))
        XCTAssertTrue(err.hasRuleID("string.min_len"))
        XCTAssertEqual(err.codes, ["TOO_SHORT"])
        XCTAssertEqual(err.violations[0].fieldPathString, "a.b.c.d3.d4.d5.d6.d7.d8.d9[4]")
        XCTAssertEqual(err.fieldViolations[0].reason, "TOO_SHORT")
    }

    func testContextBitmask() {
        let known = ["create", "patch", "update"]
        let maskCreate = resolveContextMask(active: ["create"], defaults: ["patch"], known: known)
        let maskDefault = resolveContextMask(active: [], defaults: ["patch"], known: known)
        XCTAssertEqual(maskCreate, 1 << 0)
        XCTAssertEqual(maskDefault, 1 << 1)
        XCTAssertTrue(contextAllows(activeMask: maskCreate, requiredMask: 1 << 0, skipMask: 1 << 1))
        XCTAssertFalse(contextAllows(activeMask: maskCreate, requiredMask: 1 << 1, skipMask: 0))
        XCTAssertFalse(contextAllows(activeMask: maskCreate, requiredMask: 0, skipMask: 1 << 0))
    }

    func testTemporalRangeAndCELAccessors() {
        // Year 0001 and Year 9999 boundaries (beyond Int64 nanoseconds!).
        let minTS = EVTimestamp(seconds: -62_135_596_800, nanos: 0)
        let maxTS = EVTimestamp(seconds: 253_402_300_799, nanos: 999_999_999)
        XCTAssertTrue(minTS < maxTS)
        XCTAssertEqual(minTS.fullYear, 1)
        XCTAssertEqual(minTS.month, 0)
        XCTAssertEqual(minTS.date, 1)
        XCTAssertEqual(maxTS.fullYear, 9999)
        XCTAssertEqual(maxTS.month, 11)
        XCTAssertEqual(maxTS.date, 31)
        XCTAssertEqual(maxTS.hours, 23)
        XCTAssertEqual(maxTS.minutes, 59)
        XCTAssertEqual(maxTS.secondsOfMinute, 59)
        XCTAssertEqual(maxTS.milliseconds, 999)

        // Epoch 1970-01-01T00:00:00Z (Thursday = 4)
        let epoch = EVTimestamp(seconds: 0, nanos: 123_000_000)
        XCTAssertEqual(epoch.fullYear, 1970)
        XCTAssertEqual(epoch.month, 0)
        XCTAssertEqual(epoch.date, 1)
        XCTAssertEqual(epoch.dayOfWeek, 4)
        XCTAssertEqual(epoch.milliseconds, 123)

        // Negative duration normalization & truncation toward zero
        let neg = EVDuration(seconds: -1, nanos: -500_000_000)
        XCTAssertEqual(neg.celSeconds, -1)
        XCTAssertEqual(neg.celMilliseconds, -1_500)
        XCTAssertTrue(neg < EVDuration(seconds: -1, nanos: 0))
        XCTAssertTrue(EVDuration(seconds: -2, nanos: 0) < neg)

        // Within check
        let ref = EVTimestamp(seconds: 1_000, nanos: 0)
        XCTAssertTrue(EVTimestamp(seconds: 1_010, nanos: 0).isWithin(EVDuration(seconds: 10), of: ref))
        XCTAssertTrue(EVTimestamp(seconds: 990, nanos: 0).isWithin(EVDuration(seconds: 10), of: ref))
        XCTAssertFalse(EVTimestamp(seconds: 1_011, nanos: 0).isWithin(EVDuration(seconds: 10), of: ref))
    }

    func testRegexSendableAndUnixLineSeparators() {
        let re = EVRegex(pattern: "^foo$", ignoreCase: true, dotAll: false, multiline: true)
        XCTAssertTrue(re.matches("FOO"))
        XCTAssertTrue(re.matches("bar\nFoo\nbaz"))
        XCTAssertFalse(re.matches("bar\rFoo"))
    }

    func testCELHelpers() throws {
        XCTAssertThrowsError(try EVFormats.celDiv(10, 0)) { err in
            XCTAssertTrue(err is ValidationRuntimeError)
        }
        XCTAssertThrowsError(try EVFormats.celAdd(Int64.max, 1)) { err in
            XCTAssertTrue(err is ValidationRuntimeError)
        }
        XCTAssertThrowsError(try EVFormats.celListIndex([1, 2], 5)) { err in
            XCTAssertTrue(err is ValidationRuntimeError)
        }
        XCTAssertEqual(EVFormats.celLowerAscii("HeLLo-Ä"), "hello-Ä")
        XCTAssertEqual(EVFormats.celUpperAscii("HeLLo-ä"), "HELLO-ä")
        XCTAssertEqual(EVFormats.celReverse("e\u{0301}a"), "a\u{0301}e")
        XCTAssertEqual(EVFormats.celIndexOf("a😀b", "b"), 2)
        XCTAssertEqual(EVFormats.celLastIndexOf("a😀b😀", "😀"), 3)
        XCTAssertEqual(try EVFormats.celSubstring("a😀b", 1, 2), "😀")
        XCTAssertEqual(try EVFormats.celCharAt("a😀b", 1), "😀")
        XCTAssertEqual(try EVFormats.celFormat("%s=%d (0x%X)", "n", Int64(255), Int64(255)), "n=255 (0xFF)")
    }

    func testProtoOptionsAndGencodeVersion() {
        enforceGencodeVersion(easyValidateGencodeVersion)
        var mask = SwiftProtobuf.Google_Protobuf_FieldMask()
        mask.paths = ["email", "address.city"]
        var opts = ValidateOptions.withProtoFieldMask(mask, failFast: false)
        var ts = SwiftProtobuf.Google_Protobuf_Timestamp()
        ts.seconds = 1_700_000_000
        opts.setNow(ts)
        XCTAssertEqual(opts.fieldMask, ["email", "address.city"])
        XCTAssertEqual(opts.now, EVTimestamp(seconds: 1_700_000_000, nanos: 0))
    }
}
