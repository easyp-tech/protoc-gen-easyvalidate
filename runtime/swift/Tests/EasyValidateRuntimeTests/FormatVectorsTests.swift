import Foundation
import XCTest
@testable import EasyValidateRuntime

private struct FormatVector: Decodable {
    let input: String
    let valid: Bool
    let note: String
}

private struct UTF8CountVector: Decodable {
    let input: String
    let code_points: UInt64
    let bytes: UInt64
    let note: String
}

private struct FormatVectorsSpec: Decodable {
    let version: Int
    let validators: [String: [FormatVector]]
    let utf8_counts: [UTF8CountVector]
}

final class FormatVectorsTests: XCTestCase {
    private func loadSpec() throws -> FormatVectorsSpec {
        // runtime/swift/Tests/EasyValidateRuntimeTests/FormatVectorsTests.swift -> repo root
        let fileURL = URL(fileURLWithPath: #filePath)
        let repoRoot = fileURL
            .deletingLastPathComponent() // EasyValidateRuntimeTests
            .deletingLastPathComponent() // Tests
            .deletingLastPathComponent() // swift
            .deletingLastPathComponent() // runtime
            .deletingLastPathComponent() // repo root
        let specURL = repoRoot
            .appendingPathComponent("runtime")
            .appendingPathComponent("spec")
            .appendingPathComponent("format_vectors.json")
        let data = try Data(contentsOf: specURL)
        let spec = try JSONDecoder().decode(FormatVectorsSpec.self, from: data)
        XCTAssertEqual(spec.version, 1)
        return spec
    }

    func testAllFormatVectors() throws {
        let spec = try loadSpec()
        let dispatch: [String: (String) -> Bool] = [
            "address": EVFormats.isAddress,
            "email": EVFormats.isEmail,
            "host_and_port_optional": { EVFormats.isHostAndPort($0, false) },
            "host_and_port_required": { EVFormats.isHostAndPort($0, true) },
            "hostname": EVFormats.isHostname,
            "http_header_name_loose": { EVFormats.isHTTPHeaderName($0, false) },
            "http_header_name_strict": { EVFormats.isHTTPHeaderName($0, true) },
            "http_header_value_loose": { EVFormats.isHTTPHeaderValue($0, false) },
            "http_header_value_strict": { EVFormats.isHTTPHeaderValue($0, true) },
            "ip": EVFormats.isIP,
            "ip_prefix": EVFormats.isIPPrefix,
            "ip_with_prefixlen": EVFormats.isIPWithPrefixLen,
            "ipv4": EVFormats.isIPv4,
            "ipv4_prefix": EVFormats.isIPv4Prefix,
            "ipv4_with_prefixlen": EVFormats.isIPv4WithPrefixLen,
            "ipv6": EVFormats.isIPv6,
            "ipv6_prefix": EVFormats.isIPv6Prefix,
            "ipv6_with_prefixlen": EVFormats.isIPv6WithPrefixLen,
            "protobuf_dot_fqn": EVFormats.isProtobufDotFQN,
            "protobuf_fqn": EVFormats.isProtobufFQN,
            "tuuid": EVFormats.isTUUID,
            "ulid": EVFormats.isULID,
            "uri": EVFormats.isURI,
            "uri_ref": EVFormats.isURIRef,
            "uuid": EVFormats.isUUID,
        ]

        XCTAssertEqual(spec.validators.count, dispatch.count, "validator group count mismatch")

        var totalChecked = 0
        for name in spec.validators.keys.sorted() {
            guard let fn = dispatch[name] else {
                XCTFail("missing Swift binding for validator \(name)")
                continue
            }
            guard let vectors = spec.validators[name] else { continue }
            XCTAssertFalse(vectors.isEmpty, "validator \(name) has zero vectors")
            for (idx, vec) in vectors.enumerated() {
                let got = fn(vec.input)
                XCTAssertEqual(
                    got,
                    vec.valid,
                    "vector[\(idx)] \(name)(\(vec.input.debugDescription)) [\(vec.note)] = \(got), want \(vec.valid)"
                )
                totalChecked += 1
            }
        }

        for (idx, vec) in spec.utf8_counts.enumerated() {
            let gotCP = EVFormats.utf8Len(vec.input)
            let gotBytes = EVFormats.utf8ByteLen(vec.input)
            XCTAssertEqual(
                gotCP,
                vec.code_points,
                "utf8_counts[\(idx)] code_points(\(vec.input.debugDescription)) [\(vec.note)] = \(gotCP), want \(vec.code_points)"
            )
            XCTAssertEqual(
                gotBytes,
                vec.bytes,
                "utf8_counts[\(idx)] bytes(\(vec.input.debugDescription)) [\(vec.note)] = \(gotBytes), want \(vec.bytes)"
            )
            totalChecked += 1
        }

        XCTAssertEqual(totalChecked, 665, "expected all 665 shared format vectors to execute")
    }

    func testIPHelperParity() throws {
        let spec = try loadSpec()
        let checks: [(String, (String) -> Bool)] = [
            ("ip", { EVFormats.isIPVersion($0, 0) }),
            ("ipv4", { EVFormats.isIPVersion($0, 4) }),
            ("ipv6", { EVFormats.isIPVersion($0, 6) }),
            ("ip_prefix", { EVFormats.isIPPrefixCheck($0, 0, true) }),
            ("ipv4_prefix", { EVFormats.isIPPrefixCheck($0, 4, true) }),
            ("ipv6_prefix", { EVFormats.isIPPrefixCheck($0, 6, true) }),
            ("ip_with_prefixlen", { EVFormats.isIPPrefixCheck($0, 0, false) }),
            ("ipv4_with_prefixlen", { EVFormats.isIPPrefixCheck($0, 4, false) }),
            ("ipv6_with_prefixlen", { EVFormats.isIPPrefixCheck($0, 6, false) }),
        ]
        for (name, fn) in checks {
            guard let vectors = spec.validators[name] else {
                XCTFail("missing \(name)")
                continue
            }
            for (idx, vec) in vectors.enumerated() {
                XCTAssertEqual(fn(vec.input), vec.valid, "helper \(name)[\(idx)] (\(vec.note))")
            }
        }
    }
}
