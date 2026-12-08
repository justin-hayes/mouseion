package domain

import "github.com/justin-hayes/mouseion/internal/canonicalization"

// DistinctFormPrefixShare is the share of the shorter of two normalised forms
// that their longest common prefix must stay below for the form to count as
// Distinct (ADR 0165 decision 2). It is provisional: a change to it is a
// one-line change here.
const DistinctFormPrefixShare = 0.6

// distinctFormMarks lists the combining marks each language removes before two
// forms are compared (ADR 0165 decision 2, provisional). German removes none, so
// an umlaut or ß stays a stem change; a language without an entry folds case
// only.
var distinctFormMarks = map[string][]rune{
	"el": {'\u0301', '\u0308'},                               // tonos, dialytika
	"it": {'\u0300', '\u0301'},                               // grave, acute
	"fr": {'\u0300', '\u0301', '\u0302', '\u0308', '\u0327'}, // grave, acute, circumflex, dialytika, cedilla
	"de": nil,
}

// IsDistinctForm reports whether a form's written surface is Distinct from every
// surface Study has shown for the word: after normalisation, its longest common
// prefix with each shown surface is shorter than DistinctFormPrefixShare of the
// shorter of the two, counted in runes (ADR 0165 decision 2). A word with no
// shown surface has no Distinct form, and neither has an empty surface.
func IsDistinctForm(language, surface string, shown []string) bool {
	form := distinctFormSurface(language, surface)
	if form == "" {
		return false
	}
	compared := false
	for _, other := range shown {
		normalized := distinctFormSurface(language, other)
		if normalized == "" {
			continue
		}
		compared = true
		if distinctFormPrefixShare(form, normalized) >= DistinctFormPrefixShare {
			return false
		}
	}
	return compared
}

// distinctFormSurface is the written surface in the form the Distinct predicate
// compares: case-folded as Study folds a vocabulary surface, then normalised for
// the language (ADR 0165 decision 2).
func distinctFormSurface(language, surface string) string {
	return canonicalization.WithoutCombiningMarks(caseFoldVocabularySurface(surface), distinctFormMarks[language])
}

// distinctFormPrefixShare is the longest common prefix of the two normalised
// forms as a share of the shorter one, counted in runes.
func distinctFormPrefixShare(a, b string) float64 {
	first, second := []rune(a), []rune(b)
	shorter := min(len(first), len(second))
	if shorter == 0 {
		return 1
	}
	prefix := 0
	for prefix < shorter && first[prefix] == second[prefix] {
		prefix++
	}
	return float64(prefix) / float64(shorter)
}
