package tech.easyp.validate.runtime;

import java.time.Instant;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

/**
 * Low-allocation traversal cursor shared across nested message validation calls.
 *
 * <p>Uses inline parallel arrays for the field path stack and static skip scopes so valid
 * messages incur zero per-field object allocations on the hot path.
 */
public final class ValidationState {
    private static final int INITIAL_PATH_CAP = 8;
    private static final int INITIAL_SKIP_CAP = 4;

    private final ValidateOptions options;
    private Instant nowCached;
    private boolean nowLoaded;

    // Parallel path stack arrays avoid allocating FieldPathElement objects unless a violation occurs.
    private int[] pathFieldNumber = new int[INITIAL_PATH_CAP];
    private String[] pathFieldName = new String[INITIAL_PATH_CAP];
    private int[] pathFieldType = new int[INITIAL_PATH_CAP];
    private int[] pathKeyType = new int[INITIAL_PATH_CAP];
    private int[] pathValueType = new int[INITIAL_PATH_CAP];
    private FieldPathElement.SubscriptKind[] pathSubscript =
            new FieldPathElement.SubscriptKind[INITIAL_PATH_CAP];
    private long[] pathLongSub = new long[INITIAL_PATH_CAP];
    private boolean[] pathBoolSub = new boolean[INITIAL_PATH_CAP];
    private String[] pathStringSub = new String[INITIAL_PATH_CAP];
    private int pathLen;

    // Scoped static skipped_fields stack.
    private int[] skipDepth = new int[INITIAL_SKIP_CAP];
    private String[][] skipFields = new String[INITIAL_SKIP_CAP][];
    private int skipLen;

    // Active FieldMask (initialized from options; may be temporarily overridden by field_mask_field).
    private List<String> activeFieldMask;

    private List<Violation> violations;
    private ValidationRuntimeException runtimeError;

    public ValidationState(ValidateOptions options) {
        ValidateOptions resolved = options == null ? ValidateOptions.FAIL_FAST : options;
        this.options = resolved;
        this.activeFieldMask = resolved.fieldMask();
        if (resolved.hasNow()) {
            this.nowCached = resolved.now();
            this.nowLoaded = true;
        }
    }

    public ValidateOptions options() {
        return options;
    }

    public boolean includeShadow() {
        return options.includeShadow();
    }

    /** Returns a consistent timestamp for the duration of a single validation call. */
    public Instant now() {
        if (!nowLoaded) {
            nowCached = Instant.now();
            nowLoaded = true;
        }
        return nowCached;
    }

    public List<String> activeFieldMask() {
        return activeFieldMask;
    }

    public void setActiveFieldMask(List<String> mask) {
        this.activeFieldMask = mask == null ? List.of() : mask;
    }

    public void pushField(int fieldNumber, String fieldName, int fieldType) {
        pushMapField(fieldNumber, fieldName, fieldType, 0, 0);
    }

    public void pushMapField(
            int fieldNumber, String fieldName, int fieldType, int keyType, int valueType) {
        ensurePathCapacity(pathLen + 1);
        int idx = pathLen++;
        pathFieldNumber[idx] = fieldNumber;
        pathFieldName[idx] = fieldName;
        pathFieldType[idx] = fieldType;
        pathKeyType[idx] = keyType;
        pathValueType[idx] = valueType;
        pathSubscript[idx] = FieldPathElement.SubscriptKind.NONE;
        pathLongSub[idx] = 0L;
        pathBoolSub[idx] = false;
        pathStringSub[idx] = null;
    }

    public void pushOneof(String oneofName) {
        pushMapField(0, oneofName, 0, 0, 0);
    }

    public void setTopIndex(long index) {
        int idx = pathLen - 1;
        pathSubscript[idx] = FieldPathElement.SubscriptKind.INDEX;
        pathLongSub[idx] = index;
    }

    public void setTopStringKey(String key) {
        int idx = pathLen - 1;
        pathSubscript[idx] = FieldPathElement.SubscriptKind.STRING_KEY;
        pathStringSub[idx] = key;
    }

    public void setTopIntKey(long key) {
        int idx = pathLen - 1;
        pathSubscript[idx] = FieldPathElement.SubscriptKind.INT_KEY;
        pathLongSub[idx] = key;
    }

    public void setTopUintKey(long key) {
        int idx = pathLen - 1;
        pathSubscript[idx] = FieldPathElement.SubscriptKind.UINT_KEY;
        pathLongSub[idx] = key;
    }

    public void setTopBoolKey(boolean key) {
        int idx = pathLen - 1;
        pathSubscript[idx] = FieldPathElement.SubscriptKind.BOOL_KEY;
        pathBoolSub[idx] = key;
    }

    public void clearTopSubscript() {
        int idx = pathLen - 1;
        pathSubscript[idx] = FieldPathElement.SubscriptKind.NONE;
        pathStringSub[idx] = null;
    }

    public void popField() {
        if (pathLen > 0) {
            pathLen--;
            pathFieldName[pathLen] = null;
            pathStringSub[pathLen] = null;
        }
    }

    public void pushSkips(String[] fields) {
        if (fields == null || fields.length == 0) {
            return;
        }
        if (skipLen >= skipDepth.length) {
            int nextCap = skipDepth.length * 2;
            skipDepth = Arrays.copyOf(skipDepth, nextCap);
            skipFields = Arrays.copyOf(skipFields, nextCap);
        }
        skipDepth[skipLen] = pathLen;
        skipFields[skipLen] = fields;
        skipLen++;
    }

    public void popSkips() {
        if (skipLen > 0) {
            skipLen--;
            skipFields[skipLen] = null;
        }
    }

    /** Reports whether fail-fast has already recorded a violation or a runtime error occurred. */
    public boolean stop() {
        return runtimeError != null
                || (options.failFast() && violations != null && !violations.isEmpty());
    }

    /** Records a runtime evaluation error and halts further validation. */
    public boolean setRuntimeError(String message) {
        if (runtimeError == null) {
            runtimeError = new ValidationRuntimeException(message);
        }
        return true;
    }

    /**
     * Records a constraint violation (snapshotting the field path only on failure) and
     * returns {@code true} if fail-fast requires an immediate return.
     */
    public boolean addViolation(
            String ruleId,
            String rulePath,
            String code,
            String message,
            boolean forKey,
            boolean shadow) {
        if (violations == null) {
            violations = new ArrayList<>(options.failFast() ? 1 : 4);
        }
        List<FieldPathElement> snapshot = snapshotPath();
        violations.add(new Violation(snapshot, rulePath, ruleId, code, message, forKey, shadow));
        return options.failFast();
    }

    /**
     * Throws {@link ValidationRuntimeException} if a runtime error occurred, or
     * {@link ValidationException} if one or more violations were recorded.
     */
    public void throwIfInvalid() {
        if (runtimeError != null) {
            throw runtimeError;
        }
        if (violations != null && !violations.isEmpty()) {
            throw new ValidationException(violations);
        }
    }

    /** Returns the recorded {@link ValidationException}, or {@code null} if valid. */
    public ValidationException validationException() {
        if (runtimeError != null) {
            throw runtimeError;
        }
        if (violations == null || violations.isEmpty()) {
            return null;
        }
        return new ValidationException(violations);
    }

    /**
     * Checks active FieldMask, configured skippedFields, and scoped static skips against
     * the current path + {@code fieldName} without allocating strings.
     */
    public boolean shouldSkipField(String fieldName) {
        List<String> skipped = options.skippedFields();
        for (int i = 0; i < skipped.size(); i++) {
            if (pathMatchesRelative(0, fieldName, skipped.get(i))) {
                return true;
            }
        }
        for (int i = 0; i < skipLen; i++) {
            int depth = skipDepth[i];
            if (pathLen < depth) {
                continue;
            }
            String[] fields = skipFields[i];
            for (int j = 0; j < fields.length; j++) {
                if (pathMatchesRelative(depth, fieldName, fields[j])) {
                    return true;
                }
            }
        }
        if (!activeFieldMask.isEmpty()) {
            for (int i = 0; i < activeFieldMask.size(); i++) {
                if (pathIntersectsMask(fieldName, activeFieldMask.get(i))) {
                    return false;
                }
            }
            return true;
        }
        return false;
    }

    /**
     * Maps active contexts (or message defaults when active is empty) onto a 64-bit bitmask
     * aligned with the message's sorted {@code known} context table.
     */
    public long resolveContextMask(String[] defaults, String[] known) {
        if (known == null || known.length == 0) {
            return 0L;
        }
        List<String> active = options.contexts();
        if (!active.isEmpty()) {
            long mask = 0L;
            for (int i = 0; i < active.size(); i++) {
                String name = active.get(i);
                for (int j = 0; j < known.length; j++) {
                    if (known[j].equals(name)) {
                        mask |= 1L << j;
                        break;
                    }
                }
            }
            return mask;
        }
        if (defaults == null || defaults.length == 0) {
            return 0L;
        }
        long mask = 0L;
        for (int i = 0; i < defaults.length; i++) {
            String name = defaults[i];
            for (int j = 0; j < known.length; j++) {
                if (known[j].equals(name)) {
                    mask |= 1L << j;
                    break;
                }
            }
        }
        return mask;
    }

    /** Evaluates include/skip context bitmasks in two bitwise operations (0 allocations). */
    public static boolean contextAllows(long activeMask, long requiredMask, long skipMask) {
        if (skipMask != 0L && (activeMask & skipMask) != 0L) {
            return false;
        }
        if (requiredMask != 0L && (activeMask & requiredMask) == 0L) {
            return false;
        }
        return true;
    }

    private List<FieldPathElement> snapshotPath() {
        if (pathLen == 0) {
            return List.of();
        }
        List<FieldPathElement> out = new ArrayList<>(pathLen);
        for (int i = 0; i < pathLen; i++) {
            FieldPathElement.SubscriptKind kind = pathSubscript[i];
            long idxVal = kind == FieldPathElement.SubscriptKind.INDEX ? pathLongSub[i] : 0L;
            boolean boolVal = kind == FieldPathElement.SubscriptKind.BOOL_KEY && pathBoolSub[i];
            long intVal = kind == FieldPathElement.SubscriptKind.INT_KEY ? pathLongSub[i] : 0L;
            long uintVal = kind == FieldPathElement.SubscriptKind.UINT_KEY ? pathLongSub[i] : 0L;
            String strVal =
                    kind == FieldPathElement.SubscriptKind.STRING_KEY ? pathStringSub[i] : "";
            out.add(
                    new FieldPathElement(
                            pathFieldNumber[i],
                            pathFieldName[i],
                            pathFieldType[i],
                            pathKeyType[i],
                            pathValueType[i],
                            kind,
                            idxVal,
                            boolVal,
                            intVal,
                            uintVal,
                            strVal));
        }
        return out;
    }

    private boolean pathMatchesRelative(int startDepth, String fieldName, String target) {
        int pos = 0;
        int len = target.length();
        for (int i = startDepth; i < pathLen; i++) {
            String seg = pathFieldName[i];
            int segLen = seg.length();
            if (len - pos < segLen || !target.regionMatches(pos, seg, 0, segLen)) {
                return false;
            }
            pos += segLen;
            if (pos == len) {
                return true;
            }
            if (target.charAt(pos) != '.') {
                return false;
            }
            pos++;
        }
        int remLen = len - pos;
        return remLen == fieldName.length() && target.regionMatches(pos, fieldName, 0, remLen);
    }

    private boolean pathIntersectsMask(String fieldName, String mask) {
        int pos = 0;
        int len = mask.length();
        for (int i = 0; i < pathLen; i++) {
            String seg = pathFieldName[i];
            int segLen = seg.length();
            if (len - pos < segLen || !mask.regionMatches(pos, seg, 0, segLen)) {
                return false;
            }
            pos += segLen;
            if (pos == len) {
                return true;
            }
            if (mask.charAt(pos) != '.') {
                return false;
            }
            pos++;
        }
        int fLen = fieldName.length();
        if (len - pos < fLen || !mask.regionMatches(pos, fieldName, 0, fLen)) {
            return false;
        }
        pos += fLen;
        return pos == len || mask.charAt(pos) == '.';
    }

    private void ensurePathCapacity(int needed) {
        if (needed <= pathFieldNumber.length) {
            return;
        }
        int nextCap = pathFieldNumber.length * 2;
        pathFieldNumber = Arrays.copyOf(pathFieldNumber, nextCap);
        pathFieldName = Arrays.copyOf(pathFieldName, nextCap);
        pathFieldType = Arrays.copyOf(pathFieldType, nextCap);
        pathKeyType = Arrays.copyOf(pathKeyType, nextCap);
        pathValueType = Arrays.copyOf(pathValueType, nextCap);
        pathSubscript = Arrays.copyOf(pathSubscript, nextCap);
        pathLongSub = Arrays.copyOf(pathLongSub, nextCap);
        pathBoolSub = Arrays.copyOf(pathBoolSub, nextCap);
        pathStringSub = Arrays.copyOf(pathStringSub, nextCap);
    }
}
