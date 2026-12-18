"""Comparative Python benchmarks: EasyValidate (AOT) vs buf protovalidate."""

from __future__ import annotations

import gc
import importlib
import importlib.metadata
import json
import sys
import time
import tracemalloc
from collections.abc import Callable
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone
from pathlib import Path
from typing import Any

from google.protobuf import timestamp_pb2

BENCH_DIR = Path(__file__).resolve().parent
REPO_ROOT = BENCH_DIR.parents[1]
sys.path.insert(0, str(BENCH_DIR / "gen"))
sys.path.insert(0, str(REPO_ROOT / "runtime" / "python"))

from bench.v1 import bench_pb2, bench_validate  # noqa: E402


def _make_small_user() -> bench_pb2.SmallUser:
    return bench_pb2.SmallUser(
        id="550e8400-e29b-41d4-a716-446655440000",
        email="alice@easyp.tech",
        name="Alice Developer",
        age=30,
        role=bench_pb2.ROLE_ADMIN,
    )


def _make_large_batch(count: int) -> bench_pb2.LargeBatch:
    items = [
        bench_pb2.OrderItem(
            item_id="550e8400-e29b-41d4-a716-446655440000",
            sku="SKU-1024",
            price_cents=1999,
            quantity=2,
            tags=["fast", "prio", "sale"],
        )
        for _ in range(count)
    ]
    return bench_pb2.LargeBatch(
        batch_id="550e8400-e29b-41d4-a716-446655440000",
        customer_email="buyer@easyp.tech",
        items=items,
    )


def _make_custom_cel_order() -> bench_pb2.CustomCELOrder:
    now = datetime(2026, 12, 18, 12, 0, 0, tzinfo=timezone.utc)
    created = timestamp_pb2.Timestamp()
    created.FromDatetime(now)
    deliver = timestamp_pb2.Timestamp()
    deliver.FromDatetime(now + timedelta(hours=2))
    return bench_pb2.CustomCELOrder(
        created_at=created,
        deliver_by=deliver,
        subtotal_cents=50000,
        discount_cents=5000,
        scores=list(range(1, 33)),
    )


def _make_numeric_bulk(count: int) -> bench_pb2.NumericBulk:
    return bench_pb2.NumericBulk(values=[float(i) * 0.25 for i in range(count)])


@dataclass(frozen=True)
class BenchResult:
    scenario: str
    easy_us: float
    easy_ops_sec: float
    easy_alloc_bytes: float
    pv_us: float | None
    pv_ops_sec: float | None
    speedup: float | None


def _measure(fn: Callable[[], None], warmup: int, min_seconds: float = 0.35) -> tuple[float, float]:
    """Return (microseconds_per_op, allocated_bytes_per_op) for fn."""
    for _ in range(warmup):
        fn()

    # Calibrate iteration count to run for at least min_seconds.
    iters = 1
    while True:
        start = time.perf_counter_ns()
        for _ in range(iters):
            fn()
        elapsed_ns = time.perf_counter_ns() - start
        if elapsed_ns >= int(min_seconds * 1_000_000_000):
            break
        iters = max(iters * 2, int(iters * (min_seconds * 1_000_000_000) / max(elapsed_ns, 1)) + 1)

    gc.collect()
    gc.disable()
    try:
        samples: list[float] = []
        for _ in range(3):
            start = time.perf_counter_ns()
            for _ in range(iters):
                fn()
            elapsed_ns = time.perf_counter_ns() - start
            samples.append(elapsed_ns / iters / 1_000.0)
        us_per_op = min(samples)
    finally:
        gc.enable()

    # Measure average Python heap allocations per call using tracemalloc.
    alloc_iters = min(iters, 200)
    tracemalloc.start()
    snap_before = tracemalloc.take_snapshot()
    for _ in range(alloc_iters):
        fn()
    snap_after = tracemalloc.take_snapshot()
    tracemalloc.stop()
    diff = snap_after.compare_to(snap_before, "lineno")
    total_bytes = sum(stat.size_diff for stat in diff if stat.size_diff > 0)
    alloc_bytes = total_bytes / max(alloc_iters, 1)
    return us_per_op, alloc_bytes


def _load_protovalidate() -> tuple[Any, str] | None:
    try:
        pv_mod: Any = importlib.import_module("protovalidate")
    except ImportError:
        return None
    validator: Any = pv_mod.Validator()
    try:
        version = importlib.metadata.version("protovalidate")
    except importlib.metadata.PackageNotFoundError:
        version = str(getattr(pv_mod, "__version__", "unknown"))
    return validator, version


def run_benchmarks() -> list[BenchResult]:
    small_user = _make_small_user()
    large_batch = _make_large_batch(1000)
    custom_cel = _make_custom_cel_order()
    numeric_bulk = _make_numeric_bulk(10000)

    scenarios: list[tuple[str, Any, Callable[[], None], int]] = [
        ("SmallUser", small_user, lambda: bench_validate.validate_small_user(small_user), 100),
        ("LargeBatch_1000", large_batch, lambda: bench_validate.validate_large_batch(large_batch), 3),
        ("CustomCELOrder", custom_cel, lambda: bench_validate.validate_custom_cel_order(custom_cel), 50),
        ("NumericBulk_10000", numeric_bulk, lambda: bench_validate.validate_numeric_bulk(numeric_bulk), 5),
    ]

    pv_info = _load_protovalidate()
    results: list[BenchResult] = []
    for name, msg, easy_fn, warmup in scenarios:
        # Sanity check before timing.
        easy_fn()
        easy_us, easy_alloc = _measure(easy_fn, warmup=warmup)
        easy_ops = 1_000_000.0 / easy_us

        pv_us: float | None = None
        pv_ops: float | None = None
        speedup: float | None = None
        if pv_info is not None:
            pv_validator, _ver = pv_info

            def _pv_fn(v: Any = pv_validator, m: Any = msg) -> None:
                v.validate(m)

            _pv_fn()
            pv_us, _ = _measure(_pv_fn, warmup=max(1, warmup // 5))
            pv_ops = 1_000_000.0 / pv_us
            speedup = pv_us / easy_us

        results.append(
            BenchResult(
                scenario=name,
                easy_us=easy_us,
                easy_ops_sec=easy_ops,
                easy_alloc_bytes=easy_alloc,
                pv_us=pv_us,
                pv_ops_sec=pv_ops,
                speedup=speedup,
            )
        )
    return results


def main() -> None:
    results = run_benchmarks()
    pv_info = _load_protovalidate()
    pv_label = f"protovalidate ({pv_info[1]})" if pv_info else "protovalidate (not installed)"
    print(f"Python {sys.version.split()[0]} — EasyValidate AOT vs {pv_label}")
    header = (
        f"{'Scenario':<20} {'EasyValidate (us)':>18} "
        f"{'EasyValidate (ops/s)':>22} {'Protovalidate (us)':>20} {'Speedup':>10}"
    )
    print(header)
    print("-" * 94)
    for r in results:
        pv_str = f"{r.pv_us:,.2f}" if r.pv_us is not None else "n/a"
        sp_str = f"{r.speedup:,.1f}x" if r.speedup is not None else "n/a"
        print(f"{r.scenario:<20} {r.easy_us:>18,.2f} {r.easy_ops_sec:>22,.0f} {pv_str:>20} {sp_str:>10}")
    if "--json" in sys.argv:
        print(json.dumps([r.__dict__ for r in results], indent=2))


if __name__ == "__main__":
    main()
