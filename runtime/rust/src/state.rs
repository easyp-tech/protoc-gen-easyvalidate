use crate::error::{
    FieldPathElement, Subscript, ValidationError, ValidationRuntimeError, Violation,
};
use crate::options::{ValidateOptions, system_time_to_nanos};

const INLINE_PATH_CAP: usize = 8;
const INLINE_SKIP_CAP: usize = 4;

#[derive(Clone, Copy)]
enum SubscriptSlot<'a> {
    None,
    Index(u64),
    BoolKey(bool),
    IntKey(i64),
    UintKey(u64),
    StringKey(&'a str),
}

#[derive(Clone, Copy)]
struct PathSlot<'a> {
    field_number: i32,
    field_name: &'static str,
    field_type: i32,
    key_type: i32,
    value_type: i32,
    subscript: SubscriptSlot<'a>,
}

const EMPTY_PATH_SLOT: PathSlot<'static> = PathSlot {
    field_number: 0,
    field_name: "",
    field_type: 0,
    key_type: 0,
    value_type: 0,
    subscript: SubscriptSlot::None,
};

#[derive(Clone, Copy)]
struct SkipScope {
    depth: usize,
    fields: &'static [&'static str],
}

const EMPTY_SKIP_SCOPE: SkipScope = SkipScope {
    depth: 0,
    fields: &[],
};

/// Stack-allocated validation cursor shared across nested message calls so valid
/// messages incur zero heap allocations up to nesting depth 8.
pub struct ValidationState<'a> {
    fail_fast: bool,
    include_shadow: bool,
    field_mask: &'a [String],
    skipped_fields: &'a [String],
    contexts: &'a [String],
    now_nanos: Option<i128>,
    path_buf: [PathSlot<'a>; INLINE_PATH_CAP],
    path_len: usize,
    path_overflow: Vec<PathSlot<'a>>,
    skip_buf: [SkipScope; INLINE_SKIP_CAP],
    skip_len: usize,
    skip_overflow: Vec<SkipScope>,
    violations: Vec<Violation>,
    runtime_err: Option<ValidationRuntimeError>,
}

impl<'a> ValidationState<'a> {
    /// Creates a stack-only fail-fast validation state (0 heap allocations).
    #[inline]
    pub const fn new_fail_fast() -> Self {
        Self::new_const(true)
    }

    /// Creates a stack-only collect-all validation state (0 heap allocations).
    #[inline]
    pub const fn new_all() -> Self {
        Self::new_const(false)
    }

    #[inline]
    const fn new_const(fail_fast: bool) -> Self {
        Self {
            fail_fast,
            include_shadow: false,
            field_mask: &[],
            skipped_fields: &[],
            contexts: &[],
            now_nanos: None,
            path_buf: [EMPTY_PATH_SLOT; INLINE_PATH_CAP],
            path_len: 0,
            path_overflow: Vec::new(),
            skip_buf: [EMPTY_SKIP_SCOPE; INLINE_SKIP_CAP],
            skip_len: 0,
            skip_overflow: Vec::new(),
            violations: Vec::new(),
            runtime_err: None,
        }
    }

    /// Creates a validation state borrowing configuration from `opts` (0 heap allocations).
    #[inline]
    pub fn from_options(opts: &'a ValidateOptions) -> Self {
        Self {
            fail_fast: opts.fail_fast,
            include_shadow: opts.include_shadow,
            field_mask: opts.field_mask.as_slice(),
            skipped_fields: opts.skipped_fields.as_slice(),
            contexts: opts.contexts.as_slice(),
            now_nanos: opts.now_nanos,
            path_buf: [EMPTY_PATH_SLOT; INLINE_PATH_CAP],
            path_len: 0,
            path_overflow: Vec::new(),
            skip_buf: [EMPTY_SKIP_SCOPE; INLINE_SKIP_CAP],
            skip_len: 0,
            skip_overflow: Vec::new(),
            violations: Vec::new(),
            runtime_err: None,
        }
    }

    /// Reports whether rules marked `shadow = true` should be evaluated.
    #[inline(always)]
    pub fn include_shadow(&self) -> bool {
        self.include_shadow
    }

    /// Returns the active caller contexts slice.
    #[inline(always)]
    pub fn contexts(&self) -> &'a [String] {
        self.contexts
    }

    /// Returns the active `FieldMask` paths slice.
    #[inline(always)]
    pub fn field_mask(&self) -> &'a [String] {
        self.field_mask
    }

    /// Replaces the active `FieldMask` paths slice (used for message-level `field_mask_field`).
    #[inline(always)]
    pub fn set_field_mask(&mut self, paths: &'a [String]) {
        self.field_mask = paths;
    }

    /// Returns a consistent UTC epoch nanosecond timestamp for the duration of one validation call.
    #[inline]
    pub fn now_nanos(&mut self) -> i128 {
        if let Some(ts) = self.now_nanos {
            return ts;
        }
        let ts = system_time_to_nanos(::std::time::SystemTime::now());
        self.now_nanos = Some(ts);
        ts
    }

    /// Pushes a field segment onto the inline stack path buffer (0 heap allocations for depth <= 8).
    #[inline]
    pub fn push_field(
        &mut self,
        field_number: i32,
        field_name: &'static str,
        field_type: i32,
        key_type: i32,
        value_type: i32,
    ) {
        let slot = PathSlot {
            field_number,
            field_name,
            field_type,
            key_type,
            value_type,
            subscript: SubscriptSlot::None,
        };
        if self.path_len < INLINE_PATH_CAP {
            self.path_buf[self.path_len] = slot;
        } else {
            self.path_overflow.push(slot);
        }
        self.path_len += 1;
    }

    /// Updates the topmost path segment subscript to a repeated index in place (0 allocs).
    #[inline(always)]
    pub fn set_top_index(&mut self, idx: u64) {
        self.top_slot_mut().subscript = SubscriptSlot::Index(idx);
    }

    /// Updates the topmost path segment subscript to a borrowed string map key in place (0 allocs).
    #[inline(always)]
    pub fn set_top_string_key(&mut self, key: &'a str) {
        self.top_slot_mut().subscript = SubscriptSlot::StringKey(key);
    }

    /// Updates the topmost path segment subscript to a signed int64 map key in place (0 allocs).
    #[inline(always)]
    pub fn set_top_int_key(&mut self, key: i64) {
        self.top_slot_mut().subscript = SubscriptSlot::IntKey(key);
    }

    /// Updates the topmost path segment subscript to an unsigned uint64 map key in place (0 allocs).
    #[inline(always)]
    pub fn set_top_uint_key(&mut self, key: u64) {
        self.top_slot_mut().subscript = SubscriptSlot::UintKey(key);
    }

    /// Updates the topmost path segment subscript to a boolean map key in place (0 allocs).
    #[inline(always)]
    pub fn set_top_bool_key(&mut self, key: bool) {
        self.top_slot_mut().subscript = SubscriptSlot::BoolKey(key);
    }

    /// Clears any subscript on the topmost path segment.
    #[inline(always)]
    pub fn clear_top_subscript(&mut self) {
        self.top_slot_mut().subscript = SubscriptSlot::None;
    }

    /// Pops the topmost field path segment.
    #[inline]
    pub fn pop_field(&mut self) {
        if self.path_len == 0 {
            return;
        }
        self.path_len -= 1;
        if self.path_len >= INLINE_PATH_CAP {
            self.path_overflow.pop();
        }
    }

    /// Reports whether fail-fast or a runtime error demands an immediate exit.
    #[inline(always)]
    pub fn stop(&self) -> bool {
        self.runtime_err.is_some() || (self.fail_fast && !self.violations.is_empty())
    }

    /// Records a runtime evaluation error and halts validation.
    #[cold]
    #[inline(never)]
    pub fn set_runtime_error(&mut self, msg: impl Into<String>) -> bool {
        if self.runtime_err.is_none() {
            self.runtime_err = Some(ValidationRuntimeError::new(msg));
        }
        true
    }

    /// Records a constraint violation (allocating a path snapshot only on failure) and
    /// returns `true` if fail-fast demands an immediate return.
    #[cold]
    #[inline(never)]
    pub fn add_violation(
        &mut self,
        rule_id: &str,
        rule_path: &str,
        code: &str,
        message: impl Into<String>,
        for_key: bool,
        shadow: bool,
    ) -> bool {
        let mut field_path = Vec::with_capacity(self.path_len);
        for idx in 0..self.path_len {
            let slot = self.path_slot_at(idx);
            let subscript = match slot.subscript {
                SubscriptSlot::None => Subscript::None,
                SubscriptSlot::Index(i) => Subscript::Index(i),
                SubscriptSlot::BoolKey(b) => Subscript::BoolKey(b),
                SubscriptSlot::IntKey(k) => Subscript::IntKey(k),
                SubscriptSlot::UintKey(k) => Subscript::UintKey(k),
                SubscriptSlot::StringKey(s) => Subscript::StringKey(s.to_owned()),
            };
            field_path.push(FieldPathElement {
                field_number: slot.field_number,
                field_name: slot.field_name.to_owned(),
                field_type: slot.field_type,
                key_type: slot.key_type,
                value_type: slot.value_type,
                subscript,
            });
        }
        self.violations.push(Violation {
            field_path,
            rule_path: rule_path.to_owned(),
            rule_id: rule_id.to_owned(),
            code: code.to_owned(),
            message: message.into(),
            for_key,
            shadow,
        });
        self.fail_fast
    }

    /// Converts this validation state into the final `Result<(), ValidationError>`.
    #[inline]
    pub fn into_result(self) -> Result<(), ValidationError> {
        if let Some(rt_err) = self.runtime_err {
            return Err(ValidationError::from_runtime_error(rt_err));
        }
        if self.violations.is_empty() {
            return Ok(());
        }
        Err(ValidationError::from_violations(self.violations))
    }

    /// Checks `FieldMask`, configured `skipped_fields`, and static scoped skips without
    /// allocating path strings on the hot path.
    #[inline]
    pub fn should_skip_field(&self, field_name: &str) -> bool {
        if self.skipped_fields.is_empty() && self.skip_len == 0 && self.field_mask.is_empty() {
            return false;
        }
        self.should_skip_field_slow(field_name)
    }

    #[cold]
    #[inline(never)]
    fn should_skip_field_slow(&self, field_name: &str) -> bool {
        if self.matches_configured_skip(field_name) || self.matches_scoped_skip(field_name) {
            return true;
        }
        !self.field_mask.is_empty() && !self.matches_any_field_mask(field_name)
    }

    /// Pushes a static slice of relative field paths to skip while validating inside
    /// the current nested field scope (0 heap allocations for depth <= 4).
    #[inline]
    pub fn push_skips(&mut self, fields: &'static [&'static str]) {
        if fields.is_empty() {
            return;
        }
        let scope = SkipScope {
            depth: self.path_len,
            fields,
        };
        if self.skip_len < INLINE_SKIP_CAP {
            self.skip_buf[self.skip_len] = scope;
        } else {
            self.skip_overflow.push(scope);
        }
        self.skip_len += 1;
    }

    /// Pops the most recently pushed static skip scope.
    #[inline]
    pub fn pop_skips(&mut self) {
        if self.skip_len == 0 {
            return;
        }
        self.skip_len -= 1;
        if self.skip_len >= INLINE_SKIP_CAP {
            self.skip_overflow.pop();
        }
    }

    #[inline(always)]
    fn top_slot_mut(&mut self) -> &mut PathSlot<'a> {
        if self.path_len <= INLINE_PATH_CAP {
            &mut self.path_buf[self.path_len - 1]
        } else {
            &mut self.path_overflow[self.path_len - INLINE_PATH_CAP - 1]
        }
    }

    #[inline(always)]
    fn path_slot_at(&self, idx: usize) -> PathSlot<'a> {
        if idx < INLINE_PATH_CAP {
            self.path_buf[idx]
        } else {
            self.path_overflow[idx - INLINE_PATH_CAP]
        }
    }

    #[inline(always)]
    fn skip_scope_at(&self, idx: usize) -> SkipScope {
        if idx < INLINE_SKIP_CAP {
            self.skip_buf[idx]
        } else {
            self.skip_overflow[idx - INLINE_SKIP_CAP]
        }
    }

    fn matches_configured_skip(&self, field_name: &str) -> bool {
        self.skipped_fields
            .iter()
            .any(|skip| self.path_matches_relative(0, field_name, skip.as_str()))
    }

    fn matches_scoped_skip(&self, field_name: &str) -> bool {
        for idx in 0..self.skip_len {
            let scope = self.skip_scope_at(idx);
            if self.path_len < scope.depth {
                continue;
            }
            for &skip in scope.fields {
                if self.path_matches_relative(scope.depth, field_name, skip) {
                    return true;
                }
            }
        }
        false
    }

    fn matches_any_field_mask(&self, field_name: &str) -> bool {
        self.field_mask
            .iter()
            .any(|mask| self.path_intersects_mask(field_name, mask.as_str()))
    }

    fn path_matches_relative(&self, start_depth: usize, field_name: &str, target: &str) -> bool {
        let mut rem = target;
        for idx in start_depth..self.path_len {
            let seg = self.path_slot_at(idx).field_name;
            let Some(after) = rem.strip_prefix(seg) else {
                return false;
            };
            if after.is_empty() {
                return true;
            }
            let Some(next) = after.strip_prefix('.') else {
                return false;
            };
            rem = next;
        }
        rem == field_name
    }

    fn path_intersects_mask(&self, field_name: &str, mask: &str) -> bool {
        let mut rem = mask;
        for idx in 0..self.path_len {
            let seg = self.path_slot_at(idx).field_name;
            let Some(after) = rem.strip_prefix(seg) else {
                return false;
            };
            if after.is_empty() {
                return true;
            }
            let Some(next) = after.strip_prefix('.') else {
                return false;
            };
            rem = next;
        }
        let Some(after) = rem.strip_prefix(field_name) else {
            return false;
        };
        after.is_empty() || after.starts_with('.')
    }
}

/// Maps active caller contexts (or message defaults when active is empty) onto a 64-bit
/// bitmask corresponding to the message's sorted `known` context names (0 allocs).
#[inline]
pub fn resolve_context_mask(active: &[String], defaults: &[&str], known: &[&str]) -> u64 {
    if known.is_empty() {
        return 0;
    }
    let mut mask = 0u64;
    if !active.is_empty() {
        for name in active {
            for (idx, &item) in known.iter().enumerate() {
                if idx < 64 && item == name.as_str() {
                    mask |= 1u64 << idx;
                    break;
                }
            }
        }
    } else {
        for &name in defaults {
            for (idx, &item) in known.iter().enumerate() {
                if idx < 64 && item == name {
                    mask |= 1u64 << idx;
                    break;
                }
            }
        }
    }
    mask
}

/// Evaluates include/skip context bitmasks in 2 CPU instructions (0 allocs).
#[inline(always)]
pub const fn context_allows(active_mask: u64, required_mask: u64, skip_mask: u64) -> bool {
    if skip_mask != 0 && (active_mask & skip_mask) != 0 {
        return false;
    }
    if required_mask != 0 && (active_mask & required_mask) == 0 {
        return false;
    }
    true
}
