using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.Runtime.CompilerServices;
using System.Runtime.InteropServices;
using Bench.V1;
using EasyP.Validate.Runtime;
using Google.Protobuf.WellKnownTypes;

namespace EasyP.Validate.Benchmarks
{
    internal static class Program
    {
        private readonly record struct BenchResult(
            string Name,
            double NsPerOp,
            double OpsPerSec,
            double BytesPerOp,
            int Rounds,
            int Batch);

        [MethodImpl(MethodImplOptions.NoInlining)]
        private static int BlackHole(int value) => value;

        private static double TicksToNs(long ticks) => (double)ticks * 1_000_000_000.0 / Stopwatch.Frequency;

        private static BenchResult Measure(
            string name,
            Func<int> body,
            double minDurationMs = 500.0,
            int rounds = 5)
        {
            int sink = 0;

            // Warmup phase: give TieredPGO / RyuJIT time to promote hot methods to Tier 1.
            long warmupStart = Stopwatch.GetTimestamp();
            int warmupIters = 0;
            while (TicksToNs(Stopwatch.GetTimestamp() - warmupStart) < 250_000_000.0 || warmupIters < 200)
            {
                sink += body();
                warmupIters++;
            }

            // Calibrate batch size so each measurement round runs >= minDurationMs / rounds.
            double targetRoundNs = (minDurationMs * 1_000_000.0) / rounds;
            int batch = 1;
            while (true)
            {
                long start = Stopwatch.GetTimestamp();
                for (int i = 0; i < batch; i++)
                {
                    sink += body();
                }
                double elapsedNs = TicksToNs(Stopwatch.GetTimestamp() - start);
                if (elapsedNs >= targetRoundNs / 4.0 || batch >= 4_000_000)
                {
                    if (elapsedNs > 0.0)
                    {
                        batch = Math.Max(1, (int)Math.Round(batch * targetRoundNs / elapsedNs));
                    }
                    break;
                }
                batch *= 2;
            }

            double[] samples = new double[rounds];
            double totalBytesPerOp = 0.0;

            for (int r = 0; r < rounds; r++)
            {
                long allocBefore = GC.GetAllocatedBytesForCurrentThread();
                long start = Stopwatch.GetTimestamp();
                for (int i = 0; i < batch; i++)
                {
                    sink += body();
                }
                double elapsedNs = TicksToNs(Stopwatch.GetTimestamp() - start);
                long allocAfter = GC.GetAllocatedBytesForCurrentThread();

                samples[r] = elapsedNs / batch;
                long deltaBytes = Math.Max(0L, allocAfter - allocBefore);
                totalBytesPerOp += (double)deltaBytes / batch;
            }

            _ = BlackHole(sink);
            Array.Sort(samples);
            double medianNs = samples[samples.Length / 2];

            return new BenchResult(
                Name: name,
                NsPerOp: medianNs,
                OpsPerSec: 1_000_000_000.0 / medianNs,
                BytesPerOp: totalBytesPerOp / rounds,
                Rounds: rounds,
                Batch: batch);
        }

        private static string FormatNs(double ns)
        {
            if (ns >= 1_000_000.0)
            {
                return string.Format(CultureInfo.InvariantCulture, "{0:F2} ms/op", ns / 1_000_000.0);
            }
            if (ns >= 1_000.0)
            {
                return string.Format(CultureInfo.InvariantCulture, "{0:F2} us/op", ns / 1_000.0);
            }
            return string.Format(CultureInfo.InvariantCulture, "{0:F1} ns/op", ns);
        }

        private static string FormatOps(double ops)
        {
            if (ops >= 1_000_000.0)
            {
                return string.Format(CultureInfo.InvariantCulture, "{0:F2}M ops/s", ops / 1_000_000.0);
            }
            if (ops >= 1_000.0)
            {
                return string.Format(CultureInfo.InvariantCulture, "{0:F1}K ops/s", ops / 1_000.0);
            }
            return string.Format(CultureInfo.InvariantCulture, "{0:F0} ops/s", ops);
        }

        private static void PrintResult(BenchResult result)
        {
            string nameCol = result.Name.PadRight(30);
            string nsCol = FormatNs(result.NsPerOp).PadLeft(12);
            string opsCol = FormatOps(result.OpsPerSec).PadLeft(13);
            string memCol = string.Format(CultureInfo.InvariantCulture, "{0,7:F1} B/op", result.BytesPerOp);
            Console.WriteLine($"{nameCol} | {nsCol} ({opsCol}) | {memCol} [batch={result.Batch}]");
        }

        private static SmallUser MakeSmallUser() => new SmallUser
        {
            Id = "550e8400-e29b-41d4-a716-446655440000",
            Email = "alice@easyp.tech",
            Name = "Alice Developer",
            Age = 30,
            Role = Role.Admin,
        };

        private static SmallUser MakeInvalidSmallUser() => new SmallUser
        {
            Id = "not-a-uuid",
            Email = "bad-email",
            Name = "A",
            Age = 12,
            Role = Role.Unspecified,
        };

        private static LargeBatch MakeLargeBatch(int count)
        {
            var batch = new LargeBatch
            {
                BatchId = "550e8400-e29b-41d4-a716-446655440000",
                CustomerEmail = "buyer@easyp.tech",
            };
            for (int i = 0; i < count; i++)
            {
                batch.Items.Add(new OrderItem
                {
                    ItemId = "550e8400-e29b-41d4-a716-446655440000",
                    Sku = "SKU-1024",
                    PriceCents = 1999L,
                    Quantity = 2,
                    Tags = { "fast", "prio", "sale" },
                });
            }
            return batch;
        }

        private static CustomCELOrder MakeCustomCELOrder()
        {
            const long createdSeconds = 1_797_595_200L; // 2026-12-18T12:00:00Z
            var msg = new CustomCELOrder
            {
                CreatedAt = new Timestamp { Seconds = createdSeconds, Nanos = 0 },
                DeliverBy = new Timestamp { Seconds = createdSeconds + 7200L, Nanos = 0 },
                SubtotalCents = 50_000L,
                DiscountCents = 5_000L,
            };
            for (int i = 1; i <= 32; i++)
            {
                msg.Scores.Add(i);
            }
            return msg;
        }

        private static NumericBulk MakeNumericBulk(int count)
        {
            var msg = new NumericBulk();
            for (int i = 0; i < count; i++)
            {
                msg.Values.Add(i * 0.25);
            }
            return msg;
        }

        public static void Main()
        {
            SmallUser smallUser = MakeSmallUser();
            SmallUser invalidUser = MakeInvalidSmallUser();
            LargeBatch largeBatch = MakeLargeBatch(1000);
            CustomCELOrder celOrder = MakeCustomCELOrder();
            NumericBulk numericBulk = MakeNumericBulk(10_000);

            // Sanity-check all fixtures before timing.
            smallUser.Validate();
            largeBatch.Validate();
            celOrder.Validate();
            numericBulk.Validate();

            bool sawFailFast = false;
            try
            {
                invalidUser.Validate();
            }
            catch (ValidationError ex)
            {
                sawFailFast = ex.Violations.Count == 1;
            }
            if (!sawFailFast)
            {
                throw new InvalidOperationException("expected invalidUser.Validate() to fail with 1 violation");
            }

            int allCount = 0;
            try
            {
                invalidUser.ValidateAll();
            }
            catch (ValidationError ex)
            {
                allCount = ex.Violations.Count;
            }
            if (allCount != 5)
            {
                throw new InvalidOperationException($"expected invalidUser.ValidateAll() to fail with 5 violations, got {allCount}");
            }

            Console.WriteLine(
                $"EasyValidate C# Benchmarks ({RuntimeInformation.FrameworkDescription}, {RuntimeInformation.ProcessArchitecture}, Release, 5 rounds median)");
            Console.WriteLine(new string('-', 92));

            PrintResult(Measure("SmallUser (valid)", () =>
            {
                smallUser.Validate();
                return 1;
            }));

            PrintResult(Measure("SmallUser (invalid fail-fast)", () =>
            {
                try
                {
                    invalidUser.Validate();
                    return 0;
                }
                catch (ValidationError ex)
                {
                    return ex.Violations.Count;
                }
            }));

            PrintResult(Measure("SmallUser (invalid all)", () =>
            {
                try
                {
                    invalidUser.ValidateAll();
                    return 0;
                }
                catch (ValidationError ex)
                {
                    return ex.Violations.Count;
                }
            }));

            PrintResult(Measure("LargeBatch1000 (valid)", () =>
            {
                largeBatch.Validate();
                return 1;
            }));

            PrintResult(Measure("CustomCEL (valid)", () =>
            {
                celOrder.Validate();
                return 1;
            }));

            PrintResult(Measure("NumericBulk10000 (valid)", () =>
            {
                numericBulk.Validate();
                return 1;
            }));

            Console.WriteLine(new string('-', 92));
            Console.WriteLine("Runtime format microbenchmarks:");

            const string sampleUuid = "550e8400-e29b-41d4-a716-446655440000";
            const string sampleEmail = "alice.developer+tag@sub.easyp.tech";
            const string sampleIpv6 = "2001:0db8:85a3:0000:0000:8a2e:0370:7334";
            const string sampleUnicode = "Hello \U0001F30D caf\u00E9 e\u0301 \u65E5\u672C\u8A9E";

            PrintResult(Measure("FormatValidators.IsUuid", () => FormatValidators.IsUuid(sampleUuid) ? 1 : 0));
            PrintResult(Measure("FormatValidators.IsEmail", () => FormatValidators.IsEmail(sampleEmail) ? 1 : 0));
            PrintResult(Measure("FormatValidators.IsIpv6", () => FormatValidators.IsIpv6(sampleIpv6) ? 1 : 0));
            PrintResult(Measure("FormatValidators.Utf8Len", () => (int)FormatValidators.Utf8Len(sampleUnicode)));
        }
    }
}
