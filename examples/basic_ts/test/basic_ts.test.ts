import test from "node:test";
import assert from "node:assert/strict";
import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema, TimestampSchema } from "@bufbuild/protobuf/wkt";
import {
  ConnectValidationError,
  ValidationError as PkgValidationError,
  createValidateInterceptor,
} from "@easyp-tech/validate-runtime";
import type { ConnectRequestLike } from "@easyp-tech/validate-runtime";

import * as pkgPb from "../gen_pkg/orders/v1/orders_pb.js";
import * as pkgVal from "../gen_pkg/orders/v1/orders_validate.js";

import * as inlineRt from "../gen_inline/_easyvalidate_runtime.js";
import * as inlinePb from "../gen_inline/orders/v1/orders_pb.js";
import * as inlineVal from "../gen_inline/orders/v1/orders_validate.js";

import * as noEmptyVal from "../gen_no_empty/orders/v1/orders_validate.js";

interface ModeHarness {
  readonly label: string;
  readonly pb: typeof pkgPb;
  readonly val: typeof pkgVal;
  readonly ValidationErrorCtor: typeof PkgValidationError;
}

const MODES: readonly ModeHarness[] = [
  {
    label: "runtime=package",
    pb: pkgPb,
    val: pkgVal,
    ValidationErrorCtor: PkgValidationError,
  },
  {
    label: "runtime=inline",
    pb: inlinePb as unknown as typeof pkgPb,
    val: inlineVal as unknown as typeof pkgVal,
    ValidationErrorCtor: inlineRt.ValidationError as unknown as typeof PkgValidationError,
  },
];

function makeTs(unixSeconds: bigint) {
  return create(TimestampSchema, { seconds: unixSeconds, nanos: 0 });
}

function expectValidationError(
  ctor: typeof PkgValidationError,
  fn: () => void,
): PkgValidationError {
  try {
    fn();
  } catch (err) {
    assert.ok(err instanceof ctor, `expected ValidationError, got ${String(err)}`);
    return err;
  }
  assert.fail("expected validation to throw ValidationError, but it succeeded");
}

for (const mode of MODES) {
  const { label, pb, val, ValidationErrorCtor } = mode;

  test(`[${label}] val.v1 happy path + default_contexts + skipped_fields + nested + WithNow`, () => {
    const fixedNow = new Date("2026-12-01T12:00:00Z");
    const baseSec = BigInt(Math.floor(fixedNow.getTime() / 1000));

    const req = create(pb.CreateOrderRequestSchema, {
      customerEmail: "buyer@easyp.tech",
      totalCents: 2500n,
      status: pb.OrderStatus.CONFIRMED,
      shipping: create(pb.ShippingAddressSchema, {
        city: "Amsterdam",
        postalCode: "10112",
        internalNotes: "", // skipped via field-level skipped_fields on shipping
      }),
      createdAt: makeTs(baseSec - 60n),
      deliverBy: makeTs(baseSec + 3600n),
      expiresAt: makeTs(baseSec + 7200n),
    });

    assert.doesNotThrow(() => val.validateCreateOrderRequestWithOptions(req, { now: fixedNow }));
  });

  test(`[${label}] dual codes, custom error_message, AOT CEL, nested rule, and WithNow failure`, () => {
    const fixedNow = new Date("2026-12-01T12:00:00Z");
    const baseSec = BigInt(Math.floor(fixedNow.getTime() / 1000));

    const bad = create(pb.CreateOrderRequestSchema, {
      customerEmail: "not-an-email",
      totalCents: -10n,
      status: pb.OrderStatus.UNSPECIFIED,
      shipping: create(pb.ShippingAddressSchema, {
        city: "A",
        postalCode: "ABCDE", // violates message-level nested rule
      }),
      createdAt: makeTs(baseSec + 100n),
      deliverBy: makeTs(baseSec - 100n), // violates CEL order.delivery_window
      expiresAt: makeTs(baseSec - 10n), // violates gt_now relative to fixedNow
    });

    const err = expectValidationError(ValidationErrorCtor, () =>
      val.validateCreateOrderRequestWithOptions(bad, { failFast: false, now: fixedNow }),
    );

    assert.equal(val.CODE_ORD_CUSTOMER_EMAIL_INVALID, "ORD_CUSTOMER_EMAIL_INVALID");
    assert.ok(err.hasCode(val.CODE_ORD_CUSTOMER_EMAIL_INVALID));
    assert.ok(err.hasCode(val.CODE_ORD_TOTAL_OUT_OF_RANGE));
    assert.ok(err.hasCode(val.CODE_ORD_SHIP_CITY_INVALID));
    assert.ok(err.hasCode(val.CODE_ORD_SHIP_POSTAL_INVALID));
    assert.ok(err.hasCode(val.CODE_ORD_DELIVERY_WINDOW_INVALID));
    assert.ok(err.hasCode(val.CODE_ORD_ORDER_EXPIRED));
    assert.ok(err.hasRuleId("string.email"));
    assert.ok(err.hasRuleId("order.delivery_window"));
    assert.ok(err.hasRuleId("timestamp.gt_now"));

    const emailViolation = err.violations.find((v) => v.code === val.CODE_ORD_CUSTOMER_EMAIL_INVALID);
    assert.equal(emailViolation?.message, "Provide a valid customer email address");
    assert.ok(err.codes().includes(val.CODE_ORD_SHIP_POSTAL_INVALID));
    assert.ok(err.fieldViolations().some((fv) => fv.field === "shipping.postal_code"));
  });

  test(`[${label}] contexts switching (create vs patch)`, () => {
    const fixedNow = new Date("2026-12-01T12:00:00Z");
    const baseSec = BigInt(Math.floor(fixedNow.getTime() / 1000));

    // Valid for "patch" context: id is UUID, customer_email is empty (only validated in "create").
    const patchReq = create(pb.CreateOrderRequestSchema, {
      id: "550e8400-e29b-41d4-a716-446655440000",
      totalCents: 100n,
      status: pb.OrderStatus.PENDING,
      expiresAt: makeTs(baseSec + 60n),
    });

    // Default context is "create" -> fails on missing customer_email.
    const defaultErr = expectValidationError(ValidationErrorCtor, () =>
      val.validateCreateOrderRequestWithOptions(patchReq, { now: fixedNow }),
    );
    assert.ok(defaultErr.hasCode(val.CODE_ORD_CUSTOMER_EMAIL_INVALID));

    // Explicit "patch" context -> passes!
    assert.doesNotThrow(() =>
      val.validateCreateOrderRequestWithOptions(patchReq, {
        contexts: ["patch"],
        now: fixedNow,
      }),
    );

    // Explicit "patch" context with invalid UUID -> fails with ORD_ID_INVALID.
    patchReq.id = "bad-uuid";
    const patchErr = expectValidationError(ValidationErrorCtor, () =>
      val.validateCreateOrderRequestWithOptions(patchReq, {
        contexts: ["patch"],
        now: fixedNow,
      }),
    );
    assert.ok(patchErr.hasCode(val.CODE_ORD_ID_INVALID));
  });

  test(`[${label}] shadow rules hidden by default and surfaced with includeShadow`, () => {
    const fixedNow = new Date("2026-12-01T12:00:00Z");
    const baseSec = BigInt(Math.floor(fixedNow.getTime() / 1000));

    const req = create(pb.CreateOrderRequestSchema, {
      customerEmail: "buyer@easyp.tech",
      totalCents: 500n,
      status: pb.OrderStatus.CONFIRMED,
      promoCode: "INVALID-PROMO",
      expiresAt: makeTs(baseSec + 60n),
    });

    assert.doesNotThrow(() => val.validateCreateOrderRequestWithOptions(req, { now: fixedNow }));

    const shadowErr = expectValidationError(ValidationErrorCtor, () =>
      val.validateCreateOrderRequestWithOptions(req, {
        includeShadow: true,
        now: fixedNow,
      }),
    );
    assert.ok(shadowErr.hasCode(val.CODE_ORD_PROMO_CODE_SHADOW));
    assert.equal(shadowErr.violations[0]?.shadow, true);
  });

  test(`[${label}] FieldMask (message field_mask_field and opts.fieldMask) + opts.skippedFields`, () => {
    const fixedNow = new Date("2026-12-01T12:00:00Z");

    // Only total_cents is valid; customer_email and status are invalid, but update_mask limits check to total_cents.
    const maskedReq = create(pb.CreateOrderRequestSchema, {
      customerEmail: "bad",
      totalCents: 4200n,
      status: pb.OrderStatus.UNSPECIFIED,
      updateMask: create(FieldMaskSchema, { paths: ["total_cents"] }),
    });
    assert.doesNotThrow(() => val.validateCreateOrderRequestWithOptions(maskedReq, { now: fixedNow }));

    // opts.fieldMask overrides embedded mask when provided.
    const maskErr = expectValidationError(ValidationErrorCtor, () =>
      val.validateCreateOrderRequestWithOptions(maskedReq, {
        fieldMask: ["customer_email"],
        now: fixedNow,
      }),
    );
    assert.equal(maskErr.violations.length, 1);
    assert.ok(maskErr.hasCode(val.CODE_ORD_CUSTOMER_EMAIL_INVALID));

    // opts.skippedFields skips specific fields.
    const noMaskReq = create(pb.CreateOrderRequestSchema, {
      customerEmail: "bad",
      totalCents: 4200n,
      status: pb.OrderStatus.CONFIRMED,
      expiresAt: makeTs(BigInt(Math.floor(fixedNow.getTime() / 1000)) + 60n),
    });
    assert.doesNotThrow(() =>
      val.validateCreateOrderRequestWithOptions(noMaskReq, {
        skippedFields: ["customer_email"],
        now: fixedNow,
      }),
    );
  });

  test(`[${label}] buf.validate dialect (BufProfile)`, () => {
    const ok = create(pb.BufProfileSchema, {
      handle: "alice_dev",
      email: "alice@easyp.tech",
      tags: ["ts", "proto"],
    });
    assert.doesNotThrow(() => val.validateBufProfile(ok));

    const bad = create(pb.BufProfileSchema, {
      handle: "X",
      email: "not-email",
      tags: ["dup", "dup"],
    });
    const err = expectValidationError(ValidationErrorCtor, () => val.validateAllBufProfile(bad));
    assert.ok(err.hasRuleId("string.min_len"));
    assert.ok(err.hasRuleId("string.pattern"));
    assert.ok(err.hasRuleId("string.email"));
    assert.ok(err.hasRuleId("repeated.unique"));
  });

  test(`[${label}] PGV dialect (LegacyPayment)`, () => {
    const ok = create(pb.LegacyPaymentSchema, {
      currency: "EUR",
      amountCents: 9900n,
    });
    assert.doesNotThrow(() => val.validateLegacyPayment(ok));

    const bad = create(pb.LegacyPaymentSchema, {
      currency: "JPY",
      amountCents: 0n,
    });
    const err = expectValidationError(ValidationErrorCtor, () => val.validateAllLegacyPayment(bad));
    assert.ok(err.hasRuleId("string.in"));
    assert.ok(err.hasRuleId("int64.gt"));
  });

  test(`[${label}] recursive messages (OrgNode)`, () => {
    const tree = create(pb.OrgNodeSchema, {
      code: "ROOT",
      children: [
        create(pb.OrgNodeSchema, {
          code: "ENG",
          children: [
            create(pb.OrgNodeSchema, {
              code: "invalid-leaf",
            }),
          ],
        }),
      ],
    });
    const err = expectValidationError(ValidationErrorCtor, () => val.validateAllOrgNode(tree));
    assert.equal(err.violations.length, 1);
    assert.equal(err.violations[0]?.fieldPathString(), "children[0].children[0].code");
    assert.equal(err.violations[0]?.code, val.CODE_ORD_ORG_CODE_INVALID);
  });

  test(`[${label}] emit_empty=true generates callable validator for AuditMarker`, () => {
    const marker = create(pb.AuditMarkerSchema, { traceId: "trace-123" });
    assert.doesNotThrow(() => val.validateAuditMarker(marker));
    assert.doesNotThrow(() => val.validateAllAuditMarker(marker));
  });
}

test("emit_empty=false omits AuditMarker validator while keeping validated messages", () => {
  assert.equal("validateAuditMarker" in noEmptyVal, false);
  assert.equal(typeof noEmptyVal.validateCreateOrderRequest, "function");
});

test("Connect-ES validation interceptor validates incoming unary requests", async () => {
  const interceptor = createValidateInterceptor({
    "orders.v1.LegacyPayment": (m) => pkgVal.validateLegacyPayment(m as pkgPb.LegacyPayment),
  });

  let called = false;
  const wrapped = interceptor(async (req: ConnectRequestLike) => {
    called = true;
    return req;
  });

  const validPayment = create(pkgPb.LegacyPaymentSchema, {
    currency: "USD",
    amountCents: 100n,
  });
  await wrapped({ stream: false, message: validPayment });
  assert.equal(called, true);

  const invalidPayment = create(pkgPb.LegacyPaymentSchema, {
    currency: "BAD",
    amountCents: -1n,
  });
  await assert.rejects(
    async () => wrapped({ stream: false, message: invalidPayment }),
    (err: unknown) =>
      err instanceof ConnectValidationError &&
      err.code === 3 &&
      err.validationError.hasRuleId("string.in"),
  );
});
