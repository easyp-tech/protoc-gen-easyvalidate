import EasyValidateRuntime
import Foundation
import SwiftProtobuf
import XCTest
@testable import CustomPrefixInternal
import OrdersInline
import OrdersPackage

final class BasicSwiftTests: XCTestCase {
    private let fixedNow = EasyValidateRuntime.EVTimestamp(seconds: 1_800_000_000, nanos: 0)
    private let fixedNowInline = OrdersInline.EVTimestamp(seconds: 1_800_000_000, nanos: 0)

    private func makeValidPackageOrder() -> OrdersPackage.Orders_V1_CreateOrderRequest {
        var req = OrdersPackage.Orders_V1_CreateOrderRequest()
        req.customerEmail = "alice@easyp.tech"
        req.totalCents = 2_500
        req.status = .confirmed
        req.shipping.city = "Tbilisi"
        req.shipping.postalCode = "01001"
        // internalNotes intentionally empty — skipped via skipped_fields: ["internal_notes"]!
        req.createdAt.seconds = 1_799_999_000
        req.deliverBy.seconds = 1_800_003_600
        req.expiresAt.seconds = 1_800_010_000
        return req
    }

    private func makeValidInlineOrder() -> OrdersInline.Orders_V1_CreateOrderRequest {
        var req = OrdersInline.Orders_V1_CreateOrderRequest()
        req.customerEmail = "alice@easyp.tech"
        req.totalCents = 2_500
        req.status = .confirmed
        req.shipping.city = "Tbilisi"
        req.shipping.postalCode = "01001"
        req.createdAt.seconds = 1_799_999_000
        req.deliverBy.seconds = 1_800_003_600
        req.expiresAt.seconds = 1_800_010_000
        return req
    }

    // MARK: - runtime=package tests

    func testPackageValidOrderAndSkippedFieldsAndWithNow() throws {
        let req = makeValidPackageOrder()
        try req.validate(options: EasyValidateRuntime.ValidateOptions(now: fixedNow))

        // Expired relative to pinned clock -> ORD_ORDER_EXPIRED
        var expired = req
        expired.expiresAt.seconds = 1_799_999_999
        XCTAssertThrowsError(try expired.validate(options: EasyValidateRuntime.ValidateOptions(now: fixedNow))) { err in
            guard let ve = err as? EasyValidateRuntime.ValidationError else {
                return XCTFail("expected ValidationError, got \(err)")
            }
            XCTAssertTrue(ve.hasCode(OrdersPackage.Orders_V1_OrdersValidationCodes.ordOrderExpired))
            XCTAssertTrue(ve.hasRuleID("timestamp.gt_now"))
        }
    }

    func testPackageDualCodesContextsShadowNestedCELAndFieldMask() throws {
        var req = makeValidPackageOrder()
        req.customerEmail = "not-an-email"
        req.shipping.postalCode = "BAD"
        req.promoCode = "INVALID" // shadow rule
        req.deliverBy.seconds = req.createdAt.seconds - 10 // CEL violation

        // Default context ("create"), without shadow rules -> collects email, nested postal, CEL; skips shadow promo & patch id.
        XCTAssertThrowsError(try req.validate(options: EasyValidateRuntime.ValidateOptions(
            failFast: false,
            now: fixedNow
        ))) { err in
            guard let ve = err as? EasyValidateRuntime.ValidationError else {
                return XCTFail("expected ValidationError")
            }
            XCTAssertTrue(ve.hasCode(OrdersPackage.Orders_V1_OrdersValidationCodes.ordCustomerEmailInvalid))
            XCTAssertTrue(ve.hasCode(OrdersPackage.Orders_V1_OrdersValidationCodes.ordShipPostalInvalid))
            XCTAssertTrue(ve.hasCode(OrdersPackage.Orders_V1_OrdersValidationCodes.ordDeliveryWindowInvalid))
            XCTAssertFalse(ve.hasCode(OrdersPackage.Orders_V1_OrdersValidationCodes.ordPromoCodeShadow))
            XCTAssertFalse(ve.hasCode(OrdersPackage.Orders_V1_OrdersValidationCodes.ordIdInvalid))
            let emailViol = ve.violations.first { $0.code == OrdersPackage.Orders_V1_OrdersValidationCodes.ordCustomerEmailInvalid }
            XCTAssertEqual(emailViol?.ruleID, "string.email")
            XCTAssertEqual(emailViol?.message, "Provide a valid customer email address")
        }

        // Enable shadow rules + "patch" context -> requires UUID id & reports shadow promo violation, skips create-only email.
        XCTAssertThrowsError(try req.validate(options: EasyValidateRuntime.ValidateOptions(
            failFast: false,
            contexts: ["patch"],
            includeShadow: true,
            now: fixedNow
        ))) { err in
            guard let ve = err as? EasyValidateRuntime.ValidationError else {
                return XCTFail("expected ValidationError")
            }
            XCTAssertTrue(ve.hasCode(OrdersPackage.Orders_V1_OrdersValidationCodes.ordIdInvalid))
            XCTAssertTrue(ve.hasCode(OrdersPackage.Orders_V1_OrdersValidationCodes.ordPromoCodeShadow))
            XCTAssertFalse(ve.hasCode(OrdersPackage.Orders_V1_OrdersValidationCodes.ordCustomerEmailInvalid))
            let promoViol = ve.violations.first { $0.code == OrdersPackage.Orders_V1_OrdersValidationCodes.ordPromoCodeShadow }
            XCTAssertEqual(promoViol?.shadow, true)
        }

        // Message-level FieldMask (`update_mask`) restricts validation strictly to total_cents (valid!).
        var masked = req
        masked.deliverBy.seconds = masked.createdAt.seconds + 100
        masked.updateMask.paths = ["total_cents"]
        try masked.validate(options: EasyValidateRuntime.ValidateOptions(now: fixedNow))
    }

    func testPackageBufValidatePGVRecursiveAndEmitEmpty() throws {
        // buf.validate dialect
        var profile = OrdersPackage.Orders_V1_BufProfile()
        profile.handle = "alice_dev"
        profile.email = "alice@easyp.tech"
        profile.tags = ["swift", "grpc"]
        try profile.validate()

        profile.tags = ["dup", "dup"]
        XCTAssertThrowsError(try profile.validateAll()) { err in
            guard let ve = err as? EasyValidateRuntime.ValidationError else { return XCTFail() }
            XCTAssertTrue(ve.hasRuleID("repeated.unique"))
        }

        // PGV dialect
        var payment = OrdersPackage.Orders_V1_LegacyPayment()
        payment.currency = "USD"
        payment.amountCents = 500
        try payment.validate()

        payment.currency = "BTC"
        payment.amountCents = 0
        XCTAssertThrowsError(try payment.validateAll()) { err in
            guard let ve = err as? EasyValidateRuntime.ValidationError else { return XCTFail() }
            XCTAssertEqual(ve.violations.count, 2)
            XCTAssertTrue(ve.hasRuleID("string.in"))
            XCTAssertTrue(ve.hasRuleID("int64.gt"))
        }

        // Recursive OrgNode
        var leaf = OrdersPackage.Orders_V1_OrgNode()
        leaf.code = "bad!"
        var mid = OrdersPackage.Orders_V1_OrgNode()
        mid.code = "ENG"
        mid.children = [leaf]
        var root = OrdersPackage.Orders_V1_OrgNode()
        root.code = "HQ"
        root.children = [mid]

        XCTAssertThrowsError(try root.validate()) { err in
            guard let ve = err as? EasyValidateRuntime.ValidationError else { return XCTFail() }
            XCTAssertEqual(ve.violations.first?.fieldPathString, "children[0].children[0].code")
            XCTAssertTrue(ve.hasCode(OrdersPackage.Orders_V1_OrdersValidationCodes.ordOrgCodeInvalid))
        }

        // emit_empty=true -> AuditMarker conforms to Validatable
        var marker = OrdersPackage.Orders_V1_AuditMarker()
        marker.traceID = "trace-123"
        try marker.validate()
    }

    // MARK: - runtime=inline tests (zero EasyValidateRuntime package dependency!)

    func testInlineModeFullParity() throws {
        let req = makeValidInlineOrder()
        try req.validate(options: OrdersInline.ValidateOptions(now: fixedNowInline))

        var bad = req
        bad.customerEmail = "bad"
        bad.shipping.postalCode = "12"
        bad.promoCode = "NOPE"
        XCTAssertThrowsError(try bad.validate(options: OrdersInline.ValidateOptions(
            failFast: false,
            includeShadow: true,
            now: fixedNowInline
        ))) { err in
            guard let ve = err as? OrdersInline.ValidationError else {
                return XCTFail("expected OrdersInline.ValidationError, got \(err)")
            }
            XCTAssertTrue(ve.hasCode(OrdersInline.Orders_V1_OrdersValidationCodes.ordCustomerEmailInvalid))
            XCTAssertTrue(ve.hasCode(OrdersInline.Orders_V1_OrdersValidationCodes.ordShipPostalInvalid))
            XCTAssertTrue(ve.hasCode(OrdersInline.Orders_V1_OrdersValidationCodes.ordPromoCodeShadow))
        }

        // PGV + recursive + emit_empty in inline mode
        var payment = OrdersInline.Orders_V1_LegacyPayment()
        payment.currency = "EUR"
        payment.amountCents = 100
        try payment.validate()

        var child = OrdersInline.Orders_V1_OrgNode()
        child.code = "SUB"
        var root = OrdersInline.Orders_V1_OrgNode()
        root.code = "HQ"
        root.children = [child]
        try root.validate()

        let marker = OrdersInline.Orders_V1_AuditMarker()
        try marker.validate()
    }

    // MARK: - swift_prefix + swift_visibility=internal + emit_empty=false

    func testSwiftPrefixInternalVisibilityAndEmitEmptyFalse() throws {
        var item = CPXInternalItem()
        item.sku = "ABC-1234"
        item.count = 5
        try item.validate()

        item.sku = "invalid"
        item.count = 0
        XCTAssertThrowsError(try item.validateAll()) { err in
            guard let ve = err as? EasyValidateRuntime.ValidationError else {
                return XCTFail("expected ValidationError")
            }
            XCTAssertTrue(ve.hasCode(CPXItemValidationCodes.skuInvalid))
            XCTAssertTrue(ve.hasRuleID("int32.gt"))
        }

        // emit_empty=false: CPXUnusedAuditNote must NOT conform to EasyValidateRuntime.Validatable.
        let note: Any = CPXUnusedAuditNote()
        XCTAssertNil(note as? any EasyValidateRuntime.Validatable)
    }
}
