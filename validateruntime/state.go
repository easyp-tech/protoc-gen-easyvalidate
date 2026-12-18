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
	st := State{Cfg: cfg}
	if cfg.HasNow {
		st.nowCached = cfg.Now
		st.nowLoaded = true
	}

	return st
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

// SetTopIndex updates the subscript on the topmost path element to an index in-place (0 allocs).
func (s *State) SetTopIndex(idx uint64) {
	elem := s.topPtr()
	elem.Subscript = SubscriptIndex
	elem.Index = idx
}

// SetTopStringKey updates the subscript on the topmost path element to a string key in-place.
func (s *State) SetTopStringKey(key string) {
	elem := s.topPtr()
	elem.Subscript = SubscriptStringKey
	elem.StringKey = key
}

// SetTopIntKey updates the subscript on the topmost path element to an int64 key in-place.
func (s *State) SetTopIntKey(key int64) {
	elem := s.topPtr()
	elem.Subscript = SubscriptIntKey
	elem.IntKey = key
}

// SetTopUintKey updates the subscript on the topmost path element to a uint64 key in-place.
func (s *State) SetTopUintKey(key uint64) {
	elem := s.topPtr()
	elem.Subscript = SubscriptUintKey
	elem.UintKey = key
}

// SetTopBoolKey updates the subscript on the topmost path element to a bool key in-place.
func (s *State) SetTopBoolKey(key bool) {
	elem := s.topPtr()
	elem.Subscript = SubscriptBoolKey
	elem.BoolKey = key
}

// ClearTopSubscript clears any subscript on the topmost path element.
func (s *State) ClearTopSubscript() {
	elem := s.topPtr()
	elem.Subscript = SubscriptNone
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
	var fieldPath []FieldPathElement
	if s.pathLen > 0 {
		fieldPath = make([]FieldPathElement, s.pathLen)
		inlineCount := min(s.pathLen, len(s.pathBuf))
		copy(fieldPath, s.pathBuf[:inlineCount])
		if s.pathLen > len(s.pathBuf) {
			copy(fieldPath[len(s.pathBuf):], s.pathOverflow)
		}
	}
	s.err.Violations = append(s.err.Violations, &Violation{
		FieldPath: fieldPath,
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
	if s.matchesConfiguredSkip(fieldName) || s.matchesScopedSkip(fieldName) {
		return true
	}

	return len(s.Cfg.FieldMask) > 0 && !s.matchesAnyFieldMask(fieldName)
}

// PushSkips pushes a static slice of relative field paths to skip while validating
// inside the current nested field scope (0 heap allocations for depth <= 4).
func (s *State) PushSkips(fields []string) {
	if len(fields) == 0 {
		return
	}
	scope := skipScope{depth: s.pathLen, fields: fields}
	if s.skipLen < len(s.skipBuf) {
		s.skipBuf[s.skipLen] = scope
	} else {
		s.skipOverflow = append(s.skipOverflow, scope)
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

func (s *State) topPtr() *FieldPathElement {
	if s.pathLen <= len(s.pathBuf) {
		return &s.pathBuf[s.pathLen-1]
	}

	return &s.pathOverflow[s.pathLen-len(s.pathBuf)-1]
}

func (s *State) matchesConfiguredSkip(fieldName string) bool {
	for _, skip := range s.Cfg.SkippedFields {
		if s.pathMatchesRelative(0, fieldName, skip) {
			return true
		}
	}

	return false
}

func (s *State) matchesScopedSkip(fieldName string) bool {
	for idx := range s.skipLen {
		scope := s.skipScopeAt(idx)
		if s.pathLen < scope.depth {
			continue
		}
		for _, skip := range scope.fields {
			if s.pathMatchesRelative(scope.depth, fieldName, skip) {
				return true
			}
		}
	}

	return false
}

func (s *State) matchesAnyFieldMask(fieldName string) bool {
	for _, mask := range s.Cfg.FieldMask {
		if s.pathIntersectsMask(fieldName, mask) {
			return true
		}
	}

	return false
}

// pathMatchesRelative reports whether path[startDepth..pathLen-1].fieldName equals target
// or is a descendant of target (0 allocs).
func (s *State) pathMatchesRelative(startDepth int, fieldName, target string) bool {
	rem := target
	for idx := startDepth; idx < s.pathLen; idx++ {
		seg := s.pathElemAt(idx).FieldName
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
	for idx := range s.pathLen {
		seg := s.pathElemAt(idx).FieldName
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

func (s *State) pathElemAt(idx int) FieldPathElement {
	if idx < len(s.pathBuf) {
		return s.pathBuf[idx]
	}

	return s.pathOverflow[idx-len(s.pathBuf)]
}

func (s *State) skipScopeAt(idx int) skipScope {
	if idx < len(s.skipBuf) {
		return s.skipBuf[idx]
	}

	return s.skipOverflow[idx-len(s.skipBuf)]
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
		for idx, item := range known {
			if item == name {
				mask |= 1 << uint(idx)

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
