using System;
using System.Collections.Generic;
using System.Text;

namespace EasyP.Validate.Runtime
{
    /// <summary>
    /// Base validation failure carrying one or more constraint <see cref="Violation"/>s.
    /// </summary>
    public class ValidationError : Exception
    {
        private static readonly IReadOnlyList<Violation> EmptyViolations = Array.Empty<Violation>();

        public ValidationError(IReadOnlyList<Violation>? violations)
            : base(FormatMessage(violations))
        {
            if (violations == null || violations.Count == 0)
            {
                Violations = EmptyViolations;
            }
            else
            {
                var copy = new Violation[violations.Count];
                for (int i = 0; i < violations.Count; i++)
                {
                    copy[i] = violations[i];
                }
                Violations = copy;
            }
        }

        /// <summary>All constraint violations recorded during validation.</summary>
        public IReadOnlyList<Violation> Violations { get; }

        /// <summary>Reports whether any violation carries the given machine-readable code.</summary>
        public bool HasCode(string? code)
        {
            if (code == null)
            {
                return false;
            }
            for (int i = 0; i < Violations.Count; i++)
            {
                if (string.Equals(Violations[i].Code, code, StringComparison.Ordinal))
                {
                    return true;
                }
            }
            return false;
        }

        /// <summary>Reports whether any violation carries the given protovalidate rule ID.</summary>
        public bool HasRuleId(string? ruleId)
        {
            if (ruleId == null)
            {
                return false;
            }
            for (int i = 0; i < Violations.Count; i++)
            {
                if (string.Equals(Violations[i].RuleId, ruleId, StringComparison.Ordinal))
                {
                    return true;
                }
            }
            return false;
        }

        /// <summary>Returns all violation codes in violation order.</summary>
        public IReadOnlyList<string> Codes()
        {
            if (Violations.Count == 0)
            {
                return Array.Empty<string>();
            }
            var outCodes = new string[Violations.Count];
            for (int i = 0; i < Violations.Count; i++)
            {
                outCodes[i] = Violations[i].Code;
            }
            return outCodes;
        }

        /// <summary>
        /// Converts all violations into a flat list suitable for constructing
        /// <c>google.rpc.BadRequest</c> or structured HTTP/JSON error payloads.
        /// </summary>
        public IReadOnlyList<FieldViolationDetail> FieldViolations()
        {
            if (Violations.Count == 0)
            {
                return Array.Empty<FieldViolationDetail>();
            }
            var details = new FieldViolationDetail[Violations.Count];
            for (int i = 0; i < Violations.Count; i++)
            {
                Violation v = Violations[i];
                details[i] = new FieldViolationDetail(v.FieldPathString, v.Message, v.Code);
            }
            return details;
        }

        private static string FormatMessage(IReadOnlyList<Violation>? violations)
        {
            if (violations == null || violations.Count == 0)
            {
                return "validation error";
            }
            if (violations.Count == 1)
            {
                return "validation error: " + violations[0].ToString();
            }
            var buf = new StringBuilder("validation error:");
            for (int i = 0; i < violations.Count; i++)
            {
                buf.Append("\n - ").Append(violations[i].ToString());
            }
            return buf.ToString();
        }
    }

    /// <summary>
    /// Concrete exception thrown by generated C# validators when one or more constraints fail.
    /// Inherits from <see cref="ValidationError"/> so callers may catch either type.
    /// </summary>
    public sealed class ValidationException : ValidationError
    {
        public ValidationException(IReadOnlyList<Violation>? violations)
            : base(violations)
        {
        }
    }
}
