package codegen

import (
	"strings"
	"unicode"
)

// Space-delimited reserved keyword tables for each supported target language.
// Each constant starts and ends with a single space for exact word lookup.
const (
	goKeywords = " break case chan const continue default defer else fallthrough for" +
		" func go goto if import interface map package range return select struct" +
		" switch type var "

	pythonKeywords = " False None True and as assert async await break class continue def" +
		" del elif else except finally for from global if import in is lambda" +
		" nonlocal not or pass raise return try while with yield "

	typescriptKeywords = " arguments await break case catch class const continue debugger" +
		" default delete do else enum eval export extends false finally for function" +
		" if implements import in instanceof interface let new null package private" +
		" protected public return static super switch this throw true try typeof var" +
		" void while with yield "

	javaKeywords = " _ abstract assert boolean break byte case catch char class const" +
		" continue default do double else enum extends false final finally float for" +
		" goto if implements import instanceof int interface long native new null" +
		" package private protected public return short static strictfp super switch" +
		" synchronized this throw throws transient true try void volatile while "

	kotlinKeywords = " as break class continue do else false for fun if in interface is" +
		" null object package return super this throw true try typealias typeof val" +
		" var when while "

	swiftKeywords = " Any Protocol Self Type as associatedtype await break case catch" +
		" class continue default defer deinit do else enum extension fallthrough" +
		" false fileprivate for func guard if import in init inout internal is let" +
		" nil open operator private protocol public repeat rethrows return self" +
		" static struct subscript super switch throw throws true try typealias var" +
		" where while "

	dartKeywords = " assert await break case catch class const continue default do else" +
		" enum extends false final finally for if in is new null rethrow return" +
		" super switch this throw true try var void while with yield "

	rustKeywords = " Self abstract as async await become box break const continue crate" +
		" do dyn else enum extern false final fn for gen if impl in let loop macro" +
		" match mod move mut override priv pub ref return self static struct super" +
		" trait true try type typeof unsafe unsized use virtual where while yield "

	// Rust keywords that cannot be written with r# raw identifier syntax.
	rustNonRawKeywords = " Self crate self super "

	csharpKeywords = " abstract as base bool break byte case catch char checked class" +
		" const continue decimal default delegate do double else enum event explicit" +
		" extern false finally fixed float for foreach goto if implicit in int" +
		" interface internal is lock long namespace new null object operator out" +
		" override params private protected public readonly ref return sbyte sealed" +
		" short sizeof stackalloc static string struct switch this throw true try" +
		" typeof uint ulong unchecked unsafe ushort using virtual void volatile" +
		" while "

	cppKeywords = " alignas alignof and and_eq asm auto bitand bitor bool break case" +
		" catch char char16_t char32_t char8_t class co_await co_return co_yield" +
		" compl concept const const_cast consteval constexpr constinit continue" +
		" decltype default delete do double dynamic_cast else enum explicit export" +
		" extern false float for friend goto if inline int long mutable namespace" +
		" new noexcept not not_eq nullptr operator or or_eq private protected public" +
		" register reinterpret_cast requires return short signed sizeof static" +
		" static_assert static_cast struct switch template this thread_local throw" +
		" true try typedef typeid typename union unsigned using virtual void" +
		" volatile wchar_t while xor xor_eq "
)

// ToSnake converts an identifier from camelCase, PascalCase, kebab-case, or
// dotted/slashed form into lower_snake_case.
func ToSnake(name string) string {
	words := splitWords(name)
	if len(words) == 0 {
		return ""
	}
	var out strings.Builder
	for idx, word := range words {
		if idx > 0 {
			out.WriteByte('_')
		}
		out.WriteString(strings.ToLower(word))
	}

	return out.String()
}

// ToScreamingSnake converts an identifier into UPPER_SNAKE_CASE.
func ToScreamingSnake(name string) string {
	words := splitWords(name)
	if len(words) == 0 {
		return ""
	}
	var out strings.Builder
	for idx, word := range words {
		if idx > 0 {
			out.WriteByte('_')
		}
		out.WriteString(strings.ToUpper(word))
	}

	return out.String()
}

// ToPascal converts an identifier into UpperCamelCase (PascalCase).
func ToPascal(name string) string {
	words := splitWords(name)
	if len(words) == 0 {
		return ""
	}
	var out strings.Builder
	for _, word := range words {
		writeCapitalizedWord(&out, word)
	}

	return out.String()
}

// ToCamel converts an identifier into lowerCamelCase.
func ToCamel(name string) string {
	words := splitWords(name)
	if len(words) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString(strings.ToLower(words[0]))
	for _, word := range words[1:] {
		writeCapitalizedWord(&out, word)
	}

	return out.String()
}

// IsKeyword reports whether name is a reserved keyword in the target language
// (accepting both canonical names and aliases such as py, ts, kt, rs, cs).
func IsKeyword(name, lang string) bool {
	if name == "" {
		return false
	}
	canonical, err := NormalizeLang(lang)
	if err != nil {
		return false
	}

	return isCanonicalLangKeyword(name, canonical)
}

// EscapeKeyword escapes name if it collides with a reserved keyword in lang.
// Escaping follows each language's idiomatic convention:
//   - go, python, typescript, java, dart, cpp: trailing "_"
//   - kotlin, swift: backticks (`name`)
//   - rust: trailing "_" for crate/self/super/Self, raw identifier "r#name" otherwise
//   - csharp: verbatim prefix "@name"
func EscapeKeyword(name, lang string) string {
	if name == "" {
		return ""
	}
	canonical, err := NormalizeLang(lang)
	if err != nil {
		return name
	}
	if !isCanonicalLangKeyword(name, canonical) {
		return name
	}

	return formatEscapedKeyword(name, canonical)
}

func formatEscapedKeyword(name, canonical string) string {
	switch canonical {
	case LangKotlin, LangSwift:
		return "`" + name + "`"
	case LangCSharp:
		return "@" + name
	case LangRust:
		if containsWord(rustNonRawKeywords, name) {
			return name + "_"
		}

		return "r#" + name
	default:
		return name + "_"
	}
}

func isCanonicalLangKeyword(name, canonical string) bool {
	tableByLang := map[string]string{
		LangGo:         goKeywords,
		LangPython:     pythonKeywords,
		LangTypeScript: typescriptKeywords,
		LangJava:       javaKeywords,
		LangKotlin:     kotlinKeywords,
		LangSwift:      swiftKeywords,
		LangDart:       dartKeywords,
		LangRust:       rustKeywords,
		LangCSharp:     csharpKeywords,
		LangCPP:        cppKeywords,
	}
	table, ok := tableByLang[canonical]
	if !ok {
		return false
	}

	return containsWord(table, name)
}

func containsWord(spaceDelimited, word string) bool {
	if word == "" || strings.ContainsRune(word, ' ') {
		return false
	}

	return strings.Contains(spaceDelimited, " "+word+" ")
}

func writeCapitalizedWord(out *strings.Builder, word string) {
	runes := []rune(strings.ToLower(word))
	if len(runes) == 0 {
		return
	}
	out.WriteRune(unicode.ToUpper(runes[0]))
	for _, rn := range runes[1:] {
		out.WriteRune(rn)
	}
}

func splitWords(name string) []string {
	runes := []rune(name)
	var words []string
	wordStart := -1

	for idx, rn := range runes {
		if !unicode.IsLetter(rn) && !unicode.IsDigit(rn) {
			if wordStart >= 0 {
				words = append(words, string(runes[wordStart:idx]))
				wordStart = -1
			}

			continue
		}
		if wordStart < 0 {
			wordStart = idx

			continue
		}
		if isWordBoundary(runes, idx) {
			words = append(words, string(runes[wordStart:idx]))
			wordStart = idx
		}
	}
	if wordStart >= 0 {
		words = append(words, string(runes[wordStart:]))
	}

	return words
}

func isWordBoundary(runes []rune, idx int) bool {
	cur := runes[idx]
	if !unicode.IsUpper(cur) {
		return false
	}
	prev := runes[idx-1]
	if unicode.IsLower(prev) || unicode.IsDigit(prev) {
		return true
	}

	return unicode.IsUpper(prev) && idx+1 < len(runes) && unicode.IsLower(runes[idx+1])
}
