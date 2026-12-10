//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// idiomRefreshHarness is an Idiom whose one candidate sentence the test can
// change.
type idiomRefreshHarness struct {
	*studyHarness
	lookup *fakeIdiomLookup
	book   domain.Book
}

// newIdiomRefreshHarness seeds a Book with exactly one sentence of each word,
// so the Idiom's sentence text is unique.
func newIdiomRefreshHarness(t *testing.T) *idiomRefreshHarness {
	t.Helper()
	lookup := newFakeIdiomLookup(germanIdiom("mit dem haus"))
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), idioms: germanIdiomAvoidance(t, lookup, true)})
	book := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.buildIdiomCounts(book, lookup)
	return &idiomRefreshHarness{studyHarness: s, lookup: lookup, book: book}
}

// publishChangedIdiomSentence publishes another analysis of the Book and gives
// the sentence holding the Idiom new text, as an Analysis update that changed
// its boundaries does. The Book's Idiom counts are rebuilt as publishing does.
func (h *idiomRefreshHarness) publishChangedIdiomSentence(old string) string {
	h.t.Helper()
	newRun := h.republish(h.book.ID, "")
	h.changeSentenceText(newRun, old, wholeSentence)
	h.buildIdiomCountsAt(h.book, h.lookup, idiomTestIndexVersion)
	return newRun
}

func TestStudyAnalysisUpdateThatChangesAnIdiomsSentenceRefreshesItInStudy(t *testing.T) {
	t.Parallel()
	h := newIdiomRefreshHarness(t)
	h.clock.Set(berlinTime(t, 25, 22, 0))
	h.preparedIdiom()
	h.introduceAllGotIt()
	h.clock.Set(berlinTime(t, 26, 9, 0))
	idiom := h.word("mit dem haus")
	original := h.material(idiom.MaterialID)
	calls := len(h.provider.idiomRequests())
	due := h.today().Remaining
	require.True(t, domain.StudyCardIsDue(idiom, h.clock.Now()))

	newRun := h.publishChangedIdiomSentence(original.Sentence)

	// Until its refresh is prepared the earlier card stays in use.
	h.page()
	kept := h.word("mit dem haus")
	assert.Equal(t, original.ID, kept.MaterialID)
	assert.Equal(t, original.Sentence, h.material(kept.MaterialID).Sentence)
	assert.True(t, domain.StudyCardIsDue(kept, h.clock.Now()))

	var refreshed domain.StudyProgress
	h.prepare("de")
	h.page()
	refreshed = h.word("mit dem haus")
	require.NotEqual(h.t, original.ID, refreshed.MaterialID, "the Idiom still has its earlier material")
	replacement := h.material(refreshed.MaterialID)
	assert.Equal(t, wholeSentence, replacement.Sentence, "the card shows the whole sentence")
	assert.Equal(t, newRun, replacement.AnalysisRunID, "from the same occurrence in the new run")
	assert.Equal(t, original.MatchedTokenOrdinals, replacement.MatchedTokenOrdinals, "from the same matched words")
	assert.Equal(t, original.TargetWord, replacement.TargetWord)
	assert.Equal(t, replacement.Gloss, refreshed.LearnedMeaning, "the new Gloss is the Learned meaning")
	assert.Equal(t, replacement.Cited, refreshed.LearnedCitations, "with its cited senses, entries and pin")
	assert.False(t, refreshed.Reintroducing)
	assert.False(t, refreshed.Corrected(), "a refresh never shows the Corrected mark")
	assert.True(t, refreshed.CorrectedAt.IsZero())
	assert.Equal(t, idiom.IntroducedAt, refreshed.IntroducedAt)
	assert.Equal(t, idiom.Memory, refreshed.Memory, "the FSRS state and due time are unchanged")
	assert.Len(t, h.provider.idiomRequests(), calls+1, "only the changed sentence is prepared again")
	assert.Equal(t, due, h.today().Remaining, "the Idiom is still due")
}
