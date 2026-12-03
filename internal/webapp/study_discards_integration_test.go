//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// discardForm is the form a card's Discard control submits.
func (s *studyHarness) discardForm(card domain.StudyProgress) url.Values {
	return url.Values{"language": {"de"}, "progress": {card.ID}, "reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {card.MaterialID}}
}

func (s *studyHarness) discards() []domain.StudyDiscard {
	s.t.Helper()
	discards, err := s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	return discards
}

func TestStudyDiscardingANewWordLeavesTheBatchAndIsNeverOfferedAgain(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.post("/study/batches/take", url.Values{"language": {"de"}})
	require.Len(t, s.progress(), 2)
	ledger := s.ledger()

	// The introduction card offers Discard beside Report, naming the word and
	// its part of speech.
	card := s.currentCard()
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, page, `id="study-discard"`)
	assert.Contains(t, page, `<span>Never study <strong lang="de">`+lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)+"</strong> (noun)<span class=\"sr-only\"> everywhere</span>")
	assert.Contains(t, page, `id="study-report"`, "beside Report, not in its place")

	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	remaining := s.progress()
	require.Len(t, remaining, 1, "the taken batch shrinks")
	assert.NotEqual(t, card.ID, remaining[0].ID)
	assert.Equal(t, ledger, s.ledger(), "nothing replaces it and the day's cap is untouched")
	assert.Empty(t, s.reviewLog(card.ID), "a discard is never a grade")
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, card.StudyItem, discards[0].StudyItem)
	assert.Equal(t, card.MaterialID, discards[0].MaterialID)

	// A repeated tap is the same discard.
	s.post("/study/discards", s.discardForm(card))
	assert.Len(t, s.discards(), 1)
	assert.Len(t, s.progress(), 1)

	// The next card is the other word.
	assert.Equal(t, remaining[0].ID, s.currentCard().ID)

	// A Book analysed later holds the discarded word again, and another part of
	// speech of its lemma, and a new word. Study prepares and offers the other
	// two but never the discarded identity.
	// Planning from the batch taken earlier has finished, so the new plan reads
	// the new Book.
	testutil.Eventually(t, 60*time.Second, "earlier planning to settle", func() (bool, string) { return s.settled() })
	materialBefore := len(s.lemmasByReservation())
	s.seedBook("later",
		testutil.CorpusWord{Lemma: card.CanonicalLemma, UPOS: "NOUN", Occurrences: 5},
		testutil.CorpusWord{Lemma: card.CanonicalLemma, UPOS: "VERB", Occurrences: 2},
		testutil.CorpusWord{Lemma: "kind", UPOS: "NOUN", Occurrences: 2})
	require.NoError(t, s.planner.EnqueueStudyPreparation(s.ctx, s.owner.ID, "de"))
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) {
		return s.settled()
	})
	assert.Len(t, s.lemmasByReservation(), materialBefore+2, "only the verb and the new noun are prepared")

	// Finish the remaining card, so Today offers the next batch.
	other := s.currentCard()
	s.post("/study/already-known", url.Values{"language": {"de"}, "progress": {other.ID}, "reps": {"0"}})
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	introduced := map[domain.StudyItem]bool{}
	for _, word := range s.progress() {
		introduced[word.StudyItem] = true
	}
	assert.False(t, introduced[card.StudyItem], "the discarded word is not introduced again")
	assert.True(t, introduced[domain.WordItem("de", card.CanonicalLemma, "VERB", "")], "another part of speech of the same lemma is still offered")
	assert.True(t, introduced[domain.WordItem("de", "kind", "NOUN", "")])
}

func TestStudyDiscardIsRefusedForAStaleOrForeignCard(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.post("/study/batches/take", url.Values{"language": {"de"}})
	card := s.currentCard()

	stale := s.discardForm(card)
	stale.Set("reps", "4")
	s.post("/study/discards", stale)
	assert.Empty(t, s.discards(), "a card answered since it was shown is not discarded")
	assert.Len(t, s.progress(), 2)

	assert.Equal(t, http.StatusBadRequest, s.post("/study/discards", url.Values{"language": {"de"}, "progress": {card.ID}, "reps": {"x"}}).Code)
	assert.Equal(t, http.StatusNotFound, s.post("/study/discards", url.Values{"language": {"de"}, "progress": {"00000000-0000-4000-8000-000000000001"}, "reps": {"0"}}).Code)
	forged := perform(t, s.h, http.MethodPost, "/study/discards", func() url.Values { f := s.discardForm(card); f.Set("csrf_token", "forged"); return f }(), s.cookies)
	assert.Equal(t, http.StatusForbidden, forged.Code)
	assert.Empty(t, s.discards())

	// A word already graded is offered Discard on its review card; see
	// study_discards_review_integration_test.go.
}

func TestStudyDiscardingAWordIsNeverMature(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.post("/study/batches/take", url.Values{"language": {"de"}})
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)

	for _, word := range s.progress() {
		assert.False(t, domain.IsStudyMature(word), "a discard claims no knowledge")
		assert.NotEqual(t, card.StudyItem, word.StudyItem)
	}
}

// Candidates are effective identities, so an occurrence a confirmed Lemma
// correction moves onto the Discarded identity is the Discarded item: it is
// passed over like any other occurrence of it.
func TestStudyLemmaCorrectionOntoADiscardedWordIsStillDiscarded(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "hof", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	hof := s.word("hof")
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(hof)).Code)

	candidate := func(item domain.StudyItem) (domain.StudyCandidate, bool) {
		stream, err := s.store.GetStudyStream(s.ctx, s.owner.ID, "de")
		require.NoError(t, err)
		for _, c := range stream.Ordered(nil) {
			if c.StudyItem == item {
				return c, true
			}
		}
		return domain.StudyCandidate{}, false
	}
	hofBefore, ok := candidate(hof.StudyItem)
	require.True(t, ok, "the stream still holds the Discarded identity")

	// Confirm a Lemma correction of one "buch" occurrence onto "hof".
	occurrences, err := s.store.ListLemmaReviewOccurrences(s.ctx, s.owner.ID, bookID, "buch")
	require.NoError(t, err)
	require.NotEmpty(t, occurrences)
	confirmLemmaDecisionForm(t, s.h, s.owner.ID, bookID, "buch", "correct", "hof", occurrences[0].ID())

	hofAfter, ok := candidate(hof.StudyItem)
	require.True(t, ok)
	assert.Greater(t, hofAfter.Occurrences, hofBefore.Occurrences, "the correction moved an occurrence onto the Discarded identity")

	reports, err := s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	stream, err := s.store.GetStudyStream(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	for _, offered := range domain.WithoutStudyProgress(stream.Ordered(nil), nil, domain.StudyUnofferedIdentities(reports, s.discards())) {
		assert.NotEqual(t, hof.StudyItem, offered.StudyItem, "the corrected occurrence is Discarded, so it is not offered")
	}
	assert.Len(t, s.discards(), 1)
}
