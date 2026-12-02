//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// introducedLemmas are the lemmas the learner has taken, sorted.
func (s *studyHarness) introducedLemmas() []string {
	s.t.Helper()
	var lemmas []string
	for _, word := range s.progress() {
		lemmas = append(lemmas, word.CanonicalLemma)
	}
	slices.Sort(lemmas)
	return lemmas
}

// The Current reading orders nothing (ADR 0141): with one set, New-word
// batches follow frequency across the To Read Books, and switching it to
// another Book changes nothing.
func TestTheCurrentReadingOrdersNoNewWords(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	// The Current reading's words are rare and almost none are in study; the
	// library's are frequent. Frequency decides, so the library leads.
	var readingWords, libraryWords []string
	reading := make([]testutil.CorpusWord, 0, 12)
	for i := range 12 {
		lemma := fmt.Sprintf("rd%02d", i)
		readingWords = append(readingWords, lemma)
		reading = append(reading, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	library := make([]testutil.CorpusWord, 0, 22)
	for i := range 22 {
		lemma := fmt.Sprintf("lib%02d", i)
		libraryWords = append(libraryWords, lemma)
		library = append(library, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 5})
	}
	readingBook := s.seedBook("reading", reading...)
	s.seedBook("library", library...)
	// The Book the learner later switches to: rare words, none in study.
	var switchWords []string
	switchTo := make([]testutil.CorpusWord, 0, 12)
	for i := range 12 {
		lemma := fmt.Sprintf("zz%02d", i)
		switchWords = append(switchWords, lemma)
		switchTo = append(switchTo, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	switchBook := s.seedBook("second", switchTo...)
	// A Read Book is in the Corpus but adds no priority, however frequent.
	readBook := s.seedBook("finished", testutil.CorpusWord{Lemma: "mauer", UPOS: "NOUN", Occurrences: 500})
	require.NoError(t, s.store.MarkBookPreviouslyRead(s.ctx, s.owner.ID, readBook.ID))
	_, err := s.store.Pool().Exec(s.ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, s.owner.ID, readingBook.ID)
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	require.GreaterOrEqual(t, s.counts().Ready, 25, "the preparation window is ready")
	s.clock.Set(berlinTime(t, 25, 9, 0))

	s.page()
	s.take()
	first := slices.Clone(libraryWords[:10])
	assert.Equal(t, first, s.introducedLemmas(), "the library's frequent words come first, not the Current reading's")
	s.gradeAll()
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })

	// Switching the Current reading to the rare Book changes nothing: the next
	// batch is the next ten by frequency.
	_, err = s.store.Pool().Exec(s.ctx, `UPDATE primary_goals SET book_id=$2 WHERE owner_id=$1 AND language='de'`, s.owner.ID, switchBook.ID)
	require.NoError(t, err)
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.gradeAll()
	s.page()
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	s.take()
	got := s.introducedLemmas()
	assert.Len(t, got, 20)
	for _, lemma := range readingWords {
		assert.NotContains(t, got, lemma)
	}
	for _, lemma := range switchWords {
		assert.NotContains(t, got, lemma, "the new Current reading's words do not lead")
	}
	assert.NotContains(t, got, "mauer")
}
