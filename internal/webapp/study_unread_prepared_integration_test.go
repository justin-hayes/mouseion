//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// materialSuperseded reports whether the material record is kept but no longer
// current, as SupersedeStudyMaterial leaves it for the review log.
func (s *studyHarness) materialSuperseded(materialID string) bool {
	s.t.Helper()
	var superseded bool
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT superseded_at IS NOT NULL FROM study_material WHERE owner_id=$1 AND id=$2`,
		s.owner.ID, materialID).Scan(&superseded))
	return superseded
}

// readBookSentence gives the Book a counting Read span over one sentence of its
// current analysis, so that sentence is Read text and every other sentence of
// the Book stays outside it.
func (s *studyHarness) readBookSentence(t *testing.T, book domain.Book, sentence int64) {
	t.Helper()
	var runID, corpusID, unitID string
	var start, end int64
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT cai.analysis_run_id::text, cai.corpus_id::text, cs.unit_id, cs.start_offset, cs.end_offset
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id=cai.owner_id AND cs.analysis_run_id=cai.analysis_run_id
   AND cs.corpus_id=cai.corpus_id
 WHERE cai.owner_id=$1 AND cai.book_id=$2 AND cs.sentence_ordinal=$3`,
		s.owner.ID, book.ID, sentence).Scan(&runID, &corpusID, &unitID, &start, &end))
	s.seedBookReadSpan(t, book.ID, runID, corpusID, unitID, start, end)
}

// A word prepared from a Book's Read text keeps its material when that sentence
// leaves Read text: the material stays ready but is never offered, and no
// provider is called. Once a Read span covers another sentence holding the word,
// the learner has met it there, and the material is prepared again from that
// sentence (ADR 0178 §6; spec #3261, #3349).
func TestStudyKeepsMaterialOutsideReadTextUntilTheWordIsMet(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	s.seedBook("library", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.startStudy()

	before := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, before["haus"].State)
	assert.Equal(t, int64(0), before["haus"].SentenceOrdinal, "the Book's Read text may supply any passing sentence")

	// The sentence is Read text, so a plan replaces nothing.
	s.prepare("de")
	assert.Equal(t, before["haus"].ID, s.materialByLemma()["haus"].ID,
		"a sentence in Read text is allowed")

	// The position moves and replaces the Book's Read text: the prepared
	// sentence is now outside it.
	s.seedCurrentReadingPosition(t, reading, 0)

	// Before a plan runs, the batch must not offer the sentence from outside
	// Read text.
	assert.Equal(t, []string{"buch"}, s.nextBatch(t),
		"a ready material outside Read text is not offered, and other ready words fill the batch")

	// The word has no Read-text sentence yet, so it keeps its material and is
	// not prepared again.
	calls := s.provider.Calls()
	s.prepare("de")
	kept := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, kept["haus"].State, "the unmet word keeps its material")
	assert.Equal(t, before["haus"].ID, kept["haus"].ID)
	assert.False(t, s.materialSuperseded(before["haus"].ID), "kept material stays current")
	assert.Equal(t, calls, s.provider.Calls(), "a kept word calls no provider")

	// The learner reads another sentence holding the word, so the material is
	// prepared again from the sentence they met.
	s.readBookSentence(t, reading, 1)
	s.prepare("de")

	after := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, after["haus"].State)
	assert.NotEqual(t, before["haus"].ID, after["haus"].ID, "the word met elsewhere is prepared again")
	assert.Equal(t, int64(1), after["haus"].SentenceOrdinal, "from the sentence the learner met")
	assert.True(t, s.materialSuperseded(before["haus"].ID), "the superseded record is kept for the review log")
	assert.Equal(t, calls+1, s.provider.Calls(), "a re-prepared word calls the provider once")
}

// A To Read Book with no counting Read span has no Read text, so its word waits;
// a new counting span covering its sentence makes the word eligible to try
// again, even though the Book is still To Read (spec #3349).
func TestStudyWaitsForAWordInAToReadBookWithNoReadTextUntilASpanCoversIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("toread", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.clearBookReadText(t, book)
	s.startStudy()
	waiting := s.materialByLemma()["haus"]
	require.Empty(t, waiting.OmissionReason, "a Book with no Read text does not make the word unpreparable")

	// A counting span covers the sentence. A new span is new reading evidence,
	// so the next plan tries the word again.
	s.readWholeBook(t, book)
	s.prepare("de")
	assert.Equal(t, int64(0), s.materialByLemma()["haus"].SentenceOrdinal)
}

// A word already in study keeps its material even when that sentence is now
// outside Read text: the no-spoiler rule is for new material only (spec #3261,
// #3349).
func TestStudyDoesNotReplaceAnInStudyWordsMaterialOutsideReadText(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.startStudy()

	before := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, before["haus"].State)
	s.page()
	s.take()
	require.Len(t, s.progress(), 1, "haus is in study")
	// Let the plan the take queued finish before the Reading position moves, so
	// the direct plan below is the only one running.
	s.prepare("de")

	s.seedCurrentReadingPosition(t, reading, 0)
	s.prepare("de")

	after := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, after["haus"].State)
	assert.Equal(t, before["haus"].ID, after["haus"].ID, "an in-study word keeps its material")
	assert.False(t, s.materialSuperseded(before["haus"].ID), "the no-spoiler rule never supersedes in-study material")
}
