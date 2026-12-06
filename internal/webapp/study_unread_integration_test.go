//go:build integration

package webapp

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// materialByLemma is each current material of the German learner, by lemma.
func (s *studyHarness) materialByLemma() map[string]domain.StudyMaterial {
	s.t.Helper()
	material, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	byLemma := make(map[string]domain.StudyMaterial, len(material))
	for _, item := range material {
		byLemma[item.CanonicalLemma] = item
	}
	return byLemma
}

// liveMaterialJobs is the number of preparation jobs River has not finished.
func (s *studyHarness) liveMaterialJobs() int {
	s.t.Helper()
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','retryable','scheduled','running')`,
		(study.PrepareMaterialArgs{}).Kind()).Scan(&n))
	return n
}

// materialJobCount is how many preparation jobs River has recorded for the material,
// finished or not.
func (s *studyHarness) materialJobCount(materialID string) int {
	s.t.Helper()
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM river_job WHERE kind=$1 AND args->>'material_id'=$2`,
		(study.PrepareMaterialArgs{}).Kind(), materialID).Scan(&n))
	return n
}

// jobsSettled reports that no planning or material job is still live.
func (s *studyHarness) jobsSettled() (bool, string) {
	if s.planJobs() > 0 || s.liveMaterialJobs() > 0 {
		return false, "jobs remain"
	}
	return true, ""
}

// unreadWaitingSettled reports that every job is done while a word is
// deliberately left pending because its only passing sentences are unread.
func (s *studyHarness) unreadWaitingSettled() (bool, string) {
	if ok, why := s.jobsSettled(); !ok {
		return false, why
	}
	counts := s.counts()
	return counts.Ready > 0 && counts.Preparing > 0, "material has not settled"
}

// moveCurrentReadingPosition moves the Book's Reading position to the sentence,
// as a later progress_sync report and its anchor would, and replaces the Book's
// Read text with the sentences before the new position. The Read text change is
// what makes a waiting word eligible to try again; the position itself still
// starts Upcoming text.
func (s *studyHarness) moveCurrentReadingPosition(t *testing.T, book domain.Book, sentence int64) {
	t.Helper()
	var runID, corpusID, unitID string
	var sentenceStart int64
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT cai.analysis_run_id::text, cai.corpus_id::text, cs.unit_id, cs.start_offset
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id=cai.owner_id AND cs.analysis_run_id=cai.analysis_run_id
   AND cs.corpus_id=cai.corpus_id
 WHERE cai.owner_id=$1 AND cai.book_id=$2 AND cs.sentence_ordinal=$3`,
		s.owner.ID, book.ID, sentence).Scan(&runID, &corpusID, &unitID, &sentenceStart))
	_, err := s.store.Pool().Exec(s.ctx, `
UPDATE reading_position_anchors a
   SET unit_id=$3, unit_offset=$4, sentence_ordinal=$5, precision='exact', resolved_at=now()
  FROM reading_position_reports r
 WHERE r.id=a.report_id AND r.owner_id=$1 AND r.book_id=$2`,
		s.owner.ID, book.ID, unitID, sentenceStart, sentence)
	require.NoError(t, err)
	s.clearBookReadText(t, book)
	if sentence > 0 && sentenceStart > 0 {
		s.seedBookReadSpan(t, book.ID, runID, corpusID, unitID, 0, sentenceStart)
	}
}

// A word is introduced from Read text, never from outside it. A word whose only
// passing sentences are outside Read text waits, and is prepared once a counting
// span covers a passing sentence (spec #3261, #3349).
func TestStudyNeverIntroducesAWordFromOutsideReadText(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},    // sentences 0, 1, 2
		testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 1}, // sentence 3
		testutil.CorpusWord{Lemma: "morgen", UPOS: "NOUN", Occurrences: 1},  // sentence 4
	)
	// Read: sentence 0. Unread: sentence 1 onward.
	s.seedCurrentReadingPosition(t, reading, 1)

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle with an unread word waiting", s.unreadWaitingSettled)

	material := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, material["haus"].State)
	assert.Equal(t, int64(0), material["haus"].SentenceOrdinal, "the read sentence is used, never an unread one")
	require.Equal(t, domain.StudyMaterialPending, material["zukunft"].State, "an unread-only word waits")
	assert.Empty(t, material["zukunft"].OmissionReason, "an unread-only word is not recorded unpreparable")
	require.Equal(t, domain.StudyMaterialPending, material["morgen"].State)

	// Move the Reading position past zukunft's sentence, and plan again.
	s.moveCurrentReadingPosition(t, reading, 4)
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	testutil.Eventually(t, 60*time.Second, "the word to be prepared once its sentence is read", func() (bool, string) {
		item, ok := s.materialByLemma()["zukunft"]
		return ok && item.State == domain.StudyMaterialReady, "zukunft is still preparing"
	})
	assert.Equal(t, int64(3), s.materialByLemma()["zukunft"].SentenceOrdinal,
		"the passing sentence is used once the position has moved")

	// Today says the still-unread word is being prepared, not skipped.
	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "being prepared", "a waiting word is being prepared, not skipped")
}

// A waiting word is not queued again while the language's Read text and current
// analyses are unchanged; a counting span over a passing sentence queues it
// exactly once more (spec #3261, issue #3314, #3349).
func TestStudyDoesNotRetryAWaitingWordWhileTheReadingEvidenceIsUnchanged(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},    // sentence 0, read
		testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 1}, // sentence 1, unread
		testutil.CorpusWord{Lemma: "morgen", UPOS: "NOUN", Occurrences: 1},  // sentence 2
	)
	s.seedCurrentReadingPosition(t, reading, 1)
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle with a word waiting", s.unreadWaitingSettled)

	waiting := s.materialByLemma()["zukunft"]
	require.Equal(t, domain.StudyMaterialPending, waiting.State, "the unread-only word waits")
	require.NotEmpty(t, waiting.ReadingEvidenceFingerprint, "the attempt's reading evidence is recorded")
	require.Equal(t, 1, s.materialJobCount(waiting.ID), "the first attempt is prepared")

	for range 3 {
		require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	}
	assert.Equal(t, 1, s.materialJobCount(waiting.ID), "later plans queue no further preparation while the reading is unchanged")
	assert.Equal(t, domain.StudyMaterialPending, s.materialByLemma()["zukunft"].State)

	// Move the Reading position past the word's sentence, then plan once.
	s.moveCurrentReadingPosition(t, reading, 2)
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	assert.Equal(t, 2, s.materialJobCount(waiting.ID), "the moved position queues the word exactly once more")

	testutil.Eventually(t, 60*time.Second, "the word to be prepared once its sentence is read", func() (bool, string) {
		item, ok := s.materialByLemma()["zukunft"]
		return ok && item.State == domain.StudyMaterialReady, "zukunft is still preparing"
	})
	assert.Equal(t, int64(1), s.materialByLemma()["zukunft"].SentenceOrdinal)
}

// An Idiom that waits for the same reason follows the word's rule: no later
// plan queues it while the reading evidence is unchanged, and a moved Reading
// position queues it exactly once more (issue #3314).
func TestStudyDoesNotRetryAWaitingIdiomWhileTheReadingEvidenceIsUnchanged(t *testing.T) {
	t.Parallel()
	lookup := newFakeIdiomLookup(germanIdiom("mit dem haus"))
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), idioms: germanIdiomAvoidance(t, lookup, true)})
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	s.buildIdiomCounts(reading, lookup)
	// Nothing is read, so both the word and the Idiom wait.
	s.seedCurrentReadingPosition(t, reading, 0)
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "preparation to settle with an Idiom waiting", s.jobsSettled)

	waiting, ok := s.idiomMaterial()
	require.True(t, ok)
	require.Equal(t, domain.StudyMaterialPending, waiting.State, "the unread-only Idiom waits")
	require.NotEmpty(t, waiting.ReadingEvidenceFingerprint, "the attempt's reading evidence is recorded")
	require.Equal(t, 1, s.materialJobCount(waiting.ID), "the first attempt is prepared")

	for range 3 {
		require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	}
	assert.Equal(t, 1, s.materialJobCount(waiting.ID), "later plans queue no further preparation while the reading is unchanged")

	s.moveCurrentReadingPosition(t, reading, 1)
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	assert.Equal(t, 2, s.materialJobCount(waiting.ID), "the moved position queues the Idiom exactly once more")

	testutil.Eventually(t, 60*time.Second, "the Idiom to be prepared once its sentence is read", func() (bool, string) {
		item, ok := s.idiomMaterial()
		return ok && item.State == domain.StudyMaterialReady, "the Idiom is still preparing"
	})
}

// With the whole head of the stream waiting, the preparation window reaches the
// next new words, so the learner is offered words while the waiting ones wait
// (issue #3315).
func TestStudyPreparesNewWordsWhileTheHeadOfTheStreamWaits(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(studyWindowWords...)}))
	// The read part holds words whose sentences are usable now.
	read := make([]testutil.CorpusWord, 0, 5)
	for _, lemma := range studyWindowWords[:5] {
		read = append(read, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	// The text outside Read text holds a whole window of words, each upcoming
	// twice in the Current reading, so they lead the stream and all of them wait.
	waiting := make([]testutil.CorpusWord, 0, domain.StudyPreparationWindow)
	for _, lemma := range studyWindowWords[5:] {
		waiting = append(waiting, testutil.CorpusWord{
			Lemma: lemma, UPOS: "NOUN", Occurrences: domain.UpcomingMinCount,
		})
	}
	book := s.seedBook("reading", append(read, waiting...)...)
	// Read the opening sentences only: every waiting word's sentences lie ahead.
	s.seedCurrentReadingPosition(t, book, int64(len(read)))
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "the waiting head to settle", s.jobsSettled)

	// The first plan could only know the waiting words after their attempts
	// recorded the reading evidence. They now fill a whole window.
	first := s.materialByLemma()
	firstStates := make([]domain.StudyMaterialState, 0, len(waiting))
	firstFingerprints := make([]string, 0, len(waiting))
	for _, word := range waiting {
		item := first[word.Lemma]
		firstStates = append(firstStates, item.State)
		firstFingerprints = append(firstFingerprints, item.ReadingEvidenceFingerprint)
	}
	require.Equal(t, slices.Repeat([]domain.StudyMaterialState{domain.StudyMaterialPending}, len(waiting)), firstStates,
		"every unread-only word waits")
	require.NotContains(t, firstFingerprints, "", "each waiting attempt records its reading evidence")
	require.Zero(t, s.counts().Ready, "the whole window was waiting")

	// The next plan reaches past the waiting head to the words after it.
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	testutil.Eventually(t, 60*time.Second, "the words after the waiting head to be prepared", func() (bool, string) {
		if ok, why := s.jobsSettled(); !ok {
			return false, why
		}
		return s.counts().Ready == len(read), "the words after the waiting head are not ready"
	})

	material := s.materialByLemma()
	readStates := make([]domain.StudyMaterialState, 0, len(read))
	offered := make([]string, 0, len(read))
	for _, word := range read {
		readStates = append(readStates, material[word.Lemma].State)
		offered = append(offered, word.Lemma)
	}
	assert.Equal(t, slices.Repeat([]domain.StudyMaterialState{domain.StudyMaterialReady}, len(read)), readStates,
		"the words after the waiting head are prepared")
	waitingStates := make([]domain.StudyMaterialState, 0, len(waiting))
	for _, word := range waiting {
		waitingStates = append(waitingStates, material[word.Lemma].State)
	}
	assert.Equal(t, slices.Repeat([]domain.StudyMaterialState{domain.StudyMaterialPending}, len(waiting)), waitingStates,
		"the unread-only words keep waiting")
	assert.ElementsMatch(t, offered, s.nextBatch(t), "Today offers the words prepared past the waiting head")
}

// A retry that changed reading evidence triggered is in progress, so it counts
// in the preparation window even if the evidence later returns to what it was
// when the word first waited (issue #3315).
func TestStudyCountsARetryInProgressWhenTheReadingEvidenceChanges(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},    // sentence 0, read
		testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 1}, // sentence 1, unread
	)
	s.seedCurrentReadingPosition(t, reading, 1)
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle with a word waiting", s.unreadWaitingSettled)

	waiting := s.materialByLemma()["zukunft"]
	require.Equal(t, domain.StudyMaterialPending, waiting.State)
	require.NotEmpty(t, waiting.ReadingEvidenceFingerprint)

	// Stop the worker so the retry stays queued, then change the reading
	// evidence again: the word is in progress until its job records an outcome.
	require.NoError(t, s.client.Stop(s.ctx))
	s.moveCurrentReadingPosition(t, reading, 0)
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))

	assert.Equal(t, 2, s.materialJobCount(waiting.ID), "the changed evidence queues exactly one retry")
	assert.Empty(t, s.materialByLemma()["zukunft"].ReadingEvidenceFingerprint,
		"a queued retry counts as in progress, not as waiting")
}
