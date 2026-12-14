package canonicalization

import (
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	UnicodeCasefoldProfile = "unicode-casefold"
	UnicodeCasefoldVersion = "1.2.0"
	// ModernGreekProfileName and ModernGreekProfileVersion identify the
	// normalization profile registered for the el language.
	// ModernGreekProfileVersion equals the producer's
	// GREEK_NORMALIZATION_VERSION, the version stamped on every Modern Greek
	// analysis, so Lookup by a stamped version always resolves. Every change
	// that raises the producer's Greek version raises this constant to match
	// and keeps the previous version registered in the default registry
	// (modernGreekHistoricalVersions); TestGreekProfileVersionMatchesProducer
	// fails otherwise. Each version applies the closed tables it introduced, so
	// a historical analysis reproduces the canonical lemma it recorded.
	//
	// Version 13 folds the reviewed Dictionary alt-of doublet table to the
	// dictionary's main headword in the canonical lemma only (*μιλώ* ->
	// *μιλάω*, *λέγω* -> *λέω*, *χτες* -> *χθες*, *φοβούμαι* -> *φοβάμαι*,
	// *γονιός* -> *γονέας*), from the closed table in greek_doublets.json
	// (ADR 0188 §3).
	ModernGreekProfileName    = "modern-greek"
	ModernGreekProfileVersion = "16"

	// modernGreekLanguage is the base language tag the Modern Greek profile
	// serves and the language the display helpers treat as Greek.
	modernGreekLanguage = "el"
)

// modernGreekHistoricalVersions are the earlier Modern Greek profile versions
// that stay registered so an analysis stamped with one can still be
// reproduced.
var modernGreekHistoricalVersions = []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15"}

var unicodeCasefold = cases.Fold()

// LanguageNeutralProfile is the safe identity profile for languages without a
// dedicated orthographic policy. It intentionally uses full Unicode case
// folding, unlike strings.ToLower, so Greek final sigma and medial sigma share
// one identity.
type LanguageNeutralProfile struct{}

func LanguageNeutral() LanguageNeutralProfile   { return LanguageNeutralProfile{} }
func (LanguageNeutralProfile) Name() string     { return UnicodeCasefoldProfile }
func (LanguageNeutralProfile) Version() string  { return UnicodeCasefoldVersion }
func (LanguageNeutralProfile) Language() string { return "" }
func (LanguageNeutralProfile) Canonical(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	return unicodeCasefold.String(norm.NFC.String(value))
}

// ModernGreekProfile defines the vocabulary identity contract for Modern
// Greek. Its normalization is deliberately accent-sensitive: it applies NFC
// normalization and full Unicode case folding while keeping accents and
// diaeresis significant, and it strips Unicode punctuation and symbol
// decoration from the lemma's edges, the same cleaning the producer applies,
// so an abbreviation's trailing full stop and a glued ano teleia do not become
// part of the identity. In the canonical lemma only, the reviewed doublet
// table folds a formal or variant headword to the dictionary's main headword
// (*μιλώ* -> *μιλάω*, *λέγω* -> *λέω*, *χτες* -> *χθες*); a true diglossic
// pair with its own senses (*ύδωρ*/*νερό*) stays separate. Raw lemmas and
// source text are never rewritten.
type ModernGreekProfile struct{ version string }

func ModernGreek() ModernGreekProfile { return ModernGreekProfile{} }
func (ModernGreekProfile) Name() string {
	return ModernGreekProfileName
}

func (p ModernGreekProfile) Version() string {
	if p.version == "" {
		return ModernGreekProfileVersion
	}
	return p.version
}
func (ModernGreekProfile) Language() string { return modernGreekLanguage }
func (p ModernGreekProfile) Canonical(value string) string {
	// Clean the edges before and after normalizing, exactly as the producer
	// does: the analyzer may leave decoration separated by whitespace
	// (*« S. »*), and the second clean removes what the first exposed.
	value = cleanLemmaEdges(value)
	value = unicodeCasefold.String(norm.NFC.String(value))
	value = strings.Join(strings.Fields(value), " ")
	value = cleanLemmaEdges(value)
	if modernGreekVersionAtLeast(p.Version(), greekDoubletsVersion) {
		if main, ok := greekDoubletsPolicyData.Doublets[value]; ok {
			return main
		}
	}
	return value
}

// SearchKey normalizes display text for learner-facing search. It applies the
// Ancient Greek profile's NFC, simple lowercase and final-sigma folding, then
// removes combining marks so an unaccented query matches an accented title.
// Greek titles therefore use this Go key rather than SQL lower().
//
// It is a search key only, never an identity key: vocabulary identity keeps
// accents and breathings significant (see AncientGreekProfile).
func SearchKey(value string) string {
	value = AncientGreekProfile{}.Canonical(value)
	decomposed := norm.NFD.String(value)
	var builder strings.Builder
	builder.Grow(len(decomposed))
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		builder.WriteRune(r)
	}
	return norm.NFC.String(builder.String())
}

// NFC returns value in Unicode Normalization Form C. It is the comparison form
// of text from two sources that may compose a letter differently, such as an
// extracted book and a reader's selection from it.
func NFC(value string) string { return norm.NFC.String(value) }

// WithoutCombiningMarks decomposes value to NFD, drops the given combining
// marks, and recomposes to NFC. It is the mechanical half of the Distinct-form
// normalisation (ADR 0165); the caller folds case first. A mark not in marks is
// kept, so German umlauts and a language without a table entry stay significant.
func WithoutCombiningMarks(value string, marks []rune) string {
	if len(marks) == 0 {
		return norm.NFC.String(value)
	}
	drop := make(map[rune]struct{}, len(marks))
	for _, mark := range marks {
		drop[mark] = struct{}{}
	}
	decomposed := norm.NFD.String(value)
	var out strings.Builder
	out.Grow(len(decomposed))
	for _, r := range decomposed {
		if _, ok := drop[r]; ok {
			continue
		}
		out.WriteRune(r)
	}
	return norm.NFC.String(out.String())
}
