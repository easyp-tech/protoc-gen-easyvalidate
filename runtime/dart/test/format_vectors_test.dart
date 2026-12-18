import 'dart:convert';
import 'dart:io';

import 'package:easyvalidate_runtime/easyvalidate_runtime.dart';
import 'package:test/test.dart';

void main() {
  final specFile = File('../spec/format_vectors.json');
  final spec = jsonDecode(specFile.readAsStringSync()) as Map<String, Object?>;
  final validatorsMap = spec['validators']! as Map<String, Object?>;
  final utf8Counts = (spec['utf8_counts']! as List<Object?>)
      .cast<Map<String, Object?>>();

  final dispatch = <String, bool Function(String)>{
    'address': isAddress,
    'email': isEmail,
    'host_and_port_optional': (s) => isHostAndPort(s, false),
    'host_and_port_required': (s) => isHostAndPort(s, true),
    'hostname': isHostname,
    'http_header_name_loose': (s) => isHttpHeaderName(s, false),
    'http_header_name_strict': (s) => isHttpHeaderName(s, true),
    'http_header_value_loose': (s) => isHttpHeaderValue(s, false),
    'http_header_value_strict': (s) => isHttpHeaderValue(s, true),
    'ip': isIp,
    'ip_prefix': isIpPrefix,
    'ip_with_prefixlen': isIpWithPrefixLen,
    'ipv4': isIpv4,
    'ipv4_prefix': isIpv4Prefix,
    'ipv4_with_prefixlen': isIpv4WithPrefixLen,
    'ipv6': isIpv6,
    'ipv6_prefix': isIpv6Prefix,
    'ipv6_with_prefixlen': isIpv6WithPrefixLen,
    'protobuf_dot_fqn': isProtobufDotFqn,
    'protobuf_fqn': isProtobufFqn,
    'tuuid': isTuuid,
    'ulid': isUlid,
    'uri': isUri,
    'uri_ref': isUriRef,
    'uuid': isUuid,
  };

  test('format_vectors.json covers all 25 validator groups and passes 100% (665 vectors)', () {
    expect(spec['version'], equals(1));
    final specNames = validatorsMap.keys.toList()..sort();
    final dispatchNames = dispatch.keys.toList()..sort();
    expect(specNames, equals(dispatchNames));

    var totalVectors = 0;
    for (final name in specNames) {
      final fn = dispatch[name]!;
      final vectors = (validatorsMap[name]! as List<Object?>)
          .cast<Map<String, Object?>>();
      expect(vectors, isNotEmpty, reason: 'validator $name must have vectors');
      for (var i = 0; i < vectors.length; i++) {
        final vec = vectors[i];
        final input = vec['input']! as String;
        final valid = vec['valid']! as bool;
        final note = vec['note']! as String;
        final got = fn(input);
        expect(
          got,
          equals(valid),
          reason: '$name[$i] (${jsonEncode(input)}) [$note]: got $got, want $valid',
        );
        totalVectors++;
      }
    }
    expect(totalVectors + utf8Counts.length, equals(665));
  });

  test('IP version and prefix helper parity across format vectors', () {
    final checks = <(String, bool Function(String))>[
      ('ip', (s) => isIpVersion(s, 0)),
      ('ipv4', (s) => isIpVersion(s, 4)),
      ('ipv6', (s) => isIpVersion(s, 6)),
      ('ip_prefix', (s) => isIpPrefixCheck(s, 0, true)),
      ('ipv4_prefix', (s) => isIpPrefixCheck(s, 4, true)),
      ('ipv6_prefix', (s) => isIpPrefixCheck(s, 6, true)),
      ('ip_with_prefixlen', (s) => isIpPrefixCheck(s, 0, false)),
      ('ipv4_with_prefixlen', (s) => isIpPrefixCheck(s, 4, false)),
      ('ipv6_with_prefixlen', (s) => isIpPrefixCheck(s, 6, false)),
    ];
    for (final (name, fn) in checks) {
      final vectors = (validatorsMap[name]! as List<Object?>)
          .cast<Map<String, Object?>>();
      for (final vec in vectors) {
        final input = vec['input']! as String;
        final valid = vec['valid']! as bool;
        expect(
          fn(input),
          equals(valid),
          reason: 'helper $name(${jsonEncode(input)})',
        );
      }
    }
  });

  test('utf8_counts vectors match code points, runes.length, and UTF-8 byte counts', () {
    expect(utf8Counts, isNotEmpty);
    for (final vec in utf8Counts) {
      final input = vec['input']! as String;
      final codePoints = vec['code_points']! as int;
      final bytes = vec['bytes']! as int;
      final note = vec['note']! as String;

      expect(
        utf8Len(input),
        equals(codePoints),
        reason: 'utf8Len(${jsonEncode(input)}) [$note]',
      );
      expect(
        input.runes.length,
        equals(codePoints),
        reason: 'runes.length(${jsonEncode(input)}) [$note]',
      );
      expect(
        utf8ByteLen(input),
        equals(bytes),
        reason: 'utf8ByteLen(${jsonEncode(input)}) [$note]',
      );
      expect(
        isValidUtf8(utf8.encode(input)),
        isTrue,
        reason: 'isValidUtf8(${jsonEncode(input)})',
      );
    }
  });
}
