"""Version compatibility contract between generated Python validators and runtime."""

from __future__ import annotations

from .errors import ValidationRuntimeError

# GENCODE_VERSION is the current generated-code ABI version emitted by protoc-gen-easyvalidate.
GENCODE_VERSION: int = 1
MIN_GENCODE_VERSION: int = 1
MAX_GENCODE_VERSION: int = 1


def enforce_version(version: int) -> None:
    """Verify that generated validator code is compatible with this runtime."""
    if version < MIN_GENCODE_VERSION or version > MAX_GENCODE_VERSION:
        raise ValidationRuntimeError(
            f"incompatible easyvalidate gencode version {version}: "
            f"runtime supports [{MIN_GENCODE_VERSION}, {MAX_GENCODE_VERSION}]"
        )
