//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"strings"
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

// TestTodayOffersNoPrimerBatchAndIsDoneWithoutThem is the retirement's
// essential path (ADR 0190 §1, §9): Today shows no Primer batch offer, is Done
// once its reviews are answered and its New-word batch is taken, and links
// quietly to Priming.
func TestTodayOffersNoPrimerBatchAndIsDoneWithoutThem(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	// A Started, Current-reading Book whose words are still upcoming is the
	// Priming source; a read Book supplies Today's New-word batch.
	primerBook := s.seedBook("primer-source",
		testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "fenster", UPOS: "NOUN", Occurrences: 2})
	s.clearBookReadText(t, primerBook)
	s.markStarted(t, primerBook)
	s.seedCurrentReadingPosition(t, primerBook, 0)
	s.seedBook("study-reading", studyWordPair()...)
	s.seedReviews(1, s.clock.Now())
	opened := getAs(t, s.h, "/de/study", s.cookies)
	require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, opened.Code)
	s.prepare("de")

	// The due review is Today's first work.
	s.gradeAll()
	page := s.page()
	require.NotContains(t, page, `id="study-primer-batch-heading"`, "Today offers no Primer batch")
	require.NotContains(t, page, `id="study-primer-offer"`)
	require.NotContains(t, page, `action="/study/primer/batches/take"`)

	// Take and answer the day's New-word batch; no priming is asked of it.
	s.take()
	s.gradeAll()
	done := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusSeeOther, done.Code)
	assert.Equal(t, "/study", done.Header().Get("Location"), "nothing is left to serve, so Today returns to the overview")
	page = getAs(t, s.h, "/de/study/details", s.cookies).Body.String()
	assert.NotContains(t, page, `id="study-primer-batch-heading"`)
	assert.Equal(t, 1, strings.Count(page, `class="study-overview__checklist"`), "details shows one Checklist link")
	assert.Contains(t, page, `href="/de/study/checklist"`)
	assert.Contains(t, page, `id="study-checklist-link-coming-up"`)
	assert.NotContains(t, page, `id="study-done-priming"`)
	assert.NotContains(t, page, `href="/de/study/priming"`)
	assert.NotContains(t, page, "Prime for upcoming reading")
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
