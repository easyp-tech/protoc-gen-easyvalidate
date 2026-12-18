package tech.easyp.validate.runtime.kotlin

import tech.easyp.validate.runtime.ValidateOptions
import tech.easyp.validate.runtime.ValidationException

/**
 * Optional contract for Kotlin types exposing easyvalidate methods directly.
 */
public interface Validatable {
    /** Validates constraints and stops at the first violation. */
    public fun validate()

    /** Validates all constraints and throws a single {@link ValidationException} containing every violation. */
    public fun validateAll()

    /** Validates constraints using explicit {@link ValidateOptions}. */
    public fun validate(options: ValidateOptions)
}

/** Validates a {@link Validatable} instance with inline Kotlin DSL options. */
public inline fun Validatable.validate(block: ValidateOptionsBuilder.() -> Unit) {
    validate(validateOptions(block))
}

/**
 * Executes a validation block and returns the {@link ValidationException} if invalid,
 * or {@code null} if valid (handy for Kotlin code preferring value-style error handling).
 */
public inline fun runValidation(block: () -> Unit): ValidationException? =
    try {
        block()
        null
    } catch (ex: ValidationException) {
        ex
    }
