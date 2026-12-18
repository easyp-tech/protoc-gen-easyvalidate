"""Conformance test against the canonical shared runtime/spec/format_vectors.json (665 vectors)."""

from __future__ import annotations

import json
from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest

from easyp_validate_runtime import (
    is_address,
    is_email,
    is_host_and_port,
    is_hostname,
    is_http_header_name,
    is_http_header_value,
    is_ip,
    is_ip_prefix,
    is_ip_prefix_check,
    is_ip_version,
    is_ip_with_prefixlen,
    is_ipv4,
    is_ipv4_prefix,
    is_ipv4_with_prefixlen,
    is_ipv6,
    is_ipv6_prefix,
    is_ipv6_with_prefixlen,
    is_protobuf_dot_fqn,
    is_protobuf_fqn,
    is_tuuid,
    is_ulid,
    is_uri,
    is_uri_ref,
    is_uuid,
    is_valid_utf8,
    utf8_byte_len,
    utf8_len,
)

SPEC_PATH = Path(__file__).resolve().parents[2] / "spec" / "format_vectors.json"

DISPATCH: dict[str, Callable[[str], bool]] = {
    "address": is_address,
    "email": is_email,
    "host_and_port_optional": lambda s: is_host_and_port(s, False),
    "host_and_port_required": lambda s: is_host_and_port(s, True),
    "hostname": is_hostname,
    "http_header_name_loose": lambda s: is_http_header_name(s, False),
    "http_header_name_strict": lambda s: is_http_header_name(s, True),
    "http_header_value_loose": lambda s: is_http_header_value(s, False),
    "http_header_value_strict": lambda s: is_http_header_value(s, True),
    "ip": is_ip,
    "ip_prefix": is_ip_prefix,
    "ip_with_prefixlen": is_ip_with_prefixlen,
    "ipv4": is_ipv4,
    "ipv4_prefix": is_ipv4_prefix,
    "ipv4_with_prefixlen": is_ipv4_with_prefixlen,
    "ipv6": is_ipv6,
    "ipv6_prefix": is_ipv6_prefix,
    "ipv6_with_prefixlen": is_ipv6_with_prefixlen,
    "protobuf_dot_fqn": is_protobuf_dot_fqn,
    "protobuf_fqn": is_protobuf_fqn,
    "tuuid": is_tuuid,
    "ulid": is_ulid,
    "uri": is_uri,
    "uri_ref": is_uri_ref,
    "uuid": is_uuid,
}


def _load_spec() -> dict[str, Any]:
    data: dict[str, Any] = json.loads(SPEC_PATH.read_text(encoding="utf-8"))
    assert data["version"] == 1
    return data


_SPEC = _load_spec()
_VALIDATOR_CASES: list[tuple[str, int, str, bool, str]] = [
    (name, idx, vec["input"], vec["valid"], vec["note"])
    for name in sorted(_SPEC["validators"])
    for idx, vec in enumerate(_SPEC["validators"][name])
]
_UTF8_CASES: list[tuple[int, str, int, int, str]] = [
    (idx, vec["input"], vec["code_points"], vec["bytes"], vec["note"])
    for idx, vec in enumerate(_SPEC["utf8_counts"])
]


def test_validator_group_coverage() -> None:
    """Ensure every format validator group in format_vectors.json is bound and tested."""
    assert set(_SPEC["validators"].keys()) == set(DISPATCH.keys())
    assert len(_VALIDATOR_CASES) + len(_UTF8_CASES) == 665


@pytest.mark.parametrize(("group", "idx", "raw_input", "expected", "note"), _VALIDATOR_CASES)
def test_format_vector(group: str, idx: int, raw_input: str, expected: bool, note: str) -> None:
    """Verify every RFC format vector matches the shared specification."""
    fn = DISPATCH[group]
    got = fn(raw_input)
    assert got is expected, f"{group}[{idx}]({raw_input!r}) [{note}] = {got}, want {expected}"


@pytest.mark.parametrize(
    ("group", "helper"),
    [
        ("ip", lambda s: is_ip_version(s, 0)),
        ("ipv4", lambda s: is_ip_version(s, 4)),
        ("ipv6", lambda s: is_ip_version(s, 6)),
        ("ip_prefix", lambda s: is_ip_prefix_check(s, 0, True)),
        ("ipv4_prefix", lambda s: is_ip_prefix_check(s, 4, True)),
        ("ipv6_prefix", lambda s: is_ip_prefix_check(s, 6, True)),
        ("ip_with_prefixlen", lambda s: is_ip_prefix_check(s, 0, False)),
        ("ipv4_with_prefixlen", lambda s: is_ip_prefix_check(s, 4, False)),
        ("ipv6_with_prefixlen", lambda s: is_ip_prefix_check(s, 6, False)),
    ],
)
def test_ip_helper_parity(group: str, helper: Callable[[str], bool]) -> None:
    """Verify parameterized IP helpers match the dedicated validators on every vector."""
    for idx, vec in enumerate(_SPEC["validators"][group]):
        got = helper(vec["input"])
        assert got is vec["valid"], f"helper {group}[{idx}]({vec['input']!r}) = {got}, want {vec['valid']}"


@pytest.mark.parametrize(("idx", "raw_input", "expected_cp", "expected_bytes", "note"), _UTF8_CASES)
def test_utf8_count_vector(idx: int, raw_input: str, expected_cp: int, expected_bytes: int, note: str) -> None:
    """Verify Unicode code-point and UTF-8 byte counts match the shared spec."""
    assert is_valid_utf8(raw_input.encode("utf-8"))
    assert utf8_len(raw_input) == expected_cp, f"utf8_counts[{idx}] [{note}] code points mismatch"
    assert utf8_byte_len(raw_input) == expected_bytes, f"utf8_counts[{idx}] [{note}] byte count mismatch"
