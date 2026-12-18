package tech.easyp.examples

import com.google.protobuf.Timestamp
import tech.easyp.examples.legacy.v1.LegacyProto
import tech.easyp.examples.legacy.v1.bufValidateItem
import tech.easyp.examples.legacy.v1.pgvProfile
import tech.easyp.examples.legacy.v1.validate
import tech.easyp.examples.legacy.v1.validateAll
import tech.easyp.examples.orders.v1.CODE_ORD_CATEGORY_NAME_INVALID
import tech.easyp.examples.orders.v1.CODE_ORD_CUSTOMER_EMAIL_INVALID
import tech.easyp.examples.orders.v1.CODE_ORD_DELIVERY_WINDOW_INVALID
import tech.easyp.examples.orders.v1.CODE_ORD_DELIVER_BY_PAST
import tech.easyp.examples.orders.v1.CODE_ORD_ID_INVALID
import tech.easyp.examples.orders.v1.CODE_ORD_POSTAL_CODE_INVALID
import tech.easyp.examples.orders.v1.CODE_ORD_SHADOW_HIGH_VALUE
import tech.easyp.examples.orders.v1.EmptyNote
import tech.easyp.examples.orders.v1.OrderStatus
import tech.easyp.examples.orders.v1.categoryNode
import tech.easyp.examples.orders.v1.createOrderRequest
import tech.easyp.examples.orders.v1.shippingAddress
import tech.easyp.examples.orders.v1.validate
import tech.easyp.validate.runtime.kotlin.runValidation
import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class KotlinPackageModeTest {
    private val fixedNow: Instant = Instant.parse("2026-12-18T12:00:00Z")

    @Test
    fun kotlinProtobufDslAndValidateOptionsDsl() {
        val req = createOrderRequest {
            customerEmail = "alice@easyp.tech"
            totalCents = 42_000L
            status = OrderStatus.ORDER_STATUS_CONFIRMED
            shipping = shippingAddress {
                city = "Tbilisi"
                postalCode = "01001"
            }
            createdAt = Timestamp.newBuilder().setSeconds(fixedNow.epochSecond).build()
            deliverBy = Timestamp.newBuilder().setSeconds(fixedNow.plusSeconds(1800).epochSecond).build()
        }

        val ok = runValidation {
            req.validate {
                contexts("create")
                now = fixedNow
            }
        }
        assertNull(ok)

        // emit_empty extension function exists on EmptyNote.
        assertNull(runValidation { EmptyNote.getDefaultInstance().validate() })
    }

    @Test
    fun kotlinCollectAllDualCodesShadowNestedRecursive() {
        val bad = createOrderRequest {
            id = "bad-uuid"
            totalCents = 250_000L
            status = OrderStatus.ORDER_STATUS_PENDING
            shipping = shippingAddress {
                city = "Tbilisi"
                postalCode = "BAD"
            }
            category = categoryNode {
                name = "Root"
                children += categoryNode {
                    name = "X"
                }
            }
            createdAt = Timestamp.newBuilder().setSeconds(fixedNow.epochSecond).build()
            deliverBy = Timestamp.newBuilder().setSeconds(fixedNow.minusSeconds(10).epochSecond).build()
        }

        val err = runValidation {
            bad.validate {
                failFast = false
                includeShadow = true
                contexts("patch")
                now = fixedNow
            }
        }
        assertNotNull(err)
        assertTrue(err.hasCode(CODE_ORD_ID_INVALID))
        assertTrue(err.hasCode(CODE_ORD_POSTAL_CODE_INVALID))
        assertTrue(err.hasCode(CODE_ORD_DELIVER_BY_PAST))
        assertTrue(err.hasCode(CODE_ORD_DELIVERY_WINDOW_INVALID))
        assertTrue(err.hasCode(CODE_ORD_SHADOW_HIGH_VALUE))
        assertTrue(err.hasCode(CODE_ORD_CATEGORY_NAME_INVALID))
        assertFalse(err.hasCode(CODE_ORD_CUSTOMER_EMAIL_INVALID))
    }

    @Test
    fun kotlinBufValidateUnsignedAndPgvCompat() {
        val item = bufValidateItem {
            sku = "XYZ-9999"
            quantity = -1 // 4294967295u
            highId = Long.MIN_VALUE // 9223372036854775808u
        }
        assertNull(runValidation { item.validate() })

        val badPgv = pgvProfile {
            handle = "x"
            email = "bad"
            tags += listOf("a", "a")
        }
        val err = runValidation { badPgv.validateAll() }
        assertNotNull(err)
        assertEquals(3, err.violations().size)
    }
}
