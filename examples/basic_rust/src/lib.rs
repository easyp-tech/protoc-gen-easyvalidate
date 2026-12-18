//! Example crate demonstrating `protoc-gen-easyvalidate` (`lang=rust,runtime=package`)
//! with `prost` bindings, `tonic` error mapping, and `emit_empty=false`.

/// Generated `orders.v1` prost messages + EasyValidate validators (`runtime=package`).
pub mod orders {
    /// Version 1 of the orders schema.
    pub mod v1 {
        include!(concat!(env!("OUT_DIR"), "/orders.v1.rs"));
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/gen_pkg/orders.v1.validate.rs"
        ));
    }
}

/// Separate module mounting the `emit_empty=false` generated validators (omits `AuditMarker`).
pub mod orders_no_empty {
    /// Version 1 without empty-message validator impls.
    pub mod v1 {
        include!(concat!(env!("OUT_DIR"), "/orders.v1.rs"));
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/gen_no_empty/orders.v1.validate.rs"
        ));
    }
}
