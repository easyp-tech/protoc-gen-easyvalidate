//! Zero-allocation runtime library for `protoc-gen-easyvalidate` Rust validators.
//!
//! Designed for `prost` (and optionally `tonic`) with zero procedural macros,
//! zero runtime reflection, and zero runtime CEL interpreter overhead.

pub mod error;
pub mod formats;
pub mod options;
pub mod state;
#[cfg(feature = "tonic")]
pub mod tonic_layer;
pub mod version;

pub use crate::error::{
    FieldPathElement, FieldViolationDetail, Subscript, Validatable, ValidationError,
    ValidationRuntimeError, Violation, format_field_path,
};
pub use crate::formats::*;
pub use crate::options::{ValidateOptions, system_time_to_nanos};
pub use crate::state::{ValidationState, context_allows, resolve_context_mask};
#[cfg(feature = "tonic")]
pub use crate::tonic_layer::{
    validate_request, validate_request_all, validate_request_with_options,
    validation_error_to_status,
};
pub use crate::version::{
    GENCODE_VERSION, MAX_GENCODE_VERSION, MIN_GENCODE_VERSION, enforce_gencode_version,
};
