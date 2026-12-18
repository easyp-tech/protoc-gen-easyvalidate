"""Validation state cursor shared across nested message validator calls."""

from __future__ import annotations

import time
from collections.abc import Sequence
from datetime import datetime, timezone

from .errors import (
    FieldPathElement,
    SubscriptKind,
    ValidationError,
    ValidationRuntimeError,
    Violation,
)
from .options import DEFAULT_FAIL_FAST_OPTIONS, ValidateOptions

_EPOCH_UTC = datetime(1970, 1, 1, tzinfo=timezone.utc)
_NANOS_PER_SECOND = 1_000_000_000
_NANOS_PER_MICROSECOND = 1_000
_SECONDS_PER_DAY = 86_400


def datetime_to_ns(dt: datetime) -> int:
    """Convert a Python datetime into exact UTC epoch nanoseconds without float precision loss."""
    aware = dt.replace(tzinfo=timezone.utc) if dt.tzinfo is None else dt.astimezone(timezone.utc)
    delta = aware - _EPOCH_UTC
    total_seconds = delta.days * _SECONDS_PER_DAY + delta.seconds
    return total_seconds * _NANOS_PER_SECOND + delta.microseconds * _NANOS_PER_MICROSECOND


class ValidationState:
    """Mutable per-call validation cursor tracking field path, skips, clock, and violations."""

    __slots__ = (
        "_has_filter",
        "_now_ns",
        "_path",
        "_runtime_error",
        "_skip_scopes",
        "_violations",
        "contexts",
        "fail_fast",
        "field_mask",
        "include_shadow",
        "options",
        "skipped_fields",
    )

    options: ValidateOptions
    fail_fast: bool
    include_shadow: bool
    field_mask: tuple[str, ...]
    skipped_fields: tuple[str, ...]
    contexts: tuple[str, ...]
    _now_ns: int | None
    _path: list[FieldPathElement]
    _skip_scopes: list[tuple[int, Sequence[str]]]
    _violations: list[Violation]
    _runtime_error: ValidationRuntimeError | None
    _has_filter: bool

    def __init__(self, options: ValidateOptions | None = None) -> None:
        opts = DEFAULT_FAIL_FAST_OPTIONS if options is None else options
        self.options = opts
        self.fail_fast = opts.fail_fast
        self.include_shadow = opts.include_shadow
        self.field_mask = opts.field_mask
        self.skipped_fields = opts.skipped_fields
        self.contexts = opts.contexts
        if isinstance(opts.now, datetime):
            self._now_ns = datetime_to_ns(opts.now)
        elif isinstance(opts.now, int):
            self._now_ns = opts.now
        else:
            self._now_ns = None
        self._path = []
        self._skip_scopes = []
        self._violations = []
        self._runtime_error = None
        self._has_filter = bool(self.field_mask or self.skipped_fields)

    def now_ns(self) -> int:
        """Return a consistent UTC epoch nanosecond timestamp for this validation call."""
        if self._now_ns is None:
            self._now_ns = time.time_ns()
        return self._now_ns

    def set_field_mask(self, paths: Sequence[str]) -> tuple[str, ...]:
        """Temporarily replace the active FieldMask paths and return the previous tuple."""
        prev = self.field_mask
        self.field_mask = tuple(paths)
        self._update_filter_flag()
        return prev

    def restore_field_mask(self, prev: tuple[str, ...]) -> None:
        """Restore a previously saved FieldMask tuple."""
        self.field_mask = prev
        self._update_filter_flag()

    def push_field(self, elem: FieldPathElement) -> None:
        """Push a field segment onto the path stack."""
        self._path.append(elem)

    def pop_field(self) -> None:
        """Pop the topmost field segment from the path stack."""
        if self._path:
            self._path.pop()

    def set_top_index(self, idx: int) -> None:
        """Set a repeated index subscript on the topmost path element in-place."""
        top = self._path[-1]
        top.subscript = SubscriptKind.INDEX
        top.index = idx

    def set_top_string_key(self, key: str) -> None:
        """Set a string map-key subscript on the topmost path element in-place."""
        top = self._path[-1]
        top.subscript = SubscriptKind.STRING_KEY
        top.string_key = key

    def set_top_int_key(self, key: int) -> None:
        """Set a signed integer map-key subscript on the topmost path element in-place."""
        top = self._path[-1]
        top.subscript = SubscriptKind.INT_KEY
        top.int_key = key

    def set_top_uint_key(self, key: int) -> None:
        """Set an unsigned integer map-key subscript on the topmost path element in-place."""
        top = self._path[-1]
        top.subscript = SubscriptKind.UINT_KEY
        top.uint_key = key

    def set_top_bool_key(self, key: bool) -> None:
        """Set a boolean map-key subscript on the topmost path element in-place."""
        top = self._path[-1]
        top.subscript = SubscriptKind.BOOL_KEY
        top.bool_key = key

    def clear_top_subscript(self) -> None:
        """Clear any subscript on the topmost path element."""
        if self._path:
            self._path[-1].subscript = SubscriptKind.NONE

    def stop(self) -> bool:
        """Report whether fail-fast or a runtime error requires stopping validation."""
        return self._runtime_error is not None or (self.fail_fast and bool(self._violations))

    def set_runtime_error(self, message: str) -> bool:
        """Record a runtime evaluation error and request immediate halt."""
        if self._runtime_error is None:
            self._runtime_error = ValidationRuntimeError(message)
        return True

    def add_violation(
        self,
        rule_id: str,
        rule_path: str,
        code: str,
        message: str,
        for_key: bool = False,
        shadow: bool = False,
    ) -> bool:
        """Record a constraint violation and return True when fail-fast requires returning."""
        snapshot = tuple(elem.clone() for elem in self._path) if self._path else ()
        self._violations.append(
            Violation(
                field_path=snapshot,
                rule_path=rule_path,
                rule_id=rule_id,
                code=code,
                message=message,
                for_key=for_key,
                shadow=shadow,
            )
        )
        return self.fail_fast

    def error(self) -> ValidationError | ValidationRuntimeError | None:
        """Return the recorded error, or None when validation succeeded."""
        if self._runtime_error is not None:
            return self._runtime_error
        if not self._violations:
            return None
        return ValidationError(self._violations)

    def raise_if_error(self) -> None:
        """Raise ValidationRuntimeError or ValidationError if any error was recorded."""
        err = self.error()
        if err is not None:
            raise err

    def push_skips(self, fields: Sequence[str]) -> None:
        """Push static skipped-field paths relative to the current nesting depth."""
        if not fields:
            return
        self._skip_scopes.append((len(self._path), fields))
        self._has_filter = True

    def pop_skips(self) -> None:
        """Pop the most recently pushed static skip scope."""
        if self._skip_scopes:
            self._skip_scopes.pop()
            self._update_filter_flag()

    def should_skip_field(self, field_name: str) -> bool:
        """Evaluate FieldMask, skipped_fields, and scoped static skips for field_name."""
        if not self._has_filter:
            return False
        if self.skipped_fields:
            for skip in self.skipped_fields:
                if self._path_matches_relative(0, field_name, skip):
                    return True
        if self._skip_scopes:
            cur_len = len(self._path)
            for depth, fields in self._skip_scopes:
                if cur_len < depth:
                    continue
                for skip in fields:
                    if self._path_matches_relative(depth, field_name, skip):
                        return True
        if self.field_mask:
            return not any(self._path_intersects_mask(field_name, mask) for mask in self.field_mask)
        return False

    def _update_filter_flag(self) -> None:
        self._has_filter = bool(self.field_mask or self.skipped_fields or self._skip_scopes)

    def _path_matches_relative(self, start_depth: int, field_name: str, target: str) -> bool:
        rem = target
        for idx in range(start_depth, len(self._path)):
            seg = self._path[idx].field_name
            if not rem.startswith(seg):
                return False
            rem = rem[len(seg) :]
            if not rem:
                return True
            if rem[0] != ".":
                return False
            rem = rem[1:]
        return rem == field_name

    def _path_intersects_mask(self, field_name: str, mask: str) -> bool:
        rem = mask
        for elem in self._path:
            seg = elem.field_name
            if not rem.startswith(seg):
                return False
            rem = rem[len(seg) :]
            if not rem:
                return True
            if rem[0] != ".":
                return False
            rem = rem[1:]
        if not rem.startswith(field_name):
            return False
        rem = rem[len(field_name) :]
        return not rem or rem[0] == "."


State = ValidationState


def resolve_context_mask(active: Sequence[str], defaults: Sequence[str], known: Sequence[str]) -> int:
    """Map active (or default) context names onto an integer bitmask matching known."""
    src = active if active else defaults
    if not src or not known:
        return 0
    mask = 0
    for name in src:
        for idx, item in enumerate(known):
            if item == name:
                mask |= 1 << idx
                break
    return mask


def context_allows(active_mask: int, required_mask: int, skip_mask: int) -> bool:
    """Evaluate include and skip context bitmasks."""
    if skip_mask and (active_mask & skip_mask):
        return False
    return not (required_mask and not (active_mask & required_mask))
