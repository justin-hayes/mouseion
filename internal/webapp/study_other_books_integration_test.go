//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// markStarted records the Reading Book status that makes an analysed Book
// Started without a qualifying Reading day, so it is another Started Book
// rather than the Current reading.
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

// A word upcoming repeatedly in another Started Book follows the Current
// reading's upcoming words and leads the library's frequency order; its
// introduction names that Book (spec #3261, tier 3).
func TestAnotherStartedBooksUpcomingWordsFollowTheCurrentReading(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{
		"de": aboveFloor(append([]string{"anfang", "zukunft"}, libraryLemmas...)...),
	}))
	current := s.seedBook("reading", testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 3})
	other := s.seedBook("other", testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 2})
	// Neither Started Book can supply an introducing sentence (the reading is at
	// its start, the other has no anchor), so the Library supplies one already
	// read (spec #3261).
	s.seedBook("library", append(libraryWords(),
		testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 1})...)
	s.markStarted(t, other)
	s.seedCurrentReadingPosition(t, current, 0)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, readingDrivenSettle, "material to settle", func() (bool, string) { return s.settled() })
	s.clock.Set(berlinTime(t, 25, 9, 0))

	assert.Equal(t, append([]string{"anfang", "zukunft"}, libraryLemmas[:8]...), s.nextBatch(t),
		"the Current reading's word leads, then the other Started Book's, then frequency decides")

	s.page()
	s.take()
	// Answer the earlier cards until the other Book's word is the card shown.
	for range 10 {
		card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
		require.NoError(t, err)
		if card.Progress.CanonicalLemma == "zukunft" {
			break
		}
		s.grade(card.Progress, "got-it")
	}
	page := s.page()
	assert.Contains(t, page, "zukunft", "the other Book's word is the card shown")
	assert.Contains(t, page, "Coming up 2× in", "the introduction says why the other Book's word was offered")
	assert.Contains(t, page, "Study other", "the reason names the other Started Book, not the Current reading")
	assert.Contains(t, page, `<em lang="de">Study other</em>`, "the title carries the Book's language")
	assert.Contains(t, page, "Show answer", "the reason is on the question side")
}

// The Current reading is one across every study language (ADR 0155) but orders
// only in its own (spec #3261): while it is in Italian, the German stream has no
// tier 1 or 2, and the German Started Book's upcoming words fall in tier 3 with
// its title on the introduction card.
func TestACurrentReadingInAnotherLanguageLeavesTheStartedBooksInTierThree(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{
		"de": aboveFloor(append([]string{"zukunft"}, libraryLemmas...)...),
	}))
	italian := s.seedBookIn("it", "lettura", testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 3})
	started := s.seedBook("started", testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 2})
	// The Started Book has no anchor, so its words have no sentence already
	// read; the Library supplies one (spec #3261).
	s.seedBook("library", append(libraryWords(),
		testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 1})...)
	s.markStarted(t, started)
	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, italian.ID)
	current, err := s.store.GetCurrentReadingAcrossLanguages(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.Equal(t, italian.ID, current.BookID, "the Italian Book with a qualifying Reading day is the one Current reading")

	signals, err := s.store.StudyReadingSignals(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, signals.CurrentBookID, "a Current reading in another language gives German no tier 1 or 2")
	assert.Empty(t, signals.UpcomingCurrent, "a Current reading in another language gives German no tier 1 or 2")
	require.Len(t, signals.UpcomingOther, 1, "the German Started Book's upcoming text places its words in tier 3")
	assert.Equal(t, started.ID, signals.UpcomingOther[0].BookID, "tier 3 holds the German Started Book")

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, readingDrivenSettle, "material to settle", func() (bool, string) { return s.settled() })
	s.clock.Set(berlinTime(t, 25, 9, 0))

	assert.Equal(t, append([]string{"zukunft"}, libraryLemmas[:9]...), s.nextBatch(t),
		"the Started Book's upcoming word leads, then frequency decides")

	s.page()
	s.take()
	// Answer the earlier cards until the Started Book's word is the card shown.
	for range 10 {
		card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
		require.NoError(t, err)
		if card.Progress.CanonicalLemma == "zukunft" {
			break
		}
		s.grade(card.Progress, "got-it")
	}
	page := s.page()
	assert.Contains(t, page, "zukunft", "the Started Book's word is the card shown")
	assert.Contains(t, page, "Coming up 2× in", "the introduction says why the word was offered")
	assert.Contains(t, page, `<em lang="de">Study started</em>`, "the reason names the German Started Book")
	assert.NotContains(t, page, "Study lettura", "the reason never names the Current reading in another language")
}
