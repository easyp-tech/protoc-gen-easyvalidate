"""gRPC sync and asyncio server interceptors for EasyValidate Python."""

from __future__ import annotations

from collections.abc import AsyncIterator, Awaitable, Callable, Iterator
from typing import Any

from .errors import ValidationError, ValidationRuntimeError
from .options import ValidateOptions

ValidatorFunc = Callable[[Any, ValidateOptions | None], None]


def _default_dispatch_validator(
    validators: dict[type[Any], ValidatorFunc] | Callable[[Any], ValidatorFunc | None],
    request: Any,
    options: ValidateOptions | None,
) -> None:
    fn = validators.get(type(request)) if isinstance(validators, dict) else validators(request)
    if fn is not None:
        fn(request, options)


def _format_trailing_metadata(err: ValidationError) -> tuple[tuple[str, str], ...]:
    codes = ",".join(code for code in err.codes() if code)
    if not codes:
        return ()
    return (("x-validation-codes", codes),)


class EasyValidateInterceptor:
    """Synchronous grpc.ServerInterceptor validating incoming unary and streaming RPC requests.

    Pass either a dict mapping protobuf message classes to generated validate_with_options
    functions, or a callable resolving a validator function for any request message.
    """

    def __init__(
        self,
        validators: dict[type[Any], ValidatorFunc] | Callable[[Any], ValidatorFunc | None],
        options: ValidateOptions | None = None,
    ) -> None:
        self._validators = validators
        self._options = options

    def intercept_service(
        self,
        continuation: Callable[[Any], Any],
        handler_call_details: Any,
    ) -> Any:
        """Wrap unary/stream RPC handlers with request validation before handler invocation."""
        import grpc

        handler = continuation(handler_call_details)
        if handler is None:
            return None

        def _validate_or_abort(request: Any, context: Any) -> None:
            try:
                _default_dispatch_validator(self._validators, request, self._options)
            except ValidationError as exc:
                metadata = _format_trailing_metadata(exc)
                if metadata:
                    context.set_trailing_metadata(metadata)
                context.abort(grpc.StatusCode.INVALID_ARGUMENT, str(exc))
            except ValidationRuntimeError as exc:
                context.abort(grpc.StatusCode.INTERNAL, str(exc))

        if handler.unary_unary is not None:
            orig_uu = handler.unary_unary

            def wrapped_uu(request: Any, context: Any) -> Any:
                _validate_or_abort(request, context)
                return orig_uu(request, context)

            return grpc.unary_unary_rpc_method_handler(
                wrapped_uu,
                request_deserializer=handler.request_deserializer,
                response_serializer=handler.response_serializer,
            )

        if handler.unary_stream is not None:
            orig_us = handler.unary_stream

            def wrapped_us(request: Any, context: Any) -> Any:
                _validate_or_abort(request, context)
                return orig_us(request, context)

            return grpc.unary_stream_rpc_method_handler(
                wrapped_us,
                request_deserializer=handler.request_deserializer,
                response_serializer=handler.response_serializer,
            )

        if handler.stream_unary is not None:
            orig_su = handler.stream_unary

            def wrapped_su(request_iterator: Iterator[Any], context: Any) -> Any:
                def validated_iter() -> Iterator[Any]:
                    for req in request_iterator:
                        _validate_or_abort(req, context)
                        yield req

                return orig_su(validated_iter(), context)

            return grpc.stream_unary_rpc_method_handler(
                wrapped_su,
                request_deserializer=handler.request_deserializer,
                response_serializer=handler.response_serializer,
            )

        if handler.stream_stream is not None:
            orig_ss = handler.stream_stream

            def wrapped_ss(request_iterator: Iterator[Any], context: Any) -> Any:
                def validated_iter() -> Iterator[Any]:
                    for req in request_iterator:
                        _validate_or_abort(req, context)
                        yield req

                return orig_ss(validated_iter(), context)

            return grpc.stream_stream_rpc_method_handler(
                wrapped_ss,
                request_deserializer=handler.request_deserializer,
                response_serializer=handler.response_serializer,
            )

        return handler


class AsyncEasyValidateInterceptor:
    """Async grpc.aio.ServerInterceptor validating incoming unary and streaming RPC requests."""

    def __init__(
        self,
        validators: dict[type[Any], ValidatorFunc] | Callable[[Any], ValidatorFunc | None],
        options: ValidateOptions | None = None,
    ) -> None:
        self._validators = validators
        self._options = options

    async def intercept_service(
        self,
        continuation: Callable[[Any], Awaitable[Any]],
        handler_call_details: Any,
    ) -> Any:
        """Wrap async unary/stream RPC handlers with request validation."""
        import grpc

        handler = await continuation(handler_call_details)
        if handler is None:
            return None

        async def _validate_or_abort(request: Any, context: Any) -> None:
            try:
                _default_dispatch_validator(self._validators, request, self._options)
            except ValidationError as exc:
                metadata = _format_trailing_metadata(exc)
                if metadata:
                    context.set_trailing_metadata(metadata)
                await context.abort(grpc.StatusCode.INVALID_ARGUMENT, str(exc))
            except ValidationRuntimeError as exc:
                await context.abort(grpc.StatusCode.INTERNAL, str(exc))

        if handler.unary_unary is not None:
            orig_uu = handler.unary_unary

            async def wrapped_uu(request: Any, context: Any) -> Any:
                await _validate_or_abort(request, context)
                return await orig_uu(request, context)

            return grpc.unary_unary_rpc_method_handler(
                wrapped_uu,
                request_deserializer=handler.request_deserializer,
                response_serializer=handler.response_serializer,
            )

        if handler.unary_stream is not None:
            orig_us = handler.unary_stream

            async def wrapped_us(request: Any, context: Any) -> AsyncIterator[Any]:
                await _validate_or_abort(request, context)
                async for resp in orig_us(request, context):
                    yield resp

            return grpc.unary_stream_rpc_method_handler(
                wrapped_us,
                request_deserializer=handler.request_deserializer,
                response_serializer=handler.response_serializer,
            )

        if handler.stream_unary is not None:
            orig_su = handler.stream_unary

            async def wrapped_su(request_iterator: AsyncIterator[Any], context: Any) -> Any:
                async def validated_iter() -> AsyncIterator[Any]:
                    async for req in request_iterator:
                        await _validate_or_abort(req, context)
                        yield req

                return await orig_su(validated_iter(), context)

            return grpc.stream_unary_rpc_method_handler(
                wrapped_su,
                request_deserializer=handler.request_deserializer,
                response_serializer=handler.response_serializer,
            )

        if handler.stream_stream is not None:
            orig_ss = handler.stream_stream

            async def wrapped_ss(request_iterator: AsyncIterator[Any], context: Any) -> AsyncIterator[Any]:
                async def validated_iter() -> AsyncIterator[Any]:
                    async for req in request_iterator:
                        await _validate_or_abort(req, context)
                        yield req

                async for resp in orig_ss(validated_iter(), context):
                    yield resp

            return grpc.stream_stream_rpc_method_handler(
                wrapped_ss,
                request_deserializer=handler.request_deserializer,
                response_serializer=handler.response_serializer,
            )

        return handler
