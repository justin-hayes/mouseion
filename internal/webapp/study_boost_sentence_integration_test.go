//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hausMaterialBook is the Book the ready material of "haus" introduces it in.
func (s *studyHarness) hausMaterialBook() string {
	s.t.Helper()
	material, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	for _, item := range material {
		if item.CanonicalLemma == "haus" && item.State == domain.StudyMaterialReady {
			return item.BookID
		}
	}
	require.FailNow(s.t, "no ready material for haus")
	return ""
}

// A boosted word is introduced in a sentence of its Boost's Book, whichever of
// two Books the Corpus would otherwise favour (their sentences tie).
func TestBoostedWordIsIntroducedInItsBoostsBook(t *testing.T) {
	t.Parallel()
	for _, boosted := range []string{"first", "second"} {
		t.Run(boosted, func(t *testing.T) {
			s := newStudyHarness(t)
			books := map[string]domain.Book{
				"first":  s.seedBook("first", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2}),
				"second": s.seedBook("second", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2}),
			}
			_, status := s.boostBook(books[boosted])
			require.Equal(t, http.StatusSeeOther, status)

			s.startStudy()
			testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)
			assert.Equal(t, books[boosted].ID, s.hausMaterialBook())
		})
	}
}

// An item on two Boosts is introduced in the most recently boosted Book.
func TestWordOnTwoBoostsUsesTheMostRecentBoostsBook(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	first := s.seedBook("first", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	second := s.seedBook("second", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	_, status := s.boostBook(first)
	require.Equal(t, http.StatusSeeOther, status)
	s.clock.Advance(time.Hour)
	_, status = s.boostBook(second)
	require.Equal(t, http.StatusSeeOther, status)

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)
	assert.Equal(t, second.ID, s.hausMaterialBook())
}

// Material prepared before a Boost is taken keeps its sentence.
func TestBoostingDoesNotPrepareReadyMaterialAgain(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	first := s.seedBook("first", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	second := s.seedBook("second", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)
	before := s.hausMaterialBook()

	other := first
	if before == first.ID {
		other = second
	}
	_, status := s.boostBook(other)
	require.Equal(t, http.StatusSeeOther, status)
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	testutil.Eventually(t, 60*time.Second, "planning to settle", s.settled)
	assert.Equal(t, before, s.hausMaterialBook(), "the sentence is not chosen again for the new Boost")
}

// A boosted Idiom is introduced in a sentence of its Boost's Book.
func TestBoostedIdiomIsIntroducedInItsBoostsBook(t *testing.T) {
	t.Parallel()
	for _, boosted := range []string{"first", "second"} {
		t.Run(boosted, func(t *testing.T) {
			lookup := newFakeIdiomLookup(germanIdiom("mit dem haus"))
			s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), idioms: germanIdiomAvoidance(t, lookup, true)})
			books := map[string]domain.Book{
				"first":  s.seedBook("first", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2}),
				"second": s.seedBook("second", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2}),
			}
			for _, book := range books {
				s.buildIdiomCounts(book, lookup)
			}
			_, status := s.boostBook(books[boosted])
			require.Equal(t, http.StatusSeeOther, status)

			s.startStudy()
			testutil.Eventually(t, 60*time.Second, "material to settle", s.idiomSettled)
			material, ok := s.idiomMaterial()
			require.True(t, ok)
			assert.Equal(t, books[boosted].ID, material.BookID)
		})
	}
}

// An Idiom on two Boosts is introduced in the most recently boosted Book.
func TestIdiomOnTwoBoostsUsesTheMostRecentBoostsBook(t *testing.T) {
	t.Parallel()
	lookup := newFakeIdiomLookup(germanIdiom("mit dem haus"))
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), idioms: germanIdiomAvoidance(t, lookup, true)})
	first := s.seedBook("first", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	second := s.seedBook("second", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	s.buildIdiomCounts(first, lookup)
	s.buildIdiomCounts(second, lookup)
	_, status := s.boostBook(first)
	require.Equal(t, http.StatusSeeOther, status)
	s.clock.Advance(time.Hour)
	_, status = s.boostBook(second)
	require.Equal(t, http.StatusSeeOther, status)

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.idiomSettled)
	material, ok := s.idiomMaterial()
	require.True(t, ok)
	assert.Equal(t, second.ID, material.BookID)
}

// Idiom material prepared before a Boost is taken keeps its sentence.
func TestBoostingDoesNotPrepareReadyIdiomMaterialAgain(t *testing.T) {
	t.Parallel()
	lookup := newFakeIdiomLookup(germanIdiom("mit dem haus"))
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), idioms: germanIdiomAvoidance(t, lookup, true)})
	first := s.seedBook("first", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	second := s.seedBook("second", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	s.buildIdiomCounts(first, lookup)
	s.buildIdiomCounts(second, lookup)
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.idiomSettled)
	ready, ok := s.idiomMaterial()
	require.True(t, ok)

	other := first
	if ready.BookID == first.ID {
		other = second
	}
	_, status := s.boostBook(other)
	require.Equal(t, http.StatusSeeOther, status)
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	testutil.Eventually(t, 60*time.Second, "planning to settle", s.idiomSettled)
	after, ok := s.idiomMaterial()
	require.True(t, ok)
	assert.Equal(t, ready.ID, after.ID, "the material is not prepared again")
	assert.Equal(t, ready.BookID, after.BookID, "its sentence is not chosen again for the new Boost")
}
