package tech.easyp.validate.runtime;

import com.google.protobuf.FieldMask;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collection;
import java.util.List;

/**
 * Immutable runtime configuration controlling validation execution
 * (fail-fast, FieldMask, skipped fields, contexts, shadow rules, pinned clock).
 */
public final class ValidateOptions {
    /** Shared singleton for default fail-fast {@code validate(msg)} calls (0 allocations). */
    public static final ValidateOptions FAIL_FAST =
            new ValidateOptions(true, false, null, List.of(), List.of(), List.of());

    /** Shared singleton for collect-all {@code validateAll(msg)} calls (0 allocations). */
    public static final ValidateOptions COLLECT_ALL =
            new ValidateOptions(false, false, null, List.of(), List.of(), List.of());

    private final boolean failFast;
    private final boolean includeShadow;
    private final Instant now;
    private final List<String> fieldMask;
    private final List<String> skippedFields;
    private final List<String> contexts;

    private ValidateOptions(
            boolean failFast,
            boolean includeShadow,
            Instant now,
            List<String> fieldMask,
            List<String> skippedFields,
            List<String> contexts) {
        this.failFast = failFast;
        this.includeShadow = includeShadow;
        this.now = now;
        this.fieldMask = fieldMask;
        this.skippedFields = skippedFields;
        this.contexts = contexts;
    }

    public static ValidateOptions defaultFailFast() {
        return FAIL_FAST;
    }

    public static ValidateOptions defaultAll() {
        return COLLECT_ALL;
    }

    public static Builder builder() {
        return new Builder();
    }

    public boolean failFast() {
        return failFast;
    }

    public boolean isFailFast() {
        return failFast;
    }

    public boolean includeShadow() {
        return includeShadow;
    }

    public boolean isIncludeShadow() {
        return includeShadow;
    }

    public Instant now() {
        return now;
    }

    public Instant getNow() {
        return now;
    }

    public boolean hasNow() {
        return now != null;
    }

    public List<String> fieldMask() {
        return fieldMask;
    }

    public List<String> getFieldMask() {
        return fieldMask;
    }

    public List<String> skippedFields() {
        return skippedFields;
    }

    public List<String> getSkippedFields() {
        return skippedFields;
    }

    public List<String> contexts() {
        return contexts;
    }

    public List<String> getContexts() {
        return contexts;
    }

    /** Fluent builder for {@link ValidateOptions}. */
    public static final class Builder {
        private boolean failFast = true;
        private boolean includeShadow;
        private Instant now;
        private List<String> fieldMask = List.of();
        private final List<String> skippedFields = new ArrayList<>();
        private List<String> contexts = List.of();

        private Builder() {}

        public Builder failFast(boolean failFast) {
            this.failFast = failFast;
            return this;
        }

        public Builder includeShadow(boolean includeShadow) {
            this.includeShadow = includeShadow;
            return this;
        }

        public Builder now(Instant now) {
            this.now = now;
            return this;
        }

        public Builder fieldMask(String... paths) {
            this.fieldMask = paths == null || paths.length == 0 ? List.of() : List.copyOf(Arrays.asList(paths));
            return this;
        }

        public Builder fieldMask(Collection<String> paths) {
            this.fieldMask = paths == null || paths.isEmpty() ? List.of() : List.copyOf(paths);
            return this;
        }

        public Builder protoFieldMask(FieldMask mask) {
            if (mask != null) {
                this.fieldMask = mask.getPathsList().isEmpty() ? List.of() : List.copyOf(mask.getPathsList());
            }
            return this;
        }

        public Builder skippedFields(String... paths) {
            if (paths != null) {
                for (String path : paths) {
                    if (path != null) {
                        this.skippedFields.add(path);
                    }
                }
            }
            return this;
        }

        public Builder skippedFields(Collection<String> paths) {
            if (paths != null) {
                for (String path : paths) {
                    if (path != null) {
                        this.skippedFields.add(path);
                    }
                }
            }
            return this;
        }

        public Builder contexts(String... names) {
            this.contexts = names == null || names.length == 0 ? List.of() : List.copyOf(Arrays.asList(names));
            return this;
        }

        public Builder contexts(Collection<String> names) {
            this.contexts = names == null || names.isEmpty() ? List.of() : List.copyOf(names);
            return this;
        }

        public ValidateOptions build() {
            return new ValidateOptions(
                    failFast,
                    includeShadow,
                    now,
                    fieldMask,
                    skippedFields.isEmpty() ? List.of() : List.copyOf(skippedFields),
                    contexts);
        }
    }
}
