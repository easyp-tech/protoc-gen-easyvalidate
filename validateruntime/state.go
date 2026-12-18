package validateruntime

import (
	"strings"
	"time"
)

type skipScope struct {
	depth  int
	fields []string
}

// State is a stack-allocated validation cursor shared across nested message
// calls so valid messages incur 0 heap allocations.
type State struct {
	Cfg          Config
	nowCached    time.Time
	nowLoaded    bool
	pathBuf      [8]FieldPathElement
	pathLen      int
	pathOverflow []FieldPathElement
	skipBuf      [4]skipScope
	skipLen      int
	skipOverflow []skipScope
	err          *ValidationError
	runtimeErr   *RuntimeError
}

// NewState constructs a stack-friendly validation State for cfg.
func NewState(cfg Config) State {
	s := State{Cfg: cfg}
	if cfg.HasNow {
		s.nowCached = cfg.Now
		s.nowLoaded = true
	}
	return s
}

// Now returns a consistent timestamp for the duration of one validation call.
func (s *State) Now() time.Time {
	if !s.nowLoaded {
		s.nowCached = time.Now()
		s.nowLoaded = true
	}
	return s.nowCached
}

// PushField appends a field segment onto the inline stack path buffer without allocating
// for nesting depth <= 8.
func (s *State) PushField(elem FieldPathElement) {
	if s.pathLen < len(s.pathBuf) {
		s.pathBuf[s.pathLen] = elem
	} else {
		s.pathOverflow = append(s.pathOverflow, elem)
	}
	s.pathLen++
}

// SetTopSubscript updates the subscript on the topmost path element in-place (0 allocs).
func (s *State) SetTopIndex(idx uint64) {
	p := s.topPtr()
	p.Subscript = SubscriptIndex
	p.Index = idx
}

func (s *State) SetTopStringKey(k string) {
	p := s.topPtr()
	p.Subscript = SubscriptStringKey
	p.StringKey = k
}

func (s *State) SetTopIntKey(k int64) {
	p := s.topPtr()
	p.Subscript = SubscriptIntKey
	p.IntKey = k
}

func (s *State) SetTopUintKey(k uint64) {
	p := s.topPtr()
	p.Subscript = SubscriptUintKey
	p.UintKey = k
}

func (s *State) SetTopBoolKey(k bool) {
	p := s.topPtr()
	p.Subscript = SubscriptBoolKey
	p.BoolKey = k
}

func (s *State) ClearTopSubscript() {
	p := s.topPtr()
	p.Subscript = SubscriptNone
}

func (s *State) topPtr() *FieldPathElement {
	if s.pathLen <= len(s.pathBuf) {
		return &s.pathBuf[s.pathLen-1]
	}
	return &s.pathOverflow[s.pathLen-len(s.pathBuf)-1]
}

// PopField pops the topmost field path segment.
func (s *State) PopField() {
	if s.pathLen == 0 {
		return
	}
	s.pathLen--
	if s.pathLen >= len(s.pathBuf) {
		s.pathOverflow = s.pathOverflow[:s.pathLen-len(s.pathBuf)]
	}
}

// Stop reports whether FailFast has already recorded a violation or a runtime error occurred.
func (s *State) Stop() bool {
	return s.runtimeErr != nil || (s.Cfg.FailFast && s.err != nil && len(s.err.Violations) > 0)
}

// SetRuntimeError records a runtime evaluation error and halts validation.
func (s *State) SetRuntimeError(msg string) bool {
	if s.runtimeErr == nil {
		s.runtimeErr = &RuntimeError{Message: msg}
	}
	return true
}

// AddViolation records a violation (allocating a FieldPath snapshot only on failure)
// and returns true if FailFast demands an immediate return.
func (s *State) AddViolation(ruleID, rulePath, code, message string, forKey, shadow bool) bool {
	if s.err == nil {
		s.err = &ValidationError{}
	}
	var fp []FieldPathElement
	if s.pathLen > 0 {
		fp = make([]FieldPathElement, s.pathLen)
		n := min(s.pathLen, len(s.pathBuf))
		copy(fp, s.pathBuf[:n])
		if s.pathLen > len(s.pathBuf) {
			copy(fp[len(s.pathBuf):], s.pathOverflow)
		}
	}
	s.err.Violations = append(s.err.Violations, &Violation{
		FieldPath: fp,
		RulePath:  rulePath,
		RuleID:    ruleID,
		Code:      code,
		Message:   message,
		ForKey:    forKey,
		Shadow:    shadow,
	})
	return s.Cfg.FailFast
}

// Err returns nil if no violations or runtime errors were recorded.
func (s *State) Err() error {
	if s.runtimeErr != nil {
		return s.runtimeErr
	}
	if s.err == nil || len(s.err.Violations) == 0 {
		return nil
	}
	return s.err
}

// ShouldSkipField checks FieldMask, SkippedFields, and scoped static skips against
// the current path + fieldName without allocating strings on the hot path.
func (s *State) ShouldSkipField(fieldName string) bool {
	if len(s.Cfg.SkippedFields) > 0 {
		for _, skip := range s.Cfg.SkippedFields {
			if s.pathMatchesRelative(0, fieldName, skip) {
				return true
			}
		}
	}
	if s.skipLen > 0 {
		for i := 0; i < s.skipLen; i++ {
			sc := s.skipScopeAt(i)
			if s.pathLen < sc.depth {
				continue
			}
			for _, skip := range sc.fields {
				if s.pathMatchesRelative(sc.depth, fieldName, skip) {
					return true
				}
			}
		}
	}
	if len(s.Cfg.FieldMask) > 0 {
		for _, mask := range s.Cfg.FieldMask {
			if s.pathIntersectsMask(fieldName, mask) {
				return false
			}
		}
		return true
	}
	return false
}

// pathMatchesRelative reports whether path[startDepth..pathLen-1].fieldName equals target
// or is a descendant of target (0 allocs).
func (s *State) pathMatchesRelative(startDepth int, fieldName, target string) bool {
	rem := target
	for i := startDepth; i < s.pathLen; i++ {
		seg := s.pathElemAt(i).FieldName
		if !strings.HasPrefix(rem, seg) {
			return false
		}
		rem = rem[len(seg):]
		if rem == "" {
			return true
		}
		if rem[0] != '.' {
			return false
		}
		rem = rem[1:]
	}
	return rem == fieldName
}

// pathIntersectsMask reports whether currentPath.fieldName equals mask, is an ancestor of mask,
// or is a descendant of mask (standard FieldMask semantics).
func (s *State) pathIntersectsMask(fieldName, mask string) bool {
	rem := mask
	for i := 0; i < s.pathLen; i++ {
		seg := s.pathElemAt(i).FieldName
		if !strings.HasPrefix(rem, seg) {
			return false
		}
		rem = rem[len(seg):]
		if rem == "" {
			return true // mask covers an ancestor -> this field is included
		}
		if rem[0] != '.' {
			return false
		}
		rem = rem[1:]
	}
	if !strings.HasPrefix(rem, fieldName) {
		return false
	}
	rem = rem[len(fieldName):]
	return rem == "" || rem[0] == '.'
}

func (s *State) pathElemAt(i int) FieldPathElement {
	if i < len(s.pathBuf) {
		return s.pathBuf[i]
	}
	return s.pathOverflow[i-len(s.pathBuf)]
}

// ResolveContextMask maps caller's active contexts (or message defaults if empty)
// onto a 64-bit bitmask corresponding to the message's sorted ContextNames.
func ResolveContextMask(active, defaults, known []string) uint64 {
	src := active
	if len(src) == 0 {
		src = defaults
	}
	if len(src) == 0 || len(known) == 0 {
		return 0
	}
	var mask uint64
	for _, name := range src {
		for i, k := range known {
			if k == name {
				mask |= 1 << uint(i)
				break
			}
		}
	}
	return mask
}

// ContextAllows evaluates include/skip context bitmasks in 2 CPU instructions (0 allocs).
func ContextAllows(activeMask, requiredMask, skipMask uint64) bool {
	if skipMask != 0 && (activeMask&skipMask) != 0 {
		return false
	}
	if requiredMask != 0 && (activeMask&requiredMask) == 0 {
		return false
	}
	return true
}

// PushSkips pushes a static slice of relative field paths to skip while validating
// inside the current nested field scope (0 heap allocations for depth <= 4).
func (s *State) PushSkips(fields []string) {
	if len(fields) == 0 {
		return
	}
	sc := skipScope{depth: s.pathLen, fields: fields}
	if s.skipLen < len(s.skipBuf) {
		s.skipBuf[s.skipLen] = sc
	} else {
		s.skipOverflow = append(s.skipOverflow, sc)
	}
	s.skipLen++
}

// PopSkips pops the most recently pushed static skip scope.
func (s *State) PopSkips() {
	if s.skipLen == 0 {
		return
	}
	s.skipLen--
	if s.skipLen >= len(s.skipBuf) {
		s.skipOverflow = s.skipOverflow[:s.skipLen-len(s.skipBuf)]
	}
}

func (s *State) skipScopeAt(i int) skipScope {
	if i < len(s.skipBuf) {
		return s.skipBuf[i]
	}
	return s.skipOverflow[i-len(s.skipBuf)]
}
