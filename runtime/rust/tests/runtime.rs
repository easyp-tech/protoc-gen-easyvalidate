use std::collections::{BTreeMap, HashMap};

use easyvalidate_runtime::{
    CelFormatArg, FieldPathElement, GENCODE_VERSION, Subscript, Validatable, ValidateOptions,
    ValidationError, ValidationRuntimeError, ValidationState, bytes_contains, cel_bytes_to_string,
    cel_char_at, cel_div_i64, cel_div_u64, cel_format, cel_index_map, cel_index_of,
    cel_index_slice, cel_last_index_of, cel_lower_ascii, cel_rem_i64, cel_rem_u64, cel_replace,
    cel_reverse, cel_split, cel_str_to_bool, cel_str_to_f64, cel_str_to_i64, cel_str_to_u64,
    cel_substring, cel_trim, cel_upper_ascii, context_allows, dur_hours, dur_milliseconds,
    dur_minutes, dur_seconds, duration_to_nanos, enforce_gencode_version, field_mask_equal,
    field_mask_matches_any, format_field_path, is_finite_f32, is_finite_f64, is_inf_f64,
    is_ip_bytes, is_ipv4_bytes, is_ipv6_bytes, is_uuid_bytes, is_valid_utf8, resolve_context_mask,
    timestamp_to_nanos, ts_date, ts_day_of_week, ts_full_year, ts_hours, ts_milliseconds,
    ts_minutes, ts_month, ts_seconds, ts_unix_seconds, unique_bytes, unique_f32, unique_f64,
    unique_hash,
};

const _: () = enforce_gencode_version(GENCODE_VERSION);

#[test]
fn state_path_inline_and_overflow_and_subscripts() {
    let mut st = ValidationState::new_all();
    for depth in 0..12 {
        st.push_field(depth + 1, "node", 11, 0, 0);
        if depth == 2 {
            st.set_top_index(7);
        }
        if depth == 9 {
            st.set_top_string_key("env");
        }
    }
    assert!(!st.add_violation("string.const", "string.const", "NODE_BAD", "bad node", false, false));
    for _ in 0..12 {
        st.pop_field();
    }

    let err = st.into_result().expect_err("expected violation");
    assert!(!err.is_runtime_error());
    assert!(err.has_code("NODE_BAD"));
    assert!(err.has_rule_id("string.const"));
    assert_eq!(err.codes(), vec!["NODE_BAD"]);
    assert_eq!(err.violations().len(), 1);
    let viol = &err.violations()[0];
    assert_eq!(viol.field_path.len(), 12);
    assert_eq!(viol.field_path[2].subscript, Subscript::Index(7));
    assert_eq!(
        viol.field_path[9].subscript,
        Subscript::StringKey("env".to_owned())
    );
    assert!(viol.field_path_string().contains("node[7]"));
    assert!(viol.field_path_string().contains("node[\"env\"]"));
    assert!(err.to_string().contains("[NODE_BAD]"));
    let fv = err.field_violations();
    assert_eq!(fv.len(), 1);
    assert_eq!(fv[0].reason, "NODE_BAD");
}

#[test]
fn state_fail_fast_and_runtime_error() {
    let mut st = ValidationState::new_fail_fast();
    st.push_field(1, "email", 9, 0, 0);
    assert!(st.add_violation("string.email", "string.email", "BAD_EMAIL", "invalid email", false, false));
    assert!(st.stop());
    let err = st.into_result().expect_err("expected fail-fast error");
    assert_eq!(err.violations().len(), 1);
    assert_eq!(
        err.to_string(),
        "validation error: email [BAD_EMAIL]: invalid email"
    );

    let mut st_rt = ValidationState::new_all();
    assert!(st_rt.set_runtime_error("value must be valid UTF-8 to apply regexp"));
    assert!(st_rt.stop());
    let rt_err = st_rt.into_result().expect_err("expected runtime error");
    assert!(rt_err.is_runtime_error());
    assert_eq!(
        rt_err.runtime_error(),
        Some(&ValidationRuntimeError::new(
            "value must be valid UTF-8 to apply regexp"
        ))
    );
    assert!(rt_err.to_string().contains("validation runtime error"));
}

#[test]
fn state_field_mask_and_skips() {
    static NESTED_SKIPS: &[&str] = &["internal_notes", "audit.secret"];
    let opts = ValidateOptions::all()
        .with_field_mask(["shipping.city", "customer_email"])
        .with_skipped_fields(["shipping.postal_code"]);
    let mut st = ValidationState::from_options(&opts);

    assert!(!st.should_skip_field("customer_email"));
    assert!(!st.should_skip_field("shipping"));
    assert!(st.should_skip_field("total_cents"));

    st.push_field(5, "shipping", 11, 0, 0);
    st.push_skips(NESTED_SKIPS);
    assert!(!st.should_skip_field("city"));
    assert!(st.should_skip_field("postal_code"));
    assert!(st.should_skip_field("internal_notes"));
    st.push_field(9, "audit", 11, 0, 0);
    assert!(st.should_skip_field("secret"));
    st.pop_field();
    st.pop_skips();
    st.pop_field();

    // Test overflow skip scopes (> 4).
    for _ in 0..6 {
        st.push_skips(NESTED_SKIPS);
    }
    assert!(st.should_skip_field("internal_notes"));
    for _ in 0..6 {
        st.pop_skips();
    }
}

#[test]
fn contexts_resolution_and_bitmask() {
    let known = ["create", "patch", "admin"];
    let defaults = ["create"];
    let empty: Vec<String> = Vec::new();
    let mask_default = resolve_context_mask(&empty, &defaults, &known);
    assert_eq!(mask_default, 0b001);
    assert!(context_allows(mask_default, 0b001, 0));
    assert!(!context_allows(mask_default, 0b010, 0));
    assert!(!context_allows(mask_default, 0, 0b001));

    let active = vec!["patch".to_owned(), "admin".to_owned()];
    let mask_active = resolve_context_mask(&active, &defaults, &known);
    assert_eq!(mask_active, 0b110);
    assert!(context_allows(mask_active, 0b010, 0b001));
    assert!(!context_allows(mask_active, 0b010, 0b100));
}

#[test]
fn calendar_and_duration_helpers() {
    // 1970-01-01T00:00:00.123Z (Thursday = 4)
    let epoch = prost_types::Timestamp {
        seconds: 0,
        nanos: 123_000_000,
    };
    let nanos = timestamp_to_nanos(&epoch);
    assert_eq!(ts_full_year(nanos), 1970);
    assert_eq!(ts_month(nanos), 0);
    assert_eq!(ts_date(nanos), 1);
    assert_eq!(ts_day_of_week(nanos), 4);
    assert_eq!(ts_hours(nanos), 0);
    assert_eq!(ts_minutes(nanos), 0);
    assert_eq!(ts_seconds(nanos), 0);
    assert_eq!(ts_milliseconds(nanos), 123);
    assert_eq!(ts_unix_seconds(nanos), 0);

    // 1969-12-31T23:59:59.500Z (Wednesday = 3)
    let pre_epoch = prost_types::Timestamp {
        seconds: -1,
        nanos: 500_000_000,
    };
    let pre_nanos = timestamp_to_nanos(&pre_epoch);
    assert_eq!(ts_full_year(pre_nanos), 1969);
    assert_eq!(ts_month(pre_nanos), 11);
    assert_eq!(ts_date(pre_nanos), 31);
    assert_eq!(ts_day_of_week(pre_nanos), 3);
    assert_eq!(ts_hours(pre_nanos), 23);
    assert_eq!(ts_minutes(pre_nanos), 59);
    assert_eq!(ts_seconds(pre_nanos), 59);
    assert_eq!(ts_milliseconds(pre_nanos), 500);
    assert_eq!(ts_unix_seconds(pre_nanos), -1);

    // 2026-12-18T14:35:42.789Z (Friday = 5)
    let ts2026 = prost_types::Timestamp {
        seconds: 1_797_604_542,
        nanos: 789_000_000,
    };
    let n2026 = timestamp_to_nanos(&ts2026);
    assert_eq!(ts_full_year(n2026), 2026);
    assert_eq!(ts_month(n2026), 11);
    assert_eq!(ts_date(n2026), 18);
    assert_eq!(ts_day_of_week(n2026), 5);
    assert_eq!(ts_hours(n2026), 14);
    assert_eq!(ts_minutes(n2026), 35);
    assert_eq!(ts_seconds(n2026), 42);
    assert_eq!(ts_milliseconds(n2026), 789);

    let dur = prost_types::Duration {
        seconds: 3_661,
        nanos: 500_000_000,
    };
    let dnanos = duration_to_nanos(&dur);
    assert_eq!(dur_hours(dnanos), 1);
    assert_eq!(dur_minutes(dnanos), 61);
    assert_eq!(dur_seconds(dnanos), 3_661);
    assert_eq!(dur_milliseconds(dnanos), 3_661_500);
}

#[test]
fn cel_and_collection_helpers() {
    assert!(is_finite_f32(1.0));
    assert!(!is_finite_f32(f32::NAN));
    assert!(is_finite_f64(1.0));
    assert!(!is_finite_f64(f64::INFINITY));
    assert!(is_inf_f64(f64::INFINITY, 0));
    assert!(is_inf_f64(f64::INFINITY, 1));
    assert!(!is_inf_f64(f64::INFINITY, -1));
    assert!(is_inf_f64(f64::NEG_INFINITY, -1));

    assert!(is_ip_bytes(&[127, 0, 0, 1]));
    assert!(is_ipv4_bytes(&[127, 0, 0, 1]));
    assert!(is_ipv6_bytes(&[0u8; 16]));
    assert!(is_uuid_bytes(&[0u8; 16]));
    assert!(!is_valid_utf8(&[0xFF, 0xFE]));
    assert!(bytes_contains(b"hello world", b"lo wo"));
    assert!(!bytes_contains(b"hello", b"xyz"));

    assert!(unique_hash(&[1, 2, 3]));
    assert!(!unique_hash(&[1, 2, 1]));
    let big: Vec<i32> = (0..32).collect();
    assert!(unique_hash(&big));
    assert!(unique_f32(&[f32::NAN, f32::NAN, 1.0]));
    assert!(!unique_f32(&[-0.0, 0.0]));
    assert!(unique_f64(&[f64::NAN, f64::NAN, 1.0]));
    assert!(!unique_f64(&[-0.0, 0.0]));
    assert!(unique_bytes(&[b"a".to_vec(), b"b".to_vec()]));
    assert!(!unique_bytes(&[b"a".to_vec(), b"a".to_vec()]));

    assert!(field_mask_matches_any("a.b", &["a"]));
    assert!(!field_mask_matches_any("ab", &["a"]));
    assert!(field_mask_equal(&["a".to_owned(), "b".to_owned()], &["a", "b"]));

    assert_eq!(cel_lower_ascii("HeLLo"), "hello");
    assert_eq!(cel_upper_ascii("HeLLo"), "HELLO");
    assert_eq!(cel_trim("  hi \n"), "hi");
    assert_eq!(cel_split("a,b,c", ",", Some(2)), vec!["a", "b,c"]);
    assert_eq!(cel_replace("a-a-a", "a", "b", Some(2)), "b-b-a");
    assert_eq!(cel_index_of("héllo😀world", "world", None), 6);
    assert_eq!(cel_last_index_of("ab😀ab", "ab", None), 3);
    assert_eq!(cel_substring("héllo😀world", 1, Some(6)), "éllo😀");
    assert_eq!(cel_char_at("héllo😀", 5), "😀");
    assert_eq!(cel_reverse("ab😀c"), "c😀ba");
    assert_eq!(
        cel_format("user %s has %d pts (%%)", &[CelFormatArg::Str("alice"), CelFormatArg::Int(42)]),
        "user alice has 42 pts (%)"
    );

    assert_eq!(cel_div_i64(10, 3).unwrap(), 3);
    assert!(cel_div_i64(10, 0).is_err());
    assert_eq!(cel_rem_i64(10, 3).unwrap(), 1);
    assert!(cel_rem_i64(10, 0).is_err());
    assert_eq!(cel_div_u64(10, 3).unwrap(), 3);
    assert!(cel_div_u64(10, 0).is_err());
    assert_eq!(cel_rem_u64(10, 3).unwrap(), 1);
    assert!(cel_rem_u64(10, 0).is_err());
    assert_eq!(*cel_index_slice(&[10, 20], 1).unwrap(), 20);
    assert!(cel_index_slice(&[10, 20], 2).is_err());

    let mut hm = HashMap::new();
    hm.insert("k".to_owned(), 7);
    assert_eq!(*cel_index_map(&hm, "k").unwrap(), 7);
    assert!(cel_index_map(&hm, "missing").is_err());

    let mut bm = BTreeMap::new();
    bm.insert(1i32, "one");
    assert_eq!(*cel_index_map(&bm, &1i32).unwrap(), "one");

    assert_eq!(cel_bytes_to_string(b"abc").unwrap(), "abc");
    assert!(cel_bytes_to_string(&[0xff]).is_err());
    assert_eq!(cel_str_to_i64("-42").unwrap(), -42);
    assert_eq!(cel_str_to_u64("42").unwrap(), 42);
    assert_eq!(cel_str_to_f64("3.5").unwrap(), 3.5);
    assert!(cel_str_to_bool("TRUE").unwrap());
    assert!(!cel_str_to_bool("0").unwrap());
    assert!(cel_str_to_bool("maybe").is_err());

    let fp = format_field_path(&[FieldPathElement {
        field_number: 1,
        field_name: "items".to_owned(),
        field_type: 11,
        key_type: 0,
        value_type: 0,
        subscript: Subscript::Index(0),
    }]);
    assert_eq!(fp, "items[0]");
}

#[derive(Debug)]
struct DummyMsg(bool);

impl Validatable for DummyMsg {
    fn validate_with_state<'a>(&'a self, st: &mut ValidationState<'a>) {
        if !self.0 {
            st.push_field(1, "ok", 8, 0, 0);
            st.add_violation("bool.const", "bool.const", "NOT_OK", "must be true", false, false);
            st.pop_field();
        }
    }
}

#[test]
fn validatable_box_and_ref_dispatch() {
    let ok_box = Box::new(DummyMsg(true));
    assert!(ok_box.validate().is_ok());

    let bad_box = Box::new(DummyMsg(false));
    let err: ValidationError = bad_box.validate().expect_err("expected failure");
    assert!(err.has_code("NOT_OK"));
}

#[cfg(feature = "tonic")]
#[test]
fn tonic_request_helpers() {
    let ok_req = tonic::Request::new(DummyMsg(true));
    assert!(easyvalidate_runtime::validate_request(ok_req).is_ok());

    let bad_req = tonic::Request::new(DummyMsg(false));
    let status = easyvalidate_runtime::validate_request(bad_req).expect_err("expected invalid arg");
    assert_eq!(status.code(), tonic::Code::InvalidArgument);
    assert!(status.message().contains("NOT_OK"));
}
