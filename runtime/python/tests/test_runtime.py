"""Unit tests for EasyValidate Python runtime errors, options, state, CEL helpers, and gRPC interceptors."""

from __future__ import annotations

import asyncio
import math
from dataclasses import dataclass
from datetime import datetime, timezone
from typing import Any

import grpc
import pytest
from google.protobuf import duration_pb2, field_mask_pb2, timestamp_pb2

from easyp_validate_runtime import (
    GENCODE_VERSION,
    FieldPathElement,
    FieldViolationDetail,
    SubscriptKind,
    ValidateOptions,
    ValidationError,
    ValidationRuntimeError,
    ValidationState,
    Violation,
    cel_div,
    cel_dur_hours,
    cel_dur_minutes,
    cel_dur_seconds,
    cel_format,
    cel_mod,
    cel_replace,
    cel_split,
    cel_ts_date,
    cel_ts_hours,
    cel_ts_minutes,
    cel_ts_month,
    cel_ts_seconds,
    cel_ts_year,
    context_allows,
    dur_to_ns,
    enforce_version,
    field_mask_equal,
    field_mask_matches_any,
    format_field_path,
    is_finite,
    is_inf,
    is_nan,
    is_valid_utf8,
    resolve_context_mask,
    ts_to_ns,
    unique_items,
)
from easyp_validate_runtime.grpc import AsyncEasyValidateInterceptor, EasyValidateInterceptor


def test_version_enforcement() -> None:
    assert GENCODE_VERSION == 1
    enforce_version(1)
    with pytest.raises(ValidationRuntimeError):
        enforce_version(0)
    with pytest.raises(ValidationRuntimeError):
        enforce_version(99)


def test_field_path_and_validation_error() -> None:
    elems = (
        FieldPathElement(field_number=1, field_name="items", subscript=SubscriptKind.INDEX, index=2),
        FieldPathElement(field_number=2, field_name="tags", subscript=SubscriptKind.STRING_KEY, string_key="env"),
        FieldPathElement(field_number=3, field_name="flags", subscript=SubscriptKind.BOOL_KEY, bool_key=True),
        FieldPathElement(field_number=4, field_name="counts", subscript=SubscriptKind.INT_KEY, int_key=-5),
        FieldPathElement(field_number=5, field_name="ids", subscript=SubscriptKind.UINT_KEY, uint_key=42),
    )
    assert format_field_path(elems) == 'items[2].tags["env"].flags[true].counts[-5].ids[42]'

    v1 = Violation(
        field_path=elems[:2],
        rule_path="string.min_len",
        rule_id="string.min_len",
        code="ITEM_TAG_SHORT",
        message="too short",
    )
    v2 = Violation(
        field_path=(),
        rule_path="",
        rule_id="order.window",
        code="ORDER_WINDOW_BAD",
        message="invalid window",
        shadow=True,
    )
    err = ValidationError([v1, v2])
    assert v1.field_path_string == 'items[2].tags["env"]'
    assert err.has_code("ITEM_TAG_SHORT")
    assert not err.has_code("MISSING")
    assert err.has_rule_id("order.window")
    assert err.codes() == ["ITEM_TAG_SHORT", "ORDER_WINDOW_BAD"]
    assert err.field_violations() == [
        FieldViolationDetail(field='items[2].tags["env"]', description="too short", reason="ITEM_TAG_SHORT"),
        FieldViolationDetail(field="", description="invalid window", reason="ORDER_WINDOW_BAD"),
    ]
    assert "ITEM_TAG_SHORT" in str(err)
    assert "ORDER_WINDOW_BAD" in str(err)


def test_state_fail_fast_vs_collect_all_and_skips() -> None:
    fm = field_mask_pb2.FieldMask(paths=["shipping.city", "total"])
    now_dt = datetime(2026, 12, 18, 12, 30, 0, tzinfo=timezone.utc)
    opts = ValidateOptions(
        fail_fast=False,
        field_mask=fm,
        skipped_fields=["ignored"],
        contexts=["create"],
        include_shadow=True,
        now=now_dt,
    )
    st = ValidationState(opts)
    assert st.now_ns() == int(now_dt.timestamp()) * 1_000_000_000
    assert not st.should_skip_field("shipping")
    assert not st.should_skip_field("total")
    assert st.should_skip_field("email")
    assert st.should_skip_field("ignored")

    st.push_field(FieldPathElement(field_number=1, field_name="shipping"))
    assert not st.should_skip_field("city")
    assert st.should_skip_field("zip")
    st.push_skips(["city"])
    assert st.should_skip_field("city")
    st.pop_skips()
    assert not st.should_skip_field("city")
    assert not st.add_violation("string.min_len", "string.min_len", "CITY_SHORT", "short")
    st.pop_field()
    assert not st.stop()
    with pytest.raises(ValidationError) as exc_info:
        st.raise_if_error()
    assert exc_info.value.codes() == ["CITY_SHORT"]

    ff = ValidationState(ValidateOptions(fail_fast=True))
    assert ff.add_violation("required", "required", "REQ", "missing")
    assert ff.stop()


def test_contexts_and_helpers() -> None:
    known = ("create", "patch", "admin")
    mask = resolve_context_mask(("create",), ("patch",), known)
    assert context_allows(mask, 0b001, 0)
    assert not context_allows(mask, 0b010, 0)
    assert not context_allows(mask, 0, 0b001)

    default_mask = resolve_context_mask((), ("patch",), known)
    assert context_allows(default_mask, 0b010, 0)

    assert is_valid_utf8(b"hello \xc3\xa9")
    assert not is_valid_utf8(b"\xff\xfe")
    assert unique_items([1, 2, 3])
    assert not unique_items([1, 2, 1])
    assert unique_items([float("nan"), float("nan")])
    assert is_finite(1.5)
    assert not is_finite(float("inf"))
    assert is_nan(float("nan"))
    assert is_inf(float("inf"), 1)
    assert is_inf(float("-inf"), -1)
    assert not is_inf(float("-inf"), 1)
    assert field_mask_matches_any("a.b.c", ["a.b"])
    assert not field_mask_matches_any("a.bc", ["a.b"])
    assert field_mask_equal(["a", "b"], ["a", "b"])


def test_cel_helpers_precision() -> None:
    assert cel_div(-7, 2) == -3
    assert cel_mod(-7, 2) == -1
    with pytest.raises(ValidationRuntimeError):
        cel_div(1, 0)
    with pytest.raises(ValidationRuntimeError):
        cel_mod(1, 0)

    assert cel_format("user=%s count=%d hex=%x pct=%%", ["alice", 42, 255]) == "user=alice count=42 hex=ff pct=%"
    assert cel_split("a,b,c", ",", 2) == ["a", "b,c"]
    assert cel_split("a,b,c", ",", 0) == []
    assert cel_replace("aaa", "a", "b", 2) == "bba"
    assert cel_replace("aaa", "a", "b", 0) == "aaa"

    ts = timestamp_pb2.Timestamp(seconds=1_766_061_005, nanos=123_456_789)
    ns = ts_to_ns(ts)
    assert ns == 1_766_061_005 * 1_000_000_000 + 123_456_789
    assert cel_ts_year(ns) == 2025
    assert cel_ts_month(ns) == 11
    assert cel_ts_date(ns) == 18
    assert cel_ts_hours(ns) == 12
    assert cel_ts_minutes(ns) == 30
    assert cel_ts_seconds(ns) == 5

    dur = duration_pb2.Duration(seconds=-3665, nanos=-500_000_000)
    dns = dur_to_ns(dur)
    assert cel_dur_hours(dns) == -1
    assert cel_dur_minutes(dns) == -61
    assert cel_dur_seconds(dns) == -3665
    assert math.isfinite(float(dns))


@dataclass
class _DummyRequest:
    name: str


class _AbortedError(Exception):
    def __init__(self, code: grpc.StatusCode, details: str) -> None:
        self.code = code
        self.details = details
        super().__init__(details)


class _FakeSyncContext:
    def __init__(self) -> None:
        self.metadata: tuple[tuple[str, str], ...] = ()

    def set_trailing_metadata(self, md: tuple[tuple[str, str], ...]) -> None:
        self.metadata = md

    def abort(self, code: grpc.StatusCode, details: str) -> None:
        raise _AbortedError(code, details)


class _FakeAsyncContext(_FakeSyncContext):
    async def abort(self, code: grpc.StatusCode, details: str) -> None:  # type: ignore[override]
        raise _AbortedError(code, details)


def _validate_dummy(req: _DummyRequest, _opts: ValidateOptions | None) -> None:
    if req.name == "runtime-err":
        raise ValidationRuntimeError("bad bytes")
    if not req.name:
        raise ValidationError([Violation((), "required", "required", "NAME_REQUIRED", "name is required")])


def test_grpc_sync_interceptor() -> None:
    interceptor = EasyValidateInterceptor({_DummyRequest: _validate_dummy})
    base_handler: Any = grpc.unary_unary_rpc_method_handler(lambda req, _ctx: f"ok:{req.name}")
    wrapped = interceptor.intercept_service(lambda _details: base_handler, object())

    ctx = _FakeSyncContext()
    assert wrapped.unary_unary(_DummyRequest("alice"), ctx) == "ok:alice"

    bad_ctx = _FakeSyncContext()
    with pytest.raises(_AbortedError) as exc_info:
        wrapped.unary_unary(_DummyRequest(""), bad_ctx)
    assert exc_info.value.code == grpc.StatusCode.INVALID_ARGUMENT
    assert bad_ctx.metadata == (("x-validation-codes", "NAME_REQUIRED"),)

    rt_ctx = _FakeSyncContext()
    with pytest.raises(_AbortedError) as rt_exc:
        wrapped.unary_unary(_DummyRequest("runtime-err"), rt_ctx)
    assert rt_exc.value.code == grpc.StatusCode.INTERNAL


def test_grpc_async_interceptor() -> None:
    async def _run() -> None:
        interceptor = AsyncEasyValidateInterceptor({_DummyRequest: _validate_dummy})

        async def _handler(req: _DummyRequest, _ctx: Any) -> str:
            return f"async:{req.name}"

        base_handler: Any = grpc.unary_unary_rpc_method_handler(_handler)

        async def _cont(_details: Any) -> Any:
            return base_handler

        wrapped = await interceptor.intercept_service(_cont, object())
        ctx = _FakeAsyncContext()
        assert await wrapped.unary_unary(_DummyRequest("bob"), ctx) == "async:bob"

        bad_ctx = _FakeAsyncContext()
        with pytest.raises(_AbortedError) as exc_info:
            await wrapped.unary_unary(_DummyRequest(""), bad_ctx)
        assert exc_info.value.code == grpc.StatusCode.INVALID_ARGUMENT
        assert bad_ctx.metadata == (("x-validation-codes", "NAME_REQUIRED"),)

    asyncio.run(_run())
