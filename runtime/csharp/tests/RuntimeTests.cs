using System;
using System.Collections.Generic;
using System.Text.RegularExpressions;
using EasyP.Validate.Runtime;
using Google.Protobuf;
using Google.Protobuf.WellKnownTypes;
using Xunit;

namespace EasyP.Validate.Runtime.Tests
{
    public sealed class RuntimeTests
    {
        [Fact]
        public void GencodeVersionContractEnforced()
        {
            Assert.Equal(1, GencodeVersion.Current);
            GencodeVersion.Enforce(1);
            Assert.Throws<InvalidOperationException>(() => GencodeVersion.Enforce(0));
            Assert.Throws<InvalidOperationException>(() => GencodeVersion.Enforce(99));
        }

        [Fact]
        public void ValidationStateFieldPathFormattingAndDualCodes()
        {
            var opts = ValidateOptions.CreateBuilder()
                .WithCollectAll()
                .Build();
            ValidationState st = ValidationState.Rent(opts);
            try
            {
                st.PushField(1, "items", 11);
                st.SetTopIndex(3UL);
                st.PushMapField(2, "tags", 11, 9, 9);
                st.SetTopStringKey("env\n\"prod\"");
                Assert.False(st.AddViolation("string.min_len", "string.min_len", "TAG_TOO_SHORT", "too short", false, false));
                st.PopField();
                st.PopField();

                st.PushField(4, "email", 9);
                Assert.False(st.AddViolation("string.email", "string.email", "EMAIL_INVALID", "bad email", false, true));
                st.PopField();

                ValidationException ex = Assert.Throws<ValidationException>(() => st.ThrowIfInvalid());
                Assert.IsAssignableFrom<ValidationError>(ex);
                Assert.Equal(2, ex.Violations.Count);
                Assert.Equal("items[3].tags[\"env\\n\\\"prod\\\"\"]", ex.Violations[0].FieldPathString);
                Assert.True(ex.HasCode("TAG_TOO_SHORT"));
                Assert.True(ex.HasCode("EMAIL_INVALID"));
                Assert.True(ex.HasRuleId("string.email"));
                Assert.False(ex.HasCode("UNKNOWN"));
                Assert.Equal(new[] { "TAG_TOO_SHORT", "EMAIL_INVALID" }, ex.Codes());
                Assert.Equal(2, ex.FieldViolations().Count);
                Assert.Equal("email", ex.FieldViolations()[1].Field);
                Assert.True(ex.Violations[1].Shadow);
            }
            finally
            {
                st.Release();
            }
        }

        [Fact]
        public void ValidationStateOverflowPathAndSkips()
        {
            var opts = ValidateOptions.CreateBuilder()
                .WithFieldMask("a.b.c")
                .WithSkippedFields("secret")
                .Build();
            ValidationState st = new ValidationState(opts);

            Assert.True(st.ShouldSkipField("secret"));
            Assert.False(st.ShouldSkipField("a"));
            Assert.True(st.ShouldSkipField("other"));

            // Push deeper than inline capacity (8) to exercise overflow path list.
            for (int i = 0; i < 12; i++)
            {
                st.PushField(i + 1, $"f{i}", 11);
                st.PushSkips(new[] { $"s{i}" });
            }
            st.SetTopIntKey(-42L);
            Assert.True(st.ShouldSkipField("s11"));
            Assert.True(st.AddViolation("test", "test", "TEST", "boom", false, false));
            Assert.True(st.Stop());

            ValidationException ex = Assert.Throws<ValidationException>(() => st.ThrowIfInvalid());
            Assert.Equal(12, ex.Violations[0].FieldPath.Count);
            Assert.Equal(-42L, ex.Violations[0].FieldPath[11].IntKey);

            for (int i = 0; i < 12; i++)
            {
                st.PopSkips();
                st.PopField();
            }
        }

        [Fact]
        public void ContextMaskResolutionAndFiltering()
        {
            string[] known = { "create", "patch", "update" };
            string[] defaults = { "create" };

            var stDefault = new ValidationState(ValidateOptions.FailFastDefaults);
            ulong defMask = stDefault.ResolveContextMask(defaults, known);
            Assert.Equal(1UL, defMask);
            Assert.True(ValidationState.ContextAllows(defMask, 1UL, 0UL));
            Assert.False(ValidationState.ContextAllows(defMask, 2UL, 0UL));
            Assert.False(ValidationState.ContextAllows(defMask, 0UL, 1UL));

            var stPatch = new ValidationState(ValidateOptions.CreateBuilder().WithContexts("patch").Build());
            ulong patchMask = stPatch.ResolveContextMask(defaults, known);
            Assert.Equal(2UL, patchMask);
            Assert.True(ValidationState.ContextAllows(patchMask, 2UL, 1UL));
        }

        [Fact]
        public void NanosecondPrecisionTimestampAndDuration()
        {
            var t1 = new ProtoInstant(1_700_000_000L, 1);
            var t2 = new ProtoInstant(1_700_000_000L, 2);
            Assert.True(t1 < t2);
            Assert.Equal(new ProtoDuration(0L, 1L), t2 - t1);

            var negDur = ProtoDuration.FromDuration(new Duration { Seconds = -1, Nanos = -500_000_000 });
            Assert.Equal(-2L, negDur.Seconds);
            Assert.Equal(500_000_000, negDur.Nanos);
            Assert.Equal("-1.5s", FormatValidators.FormatCelDuration(negDur));
            Assert.Equal(-1L, FormatValidators.DurationGetSeconds(negDur));
            Assert.Equal(-1500L, FormatValidators.DurationGetMilliseconds(negDur));

            ProtoInstant parsed = FormatValidators.ParseCelTimestamp("2025-06-15T10:20:30.000000001Z");
            Assert.Equal(1, parsed.Nanos);
            Assert.Equal("2025-06-15T10:20:30.000000001Z", FormatValidators.FormatCelTimestamp(parsed));
            Assert.Equal(2025L, FormatValidators.TimestampGetFullYear(parsed, "UTC"));
            Assert.Equal(5L, FormatValidators.TimestampGetMonth(parsed, "UTC")); // 0-indexed June
            Assert.Equal(15L, FormatValidators.TimestampGetDate(parsed, "UTC"));
            Assert.Equal(15L, FormatValidators.TimestampGetHours(parsed, "+05:00"));
        }

        [Fact]
        public void NonBacktrackingRegexAndStrictUtf8()
        {
            Regex re = FormatValidators.CompileRegex(@"\A[a-z0-9_]+\z");
            Assert.Matches(re, "hello_123");
            Assert.DoesNotMatch(re, "hello\n");

            // Pattern with lookbehind falls back cleanly instead of throwing NotSupportedException.
            Regex reLook = FormatValidators.CompileRegex(@"(?:^|(?<=\n))foo");
            Assert.Matches(reLook, "bar\nfoo");

            ByteString badUtf8 = ByteString.CopyFrom(new byte[] { 0xFF, 0xFE });
            Assert.False(FormatValidators.IsValidUtf8(badUtf8));
            Assert.Throws<ValidationRuntimeException>(() => FormatValidators.DecodeStrictUtf8(badUtf8));
        }

        [Fact]
        public void FloatUniquenessAndCelHelpers()
        {
            Assert.False(FormatValidators.UniqueFloats(new[] { -0.0f, 0.0f }));
            Assert.True(FormatValidators.UniqueFloats(new[] { float.NaN, float.NaN }));
            Assert.False(FormatValidators.UniqueDoubles(new[] { -0.0, 0.0 }));
            Assert.True(FormatValidators.UniqueDoubles(new[] { double.NaN, double.NaN }));

            Assert.Equal("a-b", FormatValidators.CelJoin(new List<string> { "a", "b" }, "-"));
            Assert.Equal("true 42 3.14", FormatValidators.CelFormat("%s %d %.2f", true, 42L, 3.14159));
            Assert.Equal("dcba", FormatValidators.CelReverse("abcd"));
            Assert.Equal("😀b", FormatValidators.CelReverse("b😀"));
            Assert.Equal(1L, FormatValidators.CelIndexOf("a😀b", "😀"));
            Assert.Equal("😀", FormatValidators.CelCharAt("a😀b", 1L));
            Assert.Equal("😀b", FormatValidators.CelSubstring("a😀b", 1L, 3L));
            Assert.Throws<ValidationRuntimeException>(() => FormatValidators.CelDiv(10L, 0L));
            Assert.Throws<ValidationRuntimeException>(() => FormatValidators.CelDiv(long.MinValue, -1L));
        }
    }
}
