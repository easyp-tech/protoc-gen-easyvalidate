"""Canonical error, violation, and field path types for EasyValidate Python."""

from __future__ import annotations

import json
from collections.abc import Sequence
from dataclasses import dataclass
from enum import IntEnum


class SubscriptKind(IntEnum):
    """Identifies which subscript arm is active on a FieldPathElement."""

    NONE = 0
    INDEX = 1
    BOOL_KEY = 2
    INT_KEY = 3
    UINT_KEY = 4
    STRING_KEY = 5


@dataclass(slots=True)
class FieldPathElement:
    """Represents one segment of a protobuf field path."""

    field_number: int = 0
    field_name: str = ""
    field_type: int = 0
    key_type: int = 0
    value_type: int = 0
    subscript: SubscriptKind = SubscriptKind.NONE
    index: int = 0
    bool_key: bool = False
    int_key: int = 0
    uint_key: int = 0
    string_key: str = ""

    def clone(self) -> FieldPathElement:
        """Return a shallow value copy of this path element."""
        return FieldPathElement(
            field_number=self.field_number,
            field_name=self.field_name,
            field_type=self.field_type,
            key_type=self.key_type,
            value_type=self.value_type,
            subscript=self.subscript,
            index=self.index,
            bool_key=self.bool_key,
            int_key=self.int_key,
            uint_key=self.uint_key,
            string_key=self.string_key,
        )


def format_field_path(elements: Sequence[FieldPathElement]) -> str:
    """Format a sequence of FieldPathElements into canonical protovalidate dot/bracket notation."""
    if not elements:
        return ""
    parts: list[str] = []
    for elem in elements:
        seg = elem.field_name
        sub = elem.subscript
        if sub == SubscriptKind.INDEX:
            seg = f"{seg}[{elem.index}]"
        elif sub == SubscriptKind.BOOL_KEY:
            seg = f"{seg}[{'true' if elem.bool_key else 'false'}]"
        elif sub == SubscriptKind.INT_KEY:
            seg = f"{seg}[{elem.int_key}]"
        elif sub == SubscriptKind.UINT_KEY:
            seg = f"{seg}[{elem.uint_key}]"
        elif sub == SubscriptKind.STRING_KEY:
            seg = f"{seg}[{json.dumps(elem.string_key, ensure_ascii=False)}]"
        parts.append(seg)
    return ".".join(parts)


@dataclass(frozen=True, slots=True)
class FieldViolationDetail:
    """Mirrors google.rpc.BadRequest.FieldViolation for HTTP/gRPC error mapping."""

    field: str
    description: str
    reason: str


@dataclass(frozen=True, slots=True)
class Violation:
    """Represents a single constraint failure with both RuleID and machine-readable Code."""

    field_path: tuple[FieldPathElement, ...]
    rule_path: str
    rule_id: str
    code: str
    message: str
    for_key: bool = False
    shadow: bool = False

    @property
    def field_path_string(self) -> str:
        """Return the formatted field path (empty string for message-level violations)."""
        return format_field_path(self.field_path)

    def __str__(self) -> str:
        fp = self.field_path_string
        if not fp:
            if self.code:
                return f"[{self.code}] {self.message}"
            return self.message
        if self.code:
            return f"{fp} [{self.code}]: {self.message}"
        return f"{fp}: {self.message}"


class ValidationRuntimeError(Exception):
    """Reports a runtime evaluation error (e.g. UTF-8 regex on non-UTF-8 bytes)."""

    message: str

    def __init__(self, message: str) -> None:
        self.message = message
        super().__init__(f"validation runtime error: {message}")


class ValidationError(Exception):
    """Aggregates one or more constraint violations returned by validate / validate_all."""

    violations: list[Violation]

    def __init__(self, violations: Sequence[Violation]) -> None:
        self.violations = list(violations)
        super().__init__(self._format_message())

    def _format_message(self) -> str:
        if not self.violations:
            return "validation error"
        if len(self.violations) == 1:
            return f"validation error: {self.violations[0]}"
        lines = ["validation error:"]
        for viol in self.violations:
            lines.append(f" - {viol}")
        return "\n".join(lines)

    def has_code(self, code: str) -> bool:
        """Report whether any violation carries the given machine-readable Code."""
        return any(v.code == code for v in self.violations)

    def has_rule_id(self, rule_id: str) -> bool:
        """Report whether any violation carries the given protovalidate RuleID."""
        return any(v.rule_id == rule_id for v in self.violations)

    def codes(self) -> list[str]:
        """Return all violation Codes in order."""
        return [v.code for v in self.violations]

    def field_violations(self) -> list[FieldViolationDetail]:
        """Convert violations into a flat list suitable for google.rpc.BadRequest or JSON payloads."""
        return [
            FieldViolationDetail(
                field=v.field_path_string,
                description=v.message,
                reason=v.code,
            )
            for v in self.violations
        ]
