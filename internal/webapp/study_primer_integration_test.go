//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPrimerMaterialIsPreparedFromUpcomingTextAndServesTheIntroduction is the
// Primer lane's essential path (ADR 0178 §6, spec #3646 story 6): Study
// prepares a Primer word's material from the sentence it is about to meet, and
// once a Read span covers that sentence the word is introduced as a new word
// with the same material and no second provider call.
func TestPrimerMaterialIsPreparedFromUpcomingTextAndServesTheIntroduction(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedBook("primer",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 2})
	// The Book is Started and is the Current reading, and nothing in it is Read
	// text yet, so its sentences are upcoming and unread.
	s.clearBookReadText(t, book)
	s.markStarted(t, book)
	s.seedCurrentReadingPosition(t, book, 0)
	// A word the learner looked up is never primed (ADR 0178 §3).
	s.seedWordLookups(t, book, "tisch", 1)

	signals, err := s.store.StudyPrimerSignals(s.ctx, s.owner.ID, "de", domain.PrimerSpanDefault)
	require.NoError(t, err)
	require.Equal(t, book.ID, signals.Source.BookID)
	require.NotEmpty(t, signals.Words)

	s.prepare("de")

	var primerJobs int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM river_job WHERE kind=$1 AND args->>'owner_id'=$2`,
		(study.PreparePrimerMaterialArgs{}).Kind(), s.owner.ID).Scan(&primerJobs))
	require.Positive(t, primerJobs, "the Primer lane queued its preparation job")

	primer, ok := s.materialByLemma()["haus"]
	require.True(t, ok, "the Primer lane prepared the word")
	require.Equal(t, domain.StudyMaterialReady, primer.State)
	assert.NotEmpty(t, primer.Sentence)
	assert.Empty(t, readRangesFor(s, book.ID), "the sentence is outside Read text when it is prepared")
	require.Equal(t, 1, providerCallsFor(s, "haus"), "one provider call prepares the Primer material")
	assert.Equal(t, domain.StudyMaterialPending, s.materialByLemma()["tisch"].State,
		"a looked-up word is not primed, and the new-word lane waits for Read text")
	assert.NotEmpty(t, s.materialByLemma()["tisch"].ReadingEvidenceFingerprint,
		"the new-word lane works its own window beside the Primer lane")

	// Reading the sentence makes it Read text. The new-word lane now introduces
	// the word with exactly the material the Primer lane prepared.
	s.readWholeBook(t, book)
	s.prepare("de")
	material := s.materialByLemma()["haus"]
	assert.Equal(t, primer.ID, material.ID, "the same material serves the introduction")
	assert.Equal(t, primer.Sentence, material.Sentence)
	assert.Equal(t, primer.Gloss, material.Gloss)
	require.Equal(t, 1, providerCallsFor(s, "haus"), "no second provider call")

	s.take()
	progress := s.progress()
	var haus *domain.StudyProgress
	for i := range progress {
		if progress[i].CanonicalLemma == "haus" {
			haus = &progress[i]
		}
	}
	require.NotNil(t, haus, "the word is introduced as a new word")
	assert.Equal(t, primer.Gloss, haus.LearnedMeaning, "the primed Gloss is the meaning learned")
}

// TestPrimerBatchDrillsAgainThenGotItToDone is the Primer step's essential path
// (ADR 0178 §4, §5; spec #3646 stories 1-5, 7-8, 15-22): after the reviews,
// Today offers a Primer batch from unread upcoming text; taking it serves its
// cards, an Again comes back later in the batch, and the day reaches Done with
// no Study progress written.
func TestPrimerBatchDrillsAgainThenGotItToDone(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedBook("primer-batch",
		testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "blume", UPOS: "NOUN", Occurrences: 2})
	// The Book is Started and the Current reading, and nothing in it is Read
	// text yet: its Primer words come from upcoming, unread text.
	s.clearBookReadText(t, book)
	s.markStarted(t, book)
	s.seedCurrentReadingPosition(t, book, 0)
	s.prepare("de")

	page := s.page()
	require.Contains(t, page, `id="study-primer-batch-heading"`, "Today offers a Primer batch after the reviews")
	require.Contains(t, page, `id="study-primer-offer"`)
	var batchID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT id::text FROM study_primer_batch WHERE owner_id=$1 AND language='de' AND outcome='offered' ORDER BY offered_at DESC, id DESC LIMIT 1`,
		s.owner.ID).Scan(&batchID))
	require.NotEmpty(t, batchID)

	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/batches/take", url.Values{"language": {"de"}, "batch": {batchID}}).Code)
	day := domain.StudyDay(s.clock.Now())
	cards, err := s.store.ListStudyPrimerCards(s.ctx, s.owner.ID, "de", day)
	require.NoError(t, err)
	require.Len(t, cards, 2)

	// The first card shows the citation headword and no sentence.
	page = s.page()
	require.Contains(t, page, `id="study-primer-headword"`)
	assert.NotContains(t, page, "study-card__sentence")
	assert.NotContains(t, page, "Anna ist nicht mit dem", "the material's sentence is never shown")

	// Again requeues the first card after the word the learner has not seen.
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {cards[0].ID}, "grade": {"again"},
	}).Code)
	page = s.page()
	require.Contains(t, page, `>Blume<`, "the unseen word comes before the Again")

	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {cards[1].ID}, "grade": {"got-it"},
	}).Code)
	page = s.page()
	require.Contains(t, page, `>Baum<`, "the Again card comes back later in its batch")

	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {cards[0].ID}, "grade": {"got-it"},
	}).Code)
	page = s.page()
	assert.NotContains(t, page, `id="study-primer-batch-heading"`, "no further batch is ready while every word is in today's")
	assert.Contains(t, page, `id="study-finished"`, "the day is Done once its Primer batch is answered")
	assert.Empty(t, s.progress(), "priming writes no Study progress")
	var reviews int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_review_log WHERE owner_id=$1`, s.owner.ID).Scan(&reviews))
	assert.Zero(t, reviews, "priming writes no review-log row")
}

// TestPrimerBatchDeclineAndCardDiscardReachTheirRoutes drives the Primer
// decline and discard form routes: declining the day's first offer uses one of
// its places, and discarding a taken card records the learner's answer.
func TestPrimerBatchDeclineAndCardDiscardReachTheirRoutes(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedBook("primer-routes",
		testutil.CorpusWord{Lemma: "stern", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "mond", UPOS: "NOUN", Occurrences: 2})
	s.clearBookReadText(t, book)
	s.markStarted(t, book)
	s.seedCurrentReadingPosition(t, book, 0)
	s.prepare("de")

	// Rendering Today records the day's first batch offer.
	s.page()
	first := s.offeredPrimerBatchID(t)
	require.Equal(t, http.StatusSeeOther,
		s.post("/study/primer/batches/decline", url.Values{"language": {"de"}, "batch": {first}}).Code)
	var outcome string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT outcome FROM study_primer_batch WHERE owner_id=$1 AND id=$2`, s.owner.ID, first).Scan(&outcome))
	assert.Equal(t, string(domain.StudyPrimerBatchDeclined), outcome, "the decline route records the offered batch's decline")

	// The next render offers the day's second batch.
	s.page()
	second := s.offeredPrimerBatchID(t)
	require.NotEqual(t, first, second, "the day offers another batch after a decline")
	require.Equal(t, http.StatusSeeOther,
		s.post("/study/primer/batches/take", url.Values{"language": {"de"}, "batch": {second}}).Code)
	cards, err := s.store.ListStudyPrimerCards(s.ctx, s.owner.ID, "de", domain.StudyDay(s.clock.Now()))
	require.NoError(t, err)
	require.NotEmpty(t, cards)

	require.Equal(t, http.StatusSeeOther,
		s.post("/study/primer/discards", url.Values{"language": {"de"}, "card": {cards[0].ID}}).Code)
	discards, err := s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, cards[0].StudyItem, discards[0].StudyItem, "the discard route records the card's word")
}

// offeredPrimerBatchID is the day's open Primer batch offer.
func (s *studyHarness) offeredPrimerBatchID(t *testing.T) string {
	t.Helper()
	var id string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT id::text FROM study_primer_batch WHERE owner_id=$1 AND language='de' AND outcome='offered' ORDER BY offered_at DESC, id DESC LIMIT 1`,
		s.owner.ID).Scan(&id))
	require.NotEmpty(t, id)
	return id
}

// readRangesFor is the Book's Read text in the harness's language.
func readRangesFor(s *studyHarness, bookID string) []domain.StudyReadRange {
	s.t.Helper()
	readText, err := s.store.StudyReadText(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	for _, book := range readText {
		if book.BookID == bookID {
			return book.Ranges
		}
	}
	return nil
}

// providerCallsFor counts the provider requests made for one lemma.
func providerCallsFor(s *studyHarness, lemma string) int {
	calls := 0
	for _, request := range s.provider.Requests() {
		if request.CanonicalLemma == lemma {
			calls++
		}
	}
	return calls
}

// markStarted records a Reading Book status for an analysed Book, without a
// qualifying Reading day, so the Book is Started.
func (s *studyHarness) markStarted(t *testing.T, book domain.Book) {
	t.Helper()
	digest := fmt.Sprintf("started%032x", time.Now().UnixNano())
	device, err := s.store.CreateDevice(s.ctx, s.owner.ID, "Palma", "started-"+digest, "keyhash")
	require.NoError(t, err)
	observed := time.Now().UTC()
	receipt, err := s.store.RecordBookStatuses(s.ctx, s.owner.ID, device.ID, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: digest, Title: book.Title, Authors: "Study"}},
		Statuses: []domain.BookStatusReport{{
			Digest: digest, Status: domain.BookStatusReading,
			StatusDate: observed.Format(time.DateOnly), ObservedAt: observed,
		}},
	}, observed)
	require.NoError(t, err)
	require.Equal(t, 1, receipt.Accepted)
	require.NoError(t, s.store.LinkUnlinkedDocument(s.ctx, s.owner.ID, digest, book.ID))
}
