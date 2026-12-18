package tech.easyp.validate.runtime;

import java.util.List;
import java.util.Objects;

/**
 * Immutable representation of a single validation constraint failure, carrying both
 * the protovalidate-compatible {@code ruleId} and the unique machine-readable {@code code}.
 */
public final class Violation {
    private final List<FieldPathElement> fieldPath;
    private final String rulePath;
    private final String ruleId;
    private final String code;
    private final String message;
    private final boolean forKey;
    private final boolean shadow;

    public Violation(
            List<FieldPathElement> fieldPath,
            String rulePath,
            String ruleId,
            String code,
            String message,
            boolean forKey,
            boolean shadow) {
        this.fieldPath = fieldPath == null ? List.of() : List.copyOf(fieldPath);
        this.rulePath = rulePath == null ? "" : rulePath;
        this.ruleId = ruleId == null ? "" : ruleId;
        this.code = code == null ? "" : code;
        this.message = message == null ? "" : message;
        this.forKey = forKey;
        this.shadow = shadow;
    }

    public List<FieldPathElement> fieldPath() {
        return fieldPath;
    }

    public List<FieldPathElement> getFieldPath() {
        return fieldPath;
    }

    /** Returns the formatted dot/bracket field path (empty for message-level violations). */
    public String fieldPathString() {
        return FieldPathElement.formatPath(fieldPath);
    }

    public String getFieldPathString() {
        return fieldPathString();
    }

    public String rulePath() {
        return rulePath;
    }

    public String getRulePath() {
        return rulePath;
    }

    public String ruleId() {
        return ruleId;
    }

    public String getRuleId() {
        return ruleId;
    }

    public String code() {
        return code;
    }

    public String getCode() {
        return code;
    }

    public String message() {
        return message;
    }

    public String getMessage() {
        return message;
    }

    public boolean forKey() {
        return forKey;
    }

    public boolean isForKey() {
        return forKey;
    }

    public boolean shadow() {
        return shadow;
    }

    public boolean isShadow() {
        return shadow;
    }

    @Override
    public String toString() {
        String fp = fieldPathString();
        if (fp.isEmpty()) {
            if (!code.isEmpty()) {
                return "[" + code + "] " + message;
            }
            return message;
        }
        if (!code.isEmpty()) {
            return fp + " [" + code + "]: " + message;
        }
        return fp + ": " + message;
    }

    @Override
    public boolean equals(Object obj) {
        if (this == obj) {
            return true;
        }
        if (!(obj instanceof Violation other)) {
            return false;
        }
        return forKey == other.forKey
                && shadow == other.shadow
                && fieldPath.equals(other.fieldPath)
                && rulePath.equals(other.rulePath)
                && ruleId.equals(other.ruleId)
                && code.equals(other.code)
                && message.equals(other.message);
    }

    @Override
    public int hashCode() {
        return Objects.hash(fieldPath, rulePath, ruleId, code, message, forKey, shadow);
    }
}
