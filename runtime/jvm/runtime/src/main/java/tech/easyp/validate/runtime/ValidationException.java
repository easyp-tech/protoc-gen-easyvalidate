package tech.easyp.validate.runtime;

import java.util.List;

/**
 * Unchecked exception thrown by generated validators when one or more protobuf constraints fail.
 *
 * <p>Extends {@link ValidationError} so callers can catch either {@code ValidationException}
 * or {@code ValidationError}.
 */
public final class ValidationException extends ValidationError {
    private static final long serialVersionUID = 1L;

    public ValidationException(List<Violation> violations) {
        super(violations);
    }
}
