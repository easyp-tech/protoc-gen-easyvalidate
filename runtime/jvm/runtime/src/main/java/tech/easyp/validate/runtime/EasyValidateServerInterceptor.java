package tech.easyp.validate.runtime;

import io.grpc.ForwardingServerCallListener;
import io.grpc.Metadata;
import io.grpc.ServerCall;
import io.grpc.ServerCallHandler;
import io.grpc.ServerInterceptor;
import io.grpc.Status;
import java.util.HashMap;
import java.util.Map;
import java.util.Objects;

/**
 * Optional gRPC-Java {@link ServerInterceptor} that validates incoming request messages
 * using registered {@link MessageValidator}s and rejects invalid payloads with
 * {@link Status#INVALID_ARGUMENT}.
 *
 * <p>{@code io.grpc:grpc-api} is a {@code compileOnly} dependency so applications that do
 * not use gRPC incur zero transitive gRPC dependencies.
 */
public final class EasyValidateServerInterceptor implements ServerInterceptor {
    private final Map<Class<?>, MessageValidator<Object>> validators;
    private final ValidateOptions options;

    private EasyValidateServerInterceptor(
            Map<Class<?>, MessageValidator<Object>> validators, ValidateOptions options) {
        this.validators = Map.copyOf(validators);
        this.options = options == null ? ValidateOptions.FAIL_FAST : options;
    }

    public static Builder builder() {
        return new Builder();
    }

    @Override
    public <ReqT, RespT> ServerCall.Listener<ReqT> interceptCall(
            ServerCall<ReqT, RespT> call,
            Metadata headers,
            ServerCallHandler<ReqT, RespT> next) {
        ServerCall.Listener<ReqT> delegate = next.startCall(call, headers);
        return new ForwardingServerCallListener.SimpleForwardingServerCallListener<>(delegate) {
            private boolean closed;

            @Override
            public void onMessage(ReqT message) {
                if (closed) {
                    return;
                }
                if (message != null) {
                    MessageValidator<Object> validator = validators.get(message.getClass());
                    if (validator != null) {
                        ValidationState state = new ValidationState(options);
                        try {
                            validator.validate(message, state);
                            state.throwIfInvalid();
                        } catch (ValidationException ex) {
                            closed = true;
                            call.close(Status.INVALID_ARGUMENT.withDescription(ex.getMessage()), new Metadata());
                            return;
                        } catch (ValidationRuntimeException ex) {
                            closed = true;
                            call.close(Status.INTERNAL.withDescription(ex.getMessage()), new Metadata());
                            return;
                        }
                    }
                }
                super.onMessage(message);
            }

            @Override
            public void onHalfClose() {
                if (!closed) {
                    super.onHalfClose();
                }
            }
        };
    }

    /** Fluent builder for {@link EasyValidateServerInterceptor}. */
    public static final class Builder {
        private final Map<Class<?>, MessageValidator<Object>> validators = new HashMap<>();
        private ValidateOptions options = ValidateOptions.FAIL_FAST;

        private Builder() {}

        public <T> Builder register(Class<T> messageClass, MessageValidator<T> validator) {
            Objects.requireNonNull(messageClass, "messageClass");
            Objects.requireNonNull(validator, "validator");
            validators.put(messageClass, (msg, st) -> validator.validate(messageClass.cast(msg), st));
            return this;
        }

        public Builder options(ValidateOptions options) {
            this.options = Objects.requireNonNull(options, "options");
            return this;
        }

        public EasyValidateServerInterceptor build() {
            return new EasyValidateServerInterceptor(validators, options);
        }
    }
}
