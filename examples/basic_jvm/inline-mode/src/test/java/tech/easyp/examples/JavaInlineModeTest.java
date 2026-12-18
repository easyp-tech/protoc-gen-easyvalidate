package tech.easyp.examples;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.google.protobuf.FieldMask;
import com.google.protobuf.Timestamp;
import java.time.Instant;
import org.junit.jupiter.api.Test;
import tech.easyp.examples.legacy.v1.LegacyProto;
import tech.easyp.examples.legacy.v1.LegacyProtoValidators;
import tech.easyp.examples.orders.v1.CategoryNode;
import tech.easyp.examples.orders.v1.CreateOrderRequest;
import tech.easyp.examples.orders.v1.CreateOrderRequestValidator;
import tech.easyp.examples.orders.v1.EmptyNote;
import tech.easyp.examples.orders.v1.EmptyNoteValidator;
import tech.easyp.examples.orders.v1.OrderStatus;
import tech.easyp.examples.orders.v1.ShippingAddress;
import tech.easyp.examples.orders.v1.ShippingAddressValidator;
import tech.easyp.validate.runtime.ValidateOptions;
import tech.easyp.validate.runtime.ValidationError;
import tech.easyp.validate.runtime.ValidationException;

/** Verifies runtime=inline generated Java validators with ZERO runtime package dependency. */
final class JavaInlineModeTest {
    private static final Instant FIXED_NOW = Instant.parse("2026-12-18T12:00:00Z");

    @Test
    void inlineRuntimeSupportsAllFeatures() {
        CreateOrderRequest valid =
                CreateOrderRequest.newBuilder()
                        .setCustomerEmail("alice@easyp.tech")
                        .setTotalCents(50_000L)
                        .setStatus(OrderStatus.ORDER_STATUS_PENDING)
                        .setShipping(
                                ShippingAddress.newBuilder()
                                        .setCity("Tbilisi")
                                        .setPostalCode("01001")
                                        .build())
                        .setCreatedAt(Timestamp.newBuilder().setSeconds(FIXED_NOW.getEpochSecond()).build())
                        .setDeliverBy(
                                Timestamp.newBuilder().setSeconds(FIXED_NOW.plusSeconds(3600).getEpochSecond()).build())
                        .build();

        ValidateOptions createOpts =
                ValidateOptions.builder().contexts("create").now(FIXED_NOW).build();
        assertDoesNotThrow(() -> CreateOrderRequestValidator.validate(valid, createOpts));
        assertDoesNotThrow(() -> EmptyNoteValidator.validate(EmptyNote.getDefaultInstance()));

        // Direct ShippingAddress validation still enforces required internal_notes.
        assertThrows(
                ValidationException.class,
                () -> ShippingAddressValidator.validate(valid.getShipping()));

        // FieldMask partial validation ignores invalid fields outside mask.
        CreateOrderRequest partial =
                CreateOrderRequest.newBuilder()
                        .setTotalCents(500L)
                        .setUpdateMask(FieldMask.newBuilder().addPaths("total_cents").build())
                        .build();
        assertDoesNotThrow(() -> CreateOrderRequestValidator.validate(partial));

        // Shadow, nested, contexts, dual codes, recursive category tree, WithNow.
        CreateOrderRequest bad =
                valid.toBuilder()
                        .setId("not-a-uuid")
                        .setTotalCents(200_000L)
                        .setShipping(ShippingAddress.newBuilder().setCity("Tbilisi").setPostalCode("NO").build())
                        .setCategory(
                                CategoryNode.newBuilder()
                                        .setName("Root")
                                        .addChildren(CategoryNode.newBuilder().setName("Z").build())
                                        .build())
                        .setDeliverBy(
                                Timestamp.newBuilder().setSeconds(FIXED_NOW.minusSeconds(10).getEpochSecond()).build())
                        .build();

        ValidateOptions patchOpts =
                ValidateOptions.builder()
                        .failFast(false)
                        .includeShadow(true)
                        .contexts("patch")
                        .now(FIXED_NOW)
                        .build();
        ValidationError err =
                assertThrows(ValidationException.class, () -> CreateOrderRequestValidator.validate(bad, patchOpts));
        assertTrue(err.hasCode(CreateOrderRequestValidator.CODE_ORD_ID_INVALID));
        assertTrue(err.hasCode(CreateOrderRequestValidator.CODE_ORD_POSTAL_CODE_INVALID));
        assertTrue(err.hasCode(CreateOrderRequestValidator.CODE_ORD_SHADOW_HIGH_VALUE));
        assertTrue(err.hasCode(CreateOrderRequestValidator.CODE_ORD_DELIVER_BY_PAST));
        assertTrue(err.hasCode(CreateOrderRequestValidator.CODE_ORD_DELIVERY_WINDOW_INVALID));
        assertTrue(err.hasCode("ORD_CATEGORY_NAME_INVALID"));
        assertFalse(err.hasCode(CreateOrderRequestValidator.CODE_ORD_CUSTOMER_EMAIL_INVALID));
    }

    @Test
    void inlineRuntimeBufValidateAndPgv() {
        LegacyProto.BufValidateItem okBuf =
                LegacyProto.BufValidateItem.newBuilder()
                        .setSku("ABC-0001")
                        .setQuantity(-1)
                        .setHighId(Long.MIN_VALUE)
                        .build();
        assertDoesNotThrow(() -> LegacyProtoValidators.validate(okBuf));

        LegacyProto.PgvProfile badPgv =
                LegacyProto.PgvProfile.newBuilder()
                        .setHandle("a")
                        .setEmail("bad")
                        .addTags("dup")
                        .addTags("dup")
                        .build();
        ValidationException pgvErr =
                assertThrows(ValidationException.class, () -> LegacyProtoValidators.validateAll(badPgv));
        assertEquals(3, pgvErr.violations().size());
    }
}
