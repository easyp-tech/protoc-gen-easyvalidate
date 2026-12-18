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

final class JavaPackageModeTest {
    private static final Instant FIXED_NOW = Instant.parse("2026-12-18T12:00:00Z");

    private static CreateOrderRequest.Builder validCreateOrder() {
        return CreateOrderRequest.newBuilder()
                .setCustomerEmail("alice@easyp.tech")
                .setTotalCents(50_000L)
                .setStatus(OrderStatus.ORDER_STATUS_PENDING)
                .setShipping(
                        ShippingAddress.newBuilder()
                                .setCity("Tbilisi")
                                .setPostalCode("01001")
                                // internal_notes intentionally empty: skipped_fields skips it via CreateOrderRequest
                                .build())
                .setCreatedAt(Timestamp.newBuilder().setSeconds(FIXED_NOW.getEpochSecond()).build())
                .setDeliverBy(
                        Timestamp.newBuilder().setSeconds(FIXED_NOW.plusSeconds(3600).getEpochSecond()).build());
    }

    @Test
    void validCreateContextAndSkippedFieldsAndWithNow() {
        ValidateOptions opts =
                ValidateOptions.builder().contexts("create").now(FIXED_NOW).build();
        assertDoesNotThrow(() -> CreateOrderRequestValidator.validate(validCreateOrder().build(), opts));

        // Direct ShippingAddress validation still requires internal_notes!
        ValidationException shipErr =
                assertThrows(
                        ValidationException.class,
                        () -> ShippingAddressValidator.validate(validCreateOrder().getShipping()));
        assertTrue(shipErr.hasRuleId("required"));
        assertEquals("internal_notes", shipErr.violations().get(0).fieldPathString());
    }

    @Test
    void contextsDualCodesShadowNestedAndRecursive() {
        CreateOrderRequest bad =
                validCreateOrder()
                        .setId("not-a-uuid")
                        .setTotalCents(200_000L) // triggers shadow rule when includeShadow=true
                        .setShipping(ShippingAddress.newBuilder().setCity("Tbilisi").setPostalCode("ABC").build())
                        .setCategory(
                                CategoryNode.newBuilder()
                                        .setName("Root")
                                        .addChildren(
                                                CategoryNode.newBuilder()
                                                        .setName("Child")
                                                        .addChildren(CategoryNode.newBuilder().setName("X").build())
                                                        .build())
                                        .build())
                        .setDeliverBy(
                                Timestamp.newBuilder().setSeconds(FIXED_NOW.minusSeconds(60).getEpochSecond()).build())
                        .build();

        ValidateOptions opts =
                ValidateOptions.builder()
                        .failFast(false)
                        .contexts("patch")
                        .includeShadow(true)
                        .now(FIXED_NOW)
                        .build();

        ValidationError err =
                assertThrows(ValidationException.class, () -> CreateOrderRequestValidator.validate(bad, opts));
        assertTrue(err.hasCode(CreateOrderRequestValidator.CODE_ORD_ID_INVALID));
        assertTrue(err.hasCode(CreateOrderRequestValidator.CODE_ORD_POSTAL_CODE_INVALID));
        assertTrue(err.hasCode(CreateOrderRequestValidator.CODE_ORD_DELIVER_BY_PAST));
        assertTrue(err.hasCode(CreateOrderRequestValidator.CODE_ORD_DELIVERY_WINDOW_INVALID));
        assertTrue(err.hasCode(CreateOrderRequestValidator.CODE_ORD_SHADOW_HIGH_VALUE));
        assertTrue(err.hasCode("ORD_CATEGORY_NAME_INVALID"));
        // customer_email is only in context "create", so not triggered under "patch"
        assertFalse(err.hasCode(CreateOrderRequestValidator.CODE_ORD_CUSTOMER_EMAIL_INVALID));
        assertTrue(
                err.violations().stream()
                        .anyMatch(v -> v.fieldPathString().equals("category.children[0].children[0].name")));
        assertTrue(
                err.violations().stream()
                        .anyMatch(v -> v.shadow() && v.code().equals(CreateOrderRequestValidator.CODE_ORD_SHADOW_HIGH_VALUE)));
        assertEquals(err.violations().size(), err.fieldViolations().size());
    }

    @Test
    void fieldMaskFieldAndEmitEmpty() {
        // Only validate total_cents via update_mask even though other fields are invalid.
        CreateOrderRequest partial =
                CreateOrderRequest.newBuilder()
                        .setTotalCents(1000L)
                        .setStatus(OrderStatus.ORDER_STATUS_UNSPECIFIED)
                        .setUpdateMask(FieldMask.newBuilder().addPaths("total_cents").build())
                        .build();
        assertDoesNotThrow(() -> CreateOrderRequestValidator.validate(partial));

        // emit_empty=true emits EmptyNoteValidator even though EmptyNote has no rules.
        assertDoesNotThrow(() -> EmptyNoteValidator.validate(EmptyNote.getDefaultInstance()));
    }

    @Test
    void bufValidateUnsignedAndPgvCompat() {
        LegacyProto.BufValidateItem validBuf =
                LegacyProto.BufValidateItem.newBuilder()
                        .setSku("ABC-1234")
                        .setQuantity(-1) // unsigned 4294967295
                        .setHighId(Long.MIN_VALUE) // unsigned 9223372036854775808
                        .build();
        assertDoesNotThrow(() -> LegacyProtoValidators.validate(validBuf));

        LegacyProto.BufValidateItem badBuf =
                LegacyProto.BufValidateItem.newBuilder()
                        .setSku("bad")
                        .setQuantity(0)
                        .setHighId(10L)
                        .build();
        ValidationException bufErr =
                assertThrows(ValidationException.class, () -> LegacyProtoValidators.validateAll(badBuf));
        assertEquals(3, bufErr.violations().size());

        LegacyProto.PgvProfile validPgv =
                LegacyProto.PgvProfile.newBuilder()
                        .setHandle("alice")
                        .setEmail("alice@easyp.tech")
                        .addTags("dev")
                        .addTags("jvm")
                        .build();
        assertDoesNotThrow(() -> LegacyProtoValidators.validate(validPgv));

        LegacyProto.PgvProfile badPgv =
                LegacyProto.PgvProfile.newBuilder()
                        .setHandle("a")
                        .setEmail("not-an-email")
                        .addTags("dup")
                        .addTags("dup")
                        .build();
        ValidationException pgvErr =
                assertThrows(ValidationException.class, () -> LegacyProtoValidators.validateAll(badPgv));
        assertEquals(3, pgvErr.violations().size());
    }
}
