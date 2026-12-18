use basic_rust_inline_example::easyvalidate_runtime::{Validatable, ValidateOptions};
use basic_rust_inline_example::orders::v1::{
    AuditMarker, BufProfile, CODE_ORD_CONTACT_MATCH_INVALID, CODE_ORD_CUSTOMER_EMAIL_INVALID,
    CODE_ORD_DELIVERY_WINDOW_INVALID, CODE_ORD_ID_INVALID, CODE_ORD_ORDER_EXPIRED,
    CODE_ORD_ORDER_TYPE_INVALID, CODE_ORD_ORG_CODE_INVALID, CODE_ORD_PROMO_CODE_SHADOW,
    CODE_ORD_SHIP_CITY_INVALID, CODE_ORD_SHIP_POSTAL_INVALID, CODE_ORD_TOTAL_OUT_OF_RANGE,
    CreateOrderRequest, LegacyPayment, OrderStatus, OrgNode, ShippingAddress, create_order_request,
};
use prost_types::{FieldMask, Timestamp};

const FIXED_NOW_SECS: i64 = 1_700_000_000;
const FIXED_NOW_NANOS: i128 = 1_700_000_000_i128 * 1_000_000_000_i128;

fn valid_order() -> CreateOrderRequest {
    CreateOrderRequest {
        id: String::new(),
        customer_email: "alice@example.com".to_string(),
        total_cents: 4_999,
        status: OrderStatus::Confirmed as i32,
        shipping: Some(ShippingAddress {
            city: "Berlin".to_string(),
            postal_code: "10115".to_string(),
            internal_notes: String::new(),
        }),
        promo_code: "BAD-PROMO".to_string(),
        created_at: Some(Timestamp {
            seconds: FIXED_NOW_SECS,
            nanos: 0,
        }),
        deliver_by: Some(Timestamp {
            seconds: FIXED_NOW_SECS + 3_600,
            nanos: 0,
        }),
        expires_at: Some(Timestamp {
            seconds: FIXED_NOW_SECS + 7_200,
            nanos: 0,
        }),
        update_mask: None,
        r#type: Some("standard".to_string()),
        contact: Some(create_order_request::Contact::Match("vip-key".to_string())),
    }
}

#[test]
fn inline_mode_full_feature_parity() {
    let opts = ValidateOptions::all().with_now_nanos(FIXED_NOW_NANOS);
    let order = valid_order();
    assert!(order.validate_with_options(&opts).is_ok());

    let dyn_ref: &dyn Validatable = &order;
    assert!(dyn_ref.validate_with_options(&opts).is_ok());

    // Violate val.v1 fields, optional keyword field, oneof keyword variant, nested override, CEL, WithNow.
    let mut bad = valid_order();
    bad.customer_email = "bad".to_string();
    bad.total_cents = -1;
    bad.r#type = Some("invalid".to_string());
    bad.contact = Some(create_order_request::Contact::Match("x".to_string()));
    bad.deliver_by = Some(Timestamp {
        seconds: FIXED_NOW_SECS - 10,
        nanos: 0,
    });
    bad.expires_at = Some(Timestamp {
        seconds: FIXED_NOW_SECS - 1,
        nanos: 0,
    });
    if let Some(s) = bad.shipping.as_mut() {
        s.city = "X".to_string();
        s.postal_code = "nope".to_string();
    }
    let err = bad.validate_with_options(&opts).unwrap_err();
    let codes: Vec<&str> = err.violations.iter().map(|v| v.code.as_str()).collect();
    for want in [
        CODE_ORD_CUSTOMER_EMAIL_INVALID,
        CODE_ORD_TOTAL_OUT_OF_RANGE,
        CODE_ORD_ORDER_TYPE_INVALID,
        CODE_ORD_CONTACT_MATCH_INVALID,
        CODE_ORD_DELIVERY_WINDOW_INVALID,
        CODE_ORD_ORDER_EXPIRED,
        CODE_ORD_SHIP_CITY_INVALID,
        CODE_ORD_SHIP_POSTAL_INVALID,
    ] {
        assert!(codes.contains(&want), "missing code {want} in {codes:?}");
    }

    // Contexts + shadow + FieldMask.
    let mut patch_order = valid_order();
    patch_order.id = "bad-uuid".to_string();
    patch_order.customer_email = "ignored-in-patch".to_string();
    let patch_err = patch_order
        .validate_with_options(
            &ValidateOptions::all()
                .with_contexts(["patch"])
                .with_now_nanos(FIXED_NOW_NANOS),
        )
        .unwrap_err();
    assert_eq!(patch_err.violations.len(), 1);
    assert_eq!(patch_err.violations[0].code, CODE_ORD_ID_INVALID);

    let shadow_err = valid_order()
        .validate_with_options(
            &ValidateOptions::all()
                .with_shadow_rules(true)
                .with_now_nanos(FIXED_NOW_NANOS),
        )
        .unwrap_err();
    assert_eq!(shadow_err.violations[0].code, CODE_ORD_PROMO_CODE_SHADOW);

    let mut masked = valid_order();
    masked.customer_email = "ignored".to_string();
    masked.total_cents = 0;
    masked.update_mask = Some(FieldMask {
        paths: vec!["total_cents".to_string()],
    });
    let mask_err = masked.validate_with_options(&opts).unwrap_err();
    assert_eq!(mask_err.violations.len(), 1);
    assert_eq!(mask_err.violations[0].code, CODE_ORD_TOTAL_OUT_OF_RANGE);

    // buf.validate, PGV, recursive Box<OrgNode>, AuditMarker.
    assert!(
        BufProfile {
            handle: "alice_1".to_string(),
            email: "alice@example.com".to_string(),
            tags: vec!["ok".to_string()],
        }
        .validate()
        .is_ok()
    );
    assert!(
        LegacyPayment {
            currency: "USD".to_string(),
            amount_cents: 42,
        }
        .validate()
        .is_ok()
    );
    let bad_pgv = LegacyPayment {
        currency: "JPY".to_string(),
        amount_cents: 0,
    }
    .validate_all()
    .unwrap_err();
    assert_eq!(bad_pgv.violations.len(), 2);
    let tree_err = OrgNode {
        code: "HQ".to_string(),
        parent: Some(Box::new(OrgNode {
            code: "1".to_string(),
            parent: None,
            children: vec![],
        })),
        children: vec![],
    }
    .validate_all()
    .unwrap_err();
    assert_eq!(tree_err.violations[0].code, CODE_ORD_ORG_CODE_INVALID);
    assert_eq!(tree_err.violations[0].field_path_string(), "parent.code");
    assert!(AuditMarker { trace_id: "t".to_string() }.validate().is_ok());

    // Confirm generated inline validator has zero external crate references.
    let inline_val = include_str!("../gen_inline/orders.v1.validate.rs");
    assert!(!inline_val.contains("::easyvalidate_runtime::") || inline_val.replace("crate::easyvalidate_runtime::", "").find("easyvalidate_runtime").is_none());
}
