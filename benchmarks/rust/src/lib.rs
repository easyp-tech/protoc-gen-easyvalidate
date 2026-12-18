//! Benchmark fixtures and generated `bench.v1` validators for Rust (`prost`).

use prost_types::Timestamp;

/// Generated `bench.v1` prost messages + EasyValidate validators.
pub mod bench {
    /// Version 1 of the benchmark schema.
    pub mod v1 {
        include!(concat!(env!("OUT_DIR"), "/bench.v1.rs"));
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/gen/bench.v1.validate.rs"
        ));
    }
}

/// Builds a valid `SmallUser` fixture matching the cross-language benchmark suite.
pub fn valid_small_user() -> bench::v1::SmallUser {
    bench::v1::SmallUser {
        id: "550e8400-e29b-41d4-a716-446655440000".to_string(),
        email: "alice.smith@example.com".to_string(),
        name: "Alice Smith".to_string(),
        age: 34,
        role: bench::v1::Role::Member as i32,
    }
}

/// Builds an invalid `SmallUser` fixture failing all 5 field rules.
pub fn invalid_small_user() -> bench::v1::SmallUser {
    bench::v1::SmallUser {
        id: "not-a-uuid".to_string(),
        email: "bad-email".to_string(),
        name: "A".to_string(),
        age: 12,
        role: bench::v1::Role::Unspecified as i32,
    }
}

/// Builds a valid `LargeBatch` fixture with 1,000 nested `OrderItem` elements.
pub fn valid_large_batch() -> bench::v1::LargeBatch {
    let mut items = Vec::with_capacity(1_000);
    for idx in 0..1_000_u32 {
        items.push(bench::v1::OrderItem {
            item_id: format!("550e8400-e29b-41d4-a716-{idx:012}"),
            sku: format!("SKU-{:04}", idx % 10_000),
            price_cents: 1_500 + i64::from(idx),
            quantity: 1 + (idx % 10) as i32,
            tags: vec![
                "fast".to_string(),
                "prime".to_string(),
                "retail".to_string(),
            ],
        });
    }
    bench::v1::LargeBatch {
        batch_id: "550e8400-e29b-41d4-a716-446655440000".to_string(),
        customer_email: "ops@example.com".to_string(),
        items,
    }
}

/// Builds a valid `CustomCELOrder` fixture exercising 3 AOT-compiled CEL expressions.
pub fn valid_custom_cel_order() -> bench::v1::CustomCelOrder {
    bench::v1::CustomCelOrder {
        created_at: Some(Timestamp {
            seconds: 1_700_000_000,
            nanos: 0,
        }),
        deliver_by: Some(Timestamp {
            seconds: 1_700_003_600,
            nanos: 0,
        }),
        subtotal_cents: 25_000,
        discount_cents: 2_500,
        scores: vec![10, 20, 30, 40, 50, 60, 70, 80, 90, 100],
    }
}

/// Builds a valid `NumericBulk` fixture with 10,000 finite doubles.
pub fn valid_numeric_bulk() -> bench::v1::NumericBulk {
    let values = (0..10_000).map(|i| f64::from(i) * 0.25 + 1.0).collect();
    bench::v1::NumericBulk { values }
}
