//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
)

// A word the Current reading is about to need leads the other Started Book's
// word at equal memory state, and its card says where it is coming up.
func TestStudyKeepGoingUpcomingWordLeadsAndSaysWhy(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	current := s.seedBook("reading", testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 3})
	other := s.seedBook("other", testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 2})
	s.markStarted(t, other)
	s.seedCurrentReadingPosition(t, current, 0)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	upcoming := s.seedEarlyReview("anfang", 5)
	s.seedEarlyReview("zukunft", 5)

	page := s.keepGoingPage()
	assert.Contains(t, page, "Anfang", "the Current reading's word is the card shown")
	assert.Contains(t, page, "Coming up 3× in", "the card gives the Current reading's count")
	assert.Contains(t, page, "Study reading", "the reason names the Current reading's Book")
	assert.Contains(t, page, `<em lang="de">Study reading</em>`, "the title carries the Book's language")

	card := s.keepGoingCard(t)
	assert.Equal(t, upcoming.ID, card.ID, "the Current reading's word leads the other Started Book's at equal memory state")
}

// A Current reading that is not about to need the word names no Book, so the
// reason falls through to the Lookup count or the due date instead of saying
// "Coming up 0×".
func TestStudyKeepGoingReasonNamesNoBookWhenTheCurrentReadingDoesNotNeedTheWord(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	current := s.seedBook("reading", testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 3})
	s.seedCurrentReadingPosition(t, current, 0)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedEarlyReview("einsam", 5)

	page := s.keepGoingPage()
	assert.Contains(t, page, "Due in 5 days", "the reason falls through to the due date")
	assert.NotContains(t, page, "Coming up", "a Book that is not about to need the word is not named")
}

// A word the learner keeps looking up says so when no Started Book is about to
// need it.
func TestStudyKeepGoingLookedUpWordSaysWhy(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("library", testutil.CorpusWord{Lemma: "gesucht", UPOS: "NOUN", Occurrences: 2})
	s.seedWordLookups(t, book, "gesucht", 2)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedEarlyReview("gesucht", 5)

	page := s.keepGoingPage()
	assert.Contains(t, page, "You looked this up 2×")
	assert.NotContains(t, page, "Coming up", "a Lookup reason names no Book")
}

// A word with no reading evidence says when it is due.
func TestStudyKeepGoingWordWithNoReadingEvidenceSaysWhenItIsDue(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedEarlyReview("einsam", 5)

	page := s.keepGoingPage()
	assert.Contains(t, page, "Due in 5 days")
	assert.NotContains(t, page, "Coming up", "a word with no reading evidence names no Book")
	assert.NotContains(t, page, "You looked this up", "a word never looked up has no Lookup reason")
}

// A Keep going pull reads the language-wide reading signals once, the one read
// that weights every candidate and explains the card.
func TestStudyKeepGoingReadsTheReadingSignalsOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedEarlyReview("einmal", 5)
	s.seedEarlyReview("zweimal", 8)

	spy := &signalsSpyStudyStore{StudyStore: s.h.services.Store.Study}
	s.h.services.Store.Study = spy
	page := s.keepGoingPage()
	s.h.services.Store.Study = spy.StudyStore

	assert.Contains(t, page, `id="study-card-heading"`)
	assert.Equal(t, 1, spy.signalsReads, "one language-wide read per pull")
}
