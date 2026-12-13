package domain

import (
	"slices"
	"strings"
)

// vocabularyPartsOfSpeech is the fixed set of parts of speech an Eligible
// occurrence may have. It is sorted so callers that build a prefilter get a
// stable order, and it is code rather than configuration so no caller can judge
// eligibility differently (ADR 0180).
var vocabularyPartsOfSpeech = []string{"ADJ", "ADV", "NOUN", "VERB"}

// VocabularyPartsOfSpeech returns a copy of the parts of speech an Eligible
// occurrence may have, sorted. Callers build SQL prefilters from it, but the
// eligibility answer still comes from OccurrenceEligible (ADR 0087, ADR 0180).
func VocabularyPartsOfSpeech() []string {
	return append([]string(nil), vocabularyPartsOfSpeech...)
}

// OccurrenceEligible is the per-occurrence test that decides whether an
// analyzed token can count as vocabulary at all: it needs an admissible lemma,
// an allowed part of speech (trimmed and upper-cased), must not be a separable
// verb particle, and must not be a language stopword whose part of speech is
// otherwise eligible (French ADV ne/n', pas, non, point and que, ADR 0102 and
// #3903; the Ancient Greek and Latin ADV function words, ADR 0140; the Modern
// Greek ADV δε, μα and καν, #3936). Selection's projection and both store
// adapters call it so none duplicates the rule in SQL (ADR 0180).
func OccurrenceEligible(language, lemma string, upos UPOS, dependency string) bool {
	return dependency != SeparablePrefixDependency &&
		IsAdmissibleLemma(language, lemma) &&
		slices.Contains(vocabularyPartsOfSpeech, strings.ToUpper(strings.TrimSpace(string(upos)))) &&
		!IsVocabularyStopword(language, lemma, upos)
}
