import { ValidationError } from "./errors.js";
import type { ValidateOptions } from "./options.js";

/** Signature of a generated message validator function. */
export type MessageValidator<T = unknown> = (message: T, opts?: ValidateOptions) => void;

/** Minimal structural representation of a Connect-ES unary or streaming request. */
export interface ConnectRequestLike {
  readonly stream: boolean;
  readonly message?: { readonly $typeName?: string } | AsyncIterable<{ readonly $typeName?: string }>;
}

/** Structural Connect-ES interceptor signature (compatible with @connectrpc/connect without runtime dependency). */
export type ConnectInterceptor = (
  next: (req: ConnectRequestLike) => Promise<unknown>,
) => (req: ConnectRequestLike) => Promise<unknown>;

/** Options for createValidateInterceptor. */
export interface ConnectValidateInterceptorOptions {
  /** Validation options passed to every invoked validator. */
  readonly validateOptions?: ValidateOptions;
  /** Optional custom error mapper (e.g. to construct a ConnectError from @connectrpc/connect). */
  readonly onValidationError?: (err: ValidationError, req: ConnectRequestLike) => Error;
}

/** Connect-compatible InvalidArgument error thrown when no custom onValidationError mapper is provided. */
export class ConnectValidationError extends Error {
  override readonly name = "ConnectError";
  /** Connect / gRPC InvalidArgument status code (3). */
  readonly code = 3;
  readonly rawMessage: string;
  readonly validationError: ValidationError;

  constructor(err: ValidationError) {
    super(`[invalid_argument] ${err.message}`);
    this.rawMessage = err.message;
    this.validationError = err;
    Object.setPrototypeOf(this, new.target.prototype);
  }
}

/**
 * Creates a Connect-ES server/client interceptor that validates incoming messages
 * looked up by their protobuf `$typeName` in `validators`.
 */
export function createValidateInterceptor(
  validators: Readonly<Record<string, MessageValidator>> | ReadonlyMap<string, MessageValidator>,
  options?: ConnectValidateInterceptorOptions,
): ConnectInterceptor {
  const lookup = (typeName: string): MessageValidator | undefined => {
    if (validators instanceof Map) {
      return validators.get(typeName);
    }
    return Object.prototype.hasOwnProperty.call(validators, typeName)
      ? (validators as Record<string, MessageValidator>)[typeName]
      : undefined;
  };

  return (next) => async (req) => {
    if (!req.stream && req.message !== undefined && typeof req.message === "object") {
      const msg = req.message as { readonly $typeName?: string };
      if (typeof msg.$typeName === "string") {
        const validateFn = lookup(msg.$typeName);
        if (validateFn !== undefined) {
          try {
            validateFn(msg, options?.validateOptions);
          } catch (err) {
            if (err instanceof ValidationError) {
              throw options?.onValidationError
                ? options.onValidationError(err, req)
                : new ConnectValidationError(err);
            }
            throw err;
          }
        }
      }
    }
    return next(req);
  };
}
