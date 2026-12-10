//go:build integration

package webapp

import (
	"testing"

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

// materialJobCount is how many preparation jobs River has recorded for the
// material, finished or not.
func (s *studyHarness) materialJobCount(materialID string) int {
	s.t.Helper()
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM river_job WHERE kind=$1 AND args->>'material_id'=$2`,
		(study.PrepareMaterialArgs{}).Kind(), materialID).Scan(&n))
	return n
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

// A To Read Book with no counting Read span has no Read text, so its word is
// not offered; a new counting span covering its sentence makes the word
// available even though the Book is still To Read (spec #3349).
func TestStudyWaitsForAWordInAToReadBookWithNoReadTextUntilASpanCoversIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("toread", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.clearBookReadText(t, book)
	s.startStudy()

	waiting := s.materialByLemma()["haus"]
	require.Equal(t, domain.StudyMaterialPending, waiting.State, "the word waits for a read sentence")
	require.Empty(t, waiting.OmissionReason, "a Book with no Read text does not make the word unpreparable")
	assert.NotContains(t, s.nextBatch(t), "haus", "a word outside Read text is not offered")

	// A counting span covers the sentence. A new span is new reading evidence,
	// so the next plan tries the word again.
	s.readWholeBook(t, book)
	s.prepare("de")

	require.Equal(t, domain.StudyMaterialReady, s.materialByLemma()["haus"].State,
		"the word is prepared once its sentence is read")
	assert.Equal(t, int64(0), s.materialByLemma()["haus"].SentenceOrdinal)
	assert.Contains(t, s.nextBatch(t), "haus", "the word is offered once its sentence is read")
}

// A waiting word is not queued again while the language's Read text and
// current analyses are unchanged; a changed reading evidence queues it exactly
// once more, and the retry counts as in progress until its job records a new
// outcome (spec #3261, issue #3314, #3315).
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

	waiting := s.materialByLemma()["zukunft"]
	require.Equal(t, domain.StudyMaterialPending, waiting.State, "the unread-only word waits")
	require.NotEmpty(t, waiting.ReadingEvidenceFingerprint, "the attempt's reading evidence is recorded")
	require.Equal(t, 1, s.materialJobCount(waiting.ID), "the first attempt is prepared")

	for range 3 {
		require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	}
	assert.Equal(t, 1, s.materialJobCount(waiting.ID), "later plans queue no further preparation while the reading is unchanged")
	assert.Equal(t, domain.StudyMaterialPending, s.materialByLemma()["zukunft"].State)

	// Move the Reading position past the word's sentence, then plan once. The
	// queued retry is in progress, so it counts even if the evidence returns.
	s.moveCurrentReadingPosition(t, reading, 2)
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	assert.Equal(t, 2, s.materialJobCount(waiting.ID), "the moved position queues the word exactly once more")
	assert.Empty(t, s.materialByLemma()["zukunft"].ReadingEvidenceFingerprint,
		"a queued retry counts as in progress, not as waiting")

	// Working the retry prepares the word and records the new evidence.
	s.prepare("de")
	require.Equal(t, domain.StudyMaterialReady, s.materialByLemma()["zukunft"].State,
		"the word is prepared once its sentence is read")
	assert.Equal(t, int64(1), s.materialByLemma()["zukunft"].SentenceOrdinal)
}
