import 'dart:io';

import 'package:easyvalidate_basic_dart/gen_inline/_easyvalidate_runtime.dart'
    as inline_rt;
import 'package:easyvalidate_basic_dart/gen_inline/orders/v1/orders.pb.dart'
    as inline_pb;
import 'package:easyvalidate_basic_dart/gen_inline/orders/v1/orders.validate.dart'
    as inline_val;
import 'package:easyvalidate_basic_dart/gen_no_empty/orders/v1/orders.pb.dart'
    as no_empty_pb;
import 'package:easyvalidate_basic_dart/gen_no_empty/orders/v1/orders.validate.dart'
    as no_empty_val;
import 'package:easyvalidate_basic_dart/gen_pkg/orders/v1/orders.pb.dart'
    as pkg_pb;
import 'package:easyvalidate_basic_dart/gen_pkg/orders/v1/orders.validate.dart'
    as pkg_val;
import 'package:easyvalidate_runtime/easyvalidate_runtime.dart' as pkg_rt;
import 'package:fixnum/fixnum.dart';
import 'package:protobuf/well_known_types/google/protobuf/field_mask.pb.dart';
import 'package:protobuf/well_known_types/google/protobuf/timestamp.pb.dart';
import 'package:test/test.dart';

Timestamp _ts(int unixSeconds) => Timestamp()
  ..seconds = Int64(unixSeconds)
  ..nanos = 0;

void main() {
  final fixedNow = DateTime.utc(2026, 12, 1, 12, 0, 0);
  final baseSec = fixedNow.millisecondsSinceEpoch ~/ 1000;

  group('runtime=package', () {
    test(
      'val.v1 happy path + default_contexts + skipped_fields + nested + WithNow',
      () {
        final req = pkg_pb.CreateOrderRequest(
          customerEmail: 'buyer@easyp.tech',
          totalCents: Int64(2500),
          status: pkg_pb.OrderStatus.ORDER_STATUS_CONFIRMED,
          shipping: pkg_pb.ShippingAddress(
            city: 'Amsterdam',
            postalCode: '10112',
            internalNotes: '', // skipped via field-level skipped_fields
          ),
          createdAt: _ts(baseSec - 60),
          deliverBy: _ts(baseSec + 3600),
          expiresAt: _ts(baseSec + 7200),
        );

        expect(
          () => pkg_val.CreateOrderRequestValidation(req).validateWithOptions(
            pkg_rt.ValidateOptions(now: fixedNow),
          ),
          returnsNormally,
        );
      },
    );

    test(
      'dual codes, custom error_message, UTF-8 codepoint min_len, AOT CEL, nested rule, WithNow',
      () {
        final bad = pkg_pb.CreateOrderRequest(
          customerEmail: 'not-an-email',
          totalCents: Int64(-10),
          status: pkg_pb.OrderStatus.ORDER_STATUS_UNSPECIFIED,
          shipping: pkg_pb.ShippingAddress(
            // Single surrogate-pair emoji: UTF-16 length == 2, Unicode code points == 1 (< min_len 2).
            city: '🚀',
            postalCode: 'ABCDE',
          ),
          createdAt: _ts(baseSec + 100),
          deliverBy: _ts(baseSec - 100),
          expiresAt: _ts(baseSec - 10),
        );

        late pkg_rt.ValidationError err;
        try {
          pkg_val.CreateOrderRequestValidation(bad).validateWithOptions(
            pkg_rt.ValidateOptions(failFast: false, now: fixedNow),
          );
          fail('expected ValidationError');
        } on pkg_rt.ValidationError catch (e) {
          err = e;
        }

        expect(
          pkg_val.OrdersValidationCodes.ordCustomerEmailInvalid,
          equals('ORD_CUSTOMER_EMAIL_INVALID'),
        );
        expect(
          pkg_val.codeOrdCustomerEmailInvalid,
          equals(pkg_val.OrdersValidationCodes.ordCustomerEmailInvalid),
        );
        expect(err.hasCode(pkg_val.codeOrdCustomerEmailInvalid), isTrue);
        expect(err.hasCode(pkg_val.codeOrdTotalOutOfRange), isTrue);
        expect(err.hasCode(pkg_val.codeOrdShipCityInvalid), isTrue);
        expect(err.hasCode(pkg_val.codeOrdShipPostalInvalid), isTrue);
        expect(err.hasCode(pkg_val.codeOrdDeliveryWindowInvalid), isTrue);
        expect(err.hasCode(pkg_val.codeOrdOrderExpired), isTrue);
        expect(err.hasRuleId('string.email'), isTrue);
        expect(err.hasRuleId('string.min_len'), isTrue);
        expect(err.hasRuleId('order.delivery_window'), isTrue);
        expect(err.hasRuleId('timestamp.gt_now'), isTrue);

        final emailV = err.violations.firstWhere(
          (v) => v.code == pkg_val.codeOrdCustomerEmailInvalid,
        );
        expect(emailV.message, equals('Provide a valid customer email address'));
        expect(err.codes(), contains(pkg_val.codeOrdShipPostalInvalid));
        expect(
          err.fieldViolations().any((fv) => fv.field == 'shipping.postal_code'),
          isTrue,
        );
      },
    );

    test('contexts switching (create vs patch)', () {
      final patchReq = pkg_pb.CreateOrderRequest(
        id: '550e8400-e29b-41d4-a716-446655440000',
        totalCents: Int64(100),
        status: pkg_pb.OrderStatus.ORDER_STATUS_PENDING,
        expiresAt: _ts(baseSec + 60),
      );

      expect(
        () => pkg_val.CreateOrderRequestValidation(patchReq).validateWithOptions(
          pkg_rt.ValidateOptions(now: fixedNow),
        ),
        throwsA(
          isA<pkg_rt.ValidationError>().having(
            (e) => e.hasCode(pkg_val.codeOrdCustomerEmailInvalid),
            'hasCode(customer_email)',
            isTrue,
          ),
        ),
      );

      expect(
        () => pkg_val.CreateOrderRequestValidation(patchReq).validateWithOptions(
          pkg_rt.ValidateOptions(contexts: const ['patch'], now: fixedNow),
        ),
        returnsNormally,
      );

      patchReq.id = 'bad-uuid';
      expect(
        () => pkg_val.CreateOrderRequestValidation(patchReq).validateWithOptions(
          pkg_rt.ValidateOptions(contexts: const ['patch'], now: fixedNow),
        ),
        throwsA(
          isA<pkg_rt.ValidationError>().having(
            (e) => e.hasCode(pkg_val.codeOrdIdInvalid),
            'hasCode(id)',
            isTrue,
          ),
        ),
      );
    });

    test('shadow rules hidden by default and surfaced with includeShadow', () {
      final req = pkg_pb.CreateOrderRequest(
        customerEmail: 'buyer@easyp.tech',
        totalCents: Int64(500),
        status: pkg_pb.OrderStatus.ORDER_STATUS_CONFIRMED,
        promoCode: 'INVALID-PROMO',
        expiresAt: _ts(baseSec + 60),
      );

      expect(
        () => pkg_val.CreateOrderRequestValidation(req).validateWithOptions(
          pkg_rt.ValidateOptions(now: fixedNow),
        ),
        returnsNormally,
      );

      expect(
        () => pkg_val.CreateOrderRequestValidation(req).validateWithOptions(
          pkg_rt.ValidateOptions(includeShadow: true, now: fixedNow),
        ),
        throwsA(
          isA<pkg_rt.ValidationError>()
              .having(
                (e) => e.hasCode(pkg_val.codeOrdPromoCodeShadow),
                'hasCode(promo)',
                isTrue,
              )
              .having((e) => e.violations.first.shadow, 'shadow', isTrue),
        ),
      );
    });

    test('FieldMask (field_mask_field and options.fieldMask) + skippedFields', () {
      final maskedReq = pkg_pb.CreateOrderRequest(
        customerEmail: 'bad',
        totalCents: Int64(4200),
        status: pkg_pb.OrderStatus.ORDER_STATUS_UNSPECIFIED,
        updateMask: FieldMask(paths: const ['total_cents']),
      );
      expect(
        () => pkg_val.CreateOrderRequestValidation(maskedReq)
            .validateWithOptions(pkg_rt.ValidateOptions(now: fixedNow)),
        returnsNormally,
      );

      expect(
        () => pkg_val.CreateOrderRequestValidation(maskedReq)
            .validateWithOptions(
          pkg_rt.ValidateOptions(
            fieldMask: const ['customer_email'],
            now: fixedNow,
          ),
        ),
        throwsA(
          isA<pkg_rt.ValidationError>()
              .having((e) => e.violations.length, 'count', 1)
              .having(
                (e) => e.hasCode(pkg_val.codeOrdCustomerEmailInvalid),
                'hasCode',
                isTrue,
              ),
        ),
      );

      final noMaskReq = pkg_pb.CreateOrderRequest(
        customerEmail: 'bad',
        totalCents: Int64(4200),
        status: pkg_pb.OrderStatus.ORDER_STATUS_CONFIRMED,
        expiresAt: _ts(baseSec + 60),
      );
      expect(
        () => pkg_val.CreateOrderRequestValidation(noMaskReq)
            .validateWithOptions(
          pkg_rt.ValidateOptions(
            skippedFields: const ['customer_email'],
            now: fixedNow,
          ),
        ),
        returnsNormally,
      );
    });

    test('buf.validate dialect (BufProfile)', () {
      final ok = pkg_pb.BufProfile(
        handle: 'alice_dev',
        email: 'alice@easyp.tech',
        tags: const ['dart', 'proto'],
      );
      expect(() => pkg_val.BufProfileValidation(ok).validate(), returnsNormally);

      final bad = pkg_pb.BufProfile(
        handle: 'X',
        email: 'not-email',
        tags: const ['dup', 'dup'],
      );
      expect(
        () => pkg_val.BufProfileValidation(bad).validateAll(),
        throwsA(
          isA<pkg_rt.ValidationError>()
              .having((e) => e.hasRuleId('string.min_len'), 'min_len', isTrue)
              .having((e) => e.hasRuleId('string.pattern'), 'pattern', isTrue)
              .having((e) => e.hasRuleId('string.email'), 'email', isTrue)
              .having((e) => e.hasRuleId('repeated.unique'), 'unique', isTrue),
        ),
      );
    });

    test('PGV dialect (LegacyPayment)', () {
      final ok = pkg_pb.LegacyPayment(
        currency: 'EUR',
        amountCents: Int64(9900),
      );
      expect(
        () => pkg_val.LegacyPaymentValidation(ok).validate(),
        returnsNormally,
      );

      final bad = pkg_pb.LegacyPayment(
        currency: 'JPY',
        amountCents: Int64.ZERO,
      );
      expect(
        () => pkg_val.LegacyPaymentValidation(bad).validateAll(),
        throwsA(
          isA<pkg_rt.ValidationError>()
              .having((e) => e.hasRuleId('string.in'), 'in', isTrue)
              .having((e) => e.hasRuleId('int64.gt'), 'gt', isTrue),
        ),
      );
    });

    test('recursive messages (OrgNode)', () {
      final tree = pkg_pb.OrgNode(
        code: 'ROOT',
        children: [
          pkg_pb.OrgNode(
            code: 'ENG',
            children: [
              pkg_pb.OrgNode(code: 'invalid-leaf'),
            ],
          ),
        ],
      );
      expect(
        () => pkg_val.OrgNodeValidation(tree).validateAll(),
        throwsA(
          isA<pkg_rt.ValidationError>()
              .having((e) => e.violations.length, 'count', 1)
              .having(
                (e) => e.violations.first.fieldPathString(),
                'path',
                'children[0].children[0].code',
              )
              .having(
                (e) => e.violations.first.code,
                'code',
                pkg_val.codeOrdOrgCodeInvalid,
              ),
        ),
      );
    });

    test('emit_empty=true generates callable validator for AuditMarker', () {
      final marker = pkg_pb.AuditMarker(traceId: 'trace-123');
      expect(
        () => pkg_val.AuditMarkerValidation(marker).validate(),
        returnsNormally,
      );
      expect(
        () => pkg_val.AuditMarkerValidation(marker).validateAll(),
        returnsNormally,
      );
    });
  });

  group('runtime=inline', () {
    test('self-contained inline validator has zero package:easyvalidate_runtime import', () {
      final src = File('lib/gen_inline/orders/v1/orders.validate.dart')
          .readAsStringSync();
      expect(src, isNot(contains('package:easyvalidate_runtime')));
      expect(src, contains('../../_easyvalidate_runtime.dart'));

      final rtSrc =
          File('lib/gen_inline/_easyvalidate_runtime.dart').readAsStringSync();
      expect(rtSrc, isNot(contains('dart:io')));
      expect(rtSrc, isNot(contains('dart:ffi')));
    });

    test('val.v1 happy path + failure + dual codes + contexts + shadow + FieldMask', () {
      final ok = inline_pb.CreateOrderRequest(
        customerEmail: 'buyer@easyp.tech',
        totalCents: Int64(2500),
        status: inline_pb.OrderStatus.ORDER_STATUS_CONFIRMED,
        shipping: inline_pb.ShippingAddress(
          city: 'Amsterdam',
          postalCode: '10112',
          internalNotes: '',
        ),
        createdAt: _ts(baseSec - 60),
        deliverBy: _ts(baseSec + 3600),
        expiresAt: _ts(baseSec + 7200),
      );
      expect(
        () => inline_val.CreateOrderRequestValidation(ok).validateWithOptions(
          inline_rt.ValidateOptions(now: fixedNow),
        ),
        returnsNormally,
      );

      final bad = inline_pb.CreateOrderRequest(
        customerEmail: 'not-an-email',
        totalCents: Int64(-10),
        status: inline_pb.OrderStatus.ORDER_STATUS_UNSPECIFIED,
        shipping: inline_pb.ShippingAddress(city: '🚀', postalCode: 'ABCDE'),
        promoCode: 'INVALID-PROMO',
        createdAt: _ts(baseSec + 100),
        deliverBy: _ts(baseSec - 100),
        expiresAt: _ts(baseSec - 10),
      );
      expect(
        () => inline_val.CreateOrderRequestValidation(bad).validateWithOptions(
          inline_rt.ValidateOptions(
            failFast: false,
            includeShadow: true,
            now: fixedNow,
          ),
        ),
        throwsA(
          isA<inline_rt.ValidationError>()
              .having(
                (e) => e.hasCode(inline_val.codeOrdCustomerEmailInvalid),
                'email',
                isTrue,
              )
              .having(
                (e) => e.hasCode(inline_val.codeOrdShipCityInvalid),
                'city',
                isTrue,
              )
              .having(
                (e) => e.hasCode(inline_val.codeOrdShipPostalInvalid),
                'postal',
                isTrue,
              )
              .having(
                (e) => e.hasCode(inline_val.codeOrdDeliveryWindowInvalid),
                'cel',
                isTrue,
              )
              .having(
                (e) => e.hasCode(inline_val.codeOrdOrderExpired),
                'expired',
                isTrue,
              )
              .having(
                (e) => e.hasCode(inline_val.codeOrdPromoCodeShadow),
                'shadow',
                isTrue,
              ),
        ),
      );

      // Context switching + FieldMask in inline mode.
      final patchReq = inline_pb.CreateOrderRequest(
        id: '550e8400-e29b-41d4-a716-446655440000',
        totalCents: Int64(100),
        status: inline_pb.OrderStatus.ORDER_STATUS_PENDING,
        expiresAt: _ts(baseSec + 60),
      );
      expect(
        () => inline_val.CreateOrderRequestValidation(patchReq)
            .validateWithOptions(
          inline_rt.ValidateOptions(contexts: const ['patch'], now: fixedNow),
        ),
        returnsNormally,
      );

      final maskedReq = inline_pb.CreateOrderRequest(
        customerEmail: 'bad',
        totalCents: Int64(4200),
        status: inline_pb.OrderStatus.ORDER_STATUS_UNSPECIFIED,
        updateMask: FieldMask(paths: const ['total_cents']),
      );
      expect(
        () => inline_val.CreateOrderRequestValidation(maskedReq)
            .validateWithOptions(inline_rt.ValidateOptions(now: fixedNow)),
        returnsNormally,
      );
    });

    test('buf.validate + PGV + recursive OrgNode + AuditMarker in inline mode', () {
      final badProfile = inline_pb.BufProfile(
        handle: 'X',
        email: 'bad',
        tags: const ['aa', 'aa'],
      );
      expect(
        () => inline_val.BufProfileValidation(badProfile).validateAll(),
        throwsA(
          isA<inline_rt.ValidationError>()
              .having((e) => e.hasRuleId('string.email'), 'email', isTrue)
              .having((e) => e.hasRuleId('repeated.unique'), 'unique', isTrue),
        ),
      );

      final badPayment = inline_pb.LegacyPayment(
        currency: 'JPY',
        amountCents: Int64.ZERO,
      );
      expect(
        () => inline_val.LegacyPaymentValidation(badPayment).validateAll(),
        throwsA(
          isA<inline_rt.ValidationError>()
              .having((e) => e.hasRuleId('string.in'), 'in', isTrue)
              .having((e) => e.hasRuleId('int64.gt'), 'gt', isTrue),
        ),
      );

      final tree = inline_pb.OrgNode(
        code: 'ROOT',
        children: [inline_pb.OrgNode(code: 'bad')],
      );
      expect(
        () => inline_val.OrgNodeValidation(tree).validateAll(),
        throwsA(
          isA<inline_rt.ValidationError>().having(
            (e) => e.violations.first.fieldPathString(),
            'path',
            'children[0].code',
          ),
        ),
      );

      final marker = inline_pb.AuditMarker(traceId: 'inline-trace');
      expect(
        () => inline_val.AuditMarkerValidation(marker).validate(),
        returnsNormally,
      );
    });
  });

  test('emit_empty=false omits AuditMarker validator while keeping validated messages', () {
    final src = File('lib/gen_no_empty/orders/v1/orders.validate.dart')
        .readAsStringSync();
    expect(src, isNot(contains('AuditMarkerValidation')));
    expect(src, contains('CreateOrderRequestValidation'));

    final payment = no_empty_pb.LegacyPayment(
      currency: 'USD',
      amountCents: Int64(500),
    );
    expect(
      () => no_empty_val.LegacyPaymentValidation(payment).validate(),
      returnsNormally,
    );
  });
}
