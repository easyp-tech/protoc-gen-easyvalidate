package tech.easyp.validate.runtime;

/**
 * Mirrors {@code google.rpc.BadRequest.FieldViolation} without pulling additional RPC proto dependencies.
 */
public record FieldViolationDetail(String field, String description, String reason) {}
