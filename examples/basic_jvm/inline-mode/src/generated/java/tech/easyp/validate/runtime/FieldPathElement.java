package tech.easyp.validate.runtime;

import java.util.List;
import java.util.Objects;

/**
 * Immutable segment of a protobuf field path matching protovalidate FieldPathElement semantics.
 */
public final class FieldPathElement {
    /** Active subscript arm on a {@link FieldPathElement}. */
    public enum SubscriptKind {
        NONE,
        INDEX,
        BOOL_KEY,
        INT_KEY,
        UINT_KEY,
        STRING_KEY
    }

    private final int fieldNumber;
    private final String fieldName;
    private final int fieldType;
    private final int keyType;
    private final int valueType;
    private final SubscriptKind subscriptKind;
    private final long index;
    private final boolean boolKey;
    private final long intKey;
    private final long uintKey;
    private final String stringKey;

    public FieldPathElement(
            int fieldNumber,
            String fieldName,
            int fieldType,
            int keyType,
            int valueType,
            SubscriptKind subscriptKind,
            long index,
            boolean boolKey,
            long intKey,
            long uintKey,
            String stringKey) {
        this.fieldNumber = fieldNumber;
        this.fieldName = Objects.requireNonNull(fieldName, "fieldName");
        this.fieldType = fieldType;
        this.keyType = keyType;
        this.valueType = valueType;
        this.subscriptKind = Objects.requireNonNull(subscriptKind, "subscriptKind");
        this.index = index;
        this.boolKey = boolKey;
        this.intKey = intKey;
        this.uintKey = uintKey;
        this.stringKey = stringKey == null ? "" : stringKey;
    }

    public static FieldPathElement ofField(int fieldNumber, String fieldName, int fieldType) {
        return new FieldPathElement(
                fieldNumber, fieldName, fieldType, 0, 0, SubscriptKind.NONE, 0L, false, 0L, 0L, "");
    }

    public static FieldPathElement ofMapField(
            int fieldNumber, String fieldName, int fieldType, int keyType, int valueType) {
        return new FieldPathElement(
                fieldNumber,
                fieldName,
                fieldType,
                keyType,
                valueType,
                SubscriptKind.NONE,
                0L,
                false,
                0L,
                0L,
                "");
    }

    public static FieldPathElement ofOneof(String fieldName) {
        return new FieldPathElement(0, fieldName, 0, 0, 0, SubscriptKind.NONE, 0L, false, 0L, 0L, "");
    }

    public int fieldNumber() {
        return fieldNumber;
    }

    public int getFieldNumber() {
        return fieldNumber;
    }

    public String fieldName() {
        return fieldName;
    }

    public String getFieldName() {
        return fieldName;
    }

    public int fieldType() {
        return fieldType;
    }

    public int getFieldType() {
        return fieldType;
    }

    public int keyType() {
        return keyType;
    }

    public int getKeyType() {
        return keyType;
    }

    public int valueType() {
        return valueType;
    }

    public int getValueType() {
        return valueType;
    }

    public SubscriptKind subscriptKind() {
        return subscriptKind;
    }

    public SubscriptKind getSubscriptKind() {
        return subscriptKind;
    }

    /** Returns the unsigned 64-bit list index when {@link #subscriptKind()} is {@link SubscriptKind#INDEX}. */
    public long index() {
        return index;
    }

    public long getIndex() {
        return index;
    }

    public boolean boolKey() {
        return boolKey;
    }

    public boolean getBoolKey() {
        return boolKey;
    }

    public long intKey() {
        return intKey;
    }

    public long getIntKey() {
        return intKey;
    }

    /** Returns the unsigned 64-bit map key when {@link #subscriptKind()} is {@link SubscriptKind#UINT_KEY}. */
    public long uintKey() {
        return uintKey;
    }

    public long getUintKey() {
        return uintKey;
    }

    public String stringKey() {
        return stringKey;
    }

    public String getStringKey() {
        return stringKey;
    }

    /**
     * Formats field path elements into canonical protovalidate dot/bracket notation
     * (for example {@code items[0].tags["env"]}).
     */
    public static String formatPath(List<FieldPathElement> elements) {
        if (elements == null || elements.isEmpty()) {
            return "";
        }
        StringBuilder buf = new StringBuilder(elements.size() * 16);
        for (int i = 0; i < elements.size(); i++) {
            FieldPathElement elem = elements.get(i);
            if (i > 0) {
                buf.append('.');
            }
            buf.append(elem.fieldName);
            switch (elem.subscriptKind) {
                case NONE -> {}
                case INDEX -> buf.append('[').append(Long.toUnsignedString(elem.index)).append(']');
                case BOOL_KEY -> buf.append('[').append(elem.boolKey).append(']');
                case INT_KEY -> buf.append('[').append(elem.intKey).append(']');
                case UINT_KEY -> buf.append('[').append(Long.toUnsignedString(elem.uintKey)).append(']');
                case STRING_KEY -> {
                    buf.append('[');
                    appendQuotedString(buf, elem.stringKey);
                    buf.append(']');
                }
            }
        }
        return buf.toString();
    }

    static void appendQuotedString(StringBuilder buf, String value) {
        buf.append('"');
        for (int i = 0; i < value.length(); i++) {
            char ch = value.charAt(i);
            switch (ch) {
                case '\\' -> buf.append("\\\\");
                case '"' -> buf.append("\\\"");
                case '\n' -> buf.append("\\n");
                case '\r' -> buf.append("\\r");
                case '\t' -> buf.append("\\t");
                case '\b' -> buf.append("\\b");
                case '\f' -> buf.append("\\f");
                default -> {
                    if (ch < 0x20 || ch == 0x7f) {
                        buf.append(String.format("\\u%04x", (int) ch));
                    } else {
                        buf.append(ch);
                    }
                }
            }
        }
        buf.append('"');
    }

    @Override
    public boolean equals(Object obj) {
        if (this == obj) {
            return true;
        }
        if (!(obj instanceof FieldPathElement other)) {
            return false;
        }
        return fieldNumber == other.fieldNumber
                && fieldType == other.fieldType
                && keyType == other.keyType
                && valueType == other.valueType
                && index == other.index
                && boolKey == other.boolKey
                && intKey == other.intKey
                && uintKey == other.uintKey
                && fieldName.equals(other.fieldName)
                && subscriptKind == other.subscriptKind
                && stringKey.equals(other.stringKey);
    }

    @Override
    public int hashCode() {
        return Objects.hash(
                fieldNumber,
                fieldName,
                fieldType,
                keyType,
                valueType,
                subscriptKind,
                index,
                boolKey,
                intKey,
                uintKey,
                stringKey);
    }

    @Override
    public String toString() {
        return formatPath(List.of(this));
    }
}
