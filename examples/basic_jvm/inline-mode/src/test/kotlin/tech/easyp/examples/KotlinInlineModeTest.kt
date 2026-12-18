package tech.easyp.examples

import com.google.protobuf.Timestamp
import tech.easyp.examples.legacy.v1.bufValidateItem
import tech.easyp.examples.legacy.v1.pgvProfile
import tech.easyp.examples.legacy.v1.validate
import tech.easyp.examples.legacy.v1.validateAll
import tech.easyp.examples.orders.v1.CODE_ORD_CATEGORY_NAME_INVALID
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
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Verifies runtime=inline generated Kotlin validators with ZERO runtime package dependency. */
class KotlinInlineModeTest {
    private val fixedNow: Instant = Instant.parse("2026-12-18T12:00:00Z")

    @Test
    fun kotlinInlineValidatorsAndDsl() {
        val valid = createOrderRequest {
            customerEmail = "bob@easyp.tech"
            totalCents = 15_000L
            status = OrderStatus.ORDER_STATUS_CONFIRMED
            shipping = shippingAddress {
                city = "Tbilisi"
                postalCode = "01001"
            }
            createdAt = Timestamp.newBuilder().setSeconds(fixedNow.epochSecond).build()
            deliverBy = Timestamp.newBuilder().setSeconds(fixedNow.plusSeconds(600).epochSecond).build()
        }

        assertNull(
            runValidation {
                valid.validate {
                    contexts("create")
                    now = fixedNow
                }
            },
        )
        assertNull(runValidation { EmptyNote.getDefaultInstance().validate() })

        val bad = createOrderRequest {
            id = "not-a-uuid"
            totalCents = 500_000L
            status = OrderStatus.ORDER_STATUS_PENDING
            shipping = shippingAddress {
                city = "Tbilisi"
                postalCode = "XX"
            }
            category = categoryNode {
                name = "Top"
                children += categoryNode { name = "A" }
            }
            createdAt = Timestamp.newBuilder().setSeconds(fixedNow.epochSecond).build()
            deliverBy = Timestamp.newBuilder().setSeconds(fixedNow.plusSeconds(600).epochSecond).build()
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
        assertTrue(err.hasCode(CODE_ORD_SHADOW_HIGH_VALUE))
        assertTrue(err.hasCode(CODE_ORD_CATEGORY_NAME_INVALID))
    }

    @Test
    fun kotlinInlineBufValidateAndPgv() {
        val ok = bufValidateItem {
            sku = "AAA-0042"
            quantity = -1
            highId = Long.MIN_VALUE
        }
        assertNull(runValidation { ok.validate() })

        val bad = pgvProfile {
            handle = "x"
            email = "bad"
            tags += listOf("k", "k")
        }
        val err = runValidation { bad.validateAll() }
        assertNotNull(err)
        assertEquals(3, err.violations().size)
    }
}
