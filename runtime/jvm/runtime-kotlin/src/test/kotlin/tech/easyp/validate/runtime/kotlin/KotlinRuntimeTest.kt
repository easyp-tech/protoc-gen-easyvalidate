package tech.easyp.validate.runtime.kotlin

import com.google.protobuf.FieldMask
import tech.easyp.validate.runtime.ValidateOptions
import tech.easyp.validate.runtime.ValidationException
import tech.easyp.validate.runtime.ValidationState
import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class KotlinRuntimeTest {

    @Test
    fun validateOptionsDslBuildsAllFields() {
        val fixedClock = Instant.parse("2026-12-18T12:00:00Z")
        val opts = validateOptions {
            failFast = false
            includeShadow = true
            now = fixedClock
            fieldMask("email", "shipping.city")
            skippedFields("shipping.internal_notes")
            contexts("patch", "admin")
        }

        assertFalse(opts.failFast())
        assertTrue(opts.includeShadow())
        assertEquals(fixedClock, opts.now())
        assertEquals(listOf("email", "shipping.city"), opts.fieldMask())
        assertEquals(listOf("shipping.internal_notes"), opts.skippedFields())
        assertEquals(listOf("patch", "admin"), opts.contexts())
    }

    @Test
    fun validateOptionsDslAcceptsProtoFieldMask() {
        val mask = FieldMask.newBuilder().addPaths("id").addPaths("status").build()
        val opts = validateOptions {
            fieldMask(mask)
        }
        assertEquals(listOf("id", "status"), opts.fieldMask())
    }

    @Test
    fun validatableAndRunValidationHelpers() {
        val sample = object : Validatable {
            override fun validate() = validate(ValidateOptions.FAIL_FAST)
            override fun validateAll() = validate(ValidateOptions.COLLECT_ALL)
            override fun validate(options: ValidateOptions) {
                val state = ValidationState(options)
                state.pushField(1, "name", 9)
                state.addViolation("string.min_len", "string.min_len", "VAL_NAME_SHORT", "too short", false, false)
                state.popField()
                state.throwIfInvalid()
            }
        }

        val err = runValidation {
            sample.validate {
                failFast = false
            }
        }
        assertNotNull(err)
        assertTrue(err.hasCode("VAL_NAME_SHORT"))
        assertTrue(err.hasRuleId("string.min_len"))

        val ok = runValidation { /* valid */ }
        assertNull(ok)
    }
}
