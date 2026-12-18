package codegen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	defaultIndentUnit = "  "
	printableASCIIMin = 0x20
	printableASCIIMax = 0x7e
)

// TextWriter builds deterministically indented source code for any target language.
type TextWriter struct {
	buf        strings.Builder
	indentUnit string
	depth      int
}

// NewTextWriter creates a TextWriter using indentUnit per indentation level.
// If indentUnit is empty, two spaces ("  ") are used.
func NewTextWriter(indentUnit string) *TextWriter {
	if indentUnit == "" {
		indentUnit = defaultIndentUnit
	}

	return &TextWriter{indentUnit: indentUnit}
}

// Indent increases the indentation depth by one level.
func (w *TextWriter) Indent() {
	w.depth++
}

// Dedent decreases the indentation depth by one level, clamped at zero.
func (w *TextWriter) Dedent() {
	if w.depth > 0 {
		w.depth--
	}
}

// Depth returns the current indentation depth.
func (w *TextWriter) Depth() int {
	return w.depth
}

// Line writes a single line prefixed with the current indentation and terminated
// with "\n". Empty lines omit trailing indentation whitespace.
func (w *TextWriter) Line(text string) {
	if text == "" {
		w.buf.WriteByte('\n')

		return
	}
	w.writeIndent()
	w.buf.WriteString(text)
	w.buf.WriteByte('\n')
}

// Linef formats text via fmt.Sprintf and writes it as an indented line.
func (w *TextWriter) Linef(format string, args ...any) {
	w.Line(fmt.Sprintf(format, args...))
}

// Lines writes each entry as a separate indented line.
func (w *TextWriter) Lines(lines ...string) {
	for _, line := range lines {
		w.Line(line)
	}
}

// Blank writes an empty newline without indentation whitespace.
func (w *TextWriter) Blank() {
	w.buf.WriteByte('\n')
}

// Raw writes text verbatim without adding indentation or a trailing newline.
func (w *TextWriter) Raw(text string) {
	w.buf.WriteString(text)
}

// Block writes header, indents one level, invokes body, dedents, and writes
// footer if footer is non-empty.
func (w *TextWriter) Block(header, footer string, body func()) {
	if header != "" {
		w.Line(header)
	}
	w.Indent()
	if body != nil {
		body()
	}
	w.Dedent()
	if footer != "" {
		w.Line(footer)
	}
}

// String returns the accumulated source text.
func (w *TextWriter) String() string {
	return w.buf.String()
}

// Bytes returns the accumulated source text as a byte slice.
func (w *TextWriter) Bytes() []byte {
	return []byte(w.buf.String())
}

// Len returns the number of accumulated bytes.
func (w *TextWriter) Len() int {
	return w.buf.Len()
}

// Reset clears the buffer and resets indentation depth to zero.
func (w *TextWriter) Reset() {
	w.buf.Reset()
	w.depth = 0
}

func (w *TextWriter) writeIndent() {
	for range w.depth {
		w.buf.WriteString(w.indentUnit)
	}
}

// SortedKeys returns the keys of m sorted in ascending lexicographical order
// for deterministic code generation.
func SortedKeys[V any](entries map[string]V) []string {
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	return keys
}

// FormatStringLiteral formats value as a double-quoted string literal valid in
// the target language (accepting canonical names and aliases).
func FormatStringLiteral(value, lang string) string {
	canonical, err := NormalizeLang(lang)
	if err != nil {
		return strconv.Quote(value)
	}
	if canonical == LangGo {
		return strconv.Quote(value)
	}
	if canonical == LangCPP {
		return formatCPPQuotedBytes([]byte(value))
	}

	return formatUnicodeStringLiteral(value, canonical)
}

// FormatBytesLiteral formats data as an idiomatic byte-sequence literal for the
// target language (accepting canonical names and aliases).
func FormatBytesLiteral(data []byte, lang string) string {
	canonical, err := NormalizeLang(lang)
	if err != nil {
		return formatGoBytesLiteral(data)
	}
	formatterByLang := map[string]func([]byte) string{
		LangGo:         formatGoBytesLiteral,
		LangPython:     formatPythonBytesLiteral,
		LangTypeScript: formatTSBytesLiteral,
		LangJava:       formatJavaBytesLiteral,
		LangKotlin:     formatKotlinBytesLiteral,
		LangSwift:      formatSwiftBytesLiteral,
		LangDart:       formatDartBytesLiteral,
		LangRust:       formatRustBytesLiteral,
		LangCSharp:     formatCSharpBytesLiteral,
		LangCPP:        formatCPPBytesLiteral,
	}

	return formatterByLang[canonical](data)
}

func formatUnicodeStringLiteral(value, canonical string) string {
	var out strings.Builder
	out.Grow(len(value) + pairLen)
	out.WriteByte('"')

	idx := 0
	for idx < len(value) {
		rn, size := utf8.DecodeRuneInString(value[idx:])
		if rn == utf8.RuneError && size == 1 {
			writeInvalidUTF8Byte(&out, value[idx], canonical)
			idx++

			continue
		}
		writeStringRune(&out, rn, canonical)
		idx += size
	}

	out.WriteByte('"')

	return out.String()
}

func writeInvalidUTF8Byte(out *strings.Builder, raw byte, canonical string) {
	switch canonical {
	case LangJava, LangKotlin, LangCSharp:
		fmt.Fprintf(out, `\u%04x`, raw)
	case LangSwift:
		fmt.Fprintf(out, `\u{%x}`, raw)
	default:
		fmt.Fprintf(out, `\x%02x`, raw)
	}
}

func writeStringRune(out *strings.Builder, rn rune, canonical string) {
	if writeCommonStringEscape(out, rn, canonical) {
		return
	}
	if rn >= printableASCIIMin && rn <= printableASCIIMax {
		out.WriteRune(rn)

		return
	}
	writeNonPrintableStringRune(out, rn, canonical)
}

func writeCommonStringEscape(out *strings.Builder, rn rune, canonical string) bool {
	switch rn {
	case '\\':
		out.WriteString(`\\`)
	case '"':
		out.WriteString(`\"`)
	case '\n':
		out.WriteString(`\n`)
	case '\r':
		out.WriteString(`\r`)
	case '\t':
		out.WriteString(`\t`)
	case '$':
		if canonical == LangKotlin || canonical == LangDart {
			out.WriteString(`\$`)
		} else {
			out.WriteByte('$')
		}
	default:
		return false
	}

	return true
}

func writeNonPrintableStringRune(out *strings.Builder, rn rune, canonical string) {
	switch canonical {
	case LangPython:
		writePythonStringRune(out, rn)
	case LangTypeScript, LangDart:
		writeECMAStringRune(out, rn)
	case LangJava, LangKotlin:
		writeUTF16StringRune(out, rn)
	case LangSwift:
		fmt.Fprintf(out, `\u{%x}`, rn)
	case LangRust:
		writeRustStringRune(out, rn)
	case LangCSharp:
		writeCSharpStringRune(out, rn)
	default:
		fmt.Fprintf(out, `\u%04x`, rn)
	}
}

func writePythonStringRune(out *strings.Builder, rn rune) {
	switch {
	case rn <= maxLatin1Rune:
		fmt.Fprintf(out, `\x%02x`, rn)
	case rn <= maxBMPRune:
		fmt.Fprintf(out, `\u%04x`, rn)
	default:
		fmt.Fprintf(out, `\U%08x`, rn)
	}
}

func writeECMAStringRune(out *strings.Builder, rn rune) {
	switch {
	case rn <= maxLatin1Rune:
		fmt.Fprintf(out, `\x%02x`, rn)
	case rn <= maxBMPRune:
		fmt.Fprintf(out, `\u%04x`, rn)
	default:
		fmt.Fprintf(out, `\u{%x}`, rn)
	}
}

func writeUTF16StringRune(out *strings.Builder, rn rune) {
	if rn <= maxBMPRune {
		fmt.Fprintf(out, `\u%04x`, rn)

		return
	}
	lead, trail := utf16.EncodeRune(rn)
	fmt.Fprintf(out, `\u%04x\u%04x`, lead, trail)
}

func writeRustStringRune(out *strings.Builder, rn rune) {
	switch {
	case rn == 0:
		out.WriteString(`\0`)
	case rn <= maxASCIIByte:
		fmt.Fprintf(out, `\x%02x`, rn)
	default:
		fmt.Fprintf(out, `\u{%x}`, rn)
	}
}

func writeCSharpStringRune(out *strings.Builder, rn rune) {
	switch {
	case rn == 0:
		out.WriteString(`\0`)
	case rn <= maxBMPRune:
		fmt.Fprintf(out, `\u%04x`, rn)
	default:
		fmt.Fprintf(out, `\U%08x`, rn)
	}
}

func formatCPPQuotedBytes(data []byte) string {
	var out strings.Builder
	out.Grow(len(data) + pairLen)
	out.WriteByte('"')
	for _, raw := range data {
		switch {
		case raw == '\\':
			out.WriteString(`\\`)
		case raw == '"':
			out.WriteString(`\"`)
		case raw == '\n':
			out.WriteString(`\n`)
		case raw == '\r':
			out.WriteString(`\r`)
		case raw == '\t':
			out.WriteString(`\t`)
		case raw >= printableASCIIMin && raw <= printableASCIIMax:
			out.WriteByte(raw)
		default:
			// Three-digit octal escapes terminate cleanly even before hex digits ('0'-'9', 'a'-'f').
			fmt.Fprintf(&out, `\%03o`, raw)
		}
	}
	out.WriteByte('"')

	return out.String()
}

func formatGoBytesLiteral(data []byte) string {
	return formatHexByteList("[]byte{", "}", "", "", data)
}

func formatTSBytesLiteral(data []byte) string {
	return formatHexByteList("new Uint8Array([", "])", "", "", data)
}

func formatJavaBytesLiteral(data []byte) string {
	return formatHexByteList("new byte[]{", "}", "(byte) ", "", data)
}

func formatKotlinBytesLiteral(data []byte) string {
	return formatHexByteList("byteArrayOf(", ")", "", ".toByte()", data)
}

func formatSwiftBytesLiteral(data []byte) string {
	if len(data) == 0 {
		return "Data()"
	}

	return formatHexByteList("Data([", "])", "", "", data)
}

func formatDartBytesLiteral(data []byte) string {
	if len(data) == 0 {
		return "Uint8List(0)"
	}

	return formatHexByteList("Uint8List.fromList(<int>[", "])", "", "", data)
}

func formatCSharpBytesLiteral(data []byte) string {
	if len(data) == 0 {
		return "System.Array.Empty<byte>()"
	}

	return formatHexByteList("new byte[] { ", " }", "", "", data)
}

func formatCPPBytesLiteral(data []byte) string {
	return fmt.Sprintf("std::string_view(%s, %d)", formatCPPQuotedBytes(data), len(data))
}

func formatPythonBytesLiteral(data []byte) string {
	return formatByteStringLiteral(data, false)
}

func formatRustBytesLiteral(data []byte) string {
	return formatByteStringLiteral(data, true)
}

func formatByteStringLiteral(data []byte, useNullEscape bool) string {
	var out strings.Builder
	out.Grow(len(data) + maxOctalDigits)
	out.WriteString(`b"`)
	for _, raw := range data {
		writeByteStringElem(&out, raw, useNullEscape)
	}
	out.WriteByte('"')

	return out.String()
}

func writeByteStringElem(out *strings.Builder, raw byte, useNullEscape bool) {
	escapeByByte := map[byte]string{
		'\\': `\\`,
		'"':  `\"`,
		'\n': `\n`,
		'\r': `\r`,
		'\t': `\t`,
	}
	if esc, ok := escapeByByte[raw]; ok {
		out.WriteString(esc)

		return
	}
	if raw == 0 && useNullEscape {
		out.WriteString(`\0`)

		return
	}
	if raw >= printableASCIIMin && raw <= printableASCIIMax {
		out.WriteByte(raw)

		return
	}
	fmt.Fprintf(out, `\x%02x`, raw)
}

func formatHexByteList(openDelim, closeDelim, elemPrefix, elemSuffix string, data []byte) string {
	var out strings.Builder
	out.WriteString(openDelim)
	for idx, raw := range data {
		if idx > 0 {
			out.WriteString(", ")
		}
		out.WriteString(elemPrefix)
		fmt.Fprintf(&out, "0x%02x", raw)
		out.WriteString(elemSuffix)
	}
	out.WriteString(closeDelim)

	return out.String()
}
