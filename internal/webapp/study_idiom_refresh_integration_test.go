//go:build integration

package webapp

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// idiomRefreshHarness is an Idiom whose one candidate sentence the test can
// change, with the language's switch it can turn off.
type idiomRefreshHarness struct {
	*studyHarness
	lookup *fakeIdiomLookup
	book   domain.Book
	on     *atomic.Bool
}

// newIdiomRefreshHarness seeds a Book with exactly one sentence of each word,
// so the Idiom's sentence text is unique.
func newIdiomRefreshHarness(t *testing.T) *idiomRefreshHarness {
	t.Helper()
	lookup := newFakeIdiomLookup(germanIdiom("mit dem haus"))
	avoidance := germanIdiomAvoidance(t, lookup, true)
	var on atomic.Bool
	on.Store(true)
	enabled := avoidance.Enabled
	avoidance.Enabled = func(language string) bool { return on.Load() && enabled(language) }
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), idioms: avoidance})
	book := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.buildIdiomCounts(book, lookup)
	return &idiomRefreshHarness{studyHarness: s, lookup: lookup, book: book, on: &on}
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

func TestStudyAnalysisUpdateThatChangesAnIdiomsSentenceRepreparesItBeforeIntroduction(t *testing.T) {
	t.Parallel()
	h := newIdiomRefreshHarness(t)
	h.preparedIdiom()
	require.Empty(t, h.progress(), "the Idiom is not introduced yet")
	original, ok := h.idiomMaterial()
	require.True(t, ok)
	unchanged := h.currentMaterialByLemma("buch")
	calls := len(h.provider.idiomRequests())

	newRun := h.publishChangedIdiomSentence(original.Sentence)
	h.page()
	testutil.Eventually(t, 60*time.Second, "the changed Idiom sentence to be prepared again", func() (bool, string) {
		return h.settled()
	})

	refreshed, ok := h.idiomMaterial()
	require.True(t, ok)
	assert.NotEqual(t, original.ID, refreshed.ID, "the material from the fragment is replaced")
	assert.Equal(t, wholeSentence, refreshed.Sentence, "the new material names the whole sentence")
	assert.Equal(t, newRun, refreshed.AnalysisRunID)
	assert.Equal(t, unchanged.ID, h.currentMaterialByLemma("buch").ID, "an unchanged sentence keeps its material")
	assert.Len(t, h.provider.idiomRequests(), calls+1, "only the changed sentence is prepared again")
	assert.Empty(t, h.progress(), "re-preparing an Idiom not yet introduced creates no Study progress")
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
	testutil.Eventually(t, 60*time.Second, "the Idiom to be refreshed", func() (bool, string) {
		h.page()
		refreshed = h.word("mit dem haus")
		return refreshed.MaterialID != original.ID, "the Idiom still has its earlier material"
	})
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

func TestStudyFailedIdiomRefreshKeepsTheEarlierCardAndDoesNotLoop(t *testing.T) {
	t.Parallel()
	h := newIdiomRefreshHarness(t)
	h.clock.Set(berlinTime(t, 25, 22, 0))
	h.preparedIdiom()
	h.introduceAllGotIt()
	h.clock.Set(berlinTime(t, 26, 9, 0))
	idiom := h.word("mit dem haus")
	original := h.material(idiom.MaterialID)

	// The refresh's sentence uses the words literally, so it cannot be prepared.
	h.provider.answerIdioms("mit dem haus", idiomLiteralUse)
	h.publishChangedIdiomSentence(original.Sentence)
	h.page()
	testutil.Eventually(t, 60*time.Second, "the Idiom refresh to fail", func() (bool, string) {
		h.page()
		refreshes, err := h.store.ListStudyRefreshes(h.ctx, h.owner.ID, "de")
		require.NoError(t, err)
		return len(refreshes) == 1 && refreshes[0].State == domain.StudyMaterialUnpreparable, "the refresh has not failed yet"
	})
	kept := h.word("mit dem haus")
	assert.Equal(t, original.ID, kept.MaterialID, "the earlier card stays current")
	assert.False(t, kept.Reintroducing)
	assert.Equal(t, idiom.Memory, kept.Memory)
	assert.Equal(t, idiom.LearnedMeaning, kept.LearnedMeaning)

	calls := len(h.provider.idiomRequests())
	for range 3 {
		h.page()
	}
	assert.Len(t, h.provider.idiomRequests(), calls, "the same evidence does not loop provider calls")
	assert.Equal(t, original.ID, h.word("mit dem haus").MaterialID)
	refreshes, err := h.store.ListStudyRefreshes(h.ctx, h.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, refreshes, 1)
	assert.Equal(t, domain.StudyMaterialUnpreparable, refreshes[0].State)
}

func TestStudyIdiomRefreshDoesNotRunWhileTheSwitchIsOff(t *testing.T) {
	t.Parallel()
	h := newIdiomRefreshHarness(t)
	h.clock.Set(berlinTime(t, 25, 22, 0))
	h.preparedIdiom()
	h.introduceAllGotIt()
	h.clock.Set(berlinTime(t, 26, 9, 0))
	original := h.material(h.word("mit dem haus").MaterialID)
	calls := len(h.provider.idiomRequests())
	haus := h.word("haus").MaterialID

	h.on.Store(false)
	h.publishChangedIdiomSentence(original.Sentence)
	// The word "haus" shares the Idiom's sentence and is refreshed whatever
	// the switch says. Its refresh is reserved by the same planning that would
	// start the Idiom's, so once the word has moved onto its refresh that
	// planning has run.
	testutil.Eventually(t, 60*time.Second, "the word sharing the sentence to be refreshed", func() (bool, string) {
		h.page()
		return h.word("haus").MaterialID != haus, "haus still has its earlier material"
	})

	kept := h.material(h.word("mit dem haus").MaterialID)
	assert.Equal(t, original.ID, kept.ID, "an Idiom whose switch is off keeps its material")
	assert.Equal(t, original.Sentence, kept.Sentence)
	assert.Len(t, h.provider.idiomRequests(), calls, "no provider is asked")
	refreshes, err := h.store.ListStudyRefreshes(h.ctx, h.owner.ID, "de")
	require.NoError(t, err)
	for _, refresh := range refreshes {
		assert.NotEqual(t, original.ID, refresh.MaterialID, "no refresh starts for the Idiom while the switch is off")
	}
}

func TestStudyAnalysisUpdateThatKeepsAnIdiomsSentenceLeavesItAlone(t *testing.T) {
	t.Parallel()
	h := newIdiomRefreshHarness(t)
	h.clock.Set(berlinTime(t, 25, 22, 0))
	h.preparedIdiom()
	h.introduceAllGotIt()
	h.clock.Set(berlinTime(t, 26, 9, 0))
	original := h.material(h.word("mit dem haus").MaterialID)
	calls := len(h.provider.idiomRequests())

	// An Analysis update re-publishes the Book without changing the sentence.
	h.republish(h.book.ID, "")
	h.buildIdiomCountsAt(h.book, h.lookup, idiomTestIndexVersion)
	h.page()
	testutil.Eventually(t, 60*time.Second, "planning to settle", func() (bool, string) {
		h.page()
		return h.settled()
	})

	kept := h.material(h.word("mit dem haus").MaterialID)
	assert.Equal(t, original.ID, kept.ID, "an unchanged sentence keeps its material")
	assert.Equal(t, original.Sentence, kept.Sentence)
	assert.Len(t, h.provider.idiomRequests(), calls, "no provider is asked")
	assert.False(t, h.word("mit dem haus").Corrected())
}
