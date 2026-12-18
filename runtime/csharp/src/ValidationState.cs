using System;
using System.Collections.Generic;
using System.Runtime.CompilerServices;

namespace EasyP.Validate.Runtime
{
    /// <summary>
    /// Low-allocation traversal cursor shared across nested message validation calls.
    /// Uses .NET 8 <see cref="InlineArrayAttribute"/> storage and thread-local single-slot reuse
    /// so valid messages incur zero heap allocations on the hot path.
    /// </summary>
    public sealed class ValidationState
    {
        private const int InlinePathCapacity = 8;
        private const int InlineSkipCapacity = 4;
        private static readonly IReadOnlyList<string> EmptyStrings = Array.Empty<string>();

        private struct PathSlot
        {
            public int FieldNumber;
            public string? FieldName;
            public int FieldType;
            public int KeyType;
            public int ValueType;
            public SubscriptKind SubscriptKind;
            public ulong UlongSub;
            public long LongSub;
            public bool BoolSub;
            public string? StringSub;
        }

        [InlineArray(InlinePathCapacity)]
        private struct InlinePathBuffer
        {
            private PathSlot _element0;
        }

        private struct SkipScope
        {
            public int Depth;
            public string[]? Fields;
        }

        [InlineArray(InlineSkipCapacity)]
        private struct InlineSkipBuffer
        {
            private SkipScope _element0;
        }

        [ThreadStatic]
        private static ValidationState? s_cached;

        private ValidateOptions _options;
        private ProtoInstant _nowCached;
        private bool _nowLoaded;

        private InlinePathBuffer _inlinePath;
        private List<PathSlot>? _overflowPath;
        private int _pathLen;

        private InlineSkipBuffer _inlineSkips;
        private List<SkipScope>? _overflowSkips;
        private int _skipLen;

        private IReadOnlyList<string> _activeFieldMask;
        private List<Violation>? _violations;
        private ValidationRuntimeException? _runtimeError;

        public ValidationState(ValidateOptions? options = null)
        {
            ValidateOptions resolved = options ?? ValidateOptions.FailFastDefaults;
            _options = resolved;
            _activeFieldMask = resolved.FieldMask;
            if (resolved.HasNow)
            {
                _nowCached = resolved.Now!.Value;
                _nowLoaded = true;
            }
        }

        /// <summary>
        /// Rents a thread-local <see cref="ValidationState"/> initialized with <paramref name="options"/>
        /// for zero-allocation validation on valid messages. Always pair with <see cref="Release"/>.
        /// </summary>
        public static ValidationState Rent(ValidateOptions? options = null)
        {
            ValidationState? state = s_cached;
            if (state != null)
            {
                s_cached = null;
                state.Reset(options ?? ValidateOptions.FailFastDefaults);
                return state;
            }
            return new ValidationState(options);
        }

        /// <summary>Clears transient references and returns this instance to the thread-local cache.</summary>
        public void Release()
        {
            for (int i = 0; i < InlinePathCapacity; i++)
            {
                _inlinePath[i] = default;
            }
            _overflowPath?.Clear();
            _pathLen = 0;

            for (int i = 0; i < InlineSkipCapacity; i++)
            {
                _inlineSkips[i] = default;
            }
            _overflowSkips?.Clear();
            _skipLen = 0;

            _violations?.Clear();
            _runtimeError = null;
            _activeFieldMask = EmptyStrings;
            _options = ValidateOptions.FailFastDefaults;
            _nowLoaded = false;

            if (s_cached == null)
            {
                s_cached = this;
            }
        }

        private void Reset(ValidateOptions options)
        {
            _options = options;
            _activeFieldMask = options.FieldMask;
            if (options.HasNow)
            {
                _nowCached = options.Now!.Value;
                _nowLoaded = true;
            }
            else
            {
                _nowLoaded = false;
            }
            _pathLen = 0;
            _skipLen = 0;
            _violations?.Clear();
            _runtimeError = null;
        }

        public ValidateOptions Options => _options;
        public bool IncludeShadow => _options.IncludeShadow;

        /// <summary>Returns a consistent timestamp for the duration of a single validation call.</summary>
        public ProtoInstant Now()
        {
            if (!_nowLoaded)
            {
                _nowCached = ProtoInstant.UtcNow();
                _nowLoaded = true;
            }
            return _nowCached;
        }

        public IReadOnlyList<string> ActiveFieldMask => _activeFieldMask;

        public void SetActiveFieldMask(IReadOnlyList<string>? mask)
        {
            _activeFieldMask = mask ?? EmptyStrings;
        }

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public void PushField(int fieldNumber, string fieldName, int fieldType)
        {
            PushMapField(fieldNumber, fieldName, fieldType, 0, 0);
        }

        public void PushMapField(int fieldNumber, string fieldName, int fieldType, int keyType, int valueType)
        {
            var slot = new PathSlot
            {
                FieldNumber = fieldNumber,
                FieldName = fieldName,
                FieldType = fieldType,
                KeyType = keyType,
                ValueType = valueType,
                SubscriptKind = SubscriptKind.None,
            };
            int idx = _pathLen++;
            if (idx < InlinePathCapacity)
            {
                _inlinePath[idx] = slot;
            }
            else
            {
                int ovIdx = idx - InlinePathCapacity;
                _overflowPath ??= new List<PathSlot>(4);
                if (ovIdx < _overflowPath.Count)
                {
                    _overflowPath[ovIdx] = slot;
                }
                else
                {
                    _overflowPath.Add(slot);
                }
            }
        }

        public void PushOneof(string oneofName)
        {
            PushMapField(0, oneofName, 0, 0, 0);
        }

        public void SetTopIndex(ulong index)
        {
            int idx = _pathLen - 1;
            if (idx < InlinePathCapacity)
            {
                ref PathSlot slot = ref _inlinePath[idx];
                slot.SubscriptKind = SubscriptKind.Index;
                slot.UlongSub = index;
                slot.StringSub = null;
            }
            else
            {
                int ovIdx = idx - InlinePathCapacity;
                PathSlot slot = _overflowPath![ovIdx];
                slot.SubscriptKind = SubscriptKind.Index;
                slot.UlongSub = index;
                slot.StringSub = null;
                _overflowPath[ovIdx] = slot;
            }
        }

        public void SetTopStringKey(string key)
        {
            int idx = _pathLen - 1;
            if (idx < InlinePathCapacity)
            {
                ref PathSlot slot = ref _inlinePath[idx];
                slot.SubscriptKind = SubscriptKind.StringKey;
                slot.StringSub = key;
            }
            else
            {
                int ovIdx = idx - InlinePathCapacity;
                PathSlot slot = _overflowPath![ovIdx];
                slot.SubscriptKind = SubscriptKind.StringKey;
                slot.StringSub = key;
                _overflowPath[ovIdx] = slot;
            }
        }

        public void SetTopIntKey(long key)
        {
            int idx = _pathLen - 1;
            if (idx < InlinePathCapacity)
            {
                ref PathSlot slot = ref _inlinePath[idx];
                slot.SubscriptKind = SubscriptKind.IntKey;
                slot.LongSub = key;
                slot.StringSub = null;
            }
            else
            {
                int ovIdx = idx - InlinePathCapacity;
                PathSlot slot = _overflowPath![ovIdx];
                slot.SubscriptKind = SubscriptKind.IntKey;
                slot.LongSub = key;
                slot.StringSub = null;
                _overflowPath[ovIdx] = slot;
            }
        }

        public void SetTopUintKey(ulong key)
        {
            int idx = _pathLen - 1;
            if (idx < InlinePathCapacity)
            {
                ref PathSlot slot = ref _inlinePath[idx];
                slot.SubscriptKind = SubscriptKind.UintKey;
                slot.UlongSub = key;
                slot.StringSub = null;
            }
            else
            {
                int ovIdx = idx - InlinePathCapacity;
                PathSlot slot = _overflowPath![ovIdx];
                slot.SubscriptKind = SubscriptKind.UintKey;
                slot.UlongSub = key;
                slot.StringSub = null;
                _overflowPath[ovIdx] = slot;
            }
        }

        public void SetTopBoolKey(bool key)
        {
            int idx = _pathLen - 1;
            if (idx < InlinePathCapacity)
            {
                ref PathSlot slot = ref _inlinePath[idx];
                slot.SubscriptKind = SubscriptKind.BoolKey;
                slot.BoolSub = key;
                slot.StringSub = null;
            }
            else
            {
                int ovIdx = idx - InlinePathCapacity;
                PathSlot slot = _overflowPath![ovIdx];
                slot.SubscriptKind = SubscriptKind.BoolKey;
                slot.BoolSub = key;
                slot.StringSub = null;
                _overflowPath[ovIdx] = slot;
            }
        }

        public void ClearTopSubscript()
        {
            int idx = _pathLen - 1;
            if (idx < InlinePathCapacity)
            {
                ref PathSlot slot = ref _inlinePath[idx];
                slot.SubscriptKind = SubscriptKind.None;
                slot.StringSub = null;
            }
            else
            {
                int ovIdx = idx - InlinePathCapacity;
                PathSlot slot = _overflowPath![ovIdx];
                slot.SubscriptKind = SubscriptKind.None;
                slot.StringSub = null;
                _overflowPath[ovIdx] = slot;
            }
        }

        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public void PopField()
        {
            if (_pathLen > 0)
            {
                int idx = --_pathLen;
                if (idx < InlinePathCapacity)
                {
                    _inlinePath[idx].FieldName = null;
                    _inlinePath[idx].StringSub = null;
                }
                else
                {
                    int ovIdx = idx - InlinePathCapacity;
                    PathSlot slot = _overflowPath![ovIdx];
                    slot.FieldName = null;
                    slot.StringSub = null;
                    _overflowPath[ovIdx] = slot;
                }
            }
        }

        public void PushSkips(string[]? fields)
        {
            if (fields == null || fields.Length == 0)
            {
                return;
            }
            var scope = new SkipScope { Depth = _pathLen, Fields = fields };
            int idx = _skipLen++;
            if (idx < InlineSkipCapacity)
            {
                _inlineSkips[idx] = scope;
            }
            else
            {
                int ovIdx = idx - InlineSkipCapacity;
                _overflowSkips ??= new List<SkipScope>(4);
                if (ovIdx < _overflowSkips.Count)
                {
                    _overflowSkips[ovIdx] = scope;
                }
                else
                {
                    _overflowSkips.Add(scope);
                }
            }
        }

        public void PopSkips()
        {
            if (_skipLen > 0)
            {
                int idx = --_skipLen;
                if (idx < InlineSkipCapacity)
                {
                    _inlineSkips[idx].Fields = null;
                }
                else
                {
                    int ovIdx = idx - InlineSkipCapacity;
                    SkipScope scope = _overflowSkips![ovIdx];
                    scope.Fields = null;
                    _overflowSkips[ovIdx] = scope;
                }
            }
        }

        /// <summary>Reports whether fail-fast has already recorded a violation or a runtime error occurred.</summary>
        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public bool Stop()
        {
            return _runtimeError != null
                || (_options.FailFast && _violations != null && _violations.Count > 0);
        }

        /// <summary>Records a runtime evaluation error and halts further validation.</summary>
        public bool SetRuntimeError(string message)
        {
            if (_runtimeError == null)
            {
                _runtimeError = new ValidationRuntimeException(message);
            }
            return true;
        }

        /// <summary>
        /// Records a constraint violation (snapshotting the field path only on failure) and
        /// returns <c>true</c> if fail-fast requires an immediate return.
        /// </summary>
        public bool AddViolation(
            string ruleId,
            string rulePath,
            string code,
            string message,
            bool forKey,
            bool shadow)
        {
            _violations ??= new List<Violation>(_options.FailFast ? 1 : 4);
            FieldPathElement[] snapshot = SnapshotPath();
            _violations.Add(new Violation(snapshot, rulePath, ruleId, code, message, forKey, shadow));
            return _options.FailFast;
        }

        /// <summary>
        /// Throws <see cref="ValidationRuntimeException"/> if a runtime error occurred, or
        /// <see cref="ValidationException"/> if one or more violations were recorded.
        /// </summary>
        public void ThrowIfInvalid()
        {
            if (_runtimeError != null)
            {
                throw _runtimeError;
            }
            if (_violations != null && _violations.Count > 0)
            {
                throw new ValidationException(_violations);
            }
        }

        /// <summary>Returns the recorded <see cref="ValidationException"/>, or <c>null</c> if valid.</summary>
        public ValidationException? ToValidationException()
        {
            if (_runtimeError != null)
            {
                throw _runtimeError;
            }
            if (_violations == null || _violations.Count == 0)
            {
                return null;
            }
            return new ValidationException(_violations);
        }

        /// <summary>
        /// Checks active FieldMask, configured skipped fields, and scoped static skips against
        /// the current path + <paramref name="fieldName"/> without allocating strings.
        /// </summary>
        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public bool ShouldSkipField(string fieldName)
        {
            if (_options.SkippedFields.Count == 0 && _skipLen == 0 && _activeFieldMask.Count == 0)
            {
                return false;
            }
            return ShouldSkipFieldSlow(fieldName);
        }

        private bool ShouldSkipFieldSlow(string fieldName)
        {
            IReadOnlyList<string> skipped = _options.SkippedFields;
            for (int i = 0; i < skipped.Count; i++)
            {
                if (PathMatchesRelative(0, fieldName, skipped[i]))
                {
                    return true;
                }
            }
            for (int i = 0; i < _skipLen; i++)
            {
                SkipScope scope = i < InlineSkipCapacity ? _inlineSkips[i] : _overflowSkips![i - InlineSkipCapacity];
                if (_pathLen < scope.Depth || scope.Fields == null)
                {
                    continue;
                }
                string[] fields = scope.Fields;
                for (int j = 0; j < fields.Length; j++)
                {
                    if (PathMatchesRelative(scope.Depth, fieldName, fields[j]))
                    {
                        return true;
                    }
                }
            }
            if (_activeFieldMask.Count > 0)
            {
                for (int i = 0; i < _activeFieldMask.Count; i++)
                {
                    if (PathIntersectsMask(fieldName, _activeFieldMask[i]))
                    {
                        return false;
                    }
                }
                return true;
            }
            return false;
        }

        /// <summary>
        /// Maps active contexts (or message defaults when active is empty) onto a 64-bit bitmask
        /// aligned with the message's sorted <paramref name="known"/> context table.
        /// </summary>
        public ulong ResolveContextMask(string[]? defaults, string[]? known)
        {
            if (known == null || known.Length == 0)
            {
                return 0UL;
            }
            IReadOnlyList<string> active = _options.Contexts;
            if (active.Count > 0)
            {
                ulong mask = 0UL;
                for (int i = 0; i < active.Count; i++)
                {
                    string name = active[i];
                    for (int j = 0; j < known.Length; j++)
                    {
                        if (string.Equals(known[j], name, StringComparison.Ordinal))
                        {
                            mask |= 1UL << j;
                            break;
                        }
                    }
                }
                return mask;
            }
            if (defaults == null || defaults.Length == 0)
            {
                return 0UL;
            }
            ulong defMask = 0UL;
            for (int i = 0; i < defaults.Length; i++)
            {
                string name = defaults[i];
                for (int j = 0; j < known.Length; j++)
                {
                    if (string.Equals(known[j], name, StringComparison.Ordinal))
                    {
                        defMask |= 1UL << j;
                        break;
                    }
                }
            }
            return defMask;
        }

        /// <summary>Evaluates include/skip context bitmasks in two bitwise operations (0 allocations).</summary>
        [MethodImpl(MethodImplOptions.AggressiveInlining)]
        public static bool ContextAllows(ulong activeMask, ulong requiredMask, ulong skipMask)
        {
            if (skipMask != 0UL && (activeMask & skipMask) != 0UL)
            {
                return false;
            }
            if (requiredMask != 0UL && (activeMask & requiredMask) == 0UL)
            {
                return false;
            }
            return true;
        }

        private PathSlot GetPathSlot(int idx)
        {
            return idx < InlinePathCapacity ? _inlinePath[idx] : _overflowPath![idx - InlinePathCapacity];
        }

        private FieldPathElement[] SnapshotPath()
        {
            if (_pathLen == 0)
            {
                return Array.Empty<FieldPathElement>();
            }
            var outElems = new FieldPathElement[_pathLen];
            for (int i = 0; i < _pathLen; i++)
            {
                PathSlot s = GetPathSlot(i);
                ulong idxVal = s.SubscriptKind == SubscriptKind.Index ? s.UlongSub : 0UL;
                bool boolVal = s.SubscriptKind == SubscriptKind.BoolKey && s.BoolSub;
                long intVal = s.SubscriptKind == SubscriptKind.IntKey ? s.LongSub : 0L;
                ulong uintVal = s.SubscriptKind == SubscriptKind.UintKey ? s.UlongSub : 0UL;
                string strVal = s.SubscriptKind == SubscriptKind.StringKey ? (s.StringSub ?? string.Empty) : string.Empty;
                outElems[i] = new FieldPathElement(
                    s.FieldNumber,
                    s.FieldName ?? string.Empty,
                    s.FieldType,
                    s.KeyType,
                    s.ValueType,
                    s.SubscriptKind,
                    idxVal,
                    boolVal,
                    intVal,
                    uintVal,
                    strVal);
            }
            return outElems;
        }

        private bool PathMatchesRelative(int startDepth, string fieldName, string target)
        {
            ReadOnlySpan<char> rem = target.AsSpan();
            for (int i = startDepth; i < _pathLen; i++)
            {
                string seg = GetPathSlot(i).FieldName ?? string.Empty;
                if (!rem.StartsWith(seg.AsSpan(), StringComparison.Ordinal))
                {
                    return false;
                }
                rem = rem.Slice(seg.Length);
                if (rem.IsEmpty)
                {
                    return true;
                }
                if (rem[0] != '.')
                {
                    return false;
                }
                rem = rem.Slice(1);
            }
            return rem.Equals(fieldName.AsSpan(), StringComparison.Ordinal);
        }

        private bool PathIntersectsMask(string fieldName, string mask)
        {
            ReadOnlySpan<char> rem = mask.AsSpan();
            for (int i = 0; i < _pathLen; i++)
            {
                string seg = GetPathSlot(i).FieldName ?? string.Empty;
                if (!rem.StartsWith(seg.AsSpan(), StringComparison.Ordinal))
                {
                    return false;
                }
                rem = rem.Slice(seg.Length);
                if (rem.IsEmpty)
                {
                    return true;
                }
                if (rem[0] != '.')
                {
                    return false;
                }
                rem = rem.Slice(1);
            }
            if (!rem.StartsWith(fieldName.AsSpan(), StringComparison.Ordinal))
            {
                return false;
            }
            rem = rem.Slice(fieldName.Length);
            return rem.IsEmpty || rem[0] == '.';
        }
    }
}
