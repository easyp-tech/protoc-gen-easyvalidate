"""Runtime configuration options for EasyValidate Python validators."""

from __future__ import annotations

from collections.abc import Sequence
from datetime import datetime
from typing import Protocol, runtime_checkable


@runtime_checkable
class FieldMaskLike(Protocol):
    """Structural protocol matching google.protobuf.field_mask_pb2.FieldMask."""

    @property
    def paths(self) -> Sequence[str]: ...


def resolve_field_mask_paths(mask: Sequence[str] | FieldMaskLike | None) -> tuple[str, ...]:
    """Normalize a FieldMask message or sequence of path strings into an immutable tuple."""
    if mask is None:
        return ()
    if isinstance(mask, str):
        return (mask,)
    if hasattr(mask, "paths"):
        return tuple(mask.paths)
    return tuple(mask)


class ValidateOptions:
    """Immutable runtime options controlling fail-fast, FieldMask, skips, contexts, shadow, and clock."""

    __slots__ = (
        "contexts",
        "fail_fast",
        "field_mask",
        "include_shadow",
        "now",
        "skipped_fields",
    )

    fail_fast: bool
    field_mask: tuple[str, ...]
    skipped_fields: tuple[str, ...]
    contexts: tuple[str, ...]
    include_shadow: bool
    now: datetime | int | None

    def __init__(
        self,
        fail_fast: bool = True,
        field_mask: Sequence[str] | FieldMaskLike | None = None,
        skipped_fields: Sequence[str] | None = None,
        contexts: Sequence[str] | None = None,
        include_shadow: bool = False,
        now: datetime | int | None = None,
    ) -> None:
        self.fail_fast = fail_fast
        self.field_mask = resolve_field_mask_paths(field_mask)
        self.skipped_fields = tuple(skipped_fields) if skipped_fields else ()
        self.contexts = tuple(contexts) if contexts else ()
        self.include_shadow = include_shadow
        self.now = now

    def __repr__(self) -> str:
        return (
            f"ValidateOptions(fail_fast={self.fail_fast!r}, field_mask={self.field_mask!r}, "
            f"skipped_fields={self.skipped_fields!r}, contexts={self.contexts!r}, "
            f"include_shadow={self.include_shadow!r}, now={self.now!r})"
        )


DEFAULT_FAIL_FAST_OPTIONS: ValidateOptions = ValidateOptions(fail_fast=True)
DEFAULT_ALL_OPTIONS: ValidateOptions = ValidateOptions(fail_fast=False)
