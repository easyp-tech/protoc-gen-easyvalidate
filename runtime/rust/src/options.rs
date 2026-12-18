/// Runtime configuration for `Validatable::validate_with_options`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ValidateOptions {
    /// Stop validating after the first constraint violation (default: `true`).
    pub fail_fast: bool,
    /// Include rules marked `shadow = true` (default: `false`).
    pub include_shadow: bool,
    /// Optional fixed UTC clock in nanoseconds since Unix epoch for `lt_now`/`gt_now`/`within` and CEL `now`.
    pub now_nanos: Option<i128>,
    /// Optional dot-separated `FieldMask` paths restricting which fields are validated.
    pub field_mask: Vec<String>,
    /// Optional dot-separated field paths to skip during validation.
    pub skipped_fields: Vec<String>,
    /// Optional active validation context names (e.g. `"create"`, `"patch"`).
    pub contexts: Vec<String>,
}

impl Default for ValidateOptions {
    #[inline]
    fn default() -> Self {
        Self::fail_fast()
    }
}

impl ValidateOptions {
    /// Returns default fail-fast options.
    #[inline]
    pub const fn fail_fast() -> Self {
        Self {
            fail_fast: true,
            include_shadow: false,
            now_nanos: None,
            field_mask: Vec::new(),
            skipped_fields: Vec::new(),
            contexts: Vec::new(),
        }
    }

    /// Returns default collect-all options (`fail_fast = false`).
    #[inline]
    pub const fn all() -> Self {
        Self {
            fail_fast: false,
            include_shadow: false,
            now_nanos: None,
            field_mask: Vec::new(),
            skipped_fields: Vec::new(),
            contexts: Vec::new(),
        }
    }

    /// Sets whether validation stops after the first violation.
    #[inline]
    pub fn with_fail_fast(mut self, fail_fast: bool) -> Self {
        self.fail_fast = fail_fast;
        self
    }

    /// Restricts validation to the given dot-separated field paths and their descendants.
    pub fn with_field_mask<I, S>(mut self, paths: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        self.field_mask = paths.into_iter().map(Into::into).collect();
        self
    }

    /// Restricts validation to paths contained in a `google.protobuf.FieldMask`.
    pub fn with_proto_field_mask(mut self, mask: &prost_types::FieldMask) -> Self {
        self.field_mask = mask.paths.clone();
        self
    }

    /// Adds dot-separated field paths to skip during validation.
    pub fn with_skipped_fields<I, S>(mut self, paths: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        self.skipped_fields.extend(paths.into_iter().map(Into::into));
        self
    }

    /// Activates contextual rules tagged with any of the provided context names.
    pub fn with_contexts<I, S>(mut self, names: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        self.contexts = names.into_iter().map(Into::into).collect();
        self
    }

    /// Enables or disables evaluation of rules marked `shadow = true`.
    #[inline]
    pub fn with_shadow_rules(mut self, include_shadow: bool) -> Self {
        self.include_shadow = include_shadow;
        self
    }

    /// Pins the validation clock to an exact UTC Unix epoch nanosecond timestamp.
    #[inline]
    pub fn with_now_nanos(mut self, nanos: i128) -> Self {
        self.now_nanos = Some(nanos);
        self
    }

    /// Pins the validation clock to a [`std::time::SystemTime`].
    #[inline]
    pub fn with_now(mut self, time: ::std::time::SystemTime) -> Self {
        self.now_nanos = Some(system_time_to_nanos(time));
        self
    }

    /// Pins the validation clock to a `google.protobuf.Timestamp`.
    #[inline]
    pub fn with_now_timestamp(mut self, ts: &prost_types::Timestamp) -> Self {
        self.now_nanos = Some(i128::from(ts.seconds) * 1_000_000_000 + i128::from(ts.nanos));
        self
    }
}

/// Converts a [`std::time::SystemTime`] into signed nanoseconds since the Unix epoch.
#[inline]
pub fn system_time_to_nanos(time: ::std::time::SystemTime) -> i128 {
    match time.duration_since(::std::time::UNIX_EPOCH) {
        Ok(dur) => dur.as_nanos() as i128,
        Err(err) => -(err.duration().as_nanos() as i128),
    }
}
