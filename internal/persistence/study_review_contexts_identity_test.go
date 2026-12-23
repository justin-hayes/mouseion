package persistence

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestStudyReviewContextSentenceIdentifiesItsWordByTheCurrentToken(t *testing.T) {
	t.Parallel()
	word := domain.WordItem("de", "haus", "NOUN", "")
	idiom := domain.IdiomItem("de", "mit dem haus")
	for _, test := range []struct {
		name   string
		row    studyReviewContextSentence
		expect bool
	}{
		{"the word's own token", studyReviewContextSentence{item: word, effectiveLemma: "haus", upos: "NOUN"}, true},
		{"corrected to another lemma", studyReviewContextSentence{item: word, effectiveLemma: "hof", upos: "NOUN"}, false},
		{"another part of speech", studyReviewContextSentence{item: word, effectiveLemma: "haus", upos: "VERB"}, false},
		{"excluded", studyReviewContextSentence{item: word, effectiveLemma: "haus", upos: "NOUN", excluded: true}, false},
		{"an Idiom's word under another lemma", studyReviewContextSentence{item: idiom, effectiveLemma: "hof", upos: "NOUN"}, true},
		{"an excluded word of an Idiom", studyReviewContextSentence{item: idiom, effectiveLemma: "haus", upos: "NOUN", excluded: true}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, test.expect, test.row.identifies())
		})
	}
}

func TestStudyReviewContextSentenceIsEligibleByTheCurrentToken(t *testing.T) {
	t.Parallel()
	word := domain.WordItem("de", "fort", "ADV", "")
	stopword := domain.WordItem("fr", "pas", "ADV", "")
	idiom := domain.IdiomItem("de", "mit dem haus")
	for _, test := range []struct {
		name   string
		row    studyReviewContextSentence
		expect bool
	}{
		{"an eligible token", studyReviewContextSentence{item: word, effectiveLemma: "fort", upos: "ADV", dependency: "advmod"}, true},
		{"a separable particle", studyReviewContextSentence{item: word, effectiveLemma: "fort", upos: "ADV", dependency: domain.SeparablePrefixDependency}, false},
		{"a vocabulary stopword", studyReviewContextSentence{item: stopword, effectiveLemma: "pas", upos: "ADV", dependency: "advmod"}, false},
		{"an Idiom's word", studyReviewContextSentence{item: idiom, effectiveLemma: "fort", upos: "ADV", dependency: domain.SeparablePrefixDependency}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, test.expect, test.row.eligible())
		})
	}
}
