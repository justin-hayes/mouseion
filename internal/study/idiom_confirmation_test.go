package study

import (
	"errors"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newIdiomConfirmer(store *fakeStore, enricher *fakeEnricher, index idiom.Index) *IdiomConfirmer {
	return &IdiomConfirmer{Store: store, Enricher: enricher, Idioms: switchOn(index)}
}

func TestIdiomConfirmerRestrictsTheChoiceToTheBook(t *testing.T) {
	other := idiomSentence(otherBook, 1, "mit")
	reading := idiomSentence(readingBook, 2, "mit")
	reading.Sentence.Text = strings.Replace(reading.Sentence.Text, "Das", "Ein", 1)
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{other, reading}}
	enricher := &fakeEnricher{idiom: confirmedIdiom()}
	confirmer := newIdiomConfirmer(store, enricher, &fakeIdiomIndex{entries: []idiom.Entry{mitDemHaus()}})

	confirmation, err := confirmer.Confirm(t.Context(), "owner", "de", "mit dem haus", readingBook)

	require.NoError(t, err)
	assert.Equal(t, IdiomConfirmed, confirmation.Outcome)
	assert.Equal(t, readingBook, confirmation.BookID)
	assert.Equal(t, int64(2), confirmation.SentenceOrdinal)
	assert.Equal(t, reading.Sentence.Text, confirmation.Sentence)
	require.Len(t, enricher.idiomCards, 1)
	assert.Equal(t, reading.Sentence.Text, enricher.idiomCards[0].Sentence, "the provider sees the restricted Book's sentence")
}

func TestIdiomConfirmerRecordsNothing(t *testing.T) {
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit")}}
	answer := confirmedIdiom()
	answer.Translation = "at home"
	enricher := &fakeEnricher{idiom: answer}
	confirmer := newIdiomConfirmer(store, enricher, &fakeIdiomIndex{entries: []idiom.Entry{mitDemHaus()}})

	confirmation, err := confirmer.Confirm(t.Context(), "owner", "de", "mit dem haus", "")
	require.NoError(t, err)

	t.Run("it returns the confirmation with the provider's plain translation and matched forms", func(t *testing.T) {
		require.Equal(t, IdiomConfirmed, confirmation.Outcome)
		require.Equal(t, "at home", confirmation.Meaning.Translation, "the provider's plain translation is part of the result")
		require.Equal(t, "mit dem haus", confirmation.Headword)
		require.Equal(t, []string{"mit", "dem", "haus"}, confirmation.MatchedForms)
	})
	t.Run("it records no Study state", func(t *testing.T) {
		require.Nil(t, store.ready, "the operation records no ready material")
		require.Empty(t, store.unpreparable)
		require.Empty(t, store.evidence)
		require.Empty(t, store.readingEvidence)
		require.Empty(t, store.omissionPin)
	})
	t.Run("the provider was asked", func(t *testing.T) {
		require.NotEmpty(t, enricher.idiomCards)
	})
}

func TestIdiomConfirmerKeepsTheInvalidCitationError(t *testing.T) {
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit")}}
	enricher := &fakeEnricher{idiomErr: enrichment.ErrInvalidEvidenceCitation}
	confirmer := newIdiomConfirmer(store, enricher, &fakeIdiomIndex{entries: []idiom.Entry{mitDemHaus()}})

	confirmation, err := confirmer.Confirm(t.Context(), "owner", "de", "mit dem haus", "")

	require.NoError(t, err)
	require.Equal(t, IdiomInvalidResponse, confirmation.Outcome)
	require.Equal(t, domain.StudyOmissionMeaning, confirmation.Reason, "the worker still records a meaning omission")
	require.Contains(t, confirmation.Failure, "invalid evidence citation", "the review can show why the answer was rejected")
}

func TestIdiomConfirmerDoesNotConsultTheSwitch(t *testing.T) {
	store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit")}}
	enricher := &fakeEnricher{idiom: confirmedIdiom()}
	confirmer := &IdiomConfirmer{
		Store: store, Enricher: enricher,
		Idioms: &IdiomAvoidance{Index: &fakeIdiomIndex{entries: []idiom.Entry{mitDemHaus()}}, Enabled: func(string) bool { return false }},
	}

	confirmation, err := confirmer.Confirm(t.Context(), "owner", "de", "mit dem haus", "")

	require.NoError(t, err)
	assert.Equal(t, IdiomConfirmed, confirmation.Outcome, "the review passes switch-on")
	require.Len(t, enricher.idiomCards, 1)
}

func TestIdiomConfirmerReportsTheProviderOutcome(t *testing.T) {
	cases := map[string]struct {
		answer  enrichment.ContextualMeaning
		err     error
		outcome IdiomConfirmationOutcome
		reason  string
	}{
		"confirmed": {answer: confirmedIdiom(), outcome: IdiomConfirmed},
		"literal use": {
			answer:  enrichment.ContextualMeaning{Translation: "with the house", SentenceTranslation: "With the house.", UnresolvedKind: enrichment.ContextualGlossUnresolvedLiteralUse, UnresolvedReason: "literal"},
			outcome: IdiomLiteralUse, reason: domain.StudyOmissionLiteralUse,
		},
		"ambiguous": {
			answer:  enrichment.ContextualMeaning{SentenceTranslation: "With the house.", UnresolvedKind: enrichment.ContextualGlossUnresolvedAmbiguous, UnresolvedReason: "no sense"},
			outcome: IdiomAmbiguous, reason: domain.StudyOmissionMeaning,
		},
		"lemma mismatch stays unresolved": {
			answer:  enrichment.ContextualMeaning{SentenceTranslation: "With the house.", UnresolvedKind: enrichment.ContextualGlossUnresolvedLemmaMismatch, UnresolvedReason: "different lexeme"},
			outcome: IdiomUnresolved, reason: domain.StudyOmissionMeaning,
		},
		"an unknown kind stays unresolved": {
			answer:  enrichment.ContextualMeaning{SentenceTranslation: "With the house.", UnresolvedKind: enrichment.ContextualGlossUnresolvedKind("other"), UnresolvedReason: "unknown"},
			outcome: IdiomUnresolved, reason: domain.StudyOmissionMeaning,
		},
		"resolved without a cited sense is unresolved": {
			answer:  enrichment.ContextualMeaning{Gloss: "at home", SentenceTranslation: "At home."},
			outcome: IdiomUnresolved, reason: domain.StudyOmissionMeaning,
		},
		"an invalid evidence citation": {
			err: enrichment.ErrInvalidEvidenceCitation, outcome: IdiomInvalidResponse, reason: domain.StudyOmissionMeaning,
		},
		"an invalid translation response": {
			err: enrichment.ErrInvalidTranslationResponse, outcome: IdiomInvalidResponse,
		},
		"a provider error": {
			err: assert.AnError, outcome: IdiomProviderError,
		},
		"a provider that is not configured": {
			err: enrichment.ErrExternalNotConfigured, outcome: IdiomProviderError,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{idiomSentences: []persistence.StudyIdiomSentence{idiomSentence(otherBook, 1, "mit")}}
			enricher := &fakeEnricher{idiom: tc.answer, idiomErr: tc.err}
			confirmer := newIdiomConfirmer(store, enricher, &fakeIdiomIndex{entries: []idiom.Entry{mitDemHaus()}})

			confirmation, err := confirmer.Confirm(t.Context(), "owner", "de", "mit dem haus", "")

			assert.Equal(t, tc.outcome, confirmation.Outcome)
			assert.Equal(t, tc.reason, confirmation.Reason)
			if tc.err == nil || errors.Is(tc.err, enrichment.ErrInvalidEvidenceCitation) {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.err)
		})
	}
}
