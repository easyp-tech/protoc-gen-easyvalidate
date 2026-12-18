package tech.easyp.validate.runtime;

/**
 * Functional contract for generated message validators.
 *
 * @param <T> protobuf message type
 */
@FunctionalInterface
public interface MessageValidator<T> {
    /**
     * Validates {@code message} into {@code state}.
     *
     * @param message message instance to validate (may be null)
     * @param state shared traversal state
     */
    void validate(T message, ValidationState state);
}
