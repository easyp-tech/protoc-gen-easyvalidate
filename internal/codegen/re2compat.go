package codegen

import (
	"errors"
	"fmt"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// RegexDialect identifies the target regex engine syntax and semantics.
type RegexDialect uint8

const (
	// DialectRE2 targets native RE2 / linear-time NFA engines (Go, Rust regex, C++ RE2).
	DialectRE2 RegexDialect = iota
	// DialectPython targets Python's standard library re module (Python 3.10+).
	DialectPython
	// DialectECMA targets ECMAScript and Dart RegExp in Unicode ("u") mode.
	DialectECMA
	// DialectJava targets java.util.regex.Pattern (Java and Kotlin).
	DialectJava
	// DialectICU targets ICU / NSRegularExpression (Swift).
	DialectICU
	// DialectDotNet targets .NET 8 System.Text.RegularExpressions.Regex.
	DialectDotNet
)

// String returns the canonical name of the regex dialect.
func (d RegexDialect) String() string {
	switch d {
	case DialectRE2:
		return "re2"
	case DialectPython:
		return "python"
	case DialectECMA:
		return "ecma"
	case DialectJava:
		return "java"
	case DialectICU:
		return "icu"
	case DialectDotNet:
		return "dotnet"
	default:
		return "unknown"
	}
}

var (
	// ErrInvalidRE2 indicates a pattern failed RE2 syntax validation.
	ErrInvalidRE2 = errors.New("invalid RE2 regular expression")
	// ErrUnsupportedRegexDialect indicates an unknown RegexDialect value.
	ErrUnsupportedRegexDialect = errors.New("unsupported regex dialect")
)

const (
	maxASCIIByte   = 0x7f
	maxLatin1Rune  = 0xff
	maxBMPRune     = 0xffff
	minPrintable   = 0x20
	lineSepRune    = 0x2028
	paraSepRune    = 0x2029
	hexBase        = 16
	octalBase      = 8
	hexByteDigits  = 2
	maxOctalDigits = 3
	escapeLen      = 2
	pairLen        = 2
	minSurrHigh    = 0xd800
	minSurrLow     = 0xdc00
	maxSurrLow     = 0xdfff
)

// TranslatedRegex holds an RE2 pattern lowered into a target regex dialect along
// with any outer flags that must be passed to the target regex constructor.
type TranslatedRegex struct {
	Pattern    string
	Flags      string
	IgnoreCase bool
	DotAll     bool
	Multiline  bool
}

// DialectForLang maps a target language name (or alias) to its target RegexDialect.
func DialectForLang(lang string) (RegexDialect, error) {
	canonical, err := NormalizeLang(lang)
	if err != nil {
		return DialectRE2, err
	}
	dialectByLang := map[string]RegexDialect{
		LangGo:         DialectRE2,
		LangRust:       DialectRE2,
		LangCPP:        DialectRE2,
		LangPython:     DialectPython,
		LangTypeScript: DialectECMA,
		LangDart:       DialectECMA,
		LangJava:       DialectJava,
		LangKotlin:     DialectJava,
		LangSwift:      DialectICU,
		LangCSharp:     DialectDotNet,
	}

	return dialectByLang[canonical], nil
}

// TranslateRE2 validates pattern as RE2 and transpiles RE2-specific constructs
// (\A/\z anchors, inline flags, POSIX classes, Unicode properties, escapes)
// into the target RegexDialect.
func TranslateRE2(pattern string, dialect RegexDialect) (TranslatedRegex, error) {
	err := validateDialect(dialect)
	if err != nil {
		return TranslatedRegex{}, err
	}
	_, err = syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return TranslatedRegex{}, fmt.Errorf("%w: %w", ErrInvalidRE2, err)
	}
	if dialect == DialectRE2 {
		return TranslatedRegex{Pattern: pattern}, nil
	}

	info := analyzeRE2Pattern(pattern)
	outer := chooseOuterFlags(info, dialect)

	startPos := 0
	initCur := re2Flags{}
	if info.leadingEnd > 0 && canStripLeadingFlags(info, outer) {
		startPos = info.leadingEnd
		initCur = info.leadingFlags
	}

	trans := &re2Translator{
		dialect:  dialect,
		outer:    outer,
		cur:      initCur,
		emittedI: outer.ignoreCase,
		src:      pattern,
		pos:      startPos,
	}
	trans.translateGroupBody(false)

	return TranslatedRegex{
		Pattern:    trans.out.String(),
		Flags:      buildFlagsString(dialect, outer),
		IgnoreCase: outer.ignoreCase,
		DotAll:     outer.dotAll,
		Multiline:  outer.multiline,
	}, nil
}

// EscapeRegexLiteral escapes a translated pattern for safe embedding in a target
// regex literal (for example JS/TS /pattern/flags literals where "/" and raw line
// terminators must be escaped and empty patterns must become "(?:)").
func EscapeRegexLiteral(pattern string, dialect RegexDialect) string {
	if dialect == DialectECMA && pattern == "" {
		return "(?:)"
	}

	var out strings.Builder
	out.Grow(len(pattern))
	escaped := false
	for _, rn := range pattern {
		if escaped {
			out.WriteRune(rn)
			escaped = false

			continue
		}
		if rn == '\\' {
			out.WriteRune(rn)
			escaped = true

			continue
		}
		writeEscapedRegexLiteralRune(&out, rn, dialect)
	}

	return out.String()
}

func writeEscapedRegexLiteralRune(out *strings.Builder, rn rune, dialect RegexDialect) {
	switch rn {
	case '/':
		if dialect == DialectECMA {
			out.WriteString(`\/`)
		} else {
			out.WriteRune(rn)
		}
	case '\n':
		out.WriteString(`\n`)
	case '\r':
		out.WriteString(`\r`)
	case lineSepRune:
		out.WriteString(`\u2028`)
	case paraSepRune:
		out.WriteString(`\u2029`)
	default:
		out.WriteRune(rn)
	}
}

func validateDialect(dialect RegexDialect) error {
	switch dialect {
	case DialectRE2, DialectPython, DialectECMA, DialectJava, DialectICU, DialectDotNet:
		return nil
	default:
		return fmt.Errorf("%w: %d", ErrUnsupportedRegexDialect, dialect)
	}
}

type re2Flags struct {
	ignoreCase bool
	dotAll     bool
	multiline  bool
	ungreedy   bool
}

type patternAnalysis struct {
	leadingFlags re2Flags
	leadingEnd   int
	togglesI     bool
	togglesS     bool
	togglesM     bool
	hasAbsAnchor bool
}

func analyzeRE2Pattern(pattern string) patternAnalysis {
	var info patternAnalysis

	// Peel any leading bare flag directives like (?i), (?is), (?m)(?U).
	pos := 0
	cur := re2Flags{}
	for pos < len(pattern) {
		nextFlags, nextPos, ok := parseBareFlagDirective(pattern, pos, cur)
		if !ok {
			break
		}
		cur = nextFlags
		pos = nextPos
	}
	info.leadingFlags = cur
	info.leadingEnd = pos

	scanBodyForAnalysis(pattern, pos, &info)

	return info
}

func scanBodyForAnalysis(pattern string, start int, info *patternAnalysis) {
	pos := start
	for pos < len(pattern) {
		switch pattern[pos] {
		case '\\':
			pos = scanAnalysisEscape(pattern, pos, info)
		case '[':
			pos = scanCharClassEnd(pattern, pos)
		case '(':
			pos = scanAnalysisGroupOpen(pattern, pos, info)
		default:
			pos++
		}
	}
}

func scanAnalysisEscape(pattern string, pos int, info *patternAnalysis) int {
	if pos+1 >= len(pattern) {
		return pos + 1
	}
	switch pattern[pos+1] {
	case 'A', 'z':
		info.hasAbsAnchor = true

		return pos + escapeLen
	case 'Q':
		endIdx := strings.Index(pattern[pos+escapeLen:], `\E`)
		if endIdx < 0 {
			return len(pattern)
		}

		return pos + escapeLen + endIdx + escapeLen
	default:
		return pos + escapeLen
	}
}

func scanAnalysisGroupOpen(pattern string, pos int, info *patternAnalysis) int {
	if pos+1 >= len(pattern) || pattern[pos+1] != '?' {
		return pos + 1
	}
	spec, nextPos, kind := parseGroupFlagHeader(pattern, pos)
	if kind == groupFlagNone {
		return pos + escapeLen
	}
	recordFlagToggles(spec, info)

	return nextPos
}

func recordFlagToggles(spec string, info *patternAnalysis) {
	for i := range len(spec) {
		switch spec[i] {
		case 'i':
			info.togglesI = true
		case 's':
			info.togglesS = true
		case 'm':
			info.togglesM = true
		}
	}
}

func chooseOuterFlags(info patternAnalysis, dialect RegexDialect) re2Flags {
	outer := re2Flags{}
	if info.leadingFlags.ignoreCase && !info.togglesI {
		outer.ignoreCase = true
	}
	if info.leadingFlags.dotAll && !info.togglesS {
		outer.dotAll = true
	}
	if info.leadingFlags.multiline && !info.togglesM {
		// ECMA has no \A/\z anchors, so keep outer multiline off when \A or \z is present.
		if dialect != DialectECMA || !info.hasAbsAnchor {
			outer.multiline = true
		}
	}

	return outer
}

func canStripLeadingFlags(info patternAnalysis, outer re2Flags) bool {
	if info.leadingFlags.ignoreCase && !outer.ignoreCase {
		return false
	}
	if info.leadingFlags.dotAll && !outer.dotAll {
		return false
	}
	if info.leadingFlags.multiline && !outer.multiline {
		return false
	}

	return true
}

func buildFlagsString(dialect RegexDialect, outer re2Flags) string {
	var flags strings.Builder
	if outer.ignoreCase {
		flags.WriteByte('i')
	}
	if outer.multiline {
		flags.WriteByte('m')
	}
	if outer.dotAll {
		flags.WriteByte('s')
	}
	if dialect == DialectECMA {
		flags.WriteByte('u')
	}

	return flags.String()
}

type groupFlagKind uint8

const (
	groupFlagNone   groupFlagKind = iota
	groupFlagBare                 // (?ims)
	groupFlagScoped               // (?ims:...)
)

// parseGroupFlagHeader parses (?flags) or (?flags: starting at pos where pattern[pos] == '('.
func parseGroupFlagHeader(pattern string, pos int) (string, int, groupFlagKind) {
	if pos+escapeLen >= len(pattern) || pattern[pos] != '(' || pattern[pos+1] != '?' {
		return "", pos, groupFlagNone
	}
	idx := pos + escapeLen
	for idx < len(pattern) {
		ch := pattern[idx]
		if ch == ')' {
			if idx == pos+escapeLen {
				return "", pos, groupFlagNone
			}

			return pattern[pos+escapeLen : idx], idx + 1, groupFlagBare
		}
		if ch == ':' {
			return pattern[pos+escapeLen : idx], idx + 1, groupFlagScoped
		}
		if !isRE2FlagChar(ch) {
			return "", pos, groupFlagNone
		}
		idx++
	}

	return "", pos, groupFlagNone
}

func parseBareFlagDirective(pattern string, pos int, cur re2Flags) (re2Flags, int, bool) {
	spec, nextPos, kind := parseGroupFlagHeader(pattern, pos)
	if kind != groupFlagBare {
		return cur, pos, false
	}

	return applyFlagSpec(cur, spec), nextPos, true
}

func isRE2FlagChar(ch byte) bool {
	return ch == 'i' || ch == 'm' || ch == 's' || ch == 'U' || ch == '-'
}

func applyFlagSpec(base re2Flags, spec string) re2Flags {
	out := base
	enable := true
	for i := range len(spec) {
		switch spec[i] {
		case '-':
			enable = false
		case 'i':
			out.ignoreCase = enable
		case 'm':
			out.multiline = enable
		case 's':
			out.dotAll = enable
		case 'U':
			out.ungreedy = enable
		}
	}

	return out
}

type re2Translator struct {
	dialect  RegexDialect
	outer    re2Flags
	cur      re2Flags
	emittedI bool
	src      string
	pos      int
	out      strings.Builder
}

func (t *re2Translator) translateGroupBody(stopAtParen bool) {
	savedCur := t.cur
	savedEmittedI := t.emittedI
	openFlagGroup := false

	defer func() {
		if openFlagGroup {
			t.out.WriteByte(')')
		}
		t.cur = savedCur
		t.emittedI = savedEmittedI
	}()

	for t.pos < len(t.src) {
		ch := t.src[t.pos]
		if stopAtParen && ch == ')' {
			t.pos++

			return
		}
		if ch == '|' {
			openFlagGroup = t.handleAlternation(openFlagGroup, savedEmittedI)

			continue
		}
		openFlagGroup = t.translateNextToken(openFlagGroup, savedEmittedI)
	}
}

func (t *re2Translator) handleAlternation(openFlagGroup, savedEmittedI bool) bool {
	if openFlagGroup {
		t.out.WriteByte(')')
		openFlagGroup = false
		t.emittedI = savedEmittedI
	}
	t.out.WriteByte('|')
	t.pos++
	if t.dialect != DialectECMA && t.cur.ignoreCase != t.emittedI {
		t.writeIgnoreCaseGroupOpen(t.cur.ignoreCase)
		t.emittedI = t.cur.ignoreCase
		openFlagGroup = true
	}

	return openFlagGroup
}

func (t *re2Translator) translateNextToken(openFlagGroup, savedEmittedI bool) bool {
	ch := t.src[t.pos]
	switch ch {
	case '(':
		return t.translateParen(openFlagGroup, savedEmittedI)
	case '[':
		t.translateCharClass()
		t.translateTrailingQuantifier()
	case '\\':
		t.translateEscape()
		t.translateTrailingQuantifier()
	case '^':
		t.pos++
		t.emitCaretAnchor()
	case '$':
		t.pos++
		t.emitDollarAnchor()
	case '.':
		t.pos++
		t.emitDot()
		t.translateTrailingQuantifier()
	default:
		t.translatePlainRune()
		t.translateTrailingQuantifier()
	}

	return openFlagGroup
}

func (t *re2Translator) translateParen(openFlagGroup, savedEmittedI bool) bool {
	if t.pos+1 < len(t.src) && t.src[t.pos+1] == '?' {
		return t.translateSpecialGroup(openFlagGroup, savedEmittedI)
	}
	t.out.WriteByte('(')
	t.pos++
	t.translateGroupBody(true)
	t.out.WriteByte(')')
	t.translateTrailingQuantifier()

	return openFlagGroup
}

func (t *re2Translator) translateSpecialGroup(openFlagGroup, savedEmittedI bool) bool {
	if strings.HasPrefix(t.src[t.pos:], "(?P<") {
		t.translateNamedCapture()

		return openFlagGroup
	}
	spec, nextPos, kind := parseGroupFlagHeader(t.src, t.pos)
	switch kind {
	case groupFlagBare:
		t.pos = nextPos

		return t.applyBareFlags(spec, openFlagGroup, savedEmittedI)
	case groupFlagScoped:
		t.pos = nextPos
		t.translateScopedFlagGroup(spec)

		return openFlagGroup
	default:
		t.out.WriteByte('(')
		t.pos++
		t.translateGroupBody(true)
		t.out.WriteByte(')')
		t.translateTrailingQuantifier()

		return openFlagGroup
	}
}

func (t *re2Translator) translateNamedCapture() {
	nameStart := t.pos + len("(?P<")
	relEnd := strings.IndexByte(t.src[nameStart:], '>')
	if relEnd < 0 {
		t.out.WriteByte('(')
		t.pos++

		return
	}
	name := t.src[nameStart : nameStart+relEnd]
	t.pos = nameStart + relEnd + 1
	if t.dialect == DialectPython {
		t.out.WriteString("(?P<")
	} else {
		t.out.WriteString("(?<")
	}
	t.out.WriteString(name)
	t.out.WriteByte('>')
	t.translateGroupBody(true)
	t.out.WriteByte(')')
	t.translateTrailingQuantifier()
}

func (t *re2Translator) applyBareFlags(spec string, openFlagGroup, savedEmittedI bool) bool {
	t.cur = applyFlagSpec(t.cur, spec)
	if t.dialect == DialectECMA {
		return openFlagGroup
	}
	if openFlagGroup {
		t.out.WriteByte(')')
		openFlagGroup = false
		t.emittedI = savedEmittedI
	}
	if t.cur.ignoreCase != t.emittedI {
		t.writeIgnoreCaseGroupOpen(t.cur.ignoreCase)
		t.emittedI = t.cur.ignoreCase
		openFlagGroup = true
	}

	return openFlagGroup
}

func (t *re2Translator) translateScopedFlagGroup(spec string) {
	prevCur := t.cur
	prevEmittedI := t.emittedI
	t.cur = applyFlagSpec(t.cur, spec)

	if t.dialect != DialectECMA && t.cur.ignoreCase != prevEmittedI {
		t.writeIgnoreCaseGroupOpen(t.cur.ignoreCase)
		t.emittedI = t.cur.ignoreCase
	} else {
		t.out.WriteString("(?:")
	}
	t.translateGroupBody(true)
	t.out.WriteByte(')')

	t.cur = prevCur
	t.emittedI = prevEmittedI
	t.translateTrailingQuantifier()
}

func (t *re2Translator) writeIgnoreCaseGroupOpen(enable bool) {
	if enable {
		t.out.WriteString("(?i:")
	} else {
		t.out.WriteString("(?-i:")
	}
}

func (t *re2Translator) emitCaretAnchor() {
	if !t.cur.multiline {
		t.emitBeginText()

		return
	}
	if t.outer.multiline {
		t.out.WriteByte('^')

		return
	}
	t.out.WriteString(`(?:^|(?<=\n))`)
}

func (t *re2Translator) emitDollarAnchor() {
	if !t.cur.multiline {
		t.emitEndText()

		return
	}
	if t.outer.multiline {
		t.out.WriteByte('$')

		return
	}
	t.out.WriteString(`(?:$|(?=\n))`)
}

func (t *re2Translator) emitBeginText() {
	if t.dialect == DialectECMA {
		t.out.WriteByte('^')

		return
	}
	t.out.WriteString(`\A`)
}

func (t *re2Translator) emitEndText() {
	switch t.dialect {
	case DialectECMA:
		t.out.WriteByte('$')
	case DialectPython:
		t.out.WriteString(`\Z`)
	case DialectRE2, DialectJava, DialectICU, DialectDotNet:
		t.out.WriteString(`\z`)
	}
}

func (t *re2Translator) emitDot() {
	if t.cur.dotAll {
		if t.outer.dotAll {
			t.out.WriteByte('.')
		} else {
			t.out.WriteString(`[\s\S]`)
		}

		return
	}
	if !t.outer.dotAll && (t.dialect == DialectPython || t.dialect == DialectDotNet) {
		t.out.WriteByte('.')

		return
	}
	t.out.WriteString(`[^\n]`)
}

func (t *re2Translator) translateTrailingQuantifier() {
	if t.pos >= len(t.src) {
		return
	}
	switch t.src[t.pos] {
	case '*', '+', '?':
		t.out.WriteByte(t.src[t.pos])
		t.pos++
		t.emitQuantifierGreediness()
	case '{':
		endPos, ok := scanQuantifierBrace(t.src, t.pos)
		if !ok {
			return
		}
		t.out.WriteString(t.src[t.pos:endPos])
		t.pos = endPos
		t.emitQuantifierGreediness()
	}
}

func (t *re2Translator) emitQuantifierGreediness() {
	sourceLazy := t.pos < len(t.src) && t.src[t.pos] == '?'
	if sourceLazy {
		t.pos++
	}
	if sourceLazy != t.cur.ungreedy {
		t.out.WriteByte('?')
	}
}

func scanQuantifierBrace(src string, start int) (int, bool) {
	idx := start + 1
	digitStart := idx
	for idx < len(src) && isASCIIDigit(src[idx]) {
		idx++
	}
	if idx == digitStart {
		return start, false
	}
	if idx < len(src) && src[idx] == ',' {
		idx++
		for idx < len(src) && isASCIIDigit(src[idx]) {
			idx++
		}
	}
	if idx < len(src) && src[idx] == '}' {
		return idx + 1, true
	}

	return start, false
}

func isASCIIDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}

func (t *re2Translator) translatePlainRune() {
	r, size := utf8.DecodeRuneInString(t.src[t.pos:])
	t.pos += size
	t.emitLiteralRune(r)
}

func (t *re2Translator) emitLiteralRune(rn rune) {
	if t.dialect == DialectECMA && t.cur.ignoreCase && !t.outer.ignoreCase {
		folded := caseFoldRunes(rn)
		if len(folded) > 1 {
			t.out.WriteByte('[')
			for _, fr := range folded {
				writeClassRune(&t.out, fr, t.dialect)
			}
			t.out.WriteByte(']')

			return
		}
	}
	writeLiteralRune(&t.out, rn, t.dialect)
}

func (t *re2Translator) translateEscape() {
	t.pos++ // skip '\\'
	if t.pos >= len(t.src) {
		return
	}
	ch := t.src[t.pos]
	if t.translateAnchorOrShorthand(ch) {
		return
	}
	if ch == 'p' || ch == 'P' {
		t.translateUnicodeProperty(ch == 'P')

		return
	}
	if ch == 'Q' {
		t.translateQuotedLiteral()

		return
	}
	t.translateValueEscape()
}

func (t *re2Translator) translateAnchorOrShorthand(ch byte) bool {
	if t.translateAnchorEscape(ch) {
		return true
	}
	shorthandByByte := map[byte]string{
		'd': `[0-9]`,
		'D': `[^0-9]`,
		'w': `[0-9A-Za-z_]`,
		'W': `[^0-9A-Za-z_]`,
		's': `[\t\n\f\r ]`,
		'S': `[^\t\n\f\r ]`,
	}
	expanded, ok := shorthandByByte[ch]
	if !ok {
		return false
	}
	t.pos++
	t.out.WriteString(expanded)

	return true
}

func (t *re2Translator) translateAnchorEscape(ch byte) bool {
	switch ch {
	case 'A':
		t.pos++
		t.emitBeginText()
	case 'z':
		t.pos++
		t.emitEndText()
	case 'b', 'B':
		t.pos++
		t.out.WriteByte('\\')
		t.out.WriteByte(ch)
	default:
		return false
	}

	return true
}

func (t *re2Translator) translateQuotedLiteral() {
	t.pos++ // skip 'Q'
	endIdx := strings.Index(t.src[t.pos:], `\E`)
	var raw string
	if endIdx < 0 {
		raw = t.src[t.pos:]
		t.pos = len(t.src)
	} else {
		raw = t.src[t.pos : t.pos+endIdx]
		t.pos += endIdx + escapeLen
	}
	for _, r := range raw {
		t.emitLiteralRune(r)
	}
}

func (t *re2Translator) translateValueEscape() {
	r, nextPos := parseEscapeRune(t.src, t.pos)
	t.pos = nextPos
	t.emitLiteralRune(r)
}

// parseEscapeRune decodes the escape body immediately after '\'.
func parseEscapeRune(src string, pos int) (rune, int) {
	ch := src[pos]
	ctrlByByte := map[byte]rune{
		'a': '\a',
		'f': '\f',
		'n': '\n',
		'r': '\r',
		't': '\t',
		'v': '\v',
	}
	if rn, ok := ctrlByByte[ch]; ok {
		return rn, pos + 1
	}
	if ch == 'x' {
		return parseHexEscape(src, pos+1)
	}
	if ch >= '0' && ch <= '7' {
		return parseOctalEscape(src, pos)
	}
	rn, size := utf8.DecodeRuneInString(src[pos:])

	return rn, pos + size
}

func parseHexEscape(src string, pos int) (rune, int) {
	if pos < len(src) && src[pos] == '{' {
		if rn, nextPos, ok := parseBracedHex(src, pos); ok {
			return rn, nextPos
		}
	}
	if pos+hexByteDigits <= len(src) {
		val, err := strconv.ParseInt(src[pos:pos+hexByteDigits], hexBase, 32)
		if err == nil && val >= 0 && val <= unicode.MaxRune {
			return rune(val), pos + hexByteDigits
		}
	}

	return 'x', pos
}

func parseBracedHex(src string, pos int) (rune, int, bool) {
	endIdx := strings.IndexByte(src[pos+1:], '}')
	if endIdx < 0 {
		return 0, pos, false
	}
	val, err := strconv.ParseInt(src[pos+1:pos+1+endIdx], hexBase, 32)
	if err != nil || val < 0 || val > unicode.MaxRune {
		return 0, pos, false
	}

	return rune(val), pos + 1 + endIdx + 1, true
}

func parseOctalEscape(src string, pos int) (rune, int) {
	end := pos
	for end < len(src) && end-pos < maxOctalDigits && src[end] >= '0' && src[end] <= '7' {
		end++
	}
	val, err := strconv.ParseInt(src[pos:end], octalBase, 32)
	if err != nil || val < 0 || val > unicode.MaxRune {
		return rune(src[pos]), pos + 1
	}

	return rune(val), end
}

func (t *re2Translator) translateUnicodeProperty(negated bool) {
	t.pos++ // skip 'p' or 'P'
	name, innerNeg, nextPos := parseUnicodePropSpec(t.src, t.pos)
	t.pos = nextPos
	effectiveNeg := negated != innerNeg

	needsECMAFold := t.dialect == DialectECMA && t.cur.ignoreCase && !t.outer.ignoreCase
	if !needsECMAFold {
		if native, ok := formatNativeUnicodeProp(name, effectiveNeg, t.dialect); ok {
			t.out.WriteString(native)

			return
		}
	}

	// Expand via regexp/syntax into exact rune ranges for dialects that lack
	// native support (e.g. Python stdlib re, Unicode scripts in .NET, or ECMA
	// scoped case-folding where outer RegExp has no "i" flag).
	prefix := `\p{`
	if effectiveNeg {
		prefix = `\P{`
	}
	t.emitParsedRE2Class(prefix + name + "}")
}

func parseUnicodePropSpec(src string, pos int) (string, bool, int) {
	if pos < len(src) && src[pos] == '{' {
		endIdx := strings.IndexByte(src[pos+1:], '}')
		if endIdx >= 0 {
			raw := src[pos+1 : pos+1+endIdx]
			if strings.HasPrefix(raw, "^") {
				return raw[1:], true, pos + 1 + endIdx + 1
			}

			return raw, false, pos + 1 + endIdx + 1
		}
	}
	if pos < len(src) {
		return src[pos : pos+1], false, pos + 1
	}

	return "", false, pos
}

func formatNativeUnicodeProp(name string, negated bool, dialect RegexDialect) (string, bool) {
	if dialect == DialectPython {
		return "", false
	}
	prefix := `\p{`
	if negated {
		prefix = `\P{`
	}
	if _, isCat := unicode.Categories[name]; isCat {
		return prefix + name + "}", true
	}
	if _, isScript := unicode.Scripts[name]; isScript {
		switch dialect {
		case DialectECMA:
			return prefix + "Script=" + name + "}", true
		case DialectJava:
			return prefix + "Is" + name + "}", true
		case DialectICU:
			return prefix + name + "}", true
		case DialectRE2, DialectPython, DialectDotNet:
			return "", false
		}
	}

	return "", false
}

func (t *re2Translator) translateCharClass() {
	endPos := scanCharClassEnd(t.src, t.pos)
	classSrc := t.src[t.pos:endPos]
	t.pos = endPos

	needsECMAFold := t.dialect == DialectECMA && t.cur.ignoreCase && !t.outer.ignoreCase
	if t.dialect != DialectPython && !needsECMAFold && canPreserveUnicodePropsInClass(classSrc, t.dialect) {
		t.translateMixedCharClass(classSrc)

		return
	}

	t.emitParsedRE2Class(classSrc)
}

func (t *re2Translator) emitParsedRE2Class(classSrc string) {
	parseFlags := syntax.Perl
	if t.dialect == DialectECMA && t.cur.ignoreCase && !t.outer.ignoreCase {
		parseFlags |= syntax.FoldCase
	}
	ast, err := syntax.Parse(classSrc, parseFlags)
	if err != nil {
		t.out.WriteString(classSrc)

		return
	}
	t.emitClassAST(ast)
}

func (t *re2Translator) emitClassAST(ast *syntax.Regexp) {
	switch ast.Op {
	case syntax.OpCharClass:
		formatRuneClass(&t.out, ast.Rune, t.dialect)
	case syntax.OpLiteral:
		pairs := make([]rune, 0, len(ast.Rune)*pairLen)
		for _, rn := range ast.Rune {
			if ast.Flags&syntax.FoldCase != 0 {
				for _, fr := range caseFoldRunes(rn) {
					pairs = append(pairs, fr, fr)
				}
			} else {
				pairs = append(pairs, rn, rn)
			}
		}
		formatRuneClass(&t.out, pairs, t.dialect)
	case syntax.OpAnyChar:
		t.out.WriteString(`[\s\S]`)
	case syntax.OpAnyCharNotNL:
		t.out.WriteString(`[^\n]`)
	case syntax.OpNoMatch:
		t.out.WriteString(`[^\s\S]`)
	default:
		t.out.WriteString(ast.String())
	}
}

// scanCharClassEnd returns the index immediately after the closing ']' of a validated RE2 class.
func scanCharClassEnd(src string, start int) int {
	pos := start + 1
	if pos < len(src) && src[pos] == '^' {
		pos++
	}
	if pos < len(src) && src[pos] == ']' {
		pos++
	}
	for pos < len(src) {
		switch src[pos] {
		case '\\':
			pos += 2
		case '[':
			pos = skipNestedPOSIXClass(src, pos)
		case ']':
			return pos + 1
		default:
			pos++
		}
	}

	return len(src)
}

func skipNestedPOSIXClass(src string, pos int) int {
	if pos+1 < len(src) && src[pos+1] == ':' {
		relEnd := strings.Index(src[pos+escapeLen:], ":]")
		if relEnd >= 0 {
			return pos + escapeLen + relEnd + escapeLen
		}
	}

	return pos + 1
}

// canPreserveUnicodePropsInClass reports whether classSrc contains \p/\P escapes
// that are all natively representable in dialect without needing full expansion.
func canPreserveUnicodePropsInClass(classSrc string, dialect RegexDialect) bool {
	if !strings.Contains(classSrc, `\p`) && !strings.Contains(classSrc, `\P`) {
		return false
	}
	if containsNegatedClassShorthand(classSrc) {
		return false
	}

	return allClassUnicodePropsNative(classSrc, dialect)
}

func containsNegatedClassShorthand(classSrc string) bool {
	return strings.Contains(classSrc, "[:^") || strings.Contains(classSrc, `\D`) ||
		strings.Contains(classSrc, `\W`) || strings.Contains(classSrc, `\S`)
}

func allClassUnicodePropsNative(classSrc string, dialect RegexDialect) bool {
	idx := 1
	limit := len(classSrc) - 1
	for idx < limit {
		if classSrc[idx] != '\\' {
			idx++

			continue
		}
		if idx+1 >= limit {
			break
		}
		next := classSrc[idx+1]
		if next == 'p' || next == 'P' {
			name, neg, nextPos := parseUnicodePropSpec(classSrc, idx+escapeLen)
			if _, ok := formatNativeUnicodeProp(name, (next == 'P') != neg, dialect); !ok {
				return false
			}
			idx = nextPos

			continue
		}
		idx += escapeLen
	}

	return true
}

// translateMixedCharClass rewrites a character class containing native \p/\P properties.
func (t *re2Translator) translateMixedCharClass(classSrc string) {
	t.out.WriteByte('[')
	idx := 1
	end := len(classSrc) - 1
	if idx < end && classSrc[idx] == '^' {
		t.out.WriteByte('^')
		idx++
	}
	contentStart := idx
	for idx < end {
		idx = t.translateMixedClassItem(classSrc, idx, contentStart, end)
	}
	t.out.WriteByte(']')
}

func (t *re2Translator) translateMixedClassItem(classSrc string, idx, contentStart, end int) int {
	if classSrc[idx] == '[' && idx+1 < end && classSrc[idx+1] == ':' {
		relEnd := strings.Index(classSrc[idx+escapeLen:end], ":]")
		if relEnd >= 0 {
			nextIdx := idx + escapeLen + relEnd + escapeLen
			writePOSIXRanges(&t.out, classSrc[idx:nextIdx], t.dialect)

			return nextIdx
		}
	}
	if classSrc[idx] == '\\' && idx+1 < end {
		return t.translateMixedClassEscape(classSrc, idx+1)
	}
	r, size := utf8.DecodeRuneInString(classSrc[idx:end])
	if r == '-' && idx > contentStart && idx+size < end {
		t.out.WriteByte('-')
	} else {
		writeClassRune(&t.out, r, t.dialect)
	}

	return idx + size
}

func (t *re2Translator) translateMixedClassEscape(classSrc string, pos int) int {
	switch classSrc[pos] {
	case 'd':
		t.out.WriteString(`0-9`)

		return pos + 1
	case 'w':
		t.out.WriteString(`0-9A-Za-z_`)

		return pos + 1
	case 's':
		t.out.WriteString(`\t\n\f\r `)

		return pos + 1
	case 'p', 'P':
		name, innerNeg, nextPos := parseUnicodePropSpec(classSrc, pos+1)
		native, _ := formatNativeUnicodeProp(name, (classSrc[pos] == 'P') != innerNeg, t.dialect)
		t.out.WriteString(native)

		return nextPos
	default:
		r, nextPos := parseEscapeRune(classSrc, pos)
		writeClassRune(&t.out, r, t.dialect)

		return nextPos
	}
}

func writePOSIXRanges(out *strings.Builder, posix string, dialect RegexDialect) {
	ast, err := syntax.Parse("["+posix+"]", syntax.Perl)
	if err != nil || ast.Op != syntax.OpCharClass {
		out.WriteString(posix)

		return
	}
	writeRunePairs(out, ast.Rune, dialect)
}

func formatRuneClass(out *strings.Builder, ranges []rune, dialect RegexDialect) {
	if len(ranges) == 0 {
		out.WriteString(`[^\s\S]`)

		return
	}
	if len(ranges) == 2 && ranges[0] == 0 && ranges[1] == unicode.MaxRune {
		out.WriteString(`[\s\S]`)

		return
	}

	negated := false
	emitRanges := ranges
	if comp := invertRuneRanges(ranges); len(comp) > 0 && len(comp) < len(ranges) {
		negated = true
		emitRanges = comp
	}

	if dialect == DialectDotNet && hasAstralRanges(emitRanges) {
		formatDotNetAstralClass(out, ranges)

		return
	}

	out.WriteByte('[')
	if negated {
		out.WriteByte('^')
	}
	writeRunePairs(out, emitRanges, dialect)
	out.WriteByte(']')
}

func writeRunePairs(out *strings.Builder, pairs []rune, dialect RegexDialect) {
	for i := 0; i+1 < len(pairs); i += 2 {
		lo, hi := pairs[i], pairs[i+1]
		writeClassRune(out, lo, dialect)
		if hi == lo+1 {
			writeClassRune(out, hi, dialect)
		} else if hi > lo+1 {
			out.WriteByte('-')
			writeClassRune(out, hi, dialect)
		}
	}
}

func invertRuneRanges(ranges []rune) []rune {
	var comp []rune
	var cursor rune
	for i := 0; i+1 < len(ranges); i += 2 {
		lo, hi := ranges[i], ranges[i+1]
		if cursor < lo {
			comp = append(comp, cursor, lo-1)
		}
		if hi >= unicode.MaxRune {
			return comp
		}
		cursor = hi + 1
	}
	if cursor <= unicode.MaxRune {
		comp = append(comp, cursor, unicode.MaxRune)
	}

	return comp
}

func hasAstralRanges(pairs []rune) bool {
	for i := 1; i < len(pairs); i += 2 {
		if pairs[i] > maxBMPRune {
			return true
		}
	}

	return false
}

// formatDotNetAstralClass splits a rune class containing >0xFFFF runes into a
// UTF-16 BMP character class (excluding unpaired surrogates) plus surrogate-pair
// branches for .NET Regex.
func formatDotNetAstralClass(out *strings.Builder, ranges []rune) {
	bmp, astral := splitBMPAstralRanges(ranges)

	var parts []string
	if len(bmp) > 0 {
		var bmpBuf strings.Builder
		bmpBuf.WriteByte('[')
		writeRunePairs(&bmpBuf, bmp, DialectDotNet)
		bmpBuf.WriteByte(']')
		parts = append(parts, bmpBuf.String())
	}
	for i := 0; i+1 < len(astral); i += 2 {
		parts = append(parts, encodeUTF16SurrogateRange(astral[i], astral[i+1])...)
	}
	if len(parts) == 0 {
		out.WriteString(`[^\s\S]`)

		return
	}
	if len(parts) == 1 && len(astral) == 0 {
		out.WriteString(parts[0])

		return
	}
	out.WriteString("(?:")
	out.WriteString(strings.Join(parts, "|"))
	out.WriteByte(')')
}

func splitBMPAstralRanges(ranges []rune) ([]rune, []rune) {
	var bmp []rune
	var astral []rune
	for i := 0; i+1 < len(ranges); i += 2 {
		lo, hi := ranges[i], ranges[i+1]
		if lo < minSurrHigh {
			bmp = append(bmp, lo, min(hi, minSurrHigh-1))
		}
		if hi > maxSurrLow && lo <= maxBMPRune {
			bmp = append(bmp, max(lo, maxSurrLow+1), min(hi, maxBMPRune))
		}
		if hi > maxBMPRune {
			astral = append(astral, max(lo, maxBMPRune+1), hi)
		}
	}

	return bmp, astral
}

func encodeUTF16SurrogateRange(lo, hi rune) []string {
	hiLead, hiTrail := utf16.EncodeRune(hi)
	loLead, loTrail := utf16.EncodeRune(lo)
	if loLead == hiLead {
		return []string{formatSurrogateBranch(loLead, loLead, loTrail, hiTrail)}
	}

	var branches []string
	if loTrail > minSurrLow {
		branches = append(branches, formatSurrogateBranch(loLead, loLead, loTrail, maxSurrLow))
		loLead++
	}
	midEnd := hiLead
	hasTail := hiTrail < maxSurrLow
	if hasTail {
		midEnd--
	}
	if loLead <= midEnd {
		branches = append(branches, formatSurrogateBranch(loLead, midEnd, minSurrLow, maxSurrLow))
	}
	if hasTail {
		branches = append(branches, formatSurrogateBranch(hiLead, hiLead, minSurrLow, hiTrail))
	}

	return branches
}

func formatSurrogateBranch(leadLo, leadHi, trailLo, trailHi rune) string {
	var buf strings.Builder
	writeUTF16UnitRange(&buf, leadLo, leadHi)
	writeUTF16UnitRange(&buf, trailLo, trailHi)

	return buf.String()
}

func writeUTF16UnitRange(out *strings.Builder, lo, hi rune) {
	if lo == hi {
		fmt.Fprintf(out, `\u%04x`, lo)

		return
	}
	fmt.Fprintf(out, `[\u%04x-\u%04x]`, lo, hi)
}

func writeLiteralRune(out *strings.Builder, rn rune, dialect RegexDialect) {
	if isRegexMetaChar(rn) || (rn == '/' && dialect == DialectECMA) {
		out.WriteByte('\\')
		out.WriteRune(rn)

		return
	}
	writeEncodedRune(out, rn, dialect, false)
}

func writeClassRune(out *strings.Builder, rn rune, dialect RegexDialect) {
	if rn == '\\' || rn == '[' || rn == ']' || rn == '-' || rn == '^' || (rn == '/' && dialect == DialectECMA) {
		out.WriteByte('\\')
		out.WriteRune(rn)

		return
	}
	writeEncodedRune(out, rn, dialect, true)
}

func writeEncodedRune(out *strings.Builder, rn rune, dialect RegexDialect, inClass bool) {
	if writeCommonControlEscape(out, rn) {
		return
	}
	if rn >= minPrintable && rn < maxASCIIByte {
		out.WriteRune(rn)

		return
	}
	if rn <= maxLatin1Rune {
		fmt.Fprintf(out, `\x%02x`, rn)

		return
	}
	if rn <= maxBMPRune {
		fmt.Fprintf(out, `\u%04x`, rn)

		return
	}
	writeAstralRune(out, rn, dialect, inClass)
}

func writeCommonControlEscape(out *strings.Builder, rn rune) bool {
	switch rn {
	case '\t':
		out.WriteString(`\t`)
	case '\n':
		out.WriteString(`\n`)
	case '\f':
		out.WriteString(`\f`)
	case '\r':
		out.WriteString(`\r`)
	default:
		return false
	}

	return true
}

func writeAstralRune(out *strings.Builder, rn rune, dialect RegexDialect, inClass bool) {
	switch dialect {
	case DialectECMA:
		fmt.Fprintf(out, `\u{%x}`, rn)
	case DialectJava:
		fmt.Fprintf(out, `\x{%x}`, rn)
	case DialectPython, DialectICU, DialectRE2:
		fmt.Fprintf(out, `\U%08x`, rn)
	case DialectDotNet:
		lead, trail := utf16.EncodeRune(rn)
		if !inClass {
			fmt.Fprintf(out, `(?:\u%04x\u%04x)`, lead, trail)
		} else {
			fmt.Fprintf(out, `\u%04x`, lead)
		}
	}
}

func isRegexMetaChar(r rune) bool {
	switch r {
	case '^', '$', '\\', '.', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|':
		return true
	default:
		return false
	}
}

func caseFoldRunes(r rune) []rune {
	folded := []rune{r}
	for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
		folded = append(folded, next)
	}
	slices.Sort(folded)

	return folded
}
