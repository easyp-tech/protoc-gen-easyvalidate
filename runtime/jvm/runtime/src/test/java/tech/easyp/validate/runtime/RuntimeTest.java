package tech.easyp.validate.runtime;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.google.protobuf.ByteString;
import com.google.protobuf.FieldMask;
import io.grpc.Metadata;
import io.grpc.MethodDescriptor;
import io.grpc.ServerCall;
import io.grpc.Status;
import java.time.Duration;
import java.time.Instant;
import java.util.List;
import java.util.Map;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;
import org.junit.jupiter.api.Test;

final class RuntimeTest {

    @Test
    void gencodeVersionCheck() {
        assertEquals(1, GencodeVersion.GENCODE_VERSION);
        assertDoesNotThrow(() -> GencodeVersion.checkVersion(GencodeVersion.GENCODE_VERSION));
        assertThrows(IllegalStateException.class, () -> GencodeVersion.checkVersion(0));
        assertThrows(IllegalStateException.class, () -> GencodeVersion.checkVersion(2));
    }

    @Test
    void validationStatePathAndFailFast() {
        ValidationState state = new ValidationState(ValidateOptions.FAIL_FAST);
        state.pushField(1, "items", 11);
        state.setTopIndex(2L);
        state.pushMapField(3, "tags", 11, 9, 9);
        state.setTopStringKey("env\"1");

        assertTrue(
                state.addViolation(
                        "string.min_len",
                        "map.values.string.min_len",
                        "VAL_TAG_SHORT",
                        "too short",
                        false,
                        false));
        assertTrue(state.stop());

        ValidationException ex = assertThrows(ValidationException.class, state::throwIfInvalid);
        // ValidationException extends ValidationError so callers can catch either.
        ValidationError asError = ex;
        assertEquals(1, asError.violations().size());
        assertTrue(asError.hasCode("VAL_TAG_SHORT"));
        assertTrue(asError.hasRuleId("string.min_len"));
        assertFalse(asError.hasCode("OTHER"));
        assertEquals(List.of("VAL_TAG_SHORT"), asError.codes());
        assertEquals("items[2].tags[\"env\\\"1\"]", asError.violations().get(0).fieldPathString());
        assertEquals(1, asError.fieldViolations().size());
        assertEquals("items[2].tags[\"env\\\"1\"]", asError.fieldViolations().get(0).field());
        assertEquals("VAL_TAG_SHORT", asError.fieldViolations().get(0).reason());

        state.popField();
        state.clearTopSubscript();
        state.popField();
    }

    @Test
    void fieldMaskAndSkippedFieldsAndContexts() {
        FieldMask protoMask = FieldMask.newBuilder().addPaths("user.email").addPaths("age").build();
        ValidateOptions opts =
                ValidateOptions.builder()
                        .failFast(false)
                        .includeShadow(true)
                        .protoFieldMask(protoMask)
                        .skippedFields("user.internal")
                        .contexts("patch")
                        .now(Instant.parse("2026-12-18T12:00:00Z"))
                        .build();

        ValidationState state = new ValidationState(opts);
        assertEquals(Instant.parse("2026-12-18T12:00:00Z"), state.now());
        assertTrue(state.includeShadow());

        // Top-level mask checks.
        assertFalse(state.shouldSkipField("age"));
        assertFalse(state.shouldSkipField("user"));
        assertTrue(state.shouldSkipField("other"));

        state.pushField(1, "user", 11);
        assertFalse(state.shouldSkipField("email"));
        assertTrue(state.shouldSkipField("name"));
        assertTrue(state.shouldSkipField("internal"));

        // Scoped static skips.
        state.pushSkips(new String[] {"email"});
        assertTrue(state.shouldSkipField("email"));
        state.popSkips();
        assertFalse(state.shouldSkipField("email"));
        state.popField();

        // Context bitmask checks.
        String[] known = new String[] {"create", "patch"};
        long mask = state.resolveContextMask(new String[] {"create"}, known);
        assertEquals(0b10L, mask);
        assertTrue(ValidationState.contextAllows(mask, 0b10L, 0L));
        assertFalse(ValidationState.contextAllows(mask, 0b01L, 0L));
        assertFalse(ValidationState.contextAllows(mask, 0L, 0b10L));
    }

    @Test
    void runtimeErrorTakesPrecedence() {
        ValidationState state = new ValidationState(ValidateOptions.COLLECT_ALL);
        assertNull(state.validationException());
        state.setRuntimeError("invalid UTF-8");
        assertTrue(state.stop());
        ValidationRuntimeException ex =
                assertThrows(ValidationRuntimeException.class, state::throwIfInvalid);
        assertTrue(ex.getMessage().contains("invalid UTF-8"));
    }

    @Test
    void unsignedAndCelHelpers() {
        // uint32 0xFFFFFFFF stored as signed int -1 must zero-extend to 4294967295L.
        assertEquals(4294967295L, FormatValidators.toUint64(-1));
        assertEquals(-1L, FormatValidators.toUint64(-1L));
        assertEquals(18446744073709551615.0, FormatValidators.uint64ToDouble(-1L), 1e4);

        // IEEE-754 float/double uniqueness (-0.0 == +0.0, NaN != NaN).
        assertFalse(FormatValidators.uniqueDoubles(List.of(-0.0, 0.0)));
        assertTrue(FormatValidators.uniqueDoubles(List.of(Double.NaN, Double.NaN, 1.0)));
        assertFalse(FormatValidators.uniqueFloats(List.of(-0.0f, 0.0f)));
        assertTrue(FormatValidators.uniqueFloats(List.of(Float.NaN, Float.NaN, 1.0f)));

        // Negative duration truncation toward zero.
        assertEquals(-1L, FormatValidators.durationGetSeconds(Duration.ofMillis(-1500)));
        assertEquals(0L, FormatValidators.durationGetSeconds(Duration.ofNanos(-1)));
        assertEquals(-1500L, FormatValidators.durationGetMilliseconds(Duration.ofMillis(-1500)));
        assertEquals(0L, FormatValidators.durationGetMilliseconds(Duration.ofNanos(-1)));

        // Code-point string ops with 4-byte emoji.
        String emoji = "a\uD83D\uDE00b";
        assertEquals(3L, FormatValidators.utf8Len(emoji));
        assertEquals(6L, FormatValidators.utf8ByteLen(emoji));
        assertEquals("b", FormatValidators.celCharAt(emoji, 2L));
        assertEquals("\uD83D\uDE00", FormatValidators.celSubstring(emoji, 1L, 2L));
        assertEquals(2L, FormatValidators.celIndexOf(emoji, "b"));
        assertEquals("b\uD83D\uDE00a", FormatValidators.celReverse(emoji));
        assertEquals(List.of("a", "b", "c:d"), FormatValidators.celSplit("a:b:c:d", ":", 3L));
        assertEquals("x-b-a", FormatValidators.celReplace("a-b-a", "a", "x", 1L));
        assertEquals("hello 42 3.14", FormatValidators.celFormat("hello %d %.2f", 42L, 3.14159));

        // ByteString helpers.
        ByteString bs = ByteString.copyFrom(new byte[] {1, 2, 3, 4});
        assertTrue(FormatValidators.bytesStartsWith(bs, ByteString.copyFrom(new byte[] {1, 2})));
        assertTrue(FormatValidators.bytesEndsWith(bs, ByteString.copyFrom(new byte[] {3, 4})));
        assertTrue(FormatValidators.bytesContains(bs, ByteString.copyFrom(new byte[] {2, 3})));
        assertFalse(FormatValidators.isValidUtf8(new byte[] {(byte) 0xFF, (byte) 0xFE}));

        // CEL map/list lookups with int/long widening.
        assertTrue(FormatValidators.celInMap(1L, Map.of(1, "one")));
        assertEquals("one", FormatValidators.celMapGet(Map.of(1, "one"), 1L));
        assertTrue(FormatValidators.celInList(2L, List.of(1, 2, 3)));
        assertThrows(ValidationRuntimeException.class, () -> FormatValidators.celDiv(1L, 0L));
        assertThrows(ValidationRuntimeException.class, () -> FormatValidators.celListGet(List.of(1), 5L));
    }

    @Test
    void grpcServerInterceptorRejectsInvalidMessages() {
        EasyValidateServerInterceptor interceptor =
                EasyValidateServerInterceptor.builder()
                        .register(
                                String.class,
                                (msg, st) -> {
                                    if (msg.isEmpty()) {
                                        st.addViolation(
                                                "string.min_len",
                                                "string.min_len",
                                                "VAL_EMPTY",
                                                "must not be empty",
                                                false,
                                                false);
                                    }
                                })
                        .build();

        AtomicReference<Status> closedStatus = new AtomicReference<>();
        AtomicBoolean forwarded = new AtomicBoolean(false);
        ServerCall<String, String> fakeCall =
                new ServerCall<>() {
                    @Override
                    public void request(int numMessages) {}

                    @Override
                    public void sendHeaders(Metadata headers) {}

                    @Override
                    public void sendMessage(String message) {}

                    @Override
                    public void close(Status status, Metadata trailers) {
                        closedStatus.set(status);
                    }

                    @Override
                    public boolean isCancelled() {
                        return false;
                    }

                    @Override
                    public MethodDescriptor<String, String> getMethodDescriptor() {
                        return null;
                    }
                };

        ServerCall.Listener<String> listener =
                interceptor.interceptCall(
                        fakeCall,
                        new Metadata(),
                        (call, headers) ->
                                new ServerCall.Listener<>() {
                                    @Override
                                    public void onMessage(String message) {
                                        forwarded.set(true);
                                    }
                                });

        listener.onMessage("");
        assertFalse(forwarded.get());
        assertNotNull(closedStatus.get());
        assertEquals(Status.Code.INVALID_ARGUMENT, closedStatus.get().getCode());

        // Valid payload forwards cleanly.
        closedStatus.set(null);
        ServerCall.Listener<String> validListener =
                interceptor.interceptCall(
                        fakeCall,
                        new Metadata(),
                        (call, headers) ->
                                new ServerCall.Listener<>() {
                                    @Override
                                    public void onMessage(String message) {
                                        forwarded.set(true);
                                    }
                                });
        validListener.onMessage("ok");
        assertTrue(forwarded.get());
        assertNull(closedStatus.get());
    }
}
