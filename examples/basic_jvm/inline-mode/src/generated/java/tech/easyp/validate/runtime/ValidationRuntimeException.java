package tech.easyp.validate.runtime;

/**
 * Unchecked exception reporting a runtime validation evaluation error (such as applying a
 * UTF-8 regular expression to non-UTF-8 bytes or a CEL division-by-zero), distinct from
 * constraint {@link ValidationException} failures.
 */
public final class ValidationRuntimeException extends RuntimeException {
    private static final long serialVersionUID = 1L;

    public ValidationRuntimeException(String message) {
        super("validation runtime error: " + (message == null ? "" : message));
    }

    public ValidationRuntimeException(String message, Throwable cause) {
        super("validation runtime error: " + (message == null ? "" : message), cause);
    }
}
