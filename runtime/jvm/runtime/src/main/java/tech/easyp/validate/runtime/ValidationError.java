package tech.easyp.validate.runtime;

import java.util.ArrayList;
import java.util.List;

/**
 * Base validation failure carrying one or more constraint {@link Violation}s.
 *
 * <p>Both {@link ValidationException} (the concrete exception thrown by generated validators)
 * and {@code ValidationError} expose the same canonical inspection API ({@link #violations()},
 * {@link #hasCode(String)}, {@link #hasRuleId(String)}, {@link #codes()}, and
 * {@link #fieldViolations()}).
 */
@SuppressWarnings("serial")
public class ValidationError extends RuntimeException {
    private static final long serialVersionUID = 1L;

    private final List<Violation> violations;

    public ValidationError(List<Violation> violations) {
        super(formatMessage(violations));
        this.violations = violations == null ? List.of() : List.copyOf(violations);
    }

    public List<Violation> violations() {
        return violations;
    }

    public List<Violation> getViolations() {
        return violations;
    }

    /** Reports whether any violation carries the given machine-readable code. */
    public boolean hasCode(String code) {
        if (code == null) {
            return false;
        }
        for (int i = 0; i < violations.size(); i++) {
            if (code.equals(violations.get(i).code())) {
                return true;
            }
        }
        return false;
    }

    /** Reports whether any violation carries the given protovalidate rule ID. */
    public boolean hasRuleId(String ruleId) {
        if (ruleId == null) {
            return false;
        }
        for (int i = 0; i < violations.size(); i++) {
            if (ruleId.equals(violations.get(i).ruleId())) {
                return true;
            }
        }
        return false;
    }

    /** Returns all violation codes in violation order. */
    public List<String> codes() {
        if (violations.isEmpty()) {
            return List.of();
        }
        List<String> out = new ArrayList<>(violations.size());
        for (int i = 0; i < violations.size(); i++) {
            out.add(violations.get(i).code());
        }
        return List.copyOf(out);
    }

    public List<String> getCodes() {
        return codes();
    }

    /**
     * Converts all violations into a flat list suitable for constructing
     * {@code google.rpc.BadRequest} or structured HTTP/JSON error payloads.
     */
    public List<FieldViolationDetail> fieldViolations() {
        if (violations.isEmpty()) {
            return List.of();
        }
        List<FieldViolationDetail> out = new ArrayList<>(violations.size());
        for (int i = 0; i < violations.size(); i++) {
            Violation v = violations.get(i);
            out.add(new FieldViolationDetail(v.fieldPathString(), v.message(), v.code()));
        }
        return List.copyOf(out);
    }

    public List<FieldViolationDetail> getFieldViolations() {
        return fieldViolations();
    }

    private static String formatMessage(List<Violation> violations) {
        if (violations == null || violations.isEmpty()) {
            return "validation error";
        }
        if (violations.size() == 1) {
            return "validation error: " + violations.get(0);
        }
        StringBuilder buf = new StringBuilder("validation error:");
        for (int i = 0; i < violations.size(); i++) {
            buf.append("\n - ").append(violations.get(i));
        }
        return buf.toString();
    }
}
