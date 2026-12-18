import { ValidationError, ValidationRuntimeError, Violation } from "./errors.js";
import type { FieldPathElement, SubscriptKind } from "./errors.js";
import { resolveConfig } from "./options.js";
import type { ResolvedConfig, ValidateOptions } from "./options.js";

interface MutablePathElem {
  fieldNumber: number;
  fieldName: string;
  fieldType: number;
  keyType: number;
  valueType: number;
  subscript: SubscriptKind;
  index: number;
  boolKey: boolean;
  intKey: bigint;
  uintKey: bigint;
  stringKey: string;
}

interface SkipScope {
  depth: number;
  fields: readonly string[];
}

/** Mutable validation cursor shared across nested message calls. */
export class ValidationState {
  readonly cfg: ResolvedConfig;
  private nowLoaded: boolean;
  private nowCached: bigint;
  private readonly pathStack: MutablePathElem[] = [];
  private pathLen = 0;
  private readonly skipStack: SkipScope[] = [];
  private skipLen = 0;
  private violations: Violation[] | undefined;
  private runtimeErr: ValidationRuntimeError | undefined;

  constructor(cfg: ResolvedConfig) {
    this.cfg = cfg;
    this.nowLoaded = cfg.hasNow;
    this.nowCached = cfg.nowNanos;
  }

  /** Creates a new ValidationState from optional ValidateOptions. */
  static fromOptions(opts?: ValidateOptions, defaultFailFast = true): ValidationState {
    return new ValidationState(resolveConfig(opts, defaultFailFast));
  }

  /** Returns a consistent UTC epoch nanosecond timestamp for this validation call. */
  nowNanos(): bigint {
    if (!this.nowLoaded) {
      this.nowCached = BigInt(Date.now()) * 1_000_000n;
      this.nowLoaded = true;
    }
    return this.nowCached;
  }

  /** Pushes a field segment onto the reusable path stack. */
  pushField(
    fieldNumber: number,
    fieldName: string,
    fieldType: number,
    keyType = 0,
    valueType = 0,
  ): void {
    const idx = this.pathLen;
    if (idx < this.pathStack.length) {
      const slot = this.pathStack[idx];
      slot.fieldNumber = fieldNumber;
      slot.fieldName = fieldName;
      slot.fieldType = fieldType;
      slot.keyType = keyType;
      slot.valueType = valueType;
      slot.subscript = "none";
      slot.index = 0;
      slot.boolKey = false;
      slot.intKey = 0n;
      slot.uintKey = 0n;
      slot.stringKey = "";
    } else {
      this.pathStack.push({
        fieldNumber,
        fieldName,
        fieldType,
        keyType,
        valueType,
        subscript: "none",
        index: 0,
        boolKey: false,
        intKey: 0n,
        uintKey: 0n,
        stringKey: "",
      });
    }
    this.pathLen = idx + 1;
  }

  /** Updates the topmost path segment subscript to a repeated index in-place. */
  setTopIndex(index: number): void {
    const elem = this.pathStack[this.pathLen - 1];
    elem.subscript = "index";
    elem.index = index;
  }

  /** Updates the topmost path segment subscript to a string map key in-place. */
  setTopStringKey(key: string): void {
    const elem = this.pathStack[this.pathLen - 1];
    elem.subscript = "stringKey";
    elem.stringKey = key;
  }

  /** Updates the topmost path segment subscript to a signed int64 map key in-place. */
  setTopIntKey(key: bigint): void {
    const elem = this.pathStack[this.pathLen - 1];
    elem.subscript = "intKey";
    elem.intKey = key;
  }

  /** Updates the topmost path segment subscript to an unsigned uint64 map key in-place. */
  setTopUintKey(key: bigint): void {
    const elem = this.pathStack[this.pathLen - 1];
    elem.subscript = "uintKey";
    elem.uintKey = key;
  }

  /** Updates the topmost path segment subscript to a boolean map key in-place. */
  setTopBoolKey(key: boolean): void {
    const elem = this.pathStack[this.pathLen - 1];
    elem.subscript = "boolKey";
    elem.boolKey = key;
  }

  /** Clears any subscript on the topmost path segment. */
  clearTopSubscript(): void {
    const elem = this.pathStack[this.pathLen - 1];
    elem.subscript = "none";
  }

  /** Pops the topmost field path segment. */
  popField(): void {
    if (this.pathLen > 0) {
      this.pathLen--;
    }
  }

  /** Reports whether fail-fast or a runtime error requires immediate exit. */
  stop(): boolean {
    return (
      this.runtimeErr !== undefined ||
      (this.cfg.failFast && this.violations !== undefined && this.violations.length > 0)
    );
  }

  /** Records a runtime evaluation error and halts validation. */
  setRuntimeError(message: string): true {
    if (this.runtimeErr === undefined) {
      this.runtimeErr = new ValidationRuntimeError(message);
    }
    return true;
  }

  /** Records a violation (snapshotting FieldPath only on failure) and returns true if FailFast demands exit. */
  addViolation(
    ruleId: string,
    rulePath: string,
    code: string,
    message: string,
    forKey: boolean,
    shadow: boolean,
  ): boolean {
    let fieldPath: FieldPathElement[];
    if (this.pathLen === 0) {
      fieldPath = [];
    } else {
      fieldPath = new Array(this.pathLen);
      for (let i = 0; i < this.pathLen; i++) {
        const src = this.pathStack[i];
        fieldPath[i] = snapshotPathElem(src);
      }
    }
    const violation = new Violation(fieldPath, rulePath, ruleId, code, message, forKey, shadow);
    if (this.violations === undefined) {
      this.violations = [violation];
    } else {
      this.violations.push(violation);
    }
    return this.cfg.failFast;
  }

  /** Returns the recorded error, or undefined if validation succeeded. */
  error(): ValidationError | ValidationRuntimeError | undefined {
    if (this.runtimeErr !== undefined) {
      return this.runtimeErr;
    }
    if (this.violations === undefined || this.violations.length === 0) {
      return undefined;
    }
    return new ValidationError(this.violations);
  }

  /** Throws ValidationRuntimeError or ValidationError if any error was recorded. */
  throwIfError(): void {
    const err = this.error();
    if (err !== undefined) {
      throw err;
    }
  }

  /** Checks FieldMask, skippedFields, and scoped static skips without allocating path strings. */
  shouldSkipField(fieldName: string): boolean {
    if (this.matchesConfiguredSkip(fieldName) || this.matchesScopedSkip(fieldName)) {
      return true;
    }
    return this.cfg.fieldMask.length > 0 && !this.matchesAnyFieldMask(fieldName);
  }

  /** Pushes a scoped list of relative field paths to skip inside the current nested field. */
  pushSkips(fields: readonly string[]): void {
    if (fields.length === 0) {
      return;
    }
    const idx = this.skipLen;
    if (idx < this.skipStack.length) {
      this.skipStack[idx].depth = this.pathLen;
      this.skipStack[idx].fields = fields;
    } else {
      this.skipStack.push({ depth: this.pathLen, fields });
    }
    this.skipLen = idx + 1;
  }

  /** Pops the most recently pushed static skip scope. */
  popSkips(): void {
    if (this.skipLen > 0) {
      this.skipLen--;
    }
  }

  private matchesConfiguredSkip(fieldName: string): boolean {
    const skips = this.cfg.skippedFields;
    for (let i = 0; i < skips.length; i++) {
      if (this.pathMatchesRelative(0, fieldName, skips[i])) {
        return true;
      }
    }
    return false;
  }

  private matchesScopedSkip(fieldName: string): boolean {
    for (let i = 0; i < this.skipLen; i++) {
      const scope = this.skipStack[i];
      if (this.pathLen < scope.depth) {
        continue;
      }
      const fields = scope.fields;
      for (let j = 0; j < fields.length; j++) {
        if (this.pathMatchesRelative(scope.depth, fieldName, fields[j])) {
          return true;
        }
      }
    }
    return false;
  }

  private matchesAnyFieldMask(fieldName: string): boolean {
    const masks = this.cfg.fieldMask;
    for (let i = 0; i < masks.length; i++) {
      if (this.pathIntersectsMask(fieldName, masks[i])) {
        return true;
      }
    }
    return false;
  }

  private pathMatchesRelative(startDepth: number, fieldName: string, target: string): boolean {
    let offset = 0;
    const targetLen = target.length;
    for (let idx = startDepth; idx < this.pathLen; idx++) {
      const seg = this.pathStack[idx].fieldName;
      if (!target.startsWith(seg, offset)) {
        return false;
      }
      offset += seg.length;
      if (offset === targetLen) {
        return true;
      }
      if (target.charCodeAt(offset) !== 0x2e /* '.' */) {
        return false;
      }
      offset++;
    }
    return targetLen - offset === fieldName.length && target.startsWith(fieldName, offset);
  }

  private pathIntersectsMask(fieldName: string, mask: string): boolean {
    let offset = 0;
    const maskLen = mask.length;
    for (let idx = 0; idx < this.pathLen; idx++) {
      const seg = this.pathStack[idx].fieldName;
      if (!mask.startsWith(seg, offset)) {
        return false;
      }
      offset += seg.length;
      if (offset === maskLen) {
        return true;
      }
      if (mask.charCodeAt(offset) !== 0x2e /* '.' */) {
        return false;
      }
      offset++;
    }
    if (!mask.startsWith(fieldName, offset)) {
      return false;
    }
    offset += fieldName.length;
    return offset === maskLen || mask.charCodeAt(offset) === 0x2e /* '.' */;
  }
}

function snapshotPathElem(src: MutablePathElem): FieldPathElement {
  const base: {
    fieldNumber: number;
    fieldName: string;
    fieldType: number;
    keyType?: number;
    valueType?: number;
    subscript: SubscriptKind;
    index?: number;
    boolKey?: boolean;
    intKey?: bigint;
    uintKey?: bigint;
    stringKey?: string;
  } = {
    fieldNumber: src.fieldNumber,
    fieldName: src.fieldName,
    fieldType: src.fieldType,
    subscript: src.subscript,
  };
  if (src.keyType !== 0) {
    base.keyType = src.keyType;
  }
  if (src.valueType !== 0) {
    base.valueType = src.valueType;
  }
  switch (src.subscript) {
    case "none":
      break;
    case "index":
      base.index = src.index;
      break;
    case "boolKey":
      base.boolKey = src.boolKey;
      break;
    case "intKey":
      base.intKey = src.intKey;
      break;
    case "uintKey":
      base.uintKey = src.uintKey;
      break;
    case "stringKey":
      base.stringKey = src.stringKey;
      break;
  }
  return base;
}

/** Maps active contexts (or message defaults when active is empty) onto a 64-bit bigint bitmask. */
export function resolveContextMask(
  active: readonly string[],
  defaults: readonly string[] | undefined,
  known: readonly string[],
): bigint {
  const src = active.length > 0 ? active : (defaults ?? active);
  if (src.length === 0 || known.length === 0) {
    return 0n;
  }
  let mask = 0n;
  for (let i = 0; i < src.length; i++) {
    const name = src[i];
    for (let idx = 0; idx < known.length; idx++) {
      if (known[idx] === name) {
        mask |= 1n << BigInt(idx);
        break;
      }
    }
  }
  return mask;
}

/** Evaluates include/skip context bitmasks with exact 64-bit precision. */
export function contextAllows(activeMask: bigint, requiredMask: bigint, skipMask: bigint): boolean {
  if (skipMask !== 0n && (activeMask & skipMask) !== 0n) {
    return false;
  }
  if (requiredMask !== 0n && (activeMask & requiredMask) === 0n) {
    return false;
  }
  return true;
}
