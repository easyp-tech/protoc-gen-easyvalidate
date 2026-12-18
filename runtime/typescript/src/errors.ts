/** Identifies which subscript arm is active on a FieldPathElement. */
export type SubscriptKind =
  | "none"
  | "index"
  | "boolKey"
  | "intKey"
  | "uintKey"
  | "stringKey";

/** Represents one segment of a protobuf field path on a Violation. */
export interface FieldPathElement {
  readonly fieldNumber: number;
  readonly fieldName: string;
  readonly fieldType: number;
  readonly keyType?: number;
  readonly valueType?: number;
  readonly subscript: SubscriptKind;
  readonly index?: number;
  readonly boolKey?: boolean;
  readonly intKey?: bigint;
  readonly uintKey?: bigint;
  readonly stringKey?: string;
}

/** Flat violation detail mirroring google.rpc.BadRequest.FieldViolation. */
export interface FieldViolationDetail {
  readonly field: string;
  readonly description: string;
  readonly reason: string;
}

/** Formats FieldPathElement segments into canonical protovalidate dot/bracket notation. */
export function formatFieldPath(elements: readonly FieldPathElement[]): string {
  if (elements.length === 0) {
    return "";
  }
  let out = "";
  for (let i = 0; i < elements.length; i++) {
    const elem = elements[i];
    if (i > 0) {
      out += ".";
    }
    out += elem.fieldName;
    switch (elem.subscript) {
      case "none":
        break;
      case "index":
        out += `[${elem.index ?? 0}]`;
        break;
      case "boolKey":
        out += `[${elem.boolKey ? "true" : "false"}]`;
        break;
      case "intKey":
        out += `[${(elem.intKey ?? 0n).toString()}]`;
        break;
      case "uintKey":
        out += `[${(elem.uintKey ?? 0n).toString()}]`;
        break;
      case "stringKey":
        out += `[${JSON.stringify(elem.stringKey ?? "")}]`;
        break;
    }
  }
  return out;
}

/** Single constraint violation carrying both protovalidate RuleID and unique machine Code. */
export class Violation {
  readonly fieldPath: readonly FieldPathElement[];
  readonly rulePath: string;
  readonly ruleId: string;
  readonly code: string;
  readonly message: string;
  readonly forKey: boolean;
  readonly shadow: boolean;

  constructor(
    fieldPath: readonly FieldPathElement[],
    rulePath: string,
    ruleId: string,
    code: string,
    message: string,
    forKey: boolean,
    shadow: boolean,
  ) {
    this.fieldPath = fieldPath;
    this.rulePath = rulePath;
    this.ruleId = ruleId;
    this.code = code;
    this.message = message;
    this.forKey = forKey;
    this.shadow = shadow;
  }

  /** Returns the formatted field path (empty string for message-level violations). */
  fieldPathString(): string {
    return formatFieldPath(this.fieldPath);
  }

  /** Formats the individual violation into a human-readable message. */
  toString(): string {
    const fp = this.fieldPathString();
    if (fp === "") {
      return this.code !== "" ? `[${this.code}] ${this.message}` : this.message;
    }
    return this.code !== "" ? `${fp} [${this.code}]: ${this.message}` : `${fp}: ${this.message}`;
  }
}

/** Reports a runtime evaluation error (e.g. non-UTF-8 bytes matched against a UTF-8 regex). */
export class ValidationRuntimeError extends Error {
  override readonly name = "ValidationRuntimeError";
  readonly detail: string;

  constructor(detail: string) {
    super(`validation runtime error: ${detail}`);
    this.detail = detail;
    Object.setPrototypeOf(this, new.target.prototype);
  }
}

/** Aggregates one or more constraint violations returned by generated validators. */
export class ValidationError extends Error {
  override readonly name = "ValidationError";
  readonly violations: readonly Violation[];

  constructor(violations: readonly Violation[]) {
    super(formatValidationErrorMessage(violations));
    this.violations = violations;
    Object.setPrototypeOf(this, new.target.prototype);
  }

  /** Reports whether any violation carries the given machine-readable Code. */
  hasCode(code: string): boolean {
    for (let i = 0; i < this.violations.length; i++) {
      if (this.violations[i].code === code) {
        return true;
      }
    }
    return false;
  }

  /** Reports whether any violation carries the given protovalidate RuleID. */
  hasRuleId(ruleId: string): boolean {
    for (let i = 0; i < this.violations.length; i++) {
      if (this.violations[i].ruleId === ruleId) {
        return true;
      }
    }
    return false;
  }

  /** Returns all violation Codes in order. */
  codes(): string[] {
    const out: string[] = new Array(this.violations.length);
    for (let i = 0; i < this.violations.length; i++) {
      out[i] = this.violations[i].code;
    }
    return out;
  }

  /** Converts violations into a flat list suitable for BadRequest or JSON error payloads. */
  fieldViolations(): FieldViolationDetail[] {
    const out: FieldViolationDetail[] = new Array(this.violations.length);
    for (let i = 0; i < this.violations.length; i++) {
      const v = this.violations[i];
      out[i] = {
        field: v.fieldPathString(),
        description: v.message,
        reason: v.code,
      };
    }
    return out;
  }
}

function formatValidationErrorMessage(violations: readonly Violation[]): string {
  if (violations.length === 0) {
    return "validation error";
  }
  if (violations.length === 1) {
    return `validation error: ${violations[0].toString()}`;
  }
  let out = "validation error:";
  for (let i = 0; i < violations.length; i++) {
    out += `\n - ${violations[i].toString()}`;
  }
  return out;
}
