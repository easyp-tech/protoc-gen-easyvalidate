use crate::options::ValidateOptions;
use crate::state::ValidationState;

/// Trait implemented by generated protobuf message validators.
pub trait Validatable {
    /// Appends violations into the stack-allocated validation state.
    fn validate_with_state<'a>(&'a self, st: &mut ValidationState<'a>);

    /// Validates this message and stops at the first constraint violation.
    #[inline]
    fn validate(&self) -> Result<(), ValidationError> {
        let mut st = ValidationState::new_fail_fast();
        self.validate_with_state(&mut st);
        st.into_result()
    }

    /// Validates all constraints on this message and returns every violation.
    #[inline]
    fn validate_all(&self) -> Result<(), ValidationError> {
        let mut st = ValidationState::new_all();
        self.validate_with_state(&mut st);
        st.into_result()
    }

    /// Validates this message with runtime options (`FieldMask`, contexts, shadow rules, clock).
    #[inline]
    fn validate_with_options(&self, opts: &ValidateOptions) -> Result<(), ValidationError> {
        let mut st = ValidationState::from_options(opts);
        self.validate_with_state(&mut st);
        st.into_result()
    }
}

impl<T: Validatable + ?Sized> Validatable for Box<T> {
    #[inline(always)]
    fn validate_with_state<'a>(&'a self, st: &mut ValidationState<'a>) {
        (**self).validate_with_state(st);
    }
}

impl<T: Validatable + ?Sized> Validatable for &T {
    #[inline(always)]
    fn validate_with_state<'a>(&'a self, st: &mut ValidationState<'a>) {
        (**self).validate_with_state(st);
    }
}

/// Active subscript arm on a [`FieldPathElement`].
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub enum Subscript {
    /// No subscript (plain field segment).
    #[default]
    None,
    /// Zero-based index into a repeated field.
    Index(u64),
    /// Boolean map key.
    BoolKey(bool),
    /// Signed 64-bit integer map key.
    IntKey(i64),
    /// Unsigned 64-bit integer map key.
    UintKey(u64),
    /// String map key.
    StringKey(String),
}

/// One segment of a structured protobuf field path.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FieldPathElement {
    /// Protobuf field tag number (0 for oneof-level violations).
    pub field_number: i32,
    /// Protobuf snake_case field or oneof name.
    pub field_name: String,
    /// Protobuf `FieldDescriptorProto.Type` numeric discriminant.
    pub field_type: i32,
    /// Map key `FieldDescriptorProto.Type` discriminant (0 if not a map).
    pub key_type: i32,
    /// Map value `FieldDescriptorProto.Type` discriminant (0 if not a map).
    pub value_type: i32,
    /// Repeated index or map key subscript when inside a collection.
    pub subscript: Subscript,
}

/// Formats field path elements into canonical protovalidate dot/bracket notation
/// (for example `items[0].tags["env"]`).
pub fn format_field_path(elems: &[FieldPathElement]) -> String {
    if elems.is_empty() {
        return String::new();
    }
    let mut out = String::new();
    for (idx, elem) in elems.iter().enumerate() {
        if idx > 0 {
            out.push('.');
        }
        out.push_str(&elem.field_name);
        match &elem.subscript {
            Subscript::None => {}
            Subscript::Index(i) => {
                use ::core::fmt::Write as _;
                let _ = write!(out, "[{i}]");
            }
            Subscript::BoolKey(b) => {
                use ::core::fmt::Write as _;
                let _ = write!(out, "[{b}]");
            }
            Subscript::IntKey(k) => {
                use ::core::fmt::Write as _;
                let _ = write!(out, "[{k}]");
            }
            Subscript::UintKey(k) => {
                use ::core::fmt::Write as _;
                let _ = write!(out, "[{k}]");
            }
            Subscript::StringKey(s) => {
                use ::core::fmt::Write as _;
                let _ = write!(out, "[{s:?}]");
            }
        }
    }
    out
}

/// Single constraint failure carrying both the protovalidate `rule_id` and
/// unique machine-readable `code`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Violation {
    /// Structured field path (empty for message-level violations).
    pub field_path: Vec<FieldPathElement>,
    /// Dotted protovalidate rule path (e.g. `string.email`, `repeated.items.int32.gt`).
    pub rule_path: String,
    /// Protovalidate rule identifier (e.g. `string.email`, `required`).
    pub rule_id: String,
    /// Unique machine-readable error code (e.g. `ORD_CUSTOMER_EMAIL_INVALID`).
    pub code: String,
    /// Human-readable error description.
    pub message: String,
    /// True when the violation originated on a map key rather than a map value.
    pub for_key: bool,
    /// True when the violation came from a rule marked `shadow = true`.
    pub shadow: bool,
}

impl Violation {
    /// Returns the formatted dot/bracket field path (empty for message-level violations).
    pub fn field_path_string(&self) -> String {
        format_field_path(&self.field_path)
    }
}

impl ::core::fmt::Display for Violation {
    fn fmt(&self, f: &mut ::core::fmt::Formatter<'_>) -> ::core::fmt::Result {
        let fp = self.field_path_string();
        if fp.is_empty() {
            if !self.code.is_empty() {
                write!(f, "[{}] {}", self.code, self.message)
            } else {
                f.write_str(&self.message)
            }
        } else if !self.code.is_empty() {
            write!(f, "{fp} [{}]: {}", self.code, self.message)
        } else {
            write!(f, "{fp}: {}", self.message)
        }
    }
}

impl ::std::error::Error for Violation {}

/// Runtime evaluation error (such as applying a UTF-8 regex to non-UTF-8 bytes
/// or division by zero inside a CEL expression), distinct from schema constraint violations.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ValidationRuntimeError {
    /// Human-readable diagnostic message.
    pub message: String,
}

impl ValidationRuntimeError {
    /// Creates a new runtime evaluation error.
    pub fn new(message: impl Into<String>) -> Self {
        Self {
            message: message.into(),
        }
    }
}

impl ::core::fmt::Display for ValidationRuntimeError {
    fn fmt(&self, f: &mut ::core::fmt::Formatter<'_>) -> ::core::fmt::Result {
        write!(f, "validation runtime error: {}", self.message)
    }
}

impl ::std::error::Error for ValidationRuntimeError {}

/// Flat field violation detail suitable for building `google.rpc.BadRequest`
/// or structured HTTP/JSON error responses.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FieldViolationDetail {
    /// Formatted field path.
    pub field: String,
    /// Human-readable description.
    pub description: String,
    /// Machine-readable reason/code.
    pub reason: String,
}

/// Aggregated error returned by [`Validatable::validate`], [`Validatable::validate_all`],
/// and [`Validatable::validate_with_options`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ValidationError {
    /// Recorded constraint violations in evaluation order.
    pub violations: Vec<Violation>,
    /// Populated when validation aborted due to a runtime evaluation error.
    pub runtime_error: Option<ValidationRuntimeError>,
}

impl ValidationError {
    /// Constructs a `ValidationError` from constraint violations.
    pub fn from_violations(violations: Vec<Violation>) -> Self {
        Self {
            violations,
            runtime_error: None,
        }
    }

    /// Constructs a `ValidationError` wrapping a runtime evaluation error.
    pub fn from_runtime_error(err: ValidationRuntimeError) -> Self {
        Self {
            violations: Vec::new(),
            runtime_error: Some(err),
        }
    }

    /// Returns all recorded violations.
    #[inline]
    pub fn violations(&self) -> &[Violation] {
        &self.violations
    }

    /// Reports whether this error represents a runtime evaluation error rather than violations.
    #[inline]
    pub fn is_runtime_error(&self) -> bool {
        self.runtime_error.is_some()
    }

    /// Returns the underlying runtime evaluation error, if any.
    #[inline]
    pub fn runtime_error(&self) -> Option<&ValidationRuntimeError> {
        self.runtime_error.as_ref()
    }

    /// Reports whether any violation carries the given machine-readable `code`.
    pub fn has_code(&self, code: &str) -> bool {
        self.violations.iter().any(|v| v.code == code)
    }

    /// Reports whether any violation carries the given protovalidate `rule_id`.
    pub fn has_rule_id(&self, rule_id: &str) -> bool {
        self.violations.iter().any(|v| v.rule_id == rule_id)
    }

    /// Returns all violation codes in order.
    pub fn codes(&self) -> Vec<&str> {
        self.violations.iter().map(|v| v.code.as_str()).collect()
    }

    /// Converts all violations into flat [`FieldViolationDetail`] entries.
    pub fn field_violations(&self) -> Vec<FieldViolationDetail> {
        self.violations
            .iter()
            .map(|v| FieldViolationDetail {
                field: v.field_path_string(),
                description: v.message.clone(),
                reason: v.code.clone(),
            })
            .collect()
    }
}

impl ::core::fmt::Display for ValidationError {
    fn fmt(&self, f: &mut ::core::fmt::Formatter<'_>) -> ::core::fmt::Result {
        if let Some(ref rt_err) = self.runtime_error {
            return write!(f, "{rt_err}");
        }
        match self.violations.as_slice() {
            [] => f.write_str("validation error"),
            [single] => write!(f, "validation error: {single}"),
            many => {
                f.write_str("validation error:")?;
                for viol in many {
                    write!(f, "\n - {viol}")?;
                }
                Ok(())
            }
        }
    }
}

impl ::std::error::Error for ValidationError {
    fn source(&self) -> Option<&(dyn ::std::error::Error + 'static)> {
        self.runtime_error
            .as_ref()
            .map(|e| e as &(dyn ::std::error::Error + 'static))
    }
}
