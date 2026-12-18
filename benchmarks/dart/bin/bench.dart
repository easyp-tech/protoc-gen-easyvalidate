import 'dart:convert';
import 'dart:io';

import 'package:easyvalidate_bench_dart/gen/bench/v1/bench.pb.dart';
import 'package:easyvalidate_bench_dart/gen/bench/v1/bench.validate.dart';
import 'package:easyvalidate_runtime/easyvalidate_runtime.dart';
import 'package:fixnum/fixnum.dart';
import 'package:protobuf/well_known_types/google/protobuf/timestamp.pb.dart';

class BenchResult {
  const BenchResult({
    required this.name,
    required this.nsPerOp,
    required this.opsPerSec,
  });

  final String name;
  final double nsPerOp;
  final double opsPerSec;
}

BenchResult measure(
  String name,
  void Function() fn, {
  int minDurationMs = 350,
  int rounds = 5,
}) {
  final warmSw = Stopwatch()..start();
  var warmCount = 0;
  while (warmSw.elapsedMilliseconds < 100 || warmCount < 50) {
    fn();
    warmCount++;
  }
  warmSw.stop();

  final targetSampleUs = (minDurationMs * 1000) / rounds;
  var batch = 1;
  while (true) {
    final sw = Stopwatch()..start();
    for (var i = 0; i < batch; i++) {
      fn();
    }
    sw.stop();
    final elapsedUs = sw.elapsedMicroseconds;
    if (elapsedUs >= targetSampleUs / 4 || batch >= 2000000) {
      if (elapsedUs > 0) {
        final scaled = (batch * targetSampleUs / elapsedUs).round();
        batch = scaled < 1 ? 1 : scaled;
      }
      break;
    }
    batch *= 2;
  }

  final samples = <double>[];
  for (var r = 0; r < rounds; r++) {
    final sw = Stopwatch()..start();
    for (var i = 0; i < batch; i++) {
      fn();
    }
    sw.stop();
    samples.add((sw.elapsedMicroseconds * 1000.0) / batch);
  }
  samples.sort();
  final medianNs = samples[samples.length ~/ 2];
  return BenchResult(
    name: name,
    nsPerOp: medianNs,
    opsPerSec: 1e9 / medianNs,
  );
}

String fmtNs(double ns) {
  if (ns >= 1e6) {
    return '${(ns / 1e6).toStringAsFixed(2)} ms/op';
  }
  if (ns >= 1e3) {
    return '${(ns / 1e3).toStringAsFixed(2)} us/op';
  }
  return '${ns.toStringAsFixed(1)} ns/op';
}

String fmtOps(double ops) {
  if (ops >= 1e6) {
    return '${(ops / 1e6).toStringAsFixed(2)}M ops/s';
  }
  if (ops >= 1e3) {
    return '${(ops / 1e3).toStringAsFixed(1)}K ops/s';
  }
  return '${ops.toStringAsFixed(0)} ops/s';
}

void printResult(BenchResult r) {
  stdout.writeln(
    '  ${r.name.padRight(28)} | ${fmtNs(r.nsPerOp).padLeft(12)} (${fmtOps(r.opsPerSec).padLeft(12)})',
  );
}

SmallUser makeSmallUser() => SmallUser(
      id: '550e8400-e29b-41d4-a716-446655440000',
      email: 'alice@easyp.tech',
      name: 'Alice Developer',
      age: 30,
      role: Role.ROLE_ADMIN,
    );

SmallUser makeInvalidSmallUser() => SmallUser(
      id: 'not-a-uuid',
      email: 'bad-email',
      name: 'A',
      age: 10,
      role: Role.ROLE_UNSPECIFIED,
    );

LargeBatch makeLargeBatch(int count) {
  final items = List<OrderItem>.generate(
    count,
    (_) => OrderItem(
      itemId: '550e8400-e29b-41d4-a716-446655440000',
      sku: 'SKU-1024',
      priceCents: Int64(1999),
      quantity: 2,
      tags: const ['fast', 'prio', 'sale'],
    ),
  );
  return LargeBatch(
    batchId: '550e8400-e29b-41d4-a716-446655440000',
    customerEmail: 'buyer@easyp.tech',
    items: items,
  );
}

CustomCELOrder makeCustomCELOrder() {
  final baseSec = Int64(1797595200);
  final scores = List<int>.generate(32, (i) => i + 1);
  return CustomCELOrder(
    createdAt: Timestamp(seconds: baseSec, nanos: 0),
    deliverBy: Timestamp(seconds: baseSec + Int64(7200), nanos: 0),
    subtotalCents: Int64(50000),
    discountCents: Int64(5000),
    scores: scores,
  );
}

NumericBulk makeNumericBulk(int count) => NumericBulk(
      values: List<double>.generate(count, (i) => i * 0.25),
    );

void main() {
  final smallUser = makeSmallUser();
  final invalidSmallUser = makeInvalidSmallUser();
  final largeBatch = makeLargeBatch(1000);
  final celOrder = makeCustomCELOrder();
  final numericBulk = makeNumericBulk(10000);

  // Sanity-check before timing.
  smallUser.validate();
  largeBatch.validate();
  celOrder.validate();
  numericBulk.validate();

  stdout.writeln(
    'Dart ${Platform.version.split(' ').first} (${Platform.operatingSystem})',
  );
  stdout.writeln('protoc-gen-easyvalidate (Dart) throughput benchmarks:\n');

  final scenarios = <BenchResult>[
    measure('SmallUser (valid)', () => smallUser.validate()),
    measure('SmallUser (invalid, all)', () {
      try {
        invalidSmallUser.validateAll();
      } on ValidationError {
        // expected
      }
    }),
    measure('LargeBatch (1,000 items)', () => largeBatch.validate()),
    measure('CustomCELOrder (3 CELs)', () => celOrder.validate()),
    measure('NumericBulk (10K doubles)', () => numericBulk.validate()),
  ];
  for (final r in scenarios) {
    printResult(r);
  }

  stdout.writeln('\nRuntime micro-benchmarks:');
  const utf8Sample = 'Привет мир 🚀 easyvalidate';
  final expectedUtf8Bytes = utf8.encode(utf8Sample).length;
  final micros = <BenchResult>[
    measure('isEmail (valid)', () {
      if (!isEmail('alice.developer@easyp.tech')) {
        throw StateError('unexpected');
      }
    }),
    measure('isUuid (valid)', () {
      if (!isUuid('550e8400-e29b-41d4-a716-446655440000')) {
        throw StateError('unexpected');
      }
    }),
    measure('isIpv6 (valid)', () {
      if (!isIpv6('2001:db8:85a3::8a2e:370:7334')) {
        throw StateError('unexpected');
      }
    }),
    measure('utf8Len (64-char ASCII)', () {
      if (utf8Len(
            'abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ_-',
          ) !=
          64) {
        throw StateError('unexpected');
      }
    }),
    measure('utf8ByteLen (UTF-8 + emoji)', () {
      if (utf8ByteLen(utf8Sample) != expectedUtf8Bytes) {
        throw StateError('unexpected');
      }
    }),
  ];
  for (final m in micros) {
    printResult(m);
  }
}
