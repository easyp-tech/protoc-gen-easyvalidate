use basic_rust_example::orders::v1::{
    self, AuditMarker, BufProfile, CODE_ORD_CONTACT_MATCH_INVALID, CODE_ORD_CONTACT_PHONE_INVALID,
    CODE_ORD_CUSTOMER_EMAIL_INVALID, CODE_ORD_DELIVERY_WINDOW_INVALID, CODE_ORD_ID_INVALID,
    CODE_ORD_ORDER_EXPIRED, CODE_ORD_ORDER_TYPE_INVALID, CODE_ORD_ORG_CODE_INVALID,
    CODE_ORD_PROMO_CODE_SHADOW, CODE_ORD_SHIP_CITY_INVALID, CODE_ORD_SHIP_POSTAL_INVALID,
    CODE_ORD_TOTAL_OUT_OF_RANGE, CreateOrderRequest, LegacyPayment, OrderStatus, OrgNode,
    ShippingAddress, create_order_request,
};
use easyvalidate_runtime::{Validatable, ValidateOptions, validate_request};
use prost_types::{FieldMask, Timestamp};

const FIXED_NOW_SECS: i64 = 1_700_000_000;
const FIXED_NOW_NANOS: i128 = 1_700_000_000_i128 * 1_000_000_000_i128;

fn valid_order() -> CreateOrderRequest {
    CreateOrderRequest {
        id: String::new(), // skipped in default "create" context
        customer_email: "alice@example.com".to_string(),
        total_cents: 4_999,
        status: OrderStatus::Pending as i32,
        shipping: Some(ShippingAddress {
            city: "Berlin".to_string(),
            postal_code: "10115".to_string(),
            internal_notes: String::new(), // skipped via skipped_fields on parent
        }),
        promo_code: "BAD-PROMO".to_string(), // shadow rule: ignored unless shadow enabled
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
        r#type: Some("express".to_string()),
        contact: Some(create_order_request::Contact::Phone(
            "+491701234567".to_string(),
        )),
    }
}

#[test]
fn valid_order_passes_with_fixed_now() {
    let order = valid_order();
    let opts = ValidateOptions::all().with_now_nanos(FIXED_NOW_NANOS);
    assert!(order.validate_with_options(&opts).is_ok());
    // Also verify Validatable trait dispatch.
    let dyn_ref: &dyn Validatable = &order;
    assert!(dyn_ref.validate_with_options(&opts).is_ok());
}

#[test]
fn dual_codes_and_error_message_and_oneof_and_optional() {
    let mut order = valid_order();
    order.customer_email = "not-an-email".to_string();
    order.total_cents = 0;
    order.r#type = Some("overnight".to_string());
    order.contact = None;
    order.deliver_by = Some(Timestamp {
        seconds: FIXED_NOW_SECS - 60,
        nanos: 0,
    });
    order.expires_at = Some(Timestamp {
        seconds: FIXED_NOW_SECS - 1,
        nanos: 0,
    });
    if let Some(ship) = order.shipping.as_mut() {
        ship.city = "A".to_string();
        ship.postal_code = "ABC".to_string();
    }

    let opts = ValidateOptions::all().with_now_nanos(FIXED_NOW_NANOS);
    let err = order.validate_with_options(&opts).unwrap_err();
    let codes: Vec<&str> = err.violations.iter().map(|v| v.code.as_str()).collect();
    assert!(codes.contains(&CODE_ORD_CUSTOMER_EMAIL_INVALID));
    assert!(codes.contains(&CODE_ORD_TOTAL_OUT_OF_RANGE));
    assert!(codes.contains(&CODE_ORD_ORDER_TYPE_INVALID));
    assert!(codes.contains(&CODE_ORD_DELIVERY_WINDOW_INVALID));
    assert!(codes.contains(&CODE_ORD_ORDER_EXPIRED));
    assert!(codes.contains(&CODE_ORD_SHIP_CITY_INVALID));
    assert!(codes.contains(&CODE_ORD_SHIP_POSTAL_INVALID));
    assert!(err.violations.iter().any(|v| v.rule_id == "required" && v.field_path_string() == "contact"));

    let email_v = err
        .violations
        .iter()
        .find(|v| v.code == CODE_ORD_CUSTOMER_EMAIL_INVALID)
        .expect("email violation");
    assert_eq!(email_v.message, "Provide a valid customer email address");

    // Verify optional `r#type: None` skips type check, and keyword oneof variant `Match` is validated.
    let mut order2 = valid_order();
    order2.r#type = None;
    order2.contact = Some(create_order_request::Contact::Match("ab".to_string()));
    let err2 = order2.validate_with_options(&opts).unwrap_err();
    assert_eq!(err2.violations.len(), 1);
    assert_eq!(err2.violations[0].code, CODE_ORD_CONTACT_MATCH_INVALID);

    // Invalid phone variant.
    let mut order3 = valid_order();
    order3.contact = Some(create_order_request::Contact::Phone("123".to_string()));
    let err3 = order3.validate_with_options(&opts).unwrap_err();
    assert_eq!(err3.violations.len(), 1);
    assert_eq!(err3.violations[0].code, CODE_ORD_CONTACT_PHONE_INVALID);
}

#[test]
fn contexts_shadow_field_mask_and_skipped_fields() {
    // Patch context requires valid UUID `id` and skips `customer_email`.
    let mut order = valid_order();
    order.customer_email = "invalid-but-skipped-in-patch".to_string();
    order.id = "not-a-uuid".to_string();
    let patch_opts = ValidateOptions::all()
        .with_contexts(["patch"])
        .with_now_nanos(FIXED_NOW_NANOS);
    let err = order.validate_with_options(&patch_opts).unwrap_err();
    assert_eq!(err.violations.len(), 1);
    assert_eq!(err.violations[0].code, CODE_ORD_ID_INVALID);

    // Shadow rule is checked only when `with_shadow_rules(true)` is enabled.
    let shadow_opts = ValidateOptions::all()
        .with_shadow_rules(true)
        .with_now_nanos(FIXED_NOW_NANOS);
    let shadow_err = valid_order().validate_with_options(&shadow_opts).unwrap_err();
    assert_eq!(shadow_err.violations.len(), 1);
    assert_eq!(shadow_err.violations[0].code, CODE_ORD_PROMO_CODE_SHADOW);
    assert!(shadow_err.violations[0].shadow);

    // FieldMask via message's own `update_mask` restricts validation to `total_cents`.
    let mut masked = valid_order();
    masked.customer_email = "broken".to_string();
    masked.total_cents = -5;
    masked.update_mask = Some(FieldMask {
        paths: vec!["total_cents".to_string()],
    });
    let mask_err = masked
        .validate_with_options(&ValidateOptions::all().with_now_nanos(FIXED_NOW_NANOS))
        .unwrap_err();
    assert_eq!(mask_err.violations.len(), 1);
    assert_eq!(mask_err.violations[0].code, CODE_ORD_TOTAL_OUT_OF_RANGE);

    // Standalone ShippingAddress still validates `internal_notes` (only skipped via CreateOrderRequest.shipping).
    let standalone_addr = ShippingAddress {
        city: "Berlin".to_string(),
        postal_code: String::new(),
        internal_notes: String::new(),
    };
    let addr_err = standalone_addr.validate_all().unwrap_err();
    assert!(
        addr_err
            .violations
            .iter()
            .any(|v| v.field_path_string() == "internal_notes")
    );
}

#[test]
fn buf_validate_and_pgv_and_recursive_boxed_org_node() {
    // buf.validate dialect
    let bad_profile = BufProfile {
        handle: "alice@example.com".to_string(),
        email: "alice@example.com".to_string(),
        tags: vec!["go".to_string(), "go".to_string()],
    };
    let prof_err = bad_profile.validate_all().unwrap_err();
    assert!(
        prof_err
            .violations
            .iter()
            .any(|v| v.rule_id == "profile.handle_matches_email")
    );
    assert!(
        prof_err
            .violations
            .iter()
            .any(|v| v.rule_id == "repeated.unique")
    );

    let ok_profile = BufProfile {
        handle: "alice_dev".to_string(),
        email: "alice@example.com".to_string(),
        tags: vec!["rust".to_string(), "prost".to_string()],
    };
    assert!(ok_profile.validate().is_ok());

    // PGV dialect
    let bad_pay = LegacyPayment {
        currency: "JPY".to_string(),
        amount_cents: 0,
    };
    let pay_err = bad_pay.validate_all().unwrap_err();
    assert_eq!(pay_err.violations.len(), 2);

    let ok_pay = LegacyPayment {
        currency: "EUR".to_string(),
        amount_cents: 100,
    };
    assert!(ok_pay.validate().is_ok());

    // Recursive message with prost `Option<Box<OrgNode>>` and `Vec<OrgNode>`
    let tree = OrgNode {
        code: "ROOT".to_string(),
        parent: Some(Box::new(OrgNode {
            code: "bad".to_string(),
            parent: None,
            children: vec![],
        })),
        children: vec![OrgNode {
            code: "ok".to_string(),
            parent: None,
            children: vec![],
        }],
    };
    let tree_err = tree.validate_all().unwrap_err();
    let paths: Vec<String> = tree_err
        .violations
        .iter()
        .map(|v| v.field_path_string())
        .collect();
    assert_eq!(paths, vec!["parent.code", "children[0].code"]);
    assert!(
        tree_err
            .violations
            .iter()
            .all(|v| v.code == CODE_ORD_ORG_CODE_INVALID)
    );
}

#[test]
fn emit_empty_and_tonic_integration() {
    // Default emit_empty=true emits AuditMarker::validate().
    let marker = AuditMarker {
        trace_id: "trace-123".to_string(),
    };
    assert!(marker.validate().is_ok());

    // Verify emit_empty=false omitted AuditMarker from gen_no_empty/orders.v1.validate.rs.
    let no_empty_src = include_str!("../gen_no_empty/orders.v1.validate.rs");
    assert!(!no_empty_src.contains("impl AuditMarker"));
    assert!(no_empty_src.contains("impl CreateOrderRequest"));
    assert_eq!(v1::CODE_ORD_ID_INVALID, "ORD_ID_INVALID");

    // Verify tonic request validation adapter converts ValidationError to InvalidArgument.
    let bad_req = tonic::Request::new(LegacyPayment {
        currency: "BTC".to_string(),
        amount_cents: -1,
    });
    let status = validate_request(bad_req).unwrap_err();
    assert_eq!(status.code(), tonic::Code::InvalidArgument);
    assert!(!status.message().is_empty());
}
