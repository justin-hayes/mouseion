package study

import (
	"context"
	"fmt"
	"slices"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/idiom"
)

// IdiomAvoidance is Study's idiom switch and dictionary lookup. It lets a word's Study material and Fluency contexts prefer a
// sentence where the word is not part of an Idiom candidate (ADR 0137 §3) and
// makes the language's Idioms Study items (ADR 0137 §1, §4).
// A nil value, or a language whose switch is off, leaves selection unchanged.
type IdiomAvoidance struct {
	// Index is the dictionary's idiom lookup. A nil Index finds no candidates.
	Index idiom.Index
	// Enabled reports whether a language's idiom switch is on: the operator
	// enabled it and its idiom-card payload assessment is recorded.
	Enabled func(language string) bool
	// Parameters are the matching rules; zero means idiom.DefaultParameters.
	Parameters idiom.Parameters
	// IndexVersion stamps the Idiom candidate counts Study reads to rank
	// Idioms (persistence.IdiomIndexVersion): counts built against another
	// version are not used.
	IndexVersion string
}

// active reports whether the language's switch is on.
func (a *IdiomAvoidance) active(language string) bool {
	if a == nil || a.Index == nil || a.Enabled == nil {
		return false
	}
	return a.Enabled(canonicalization.NormalizeLanguage(language))
}

// reader returns a per-run cached view, so the entries of a common word are
// read once for a whole search.
func (a *IdiomAvoidance) reader(language string) *idiomReader {
	if !a.active(language) {
		return nil
	}
	return &idiomReader{avoidance: a, index: idiom.NewCachedIndex(a.Index), language: canonicalization.NormalizeLanguage(language)}
}

// idiomReader answers whether a token is inside an Idiom candidate, caching
// dictionary lookups. A nil reader reports no candidate.
type idiomReader struct {
	avoidance *IdiomAvoidance
	index     *idiom.CachedIndex
	language  string
}

// PrefersSentence reports whether the avoidance rule ranks the preferred
// sentence ahead of the other for the same word: the preferred sentence's
// anchor token lies outside every Idiom candidate and the other's lies inside
// one. A tie on either side is no preference, so a sentence outside a candidate
// does not win when the other is outside one too. The language's switch must be
// on; it returns false when the switch is off or the avoidance rule is unset.
// It is the rule the word-material and Fluency searches apply (ADR 0137 §3) and
// performs no provider call.
func (a *IdiomAvoidance) PrefersSentence(ctx context.Context, language string, preferredTokens []analyzer.Token, preferredOrdinal int64, otherTokens []analyzer.Token, otherOrdinal int64) (bool, error) {
	reader := a.reader(language)
	if reader == nil {
		return false, nil
	}
	preferredInside, err := reader.inCandidate(ctx, preferredTokens, preferredOrdinal)
	if err != nil {
		return false, err
	}
	if preferredInside {
		return false, nil
	}
	otherInside, err := reader.inCandidate(ctx, otherTokens, otherOrdinal)
	if err != nil {
		return false, err
	}
	return otherInside, nil
}

// inCandidate reports whether the token at ordinal lies inside any Idiom
// candidate assembled for the sentence.
func (r *idiomReader) inCandidate(ctx context.Context, tokens []analyzer.Token, ordinal int64) (bool, error) {
	if r == nil || ordinal < 0 || ordinal >= int64(len(tokens)) {
		return false, nil
	}
	candidates, err := idiom.CandidatesInSentence(ctx, r.index, r.avoidance.Parameters, r.language, tokens)
	if err != nil {
		return false, fmt.Errorf("study: idiom candidates: %w", err)
	}
	for _, candidate := range candidates {
		if slices.Contains(candidate.MatchedTokenOrdinals, int(ordinal)) {
			return true, nil
		}
	}
	return false, nil
}
