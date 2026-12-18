using System;
using System.Collections.Generic;
using System.Globalization;
using System.Text;

namespace EasyP.Validate.Runtime
{
    /// <summary>Active subscript discriminator on a <see cref="FieldPathElement"/>.</summary>
    public enum SubscriptKind
    {
        None = 0,
        Index = 1,
        BoolKey = 2,
        IntKey = 3,
        UintKey = 4,
        StringKey = 5,
    }

    /// <summary>
    /// Immutable segment of a protobuf field path matching protovalidate FieldPathElement semantics.
    /// </summary>
    public sealed class FieldPathElement : IEquatable<FieldPathElement>
    {
        public FieldPathElement(
            int fieldNumber,
            string fieldName,
            int fieldType,
            int keyType,
            int valueType,
            SubscriptKind subscriptKind,
            ulong index,
            bool boolKey,
            long intKey,
            ulong uintKey,
            string? stringKey)
        {
            FieldNumber = fieldNumber;
            FieldName = fieldName ?? throw new ArgumentNullException(nameof(fieldName));
            FieldType = fieldType;
            KeyType = keyType;
            ValueType = valueType;
            SubscriptKind = subscriptKind;
            Index = index;
            BoolKey = boolKey;
            IntKey = intKey;
            UintKey = uintKey;
            StringKey = stringKey ?? string.Empty;
        }

        public int FieldNumber { get; }
        public string FieldName { get; }
        public int FieldType { get; }
        public int KeyType { get; }
        public int ValueType { get; }
        public SubscriptKind SubscriptKind { get; }
        public ulong Index { get; }
        public bool BoolKey { get; }
        public long IntKey { get; }
        public ulong UintKey { get; }
        public string StringKey { get; }

        public static FieldPathElement OfField(int fieldNumber, string fieldName, int fieldType)
            => new FieldPathElement(fieldNumber, fieldName, fieldType, 0, 0, SubscriptKind.None, 0UL, false, 0L, 0UL, string.Empty);

        public static FieldPathElement OfMapField(int fieldNumber, string fieldName, int fieldType, int keyType, int valueType)
            => new FieldPathElement(fieldNumber, fieldName, fieldType, keyType, valueType, SubscriptKind.None, 0UL, false, 0L, 0UL, string.Empty);

        public static FieldPathElement OfOneof(string fieldName)
            => new FieldPathElement(0, fieldName, 0, 0, 0, SubscriptKind.None, 0UL, false, 0L, 0UL, string.Empty);

        /// <summary>
        /// Formats field path elements into canonical protovalidate dot/bracket notation
        /// (for example <c>items[0].tags["env"]</c>).
        /// </summary>
        public static string FormatPath(IReadOnlyList<FieldPathElement>? elements)
        {
            if (elements == null || elements.Count == 0)
            {
                return string.Empty;
            }

            var buf = new StringBuilder(elements.Count * 16);
            for (int i = 0; i < elements.Count; i++)
            {
                FieldPathElement elem = elements[i];
                if (i > 0)
                {
                    buf.Append('.');
                }
                buf.Append(elem.FieldName);
                switch (elem.SubscriptKind)
                {
                    case SubscriptKind.None:
                        break;
                    case SubscriptKind.Index:
                        buf.Append('[').Append(elem.Index.ToString(CultureInfo.InvariantCulture)).Append(']');
                        break;
                    case SubscriptKind.BoolKey:
                        buf.Append('[').Append(elem.BoolKey ? "true" : "false").Append(']');
                        break;
                    case SubscriptKind.IntKey:
                        buf.Append('[').Append(elem.IntKey.ToString(CultureInfo.InvariantCulture)).Append(']');
                        break;
                    case SubscriptKind.UintKey:
                        buf.Append('[').Append(elem.UintKey.ToString(CultureInfo.InvariantCulture)).Append(']');
                        break;
                    case SubscriptKind.StringKey:
                        buf.Append('[');
                        AppendQuotedString(buf, elem.StringKey);
                        buf.Append(']');
                        break;
                }
            }
            return buf.ToString();
        }

        internal static void AppendQuotedString(StringBuilder buf, string value)
        {
            buf.Append('"');
            for (int i = 0; i < value.Length; i++)
            {
                char ch = value[i];
                switch (ch)
                {
                    case '\\':
                        buf.Append(@"\\");
                        break;
                    case '"':
                        buf.Append("\\\"");
                        break;
                    case '\n':
                        buf.Append(@"\n");
                        break;
                    case '\r':
                        buf.Append(@"\r");
                        break;
                    case '\t':
                        buf.Append(@"\t");
                        break;
                    case '\b':
                        buf.Append(@"\b");
                        break;
                    case '\f':
                        buf.Append(@"\f");
                        break;
                    default:
                        if (ch < 0x20 || ch == 0x7f)
                        {
                            buf.Append("\\u");
                            buf.Append(((int)ch).ToString("x4", CultureInfo.InvariantCulture));
                        }
                        else
                        {
                            buf.Append(ch);
                        }
                        break;
                }
            }
            buf.Append('"');
        }

        public bool Equals(FieldPathElement? other)
        {
            if (ReferenceEquals(this, other))
            {
                return true;
            }
            if (other is null)
            {
                return false;
            }
            return FieldNumber == other.FieldNumber
                && FieldType == other.FieldType
                && KeyType == other.KeyType
                && ValueType == other.ValueType
                && SubscriptKind == other.SubscriptKind
                && Index == other.Index
                && BoolKey == other.BoolKey
                && IntKey == other.IntKey
                && UintKey == other.UintKey
                && string.Equals(FieldName, other.FieldName, StringComparison.Ordinal)
                && string.Equals(StringKey, other.StringKey, StringComparison.Ordinal);
        }

        public override bool Equals(object? obj) => obj is FieldPathElement other && Equals(other);

        public override int GetHashCode()
        {
            var hc = new HashCode();
            hc.Add(FieldNumber);
            hc.Add(FieldName, StringComparer.Ordinal);
            hc.Add(FieldType);
            hc.Add(KeyType);
            hc.Add(ValueType);
            hc.Add(SubscriptKind);
            hc.Add(Index);
            hc.Add(BoolKey);
            hc.Add(IntKey);
            hc.Add(UintKey);
            hc.Add(StringKey, StringComparer.Ordinal);
            return hc.ToHashCode();
        }

        public override string ToString() => FormatPath(new[] { this });
    }

    /// <summary>
    /// Flat field violation projection suitable for constructing <c>google.rpc.BadRequest</c>
    /// or structured HTTP/JSON error responses.
    /// </summary>
    public sealed class FieldViolationDetail : IEquatable<FieldViolationDetail>
    {
        public FieldViolationDetail(string field, string description, string code)
        {
            Field = field ?? string.Empty;
            Description = description ?? string.Empty;
            Code = code ?? string.Empty;
        }

        public string Field { get; }
        public string Description { get; }
        public string Code { get; }

        public bool Equals(FieldViolationDetail? other)
        {
            if (ReferenceEquals(this, other))
            {
                return true;
            }
            if (other is null)
            {
                return false;
            }
            return string.Equals(Field, other.Field, StringComparison.Ordinal)
                && string.Equals(Description, other.Description, StringComparison.Ordinal)
                && string.Equals(Code, other.Code, StringComparison.Ordinal);
        }

        public override bool Equals(object? obj) => obj is FieldViolationDetail other && Equals(other);

        public override int GetHashCode() => HashCode.Combine(Field, Description, Code);

        public override string ToString() => $"{Field} [{Code}]: {Description}";
    }

    /// <summary>
    /// Immutable representation of a single validation constraint failure carrying both
    /// the protovalidate-compatible <see cref="RuleId"/> and the unique machine-readable <see cref="Code"/>.
    /// </summary>
    public sealed class Violation : IEquatable<Violation>
    {
        private static readonly IReadOnlyList<FieldPathElement> EmptyPath = Array.Empty<FieldPathElement>();

        public Violation(
            IReadOnlyList<FieldPathElement>? fieldPath,
            string? rulePath,
            string? ruleId,
            string? code,
            string? message,
            bool forKey,
            bool shadow)
        {
            if (fieldPath == null || fieldPath.Count == 0)
            {
                FieldPath = EmptyPath;
            }
            else
            {
                var copy = new FieldPathElement[fieldPath.Count];
                for (int i = 0; i < fieldPath.Count; i++)
                {
                    copy[i] = fieldPath[i];
                }
                FieldPath = copy;
            }
            RulePath = rulePath ?? string.Empty;
            RuleId = ruleId ?? string.Empty;
            Code = code ?? string.Empty;
            Message = message ?? string.Empty;
            ForKey = forKey;
            Shadow = shadow;
        }

        public IReadOnlyList<FieldPathElement> FieldPath { get; }
        public string FieldPathString => FieldPathElement.FormatPath(FieldPath);
        public string RulePath { get; }
        public string RuleId { get; }
        public string Code { get; }
        public string Message { get; }
        public bool ForKey { get; }
        public bool Shadow { get; }

        public override string ToString()
        {
            string fp = FieldPathString;
            if (fp.Length == 0)
            {
                return Code.Length > 0 ? $"[{Code}] {Message}" : Message;
            }
            return Code.Length > 0 ? $"{fp} [{Code}]: {Message}" : $"{fp}: {Message}";
        }

        public bool Equals(Violation? other)
        {
            if (ReferenceEquals(this, other))
            {
                return true;
            }
            if (other is null)
            {
                return false;
            }
            if (ForKey != other.ForKey
                || Shadow != other.Shadow
                || FieldPath.Count != other.FieldPath.Count
                || !string.Equals(RulePath, other.RulePath, StringComparison.Ordinal)
                || !string.Equals(RuleId, other.RuleId, StringComparison.Ordinal)
                || !string.Equals(Code, other.Code, StringComparison.Ordinal)
                || !string.Equals(Message, other.Message, StringComparison.Ordinal))
            {
                return false;
            }
            for (int i = 0; i < FieldPath.Count; i++)
            {
                if (!FieldPath[i].Equals(other.FieldPath[i]))
                {
                    return false;
                }
            }
            return true;
        }

        public override bool Equals(object? obj) => obj is Violation other && Equals(other);

        public override int GetHashCode()
        {
            var hc = new HashCode();
            for (int i = 0; i < FieldPath.Count; i++)
            {
                hc.Add(FieldPath[i]);
            }
            hc.Add(RulePath, StringComparer.Ordinal);
            hc.Add(RuleId, StringComparer.Ordinal);
            hc.Add(Code, StringComparer.Ordinal);
            hc.Add(Message, StringComparer.Ordinal);
            hc.Add(ForKey);
            hc.Add(Shadow);
            return hc.ToHashCode();
        }
    }
}
