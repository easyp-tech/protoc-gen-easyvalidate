"""End-to-end integration tests for examples/basic_python across runtime=package and runtime=inline."""

from __future__ import annotations

import asyncio
import importlib
import sys
from collections.abc import Iterator
from datetime import datetime, timedelta, timezone
from pathlib import Path
from typing import Any

import grpc
import pytest
from google.protobuf import field_mask_pb2, timestamp_pb2

EXAMPLE_ROOT = Path(__file__).resolve().parents[1]


def _load_variant(subdir: str) -> tuple[Any, Any, Any]:
    """Load (orders_pb2, orders_validate, runtime_mod) from a clean sys.path prefix."""
    gen_dir = str(EXAMPLE_ROOT / subdir)
    for key in list(sys.modules):
        if key in ("orders", "_easyvalidate_runtime") or key.startswith(("orders.", "_easyvalidate_runtime.")):
            del sys.modules[key]
    sys.path.insert(0, gen_dir)
    try:
        pb2 = importlib.import_module("orders.v1.orders_pb2")
        val = importlib.import_module("orders.v1.orders_validate")
        rt = val._ev_rt
        return pb2, val, rt
    finally:
        sys.path.remove(gen_dir)


@pytest.fixture(params=["gen_pkg", "gen_inline"])
def variant(request: pytest.FixtureRequest) -> Iterator[tuple[str, Any, Any, Any]]:
    subdir: str = request.param
    pb2, val, rt = _load_variant(subdir)
    yield subdir, pb2, val, rt


def _ts(dt: datetime) -> timestamp_pb2.Timestamp:
    ts = timestamp_pb2.Timestamp()
    ts.FromDatetime(dt)
    return ts


def test_runtime_binding(variant: tuple[str, Any, Any, Any]) -> None:
    subdir, _pb2, _val, rt = variant
    expected = "easyp_validate_runtime" if subdir == "gen_pkg" else "_easyvalidate_runtime"
    assert rt.__name__ == expected


def test_val_v1_contexts_field_mask_skipped_nested_shadow_and_now(variant: tuple[str, Any, Any, Any]) -> None:
    _subdir, pb2, val, rt = variant
    pinned_now = datetime(2026, 12, 18, 12, 0, 0, tzinfo=timezone.utc)

    # 1. Create context: id is NOT required; shipping.internal_notes is skipped;
    #    shipping.zip_code is checked by nested rule; promo_code shadow rule is inactive by default.
    create_req = pb2.CreateOrderRequest(
        customer_email="buyer@easyp.tech",
        total_cents=4200,
        status=pb2.ORDER_STATUS_PENDING,
        shipping=pb2.ShippingAddress(city="Tbilisi", zip_code="01001"),
        promo_code="NOT-A-PROMO",
        created_at=_ts(pinned_now - timedelta(minutes=5)),
        deliver_by=_ts(pinned_now + timedelta(hours=2)),
    )
    val.validate_with_options(
        create_req,
        rt.ValidateOptions(contexts=["create"], now=pinned_now),
    )

    # 2. Shadow rules activate only when include_shadow=True.
    with pytest.raises(rt.ValidationError) as shadow_exc:
        val.validate_with_options(
            create_req,
            rt.ValidateOptions(contexts=["create"], include_shadow=True, now=pinned_now),
        )
    assert shadow_exc.value.has_code(val.CODE_ORD_PROMO_SHADOW_INVALID)
    assert shadow_exc.value.violations[0].shadow is True

    # 3. WithNow detects created_at >= pinned_now as violation.
    future_req = pb2.CreateOrderRequest()
    future_req.CopyFrom(create_req)
    future_req.created_at.CopyFrom(_ts(pinned_now + timedelta(seconds=10)))
    with pytest.raises(rt.ValidationError) as now_exc:
        val.validate_with_options(
            future_req,
            rt.ValidateOptions(contexts=["create"], now=pinned_now),
        )
    assert now_exc.value.has_code(val.CODE_ORD_CREATED_AT_FUTURE)
    assert now_exc.value.has_rule_id("timestamp.lt_now")

    # 4. Nested rule violation reports nested field path "shipping.zip_code".
    bad_zip = pb2.CreateOrderRequest()
    bad_zip.CopyFrom(create_req)
    bad_zip.shipping.zip_code = "ABCDE"
    with pytest.raises(rt.ValidationError) as zip_exc:
        val.validate_with_options(
            bad_zip,
            rt.ValidateOptions(contexts=["create"], now=pinned_now),
        )
    assert zip_exc.value.has_code(val.CODE_ORD_SHIP_ZIP_FORMAT)
    assert zip_exc.value.violations[0].field_path_string == "shipping.zip_code"

    # 5. Patch request with message-level field_mask_field ("update_mask") validates ONLY masked fields.
    patch_req = pb2.CreateOrderRequest(
        id="550e8400-e29b-41d4-a716-446655440000",
        total_cents=9900,
        update_mask=field_mask_pb2.FieldMask(paths=["id", "total_cents"]),
    )
    val.validate_with_options(patch_req, rt.ValidateOptions(contexts=["patch"], now=pinned_now))

    # 6. Collect-all surfaces dual codes + protovalidate RuleIDs + FieldViolations.
    bad = pb2.CreateOrderRequest(
        customer_email="bad",
        total_cents=0,
        status=pb2.ORDER_STATUS_UNSPECIFIED,
        created_at=_ts(pinned_now - timedelta(minutes=1)),
        deliver_by=_ts(pinned_now - timedelta(minutes=5)),
    )
    with pytest.raises(rt.ValidationError) as multi_exc:
        val.validate_with_options(
            bad,
            rt.ValidateOptions(fail_fast=False, contexts=["create"], now=pinned_now),
        )
    err = multi_exc.value
    for expected_code in (
        val.CODE_ORD_CUSTOMER_EMAIL_INVALID,
        val.CODE_ORD_TOTAL_OUT_OF_RANGE,
        val.CODE_ORD_STATUS_INVALID,
        val.CODE_ORD_DELIVERY_WINDOW_INVALID,
    ):
        assert err.has_code(expected_code), f"missing {expected_code} in {err.codes()}"
    assert err.has_rule_id("order.delivery_window")
    assert len(err.field_violations()) >= 4


def test_buf_validate_and_pgv_dialects(variant: tuple[str, Any, Any, Any]) -> None:
    _subdir, pb2, val, rt = variant

    good_item = pb2.CatalogItem(
        item_id="550e8400-e29b-41d4-a716-446655440000",
        sku="ABC-1234",
        list_cents=1000,
        sale_cents=800,
        tags=["sale", "featured"],
        stock_by_region={"us": 10, "eu": 5},
    )
    val.validate(good_item)
    val.validate_catalog_item(good_item)

    bad_item = pb2.CatalogItem(
        item_id="not-a-uuid",
        sku="bad",
        list_cents=500,
        sale_cents=900,
        tags=["dup", "dup"],
        stock_by_region={"usa": -1},
    )
    with pytest.raises(rt.ValidationError) as item_exc:
        val.validate_all(bad_item)
    assert item_exc.value.has_rule_id("string.uuid")
    assert item_exc.value.has_rule_id("string.pattern")
    assert item_exc.value.has_rule_id("repeated.unique")
    assert item_exc.value.has_rule_id("catalog.price_bounds")

    # PGV dialect: skipped_address has (validate.rules).message.skip = true so invalid city is ignored!
    good_pgv = pb2.LegacyCustomer(
        email="legacy@easyp.tech",
        age=21,
        skipped_address=pb2.ShippingAddress(city=""),
    )
    val.validate(good_pgv)

    bad_pgv = pb2.LegacyCustomer(email="nope", age=12)
    with pytest.raises(rt.ValidationError) as pgv_exc:
        val.validate_all(bad_pgv)
    assert pgv_exc.value.has_rule_id("string.email")
    assert pgv_exc.value.has_rule_id("int32.gte")


def test_recursive_messages_and_emit_empty(variant: tuple[str, Any, Any, Any]) -> None:
    _subdir, pb2, val, rt = variant

    tree_ok = pb2.CategoryNode(
        name="Root",
        children=[
            pb2.CategoryNode(
                name="Electronics",
                children=[pb2.CategoryNode(name="Audio"), pb2.CategoryNode(name="Video")],
            )
        ],
    )
    val.validate(tree_ok)

    tree_bad = pb2.CategoryNode(
        name="Root",
        children=[
            pb2.CategoryNode(
                name="Electronics",
                children=[pb2.CategoryNode(name="Audio"), pb2.CategoryNode(name="X")],
            )
        ],
    )
    with pytest.raises(rt.ValidationError) as rec_exc:
        val.validate(tree_bad)
    assert rec_exc.value.has_code(val.CODE_ORD_CATEGORY_NAME_SHORT)
    assert rec_exc.value.violations[0].field_path_string == "children[0].children[1].name"

    # emit_empty=true includes PingRequest validator
    val.validate(pb2.PingRequest(nonce="abc"))
    val.validate_ping_request(pb2.PingRequest(nonce="abc"))


def test_emit_empty_false_omits_empty_message() -> None:
    pb2, val, _rt = _load_variant("gen_no_empty")
    assert not hasattr(val, "validate_ping_request")
    with pytest.raises(TypeError):
        val.validate(pb2.PingRequest(nonce="abc"))


class _AbortSignal(Exception):
    def __init__(self, code: grpc.StatusCode, details: str) -> None:
        self.code = code
        self.details = details
        super().__init__(details)


class _SyncCtx:
    def __init__(self) -> None:
        self.md: tuple[tuple[str, str], ...] = ()

    def set_trailing_metadata(self, md: tuple[tuple[str, str], ...]) -> None:
        self.md = md

    def abort(self, code: grpc.StatusCode, details: str) -> None:
        raise _AbortSignal(code, details)


class _AsyncCtx(_SyncCtx):
    async def abort(self, code: grpc.StatusCode, details: str) -> None:  # type: ignore[override]
        raise _AbortSignal(code, details)


def test_grpc_interceptors_with_generated_validators(variant: tuple[str, Any, Any, Any]) -> None:
    subdir, pb2, val, rt = variant
    grpc_mod = importlib.import_module(
        "easyp_validate_runtime.grpc" if subdir == "gen_pkg" else "_easyvalidate_runtime.grpc"
    )
    pinned_now = datetime(2026, 12, 18, 12, 0, 0, tzinfo=timezone.utc)
    opts = rt.ValidateOptions(contexts=["create"], now=pinned_now)

    sync_interceptor = grpc_mod.EasyValidateInterceptor({pb2.CreateOrderRequest: val.validate_with_options}, opts)
    base_sync: Any = grpc.unary_unary_rpc_method_handler(lambda req, _ctx: f"created:{req.customer_email}")
    wrapped_sync = sync_interceptor.intercept_service(lambda _d: base_sync, object())

    good = pb2.CreateOrderRequest(
        customer_email="rpc@easyp.tech",
        total_cents=500,
        status=pb2.ORDER_STATUS_CONFIRMED,
        created_at=_ts(pinned_now - timedelta(seconds=10)),
    )
    assert wrapped_sync.unary_unary(good, _SyncCtx()) == "created:rpc@easyp.tech"

    bad = pb2.CreateOrderRequest(customer_email="invalid", total_cents=0)
    bad_ctx = _SyncCtx()
    with pytest.raises(_AbortSignal) as exc_info:
        wrapped_sync.unary_unary(bad, bad_ctx)
    assert exc_info.value.code == grpc.StatusCode.INVALID_ARGUMENT
    assert val.CODE_ORD_CUSTOMER_EMAIL_INVALID in dict(bad_ctx.md)["x-validation-codes"]

    async def _check_async() -> None:
        async_interceptor = grpc_mod.AsyncEasyValidateInterceptor(
            {pb2.CreateOrderRequest: val.validate_with_options}, opts
        )

        async def _handler(req: Any, _ctx: Any) -> str:
            return f"async:{req.customer_email}"

        base_async: Any = grpc.unary_unary_rpc_method_handler(_handler)

        async def _cont(_d: Any) -> Any:
            return base_async

        wrapped_async = await async_interceptor.intercept_service(_cont, object())
        assert await wrapped_async.unary_unary(good, _AsyncCtx()) == "async:rpc@easyp.tech"
        with pytest.raises(_AbortSignal) as a_exc:
            await wrapped_async.unary_unary(bad, _AsyncCtx())
        assert a_exc.value.code == grpc.StatusCode.INVALID_ARGUMENT

    asyncio.run(_check_async())
