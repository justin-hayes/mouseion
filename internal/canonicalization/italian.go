package canonicalization

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	// ItalianProfileName and ItalianProfileVersion identify the normalization
	// profile registered for the it language. Version 1 stays registered for
	// reproducible historical analysis; version 2 is active.
	ItalianProfileName    = "italian"
	ItalianProfileVersion = "2"

	// italianLanguage is the base language tag the profile serves.
	italianLanguage = "it"
)

// ItalianProfile derives vocabulary identity keys for Italian. It applies NFC
// normalization and full Unicode case folding while keeping accents
// significant, so là and la, and è and e, stay distinct. In the canonical lemma
// only, U+2019 RIGHT SINGLE QUOTATION MARK folds to U+0027 APOSTROPHE and
// Unicode punctuation and symbol decoration is stripped from the lemma's edges,
// the same cleaning the producer applies. Raw lemmas and source text are never
// rewritten.
type ItalianProfile struct{ version string }

func Italian() ItalianProfile       { return ItalianProfile{} }
func (ItalianProfile) Name() string { return ItalianProfileName }
func (p ItalianProfile) Version() string {
	if p.version == "" {
		return ItalianProfileVersion
	}
	return p.version
}
func (ItalianProfile) Language() string { return italianLanguage }
func (ItalianProfile) Canonical(value string) string {
	value = unicodeCasefold.String(norm.NFC.String(value))
	value = strings.Join(strings.Fields(value), " ")
	value = cleanItalianLemmaEdges(value)
	return strings.ReplaceAll(value, rightSingleQuotationMark, asciiApostrophe)
}

// cleanItalianLemmaEdges removes Unicode punctuation and symbol decoration
// from both edges of a lemma while preserving apostrophes, which are lexical in
// elided forms such as l' and dell'. A lemma that is entirely decoration is
// returned unchanged, so a standalone punctuation token keeps its identity.
func cleanItalianLemmaEdges(value string) string {
	runes := []rune(value)
	start, end := 0, len(runes)
	for start < end && isItalianEdgeDecoration(runes[start]) {
		start++
	}
	for end > start && isItalianEdgeDecoration(runes[end-1]) {
		end--
	}
	if start == end {
		return value
	}
	return string(runes[start:end])
}

func isItalianEdgeDecoration(r rune) bool {
	return r != '\'' && r != '\u2019' && (unicode.IsPunct(r) || unicode.IsSymbol(r))
}
