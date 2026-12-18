using System;
using System.Collections.Generic;
using Google.Protobuf.WellKnownTypes;

namespace EasyP.Validate.Runtime
{
    /// <summary>
    /// Immutable runtime configuration controlling validation execution
    /// (fail-fast, FieldMask, skipped fields, contexts, shadow rules, pinned clock).
    /// </summary>
    public sealed class ValidateOptions
    {
        private static readonly IReadOnlyList<string> EmptyStrings = Array.Empty<string>();

        /// <summary>Shared singleton for default fail-fast <c>Validate()</c> calls (0 allocations).</summary>
        public static readonly ValidateOptions FailFastDefaults =
            new ValidateOptions(true, false, null, EmptyStrings, EmptyStrings, EmptyStrings);

        /// <summary>Shared singleton for collect-all <c>ValidateAll()</c> calls (0 allocations).</summary>
        public static readonly ValidateOptions CollectAllDefaults =
            new ValidateOptions(false, false, null, EmptyStrings, EmptyStrings, EmptyStrings);

        private ValidateOptions(
            bool failFast,
            bool includeShadow,
            ProtoInstant? now,
            IReadOnlyList<string> fieldMask,
            IReadOnlyList<string> skippedFields,
            IReadOnlyList<string> contexts)
        {
            FailFast = failFast;
            IncludeShadow = includeShadow;
            Now = now;
            FieldMask = fieldMask;
            SkippedFields = skippedFields;
            Contexts = contexts;
        }

        public bool FailFast { get; }
        public bool IncludeShadow { get; }
        public ProtoInstant? Now { get; }
        public bool HasNow => Now.HasValue;
        public IReadOnlyList<string> FieldMask { get; }
        public IReadOnlyList<string> SkippedFields { get; }
        public IReadOnlyList<string> Contexts { get; }

        public static ValidateOptions DefaultFailFast() => FailFastDefaults;
        public static ValidateOptions DefaultAll() => CollectAllDefaults;
        public static Builder CreateBuilder() => new Builder();

        /// <summary>Fluent builder for constructing immutable <see cref="ValidateOptions"/> instances.</summary>
        public sealed class Builder
        {
            private bool _failFast = true;
            private bool _includeShadow;
            private ProtoInstant? _now;
            private IReadOnlyList<string> _fieldMask = EmptyStrings;
            private readonly List<string> _skippedFields = new List<string>();
            private IReadOnlyList<string> _contexts = EmptyStrings;

            public Builder WithFailFast(bool failFast = true)
            {
                _failFast = failFast;
                return this;
            }

            public Builder WithCollectAll()
            {
                _failFast = false;
                return this;
            }

            public Builder WithIncludeShadow(bool includeShadow = true)
            {
                _includeShadow = includeShadow;
                return this;
            }

            public Builder WithNow(ProtoInstant now)
            {
                _now = now;
                return this;
            }

            public Builder WithNow(DateTimeOffset now)
            {
                _now = ProtoInstant.FromDateTimeOffset(now);
                return this;
            }

            public Builder WithNow(Timestamp? now)
            {
                _now = now is null ? null : ProtoInstant.FromTimestamp(now);
                return this;
            }

            public Builder WithFieldMask(params string[]? paths)
            {
                _fieldMask = CopyNonNull(paths);
                return this;
            }

            public Builder WithFieldMask(IEnumerable<string>? paths)
            {
                _fieldMask = CopyNonNull(paths);
                return this;
            }

            public Builder WithProtoFieldMask(FieldMask? mask)
            {
                if (mask != null)
                {
                    _fieldMask = CopyNonNull(mask.Paths);
                }
                return this;
            }

            public Builder WithSkippedFields(params string[]? paths)
            {
                if (paths != null)
                {
                    for (int i = 0; i < paths.Length; i++)
                    {
                        if (paths[i] != null)
                        {
                            _skippedFields.Add(paths[i]);
                        }
                    }
                }
                return this;
            }

            public Builder WithSkippedFields(IEnumerable<string>? paths)
            {
                if (paths != null)
                {
                    foreach (string path in paths)
                    {
                        if (path != null)
                        {
                            _skippedFields.Add(path);
                        }
                    }
                }
                return this;
            }

            public Builder WithContexts(params string[]? names)
            {
                _contexts = CopyNonNull(names);
                return this;
            }

            public Builder WithContexts(IEnumerable<string>? names)
            {
                _contexts = CopyNonNull(names);
                return this;
            }

            public ValidateOptions Build()
            {
                IReadOnlyList<string> skipped = _skippedFields.Count == 0
                    ? EmptyStrings
                    : _skippedFields.ToArray();
                return new ValidateOptions(_failFast, _includeShadow, _now, _fieldMask, skipped, _contexts);
            }

            private static IReadOnlyList<string> CopyNonNull(IEnumerable<string>? items)
            {
                if (items == null)
                {
                    return EmptyStrings;
                }
                var list = new List<string>();
                foreach (string item in items)
                {
                    if (item != null)
                    {
                        list.Add(item);
                    }
                }
                return list.Count == 0 ? EmptyStrings : list.ToArray();
            }
        }
    }
}
