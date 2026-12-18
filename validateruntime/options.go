package validateruntime

import (
	"time"

	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// Config holds runtime validation flags on the stack so hot-path Validate()
// executes with 0 heap allocations on valid messages.
type Config struct {
	FailFast      bool
	IncludeShadow bool
	HasNow        bool
	Now           time.Time
	FieldMask     []string
	SkippedFields []string
	Contexts      []string
}

// Option mutates a stack-allocated Config passed to ValidateWithOptions.
type Option func(*Config)

// DefaultFailFastConfig returns the default config used by Validate().
func DefaultFailFastConfig() Config {
	return Config{FailFast: true}
}

// DefaultAllConfig returns the default config used by ValidateAll().
func DefaultAllConfig() Config {
	return Config{FailFast: false}
}

// BuildConfig applies zero or more Options to a fail-fast Config.
func BuildConfig(opts ...Option) Config {
	cfg := DefaultFailFastConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	return cfg
}

// WithFailFast controls whether validation stops after the first violation.
func WithFailFast(v bool) Option {
	return func(c *Config) { c.FailFast = v }
}

// WithFieldMask restricts validation to the listed dot-separated field paths (and their descendants).
func WithFieldMask(paths ...string) Option {
	return func(c *Config) { c.FieldMask = paths }
}

// WithProtoFieldMask restricts validation to paths inside a google.protobuf.FieldMask.
func WithProtoFieldMask(mask *fieldmaskpb.FieldMask) Option {
	return func(c *Config) {
		if mask != nil {
			c.FieldMask = mask.GetPaths()
		}
	}
}

// WithSkippedFields skips validation for the listed dot-separated field paths.
func WithSkippedFields(paths ...string) Option {
	return func(c *Config) { c.SkippedFields = append(c.SkippedFields, paths...) }
}

// WithContexts activates contextual rules tagged with any of the listed names (e.g. "create", "patch").
func WithContexts(names ...string) Option {
	return func(c *Config) { c.Contexts = names }
}

// WithShadowRules enables evaluation of rules marked shadow=true.
func WithShadowRules(v bool) Option {
	return func(c *Config) { c.IncludeShadow = v }
}

// WithNow pins the clock used by timestamp lt_now / gt_now / within and CEL now.
func WithNow(t time.Time) Option {
	return func(c *Config) {
		c.HasNow = true
		c.Now = t
	}
}
