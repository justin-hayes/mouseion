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

// idiomMaterial is the learner's current Study material of the Idiom "mit dem
// haus", if any.
func (s *studyHarness) idiomMaterial() (domain.StudyMaterial, bool) {
	s.t.Helper()
	material, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	for _, item := range material {
		if item.IsIdiom() && item.CanonicalLemma == "mit dem haus" {
			return item, true
		}
	}
	return domain.StudyMaterial{}, false
}

// startStudy opens the page and prepares the words and the Idiom.
func (s *studyHarness) startStudy() {
	s.t.Helper()
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	s.prepare("de")
}

// startStudyRiver opens the page and starts the real River client, for a test
// that must observe a job between attempts: a provider answer that changes
// between two of them, or an item the page counts while its provider keeps
// failing. The prepare step leaves neither state to inspect, so these tests stay
// on the client (spec #3619 stories 16-17).
func (s *studyHarness) startStudyRiver() {
	s.t.Helper()
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	require.NoError(s.t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(s.t, "study River client", s.client.Stop)
}

// idiomStudyHarness seeds a Book where "haus" occurs in three sentences, each
// an occurrence of the Idiom "mit dem haus", and "buch" in two, and counts the
// Idiom candidates as the job does.
func idiomStudyHarness(t *testing.T, on bool) *studyHarness {
	t.Helper()
	lookup := newFakeIdiomLookup(germanIdiom("mit dem haus"))
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), idioms: germanIdiomAvoidance(t, lookup, on)})
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	s.buildIdiomCounts(book, lookup)
	return s
}

func TestStudyPreparesIdiomMaterialAlongsideWordsInStreamOrder(t *testing.T) {
	t.Parallel()
	s := idiomStudyHarness(t, true)
	s.startStudy()

	assert.Equal(t, []string{"haus", "mit dem haus", "buch"}, s.lemmasByReservation(),
		"an Idiom ranks by its candidate count among the words, a tie going to the word")
	item, ok := s.idiomMaterial()
	require.True(t, ok)
	assert.Equal(t, domain.StudyMaterialReady, item.State)
	assert.Equal(t, "the idiom mit dem haus", item.Gloss)
	assert.Equal(t, insideSentence, item.Sentence)
	assert.Equal(t, "mit dem haus", item.TargetWord)
	assert.Equal(t, domain.StudyCitations{SenseIDs: []string{"test-idiom/mit dem haus/1"}, EntryIDs: []string{"mit dem haus"}, DictionaryPin: "test-dictionary/1"}, item.Cited, "the Gloss cites the dictionary sense it rests on")
	assert.Equal(t, []int{3, 4, 5}, item.MatchedTokenOrdinals)
	assert.Equal(t, int64(3), item.TokenOrdinal)
	assert.NotEmpty(t, item.SentenceTranslation)
	assert.Equal(t, domain.StudyMaterialCounts{Ready: 3}, s.counts(), "Today counts the Idiom as an item")
	require.Len(t, s.provider.idiomRequests(), 1, "one request for the Idiom")

	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code, "ready Idiom material does not break Today")
	assert.Contains(t, page.Body.String(), "2 new words and 1 idiom are ready", "the Idiom is offered in batches with the words")
}

func TestStudySkipsAnIdiomWhoseSentenceIsLiteralOrAmbiguous(t *testing.T) {
	t.Parallel()
	for answer, reason := range map[idiomAnswer]string{idiomLiteralUse: domain.StudyOmissionLiteralUse, idiomAmbiguous: domain.StudyOmissionMeaning} {
		t.Run(string(answer), func(t *testing.T) {
			s := idiomStudyHarness(t, true)
			s.provider.answerIdioms("mit dem haus", answer)
			s.startStudy()

			item, ok := s.idiomMaterial()
			require.True(t, ok)
			assert.Equal(t, domain.StudyMaterialUnpreparable, item.State)
			assert.Equal(t, reason, item.OmissionReason)
			assert.Equal(t, domain.StudyMaterialCounts{Ready: 2, Unpreparable: 1}, s.counts(), "the words after it are prepared")
		})
	}
}

func TestStudyRetriesAnIdiomAfterAProviderFailure(t *testing.T) {
	t.Parallel()
	s := idiomStudyHarness(t, true)
	s.provider.answerIdioms("mit dem haus", idiomFailure)
	// This test's subject is the retry: the provider's answer changes between
	// two attempts, so the real River client works them.
	s.startStudyRiver()
	testutil.Eventually(t, 60*time.Second, "the provider to fail once", func() (bool, string) {
		if len(s.provider.idiomRequests()) > 0 {
			return true, ""
		}
		return false, "no idiom request yet; pending jobs: " + s.pendingStudyJobs()
	})
	item, ok := s.idiomMaterial()
	require.True(t, ok)
	assert.Equal(t, domain.StudyMaterialPending, item.State, "a provider failure is not recorded as an omission")

	s.provider.answerIdioms("mit dem haus", idiomConfirmed)
	testutil.Eventually(t, 90*time.Second, "the retry to succeed", func() (bool, string) {
		item, _ := s.idiomMaterial()
		if item.State == domain.StudyMaterialReady {
			return true, ""
		}
		return false, "the Idiom is not ready yet; pending jobs: " + s.pendingStudyJobs()
	})
}

func TestStudyPreparesNoIdiomWhileTheSwitchIsOff(t *testing.T) {
	t.Parallel()
	s := idiomStudyHarness(t, false)
	s.startStudy()

	assert.Equal(t, []string{"haus", "buch"}, s.lemmasByReservation())
	assert.Empty(t, s.provider.idiomRequests())
}

func TestStudyIdiomsFollowFrequencyWhateverTheCurrentReading(t *testing.T) {
	t.Parallel()
	lookup := newFakeIdiomLookup(germanIdiom("mit dem haus"))
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), idioms: germanIdiomAvoidance(t, lookup, true)})
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	library := s.seedBook("library", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 5}, testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 4})
	s.buildIdiomCounts(reading, lookup)
	s.buildIdiomCounts(library, lookup)

	s.startStudy()

	assert.Equal(t, []string{"buch", "baum", "haus", "mit dem haus"}, s.lemmasByReservation(),
		"the Current reading orders nothing: words and Idioms follow their frequency")
}

func TestStudyIdiomMaterialIgnoresExcludedOccurrences(t *testing.T) {
	t.Parallel()
	s := idiomStudyHarness(t, true)
	// The learner excluded "haus" from the first two sentences, so only the
	// third is a candidate of the Idiom.
	_, err := s.store.Pool().Exec(s.ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,excluded)
SELECT t.owner_id, cai.book_id, t.corpus_id, t.analysis_run_id, s.unit_id, t.start_offset, t.end_offset, NULL, true
  FROM corpus_tokens t
  JOIN corpus_sentences s ON s.owner_id=t.owner_id AND s.analysis_run_id=t.analysis_run_id AND s.corpus_id=t.corpus_id AND s.sentence_ordinal=t.sentence_ordinal
  JOIN current_analysis_identity cai ON cai.owner_id=t.owner_id AND cai.analysis_run_id=t.analysis_run_id
 WHERE t.owner_id=$1 AND t.surface='haus' AND t.sentence_ordinal < 2`, s.owner.ID)
	require.NoError(t, err)
	var book string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT book_id::text FROM current_analysis_identity WHERE owner_id=$1`, s.owner.ID).Scan(&book))
	s.buildIdiomCounts(domain.Book{ID: book}, newFakeIdiomLookup(germanIdiom("mit dem haus")))

	s.startStudy()
	item, ok := s.idiomMaterial()
	require.True(t, ok)
	assert.Equal(t, domain.StudyMaterialReady, item.State)
	assert.Equal(t, int64(2), item.SentenceOrdinal, "the excluded occurrences are not candidate sentences")
}
