import EasyValidateRuntime
import Foundation
import SwiftProtobuf

#if canImport(Darwin)
import Darwin
#endif

private struct BenchResult {
    let name: String
    let nsPerOp: Double
    let opsPerSec: Double
    let netBytesPerOp: Double
    let netBlocksPerOp: Double
    let rounds: Int
    let batch: Int
}

@inline(never)
private func blackHole(_ value: Int) -> Int {
    value
}

private func currentMallocStats() -> (blocks: UInt64, bytes: UInt64) {
#if canImport(Darwin)
    var stats = malloc_statistics_t()
    malloc_zone_statistics(nil, &stats)
    return (UInt64(stats.blocks_in_use), UInt64(stats.size_in_use))
#else
    return (0, 0)
#endif
}

private func durationNanos(_ duration: Duration) -> Double {
    let (seconds, attoseconds) = duration.components
    return Double(seconds) * 1_000_000_000.0 + Double(attoseconds) / 1_000_000_000.0
}

private func measure(
    _ name: String,
    minDurationMs: Double = 350.0,
    rounds: Int = 5,
    body: () -> Int
) -> BenchResult {
    let clock = ContinuousClock()
    var sink = 0

    // Warmup phase.
    let warmupStart = clock.now
    var warmupIters = 0
    while durationNanos(warmupStart.duration(to: clock.now)) < 100_000_000.0 || warmupIters < 50 {
        sink &+= body()
        warmupIters += 1
    }

    // Calibrate batch size so each round runs >= minDurationMs / rounds.
    let targetRoundNs = (minDurationMs * 1_000_000.0) / Double(rounds)
    var batch = 1
    while true {
        let start = clock.now
        for _ in 0..<batch {
            sink &+= body()
        }
        let elapsed = durationNanos(start.duration(to: clock.now))
        if elapsed >= targetRoundNs / 4.0 || batch >= 2_000_000 {
            if elapsed > 0 {
                batch = max(1, Int((Double(batch) * targetRoundNs / elapsed).rounded()))
            }
            break
        }
        batch *= 2
    }

    var samples: [Double] = []
    samples.reserveCapacity(rounds)
    var netBytesTotal: Double = 0
    var netBlocksTotal: Double = 0

    for _ in 0..<rounds {
        let before = currentMallocStats()
        let start = clock.now
        for _ in 0..<batch {
            sink &+= body()
        }
        let elapsed = durationNanos(start.duration(to: clock.now))
        let after = currentMallocStats()

        samples.append(elapsed / Double(batch))
        let deltaBytes = after.bytes > before.bytes ? Double(after.bytes - before.bytes) : 0.0
        let deltaBlocks = after.blocks > before.blocks ? Double(after.blocks - before.blocks) : 0.0
        netBytesTotal += deltaBytes / Double(batch)
        netBlocksTotal += deltaBlocks / Double(batch)
    }

    _ = blackHole(sink)
    samples.sort()
    let medianNs = samples[samples.count / 2]
    return BenchResult(
        name: name,
        nsPerOp: medianNs,
        opsPerSec: 1_000_000_000.0 / medianNs,
        netBytesPerOp: netBytesTotal / Double(rounds),
        netBlocksPerOp: netBlocksTotal / Double(rounds),
        rounds: rounds,
        batch: batch
    )
}

private func formatNs(_ ns: Double) -> String {
    if ns >= 1_000_000.0 {
        return String(format: "%.2f ms/op", ns / 1_000_000.0)
    }
    if ns >= 1_000.0 {
        return String(format: "%.2f us/op", ns / 1_000.0)
    }
    return String(format: "%.1f ns/op", ns)
}

private func formatOps(_ ops: Double) -> String {
    if ops >= 1_000_000.0 {
        return String(format: "%.2fM ops/s", ops / 1_000_000.0)
    }
    if ops >= 1_000.0 {
        return String(format: "%.1fK ops/s", ops / 1_000.0)
    }
    return String(format: "%.0f ops/s", ops)
}

private func padRight(_ text: String, _ width: Int) -> String {
    if text.count >= width { return text }
    return text + String(repeating: " ", count: width - text.count)
}

private func padLeft(_ text: String, _ width: Int) -> String {
    if text.count >= width { return text }
    return String(repeating: " ", count: width - text.count) + text
}

private func printResult(_ result: BenchResult) {
    let nameCol = padRight(result.name, 30)
    let nsCol = padLeft(formatNs(result.nsPerOp), 12)
    let opsCol = padLeft(formatOps(result.opsPerSec), 13)
    let memCol = String(format: "%6.1f B/op, %4.1f net-blocks/op", result.netBytesPerOp, result.netBlocksPerOp)
    print("\(nameCol) | \(nsCol) (\(opsCol)) | \(memCol) [batch=\(result.batch)]")
}

private func makeSmallUser() -> Bench_V1_SmallUser {
    var msg = Bench_V1_SmallUser()
    msg.id = "550e8400-e29b-41d4-a716-446655440000"
    msg.email = "alice@easyp.tech"
    msg.name = "Alice Developer"
    msg.age = 30
    msg.role = .admin
    return msg
}

private func makeInvalidSmallUser() -> Bench_V1_SmallUser {
    var msg = Bench_V1_SmallUser()
    msg.id = "not-a-uuid"
    msg.email = "bad-email"
    msg.name = "A"
    msg.age = 12
    msg.role = .unspecified
    return msg
}

private func makeLargeBatch(_ count: Int) -> Bench_V1_LargeBatch {
    var items: [Bench_V1_OrderItem] = []
    items.reserveCapacity(count)
    for _ in 0..<count {
        var item = Bench_V1_OrderItem()
        item.itemID = "550e8400-e29b-41d4-a716-446655440000"
        item.sku = "SKU-1024"
        item.priceCents = 1999
        item.quantity = 2
        item.tags = ["fast", "prio", "sale"]
        items.append(item)
    }

    var batch = Bench_V1_LargeBatch()
    batch.batchID = "550e8400-e29b-41d4-a716-446655440000"
    batch.customerEmail = "buyer@easyp.tech"
    batch.items = items
    return batch
}

private func makeCustomCELOrder() -> Bench_V1_CustomCELOrder {
    var created = Google_Protobuf_Timestamp()
    created.seconds = 1_797_595_200 // 2026-12-18T12:00:00Z
    created.nanos = 0

    var deliverBy = Google_Protobuf_Timestamp()
    deliverBy.seconds = created.seconds + 7200
    deliverBy.nanos = 0

    var msg = Bench_V1_CustomCELOrder()
    msg.createdAt = created
    msg.deliverBy = deliverBy
    msg.subtotalCents = 50_000
    msg.discountCents = 5_000
    msg.scores = (1...32).map { Int32($0) }
    return msg
}

private func makeNumericBulk(_ count: Int) -> Bench_V1_NumericBulk {
    var msg = Bench_V1_NumericBulk()
    msg.values = (0..<count).map { Double($0) * 0.25 }
    return msg
}

private func runAllBenchmarks() throws {
    let smallUser = makeSmallUser()
    let invalidUser = makeInvalidSmallUser()
    let largeBatch = makeLargeBatch(1000)
    let celOrder = makeCustomCELOrder()
    let numericBulk = makeNumericBulk(10_000)

    // Sanity-check all fixtures before timing.
    try smallUser.validate()
    try largeBatch.validate()
    try celOrder.validate()
    try numericBulk.validate()

    do {
        try invalidUser.validate()
        fatalError("expected invalidUser.validate() to fail")
    } catch is ValidationError {}

    do {
        try invalidUser.validateAll()
        fatalError("expected invalidUser.validateAll() to fail")
    } catch let err as ValidationError {
        precondition(err.violations.count == 5, "expected 5 violations, got \(err.violations.count)")
    }

    print("EasyValidate Swift Benchmarks (Swift 6 release, 5 rounds median)")
    print(String(repeating: "-", count: 100))

    printResult(measure("SmallUser (valid)") {
        do {
            try smallUser.validate()
            return 1
        } catch {
            fatalError("unexpected error: \(error)")
        }
    })

    printResult(measure("SmallUser (invalid fail-fast)") {
        do {
            try invalidUser.validate()
            return 0
        } catch let err as ValidationError {
            return err.violations.count
        } catch {
            fatalError("unexpected error: \(error)")
        }
    })

    printResult(measure("SmallUser (invalid all)") {
        do {
            try invalidUser.validateAll()
            return 0
        } catch let err as ValidationError {
            return err.violations.count
        } catch {
            fatalError("unexpected error: \(error)")
        }
    })

    printResult(measure("LargeBatch1000 (valid)") {
        do {
            try largeBatch.validate()
            return 1
        } catch {
            fatalError("unexpected error: \(error)")
        }
    })

    printResult(measure("CustomCEL (valid)") {
        do {
            try celOrder.validate()
            return 1
        } catch {
            fatalError("unexpected error: \(error)")
        }
    })

    printResult(measure("NumericBulk10000 (valid)") {
        do {
            try numericBulk.validate()
            return 1
        } catch {
            fatalError("unexpected error: \(error)")
        }
    })

    print(String(repeating: "-", count: 100))
    print("Runtime format microbenchmarks:")

    let sampleUUID = "550e8400-e29b-41d4-a716-446655440000"
    let sampleEmail = "alice.developer+tag@sub.easyp.tech"
    let sampleIPv6 = "2001:0db8:85a3:0000:0000:8a2e:0370:7334"
    let sampleUnicode = "Hello 🌍 café e\u{0301} 日本語"

    printResult(measure("EVFormats.isUUID") { EVFormats.isUUID(sampleUUID) ? 1 : 0 })
    printResult(measure("EVFormats.isEmail") { EVFormats.isEmail(sampleEmail) ? 1 : 0 })
    printResult(measure("EVFormats.isIPv6") { EVFormats.isIPv6(sampleIPv6) ? 1 : 0 })
    printResult(measure("EVFormats.utf8Len") { Int(EVFormats.utf8Len(sampleUnicode)) })
}

try runAllBenchmarks()
