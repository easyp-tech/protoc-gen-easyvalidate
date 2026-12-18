package tech.easyp.validate.runtime.kotlin

import com.google.protobuf.FieldMask
import tech.easyp.validate.runtime.ValidateOptions
import java.time.Instant

/** Marks the Kotlin validation options builder DSL scope. */
@DslMarker
public annotation class ValidateOptionsDsl

/**
 * Idiomatic Kotlin DSL builder for constructing immutable {@link ValidateOptions}.
 *
 * Example:
 * ```kotlin
 * val opts = validateOptions {
 *     failFast = false
 *     includeShadow = true
 *     contexts("patch")
 *     fieldMask("email", "shipping.city")
 *     skippedFields("shipping.internal_notes")
 *     now = Instant.parse("2026-12-18T12:00:00Z")
 * }
 * ```
 */
@ValidateOptionsDsl
public class ValidateOptionsBuilder {
    public var failFast: Boolean = true
    public var includeShadow: Boolean = false
    public var now: Instant? = null

    private var fieldMaskPaths: List<String> = emptyList()
    private val skippedFieldPaths: MutableList<String> = mutableListOf()
    private var activeContexts: List<String> = emptyList()

    public fun fieldMask(vararg paths: String) {
        fieldMaskPaths = paths.toList()
    }

    public fun fieldMask(paths: Iterable<String>) {
        fieldMaskPaths = paths.toList()
    }

    public fun fieldMask(mask: FieldMask) {
        fieldMaskPaths = mask.pathsList.toList()
    }

    public fun skippedFields(vararg paths: String) {
        skippedFieldPaths.addAll(paths)
    }

    public fun skippedFields(paths: Iterable<String>) {
        skippedFieldPaths.addAll(paths)
    }

    public fun contexts(vararg names: String) {
        activeContexts = names.toList()
    }

    public fun contexts(names: Iterable<String>) {
        activeContexts = names.toList()
    }

    public fun build(): ValidateOptions {
        val builder = ValidateOptions.builder()
            .failFast(failFast)
            .includeShadow(includeShadow)
        now?.let { builder.now(it) }
        if (fieldMaskPaths.isNotEmpty()) {
            builder.fieldMask(fieldMaskPaths)
        }
        if (skippedFieldPaths.isNotEmpty()) {
            builder.skippedFields(skippedFieldPaths)
        }
        if (activeContexts.isNotEmpty()) {
            builder.contexts(activeContexts)
        }
        return builder.build()
    }
}

/** Builds a {@link ValidateOptions} instance using the Kotlin DSL. */
public inline fun validateOptions(block: ValidateOptionsBuilder.() -> Unit): ValidateOptions =
    ValidateOptionsBuilder().apply(block).build()
