//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wholeSentence is the sentence an Analysis update gives the word haus when it
// puts the fragment back together.
const wholeSentence = "Gestern war Anna nicht mit dem haus da."

// currentMaterialByLemma is the learner's current ready material for a lemma.
func (s *studyHarness) currentMaterialByLemma(lemma string) domain.StudyMaterial {
	s.t.Helper()
	material, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	for _, item := range material {
		if item.CanonicalLemma == lemma && item.State == domain.StudyMaterialReady {
			return item
		}
	}
	s.t.Fatalf("no ready material for %s", lemma)
	return domain.StudyMaterial{}
}

// cardSentence is the material's sentence as the card shows it, with the target
// word marked.
func cardSentence(material domain.StudyMaterial) string {
	mark := `<mark class="study-card__target">` + material.TargetWord + `</mark>`
	return strings.Replace(material.Sentence, material.TargetWord, mark, 1)
}

// changeSentenceText rewrites the sentence in an analysis run as an Analysis
// update whose boundaries changed does.
func (s *studyHarness) changeSentenceText(runID, from, to string) {
	s.t.Helper()
	tag, err := s.store.Pool().Exec(s.ctx, `UPDATE corpus_sentences SET sentence_text=$4 WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_text=$3`, s.owner.ID, runID, from, to)
	require.NoError(s.t, err)
	require.EqualValues(s.t, 1, tag.RowsAffected(), "the old sentence is in the new run once")
}

func TestStudyAnalysisUpdateThatChangesTheSentenceRepreparesAWordNotYetIntroduced(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	require.Empty(t, s.progress(), "neither word is introduced yet")
	original := s.currentMaterialByLemma("haus")
	unchanged := s.currentMaterialByLemma("buch")
	calls := s.provider.Calls()

	// The Analysis update changes the sentence that holds haus's token but not
	// buch's.
	newRun := s.republish(bookID, "")
	s.changeSentenceText(newRun, original.Sentence, wholeSentence)
	s.page()
	testutil.Eventually(t, 60*time.Second, "the changed sentence to be prepared again", func() (bool, string) {
		return s.settled()
	})

	refreshed := s.currentMaterialByLemma("haus")
	assert.NotEqual(t, original.ID, refreshed.ID, "the material from the fragment is replaced")
	assert.Equal(t, wholeSentence, refreshed.Sentence, "the new material names the whole sentence")
	assert.Equal(t, newRun, refreshed.AnalysisRunID)
	assert.Equal(t, unchanged.ID, s.currentMaterialByLemma("buch").ID, "an unchanged sentence keeps its material")
	assert.Equal(t, calls+1, s.provider.Calls(), "only the changed sentence is prepared again")
	assert.Empty(t, s.progress(), "refreshing a word not yet introduced creates no Study progress")

	// The word is introduced from the newly prepared material.
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	haus := s.word("haus")
	assert.Equal(t, refreshed.ID, haus.MaterialID)
	for s.currentCard().ID != haus.ID {
		s.grade(s.currentCard(), "got-it")
	}
	page := s.page()
	assert.Contains(t, page, cardSentence(refreshed), "the New-word card shows the whole sentence")
	assert.NotContains(t, page, original.Sentence, "the fragment is never shown")
}

// This pins ticket #3219's boundary: a word in study keeps its material when
// its sentence changes. The in-study refresh (#3220) will change this test.
func TestStudyAnalysisUpdateThatChangesTheSentenceLeavesAWordInStudyAlone(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.introduceAllGotIt()
	haus := s.word("haus")
	original := s.material(haus.MaterialID)
	calls := s.provider.Calls()

	// The Analysis update changes the sentence the word was introduced from.
	newRun := s.republish(bookID, "")
	s.changeSentenceText(newRun, original.Sentence, wholeSentence)
	s.clock.Advance(24 * time.Hour)
	s.page()
	// The other word's review comes first; show the word whose sentence changed.
	for s.currentCard().ID != haus.ID {
		s.grade(s.currentCard(), "got-it")
	}
	page := s.page()

	kept := s.word("haus")
	assert.Equal(t, haus.MaterialID, kept.MaterialID, "the material of a word in study is kept")
	assert.Equal(t, original.Sentence, s.material(kept.MaterialID).Sentence, "its sentence is not refreshed by this ticket")
	assert.Equal(t, newRun, s.material(kept.MaterialID).AnalysisRunID, "the occurrence still names the new analysis")
	assert.False(t, kept.Reintroducing)
	assert.Equal(t, haus.Memory, kept.Memory)
	assert.Equal(t, calls, s.provider.Calls(), "no provider is asked")
	assert.Contains(t, page, cardSentence(original))
	assert.NotContains(t, page, wholeSentence)
}
