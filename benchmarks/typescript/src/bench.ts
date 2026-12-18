import { create } from "@bufbuild/protobuf";
import { TimestampSchema } from "@bufbuild/protobuf/wkt";
import { createValidator } from "@bufbuild/protovalidate";
import {
  ValidationError,
  isEmail,
  isIpv6,
  isUuid,
  utf8ByteLen,
  utf8Len,
} from "@easyp-tech/validate-runtime";

import {
  CustomCELOrderSchema,
  LargeBatchSchema,
  NumericBulkSchema,
  OrderItemSchema,
  Role,
  SmallUserSchema,
} from "../gen/bench/v1/bench_pb.js";
import {
  validateAllSmallUser,
  validateCustomCELOrder,
  validateLargeBatch,
  validateNumericBulk,
  validateSmallUser,
} from "../gen/bench/v1/bench_validate.js";

interface BenchResult {
  readonly name: string;
  readonly nsPerOp: number;
  readonly opsPerSec: number;
}

function measure(name: string, fn: () => void, minDurationMs = 350, rounds = 5): BenchResult {
  // Warm up V8 TurboFan JIT.
  const warmupStart = process.hrtime.bigint();
  let warmupCount = 0;
  while (Number(process.hrtime.bigint() - warmupStart) < 100_000_000 || warmupCount < 50) {
    fn();
    warmupCount++;
  }

  // Calibrate batch size so each sample runs >= minDurationMs / rounds.
  const targetSampleNs = (minDurationMs * 1_000_000) / rounds;
  let batch = 1;
  while (true) {
    const t0 = process.hrtime.bigint();
    for (let i = 0; i < batch; i++) {
      fn();
    }
    const elapsed = Number(process.hrtime.bigint() - t0);
    if (elapsed >= targetSampleNs / 4 || batch >= 2_000_000) {
      if (elapsed > 0) {
        batch = Math.max(1, Math.round((batch * targetSampleNs) / elapsed));
      }
      break;
    }
    batch *= 2;
  }

  const samples: number[] = [];
  for (let r = 0; r < rounds; r++) {
    const t0 = process.hrtime.bigint();
    for (let i = 0; i < batch; i++) {
      fn();
    }
    const elapsed = Number(process.hrtime.bigint() - t0);
    samples.push(elapsed / batch);
  }
  samples.sort((a, b) => a - b);
  const medianNs = samples[Math.floor(samples.length / 2)];
  return {
    name,
    nsPerOp: medianNs,
    opsPerSec: 1_000_000_000 / medianNs,
  };
}

function fmtNs(ns: number): string {
  if (ns >= 1_000_000) {
    return `${(ns / 1_000_000).toFixed(2)} ms/op`;
  }
  if (ns >= 1_000) {
    return `${(ns / 1_000).toFixed(2)} us/op`;
  }
  return `${ns.toFixed(1)} ns/op`;
}

function fmtOps(ops: number): string {
  if (ops >= 1_000_000) {
    return `${(ops / 1_000_000).toFixed(2)}M ops/s`;
  }
  if (ops >= 1_000) {
    return `${(ops / 1_000).toFixed(1)}K ops/s`;
  }
  return `${ops.toFixed(0)} ops/s`;
}

function printComparison(label: string, ev: BenchResult, pv: BenchResult): void {
  const speedup = pv.nsPerOp / ev.nsPerOp;
  console.log(
    `${label.padEnd(28)} | EasyValidate: ${fmtNs(ev.nsPerOp).padStart(12)} (${fmtOps(ev.opsPerSec).padStart(12)})` +
      ` | protovalidate: ${fmtNs(pv.nsPerOp).padStart(12)} (${fmtOps(pv.opsPerSec).padStart(12)})` +
      ` | speedup: ${speedup.toFixed(1)}x`,
  );
}

function makeSmallUser() {
  return create(SmallUserSchema, {
    id: "550e8400-e29b-41d4-a716-446655440000",
    email: "alice@easyp.tech",
    name: "Alice Developer",
    age: 30,
    role: Role.ADMIN,
  });
}

function makeInvalidSmallUser() {
  return create(SmallUserSchema, {
    id: "not-a-uuid",
    email: "bad-email",
    name: "A",
    age: 10,
    role: Role.UNSPECIFIED,
  });
}

function makeLargeBatch(n: number) {
  const items = [];
  for (let i = 0; i < n; i++) {
    items.push(
      create(OrderItemSchema, {
        itemId: "550e8400-e29b-41d4-a716-446655440000",
        sku: "SKU-1024",
        priceCents: 1999n,
        quantity: 2,
        tags: ["fast", "prio", "sale"],
      }),
    );
  }
  return create(LargeBatchSchema, {
    batchId: "550e8400-e29b-41d4-a716-446655440000",
    customerEmail: "buyer@easyp.tech",
    items,
  });
}

function makeCustomCELOrder() {
  const baseSec = 1_797_595_200n;
  const scores: number[] = [];
  for (let i = 0; i < 32; i++) {
    scores.push(i + 1);
  }
  return create(CustomCELOrderSchema, {
    createdAt: create(TimestampSchema, { seconds: baseSec, nanos: 0 }),
    deliverBy: create(TimestampSchema, { seconds: baseSec + 7200n, nanos: 0 }),
    subtotalCents: 50_000n,
    discountCents: 5_000n,
    scores,
  });
}

function makeNumericBulk(n: number) {
  const values: number[] = new Array<number>(n);
  for (let i = 0; i < n; i++) {
    values[i] = i * 0.25;
  }
  return create(NumericBulkSchema, { values });
}

function main(): void {
  const pvFast = createValidator({ failFast: true });
  const pvAll = createValidator({ failFast: false });

  const smallUser = makeSmallUser();
  const invalidSmallUser = makeInvalidSmallUser();
  const largeBatch = makeLargeBatch(1000);
  const celOrder = makeCustomCELOrder();
  const numericBulk = makeNumericBulk(10_000);

  // Sanity-check parity before timing.
  validateSmallUser(smallUser);
  if (pvFast.validate(SmallUserSchema, smallUser).kind !== "valid") {
    throw new Error("protovalidate rejected valid SmallUser");
  }
  validateLargeBatch(largeBatch);
  if (pvFast.validate(LargeBatchSchema, largeBatch).kind !== "valid") {
    throw new Error("protovalidate rejected valid LargeBatch");
  }
  validateCustomCELOrder(celOrder);
  if (pvFast.validate(CustomCELOrderSchema, celOrder).kind !== "valid") {
    throw new Error("protovalidate rejected valid CustomCELOrder");
  }
  validateNumericBulk(numericBulk);
  if (pvFast.validate(NumericBulkSchema, numericBulk).kind !== "valid") {
    throw new Error("protovalidate rejected valid NumericBulk");
  }

  console.log(`Node ${process.version} (${process.arch} ${process.platform})`);
  console.log("Head-to-head: protoc-gen-easyvalidate (TS) vs @bufbuild/protovalidate (v1.3.2)\n");

  printComparison(
    "SmallUser (valid)",
    measure("ev-small", () => validateSmallUser(smallUser)),
    measure("pv-small", () => {
      if (pvFast.validate(SmallUserSchema, smallUser).kind !== "valid") {
        throw new Error("unexpected");
      }
    }),
  );

  printComparison(
    "SmallUser (invalid, all)",
    measure("ev-small-err", () => {
      try {
        validateAllSmallUser(invalidSmallUser);
      } catch (e) {
        if (!(e instanceof ValidationError)) {
          throw e;
        }
      }
    }),
    measure("pv-small-err", () => {
      if (pvAll.validate(SmallUserSchema, invalidSmallUser).kind !== "invalid") {
        throw new Error("unexpected");
      }
    }),
  );

  printComparison(
    "LargeBatch (1,000 items)",
    measure("ev-large", () => validateLargeBatch(largeBatch)),
    measure("pv-large", () => {
      if (pvFast.validate(LargeBatchSchema, largeBatch).kind !== "valid") {
        throw new Error("unexpected");
      }
    }),
  );

  printComparison(
    "CustomCELOrder (3 CELs)",
    measure("ev-cel", () => validateCustomCELOrder(celOrder)),
    measure("pv-cel", () => {
      if (pvFast.validate(CustomCELOrderSchema, celOrder).kind !== "valid") {
        throw new Error("unexpected");
      }
    }),
  );

  printComparison(
    "NumericBulk (10K doubles)",
    measure("ev-num", () => validateNumericBulk(numericBulk)),
    measure("pv-num", () => {
      if (pvFast.validate(NumericBulkSchema, numericBulk).kind !== "valid") {
        throw new Error("unexpected");
      }
    }),
  );

  console.log("\nRuntime micro-benchmarks:");
  const utf8Sample = "Привет мир 🚀 easyvalidate";
  const expectedUtf8Bytes = Buffer.byteLength(utf8Sample, "utf8");
  const micros: BenchResult[] = [
    measure("isEmail (valid)", () => {
      if (!isEmail("alice.developer@easyp.tech")) throw new Error("unexpected");
    }),
    measure("isUuid (valid)", () => {
      if (!isUuid("550e8400-e29b-41d4-a716-446655440000")) throw new Error("unexpected");
    }),
    measure("isIpv6 (valid)", () => {
      if (!isIpv6("2001:db8:85a3::8a2e:370:7334")) throw new Error("unexpected");
    }),
    measure("utf8Len (64-char ASCII)", () => {
      if (utf8Len("abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ_-") !== 64) {
        throw new Error("unexpected");
      }
    }),
    measure("utf8ByteLen (UTF-8 + emoji)", () => {
      if (utf8ByteLen(utf8Sample) !== expectedUtf8Bytes) {
        throw new Error("unexpected");
      }
    }),
  ];
  for (const m of micros) {
    console.log(`  ${m.name.padEnd(28)} | ${fmtNs(m.nsPerOp).padStart(12)} (${fmtOps(m.opsPerSec).padStart(12)})`);
  }
}

main();
