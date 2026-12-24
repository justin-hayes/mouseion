//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// preparedBook seeds an analyzed Book, opens Study and prepares every word's
// material. It returns the Book's ID.
func (s *studyHarness) preparedBook(words ...testutil.CorpusWord) string {
	s.t.Helper()
	book := s.seedBook("reading", words...)
	s.page()
	s.prepare("de")
	s.clearTodayPlan()
	return book.ID
}

// word is the learner's progress for one lemma.
func (s *studyHarness) word(lemma string) domain.StudyProgress {
	s.t.Helper()
	for _, item := range s.progress() {
		if item.CanonicalLemma == lemma {
			return item
		}
	}
	s.t.Fatalf("%s is not in study", lemma)
	return domain.StudyProgress{}
}

// material is one Study material record.
func (s *studyHarness) material(id string) domain.StudyMaterial {
	s.t.Helper()
	item, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, id)
	require.NoError(s.t, err)
	return item
}

// decide drives the shared Lemma decision workflow for the occurrence of
// the word's surface form that is in the given sentence.
func (s *studyHarness) decide(bookID, surface string, sentence int64, decision, lemma string) {
	s.t.Helper()
	occurrences, err := s.store.ListLemmaReviewOccurrences(s.ctx, s.owner.ID, bookID, surface)
	require.NoError(s.t, err)
	for _, occurrence := range occurrences {
		if occurrence.SentenceOrdinal == sentence {
			confirmLemmaDecisionForm(s.t, s.h, s.owner.ID, bookID, surface, decision, lemma, occurrence.ID())
			return
		}
	}
	s.t.Fatalf("no occurrence of %s in sentence %d", surface, sentence)
}

func TestStudyCorrectionReintroducesAWordInNewMaterialAndKeepsItsProgress(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	s.introduceAllGotIt()
	haus := s.word("haus")
	original := s.material(haus.MaterialID)
	require.EqualValues(t, 1, haus.Memory.Reps)

	// The learner confirms that the sentence Study introduced the word in
	// actually held another word.
	s.decide(bookID, "haus", original.SentenceOrdinal, "correct", "hof")
	s.clock.Advance(24 * time.Hour)
	assert.Equal(t, 2, s.today().Remaining, "both words are due at the start of the next Study day")
	// The other word comes first and its sentence is still valid.
	require.Equal(t, s.word("buch").ID, s.currentCard().ID)
	s.grade(s.word("buch"), "got-it")

	// Opening Study checks the word that is due next: its sentence no longer
	// belongs to it, so the review waits for new material. It does not hold the
	// finish line open while it has nothing to show.
	page := s.page()
	waiting := s.word("haus")
	assert.True(t, waiting.Reintroducing, "its material was replaced")
	assert.Equal(t, haus.MaterialID, waiting.MaterialID)
	assert.Equal(t, haus.Memory, waiting.Memory, "the FSRS state is unchanged")
	assert.Contains(t, s.detailsPage("de"), "waiting for a new sentence after a correction")
	assert.True(t, s.today().Finished, "a review without material does not hold the finish line open")
	assert.NotContains(t, page, original.Sentence, "the corrected sentence is not shown")

	// The study job prepares the replacement; the next visit moves the word
	// onto it.
	s.prepare("de")
	s.page()
	reintroduced := s.word("haus")
	replacement := s.material(reintroduced.MaterialID)
	assert.NotEqual(t, original.SentenceOrdinal, replacement.SentenceOrdinal, "the new sentence is another occurrence")
	assert.Equal(t, domain.StudyMaterialReady, replacement.State)
	assert.Equal(t, replacement.Gloss, reintroduced.LearnedMeaning, "the learned meaning is re-anchored to the new Gloss")
	assert.True(t, reintroduced.Corrected(), "the card is marked as corrected")
	assert.False(t, reintroduced.Reintroducing)
	assert.Equal(t, haus.Memory, reintroduced.Memory, "the FSRS state, due time and counts are unchanged")
	assert.Equal(t, haus.IntroducedAt, reintroduced.IntroducedAt)
	assert.Len(t, s.reviewLog(haus.ID), 1, "the review history is kept")

	card := s.currentCard()
	require.Equal(t, haus.ID, card.ID)
	page = getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, page, `id="study-corrected"`, "the card says it was corrected")
	assert.Contains(t, page, replacement.TargetWord)

	// The word the correction points to is never put into study.
	for _, item := range s.progress() {
		assert.NotEqual(t, "hof", item.CanonicalLemma)
	}
	s.grade(card, "got-it")
	assert.False(t, s.word("haus").Corrected(), "answering the card clears the mark")
	assert.Len(t, s.reviewLog(haus.ID), 2)
}

func TestStudyReintroducesAWordWhoseSentenceUsesAParticle(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "fort", UPOS: "ADV", Occurrences: 2})
	s.introduceAllGotIt()
	fort := s.word("fort")
	original := s.material(fort.MaterialID)
	require.Equal(t, domain.StudyMaterialReady, original.State)

	// A later Analysis update keeps the introducing occurrence's locator and
	// tags it a Separable particle, so it is not an Eligible occurrence of the
	// adverb in the Book's current analysis.
	s.republish(bookID)
	located, err := s.store.StudyOccurrenceLocator(s.ctx, s.owner.ID, original.Source())
	require.NoError(t, err)
	current, err := s.store.StudyOccurrenceSentence(s.ctx, s.owner.ID, located)
	require.NoError(t, err)
	tag, err := s.store.Pool().Exec(s.ctx, `
UPDATE corpus_tokens SET dependency='compound:prt'
 WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND sentence_ordinal=$4 AND token_ordinal=$5`,
		s.owner.ID, current.Occurrence.AnalysisRunID, current.Occurrence.CorpusID, current.Occurrence.SentenceOrdinal, current.Occurrence.TokenOrdinal)
	require.NoError(t, err)
	require.EqualValues(t, 1, tag.RowsAffected(), "exactly the introducing occurrence becomes a Separable particle in the current analysis")

	s.clock.Advance(24 * time.Hour)
	page := s.page()
	waiting := s.word("fort")
	assert.True(t, waiting.Reintroducing, "material whose occurrence is ineligible is replaced")
	assert.Equal(t, fort.MaterialID, waiting.MaterialID)
	assert.Equal(t, fort.Memory, waiting.Memory, "the scheduling state is unchanged")
	assert.Contains(t, s.detailsPage("de"), "waiting for a new sentence after a correction")
	assert.NotContains(t, page, original.Sentence, "the particle sentence is not shown")

	// Preparation takes the remaining free-adverb occurrence.
	s.prepare("de")
	s.page()
	reintroduced := s.word("fort")
	replacement := s.material(reintroduced.MaterialID)
	assert.NotEqual(t, original.SentenceOrdinal, replacement.SentenceOrdinal, "the new material comes from the valid occurrence")
	assert.Equal(t, domain.StudyMaterialReady, replacement.State)
	assert.Equal(t, "fort", replacement.TargetWord)
	assert.Equal(t, replacement.Gloss, reintroduced.LearnedMeaning, "the learned meaning is re-anchored to the new Gloss")
	assert.True(t, reintroduced.Corrected(), "the card is marked as corrected")
	assert.False(t, reintroduced.Reintroducing)
	assert.Equal(t, fort.Memory, reintroduced.Memory, "the FSRS state, due time and counts are unchanged")
	assert.Equal(t, fort.IntroducedAt, reintroduced.IntroducedAt)
	assert.Len(t, s.reviewLog(fort.ID), 1, "the review history is kept")
}

// republish simulates an Analysis update that publishes a new run of the Book
// under the same extraction: every sentence is copied with its ordinal shifted,
// so only the token's place in its unit says it is the same occurrence.
func (s *studyHarness) republish(bookID string) string {
	s.t.Helper()
	return s.republishIn("de", bookID)
}

// republishIn is republish for a Book in any language.
func (s *studyHarness) republishIn(language, bookID string) string {
	s.t.Helper()
	exec := func(query string, args ...any) {
		_, err := s.store.Pool().Exec(s.ctx, query, args...)
		require.NoError(s.t, err)
	}
	var runID, corpusID, sourceID, newRun, newCorpus string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT analysis_run_id::text, source_material_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, bookID).Scan(&runID, &sourceID))
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT corpus_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`, s.owner.ID, runID).Scan(&corpusID))
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
		SELECT owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity||'-update','completed',now() FROM analysis_runs WHERE owner_id=$1 AND id=$2 RETURNING id::text`, s.owner.ID, runID).Scan(&newRun))
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `INSERT INTO corpora(owner_id,source_material_id,artifact_hash,status,analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count)
		SELECT owner_id,source_material_id,artifact_hash,'complete',analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count FROM corpora WHERE owner_id=$1 AND id=$2 RETURNING id::text`, s.owner.ID, corpusID).Scan(&newCorpus))
	exec(`UPDATE corpora SET analysis_run_id=$1 WHERE owner_id=$2 AND id=$3`, newRun, s.owner.ID, newCorpus)
	exec(`UPDATE analysis_runs SET corpus_id=$1 WHERE owner_id=$2 AND id=$3`, newCorpus, s.owner.ID, newRun)
	const shift = 10
	exec(`INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset)
		SELECT owner_id,$3,$4,unit_id,sentence_ordinal+$5,sentence_text,start_offset,end_offset FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, s.owner.ID, runID, newRun, newCorpus, shift)
	exec(`INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset,lexical_discriminator,headword)
		SELECT owner_id,language,$3,$4,sentence_ordinal+$5,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset,lexical_discriminator,headword FROM corpus_tokens WHERE owner_id=$1 AND analysis_run_id=$2`, s.owner.ID, runID, newRun, newCorpus, shift)
	exec(`UPDATE book_current_analyses SET analysis_run_id=$3 WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, bookID, newRun)
	tx, err := s.store.Pool().Begin(s.ctx)
	require.NoError(s.t, err)
	require.NoError(s.t, persistence.BuildVocabularyBrowseCountsTx(s.ctx, tx, s.owner.ID, bookID, sourceID, newRun, newCorpus, language))
	require.NoError(s.t, tx.Commit(s.ctx))
	// The new analysis has no placements from the Book's Read spans yet; place
	// them over the copied sentences as the placement job would, so Read text
	// follows the analysis.
	var unitID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 LIMIT 1`,
		s.owner.ID, newRun, newCorpus).Scan(&unitID))
	s.seedWholeBookReadText(s.t, bookID, newRun, newCorpus, unitID)
	return newRun
}

// TestStudyCorrectionCheckValidatesTheReturningWordBeforeItIsServed holds that
// the correction check verifies the word the day plan actually selects: a
// returning Again word ahead of an earlier-due fresh review. Its Introducing
// occurrence became a Separable particle in the current analysis, so the stale
// sentence is replaced before it is served and the fresh review follows.
func TestStudyCorrectionCheckValidatesTheReturningWordBeforeItIsServed(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.sevenReviewsDue()
	studyDay := "2026-11-26"
	page := s.page()
	plan := s.dayPlan("de", studyDay)
	require.Len(t, plan.Items, 7)
	firstLemma := plan.Items[0].Item.CanonicalLemma
	first := s.progressByLemma(firstLemma)
	original := s.material(first.MaterialID)
	require.Equal(t, domain.StudyMaterialReady, original.State)

	require.Equal(t, http.StatusSeeOther, s.gradePlanCardAs(page, "again").Code)
	for i := 1; i <= 5; i++ {
		page = s.page()
		require.Equal(t, s.progressByLemma(plan.Items[i].Item.CanonicalLemma).ID, pageProgressID(t, page), "fresh plan entry %d", i)
		require.Equal(t, http.StatusSeeOther, s.gradePlanCardAs(page, "got-it").Code)
	}
	plan = s.dayPlan("de", studyDay)
	require.Equal(t, 6, plan.AnswerCount)
	require.Equal(t, 2, plan.Remaining())
	returning := s.progressByLemma(firstLemma)

	// The returning word's introducing token becomes a Separable particle in
	// the Book's current analysis while the last fresh review stays valid.
	tag, err := s.store.Pool().Exec(s.ctx, `
UPDATE corpus_tokens SET dependency='compound:prt'
 WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND sentence_ordinal=$4 AND token_ordinal=$5`,
		s.owner.ID, original.AnalysisRunID, original.CorpusID, original.SentenceOrdinal, original.TokenOrdinal)
	require.NoError(t, err)
	require.EqualValues(t, 1, tag.RowsAffected(), "exactly the returning word's introducing occurrence becomes a Separable particle")

	page = s.page()
	returned := s.word(firstLemma)
	assert.True(t, returned.Reintroducing, "the returning word's particle material is replaced")
	assert.Equal(t, original.ID, returned.MaterialID)
	assert.Equal(t, returning.Memory, returned.Memory, "the FSRS state is kept")
	assert.NotContains(t, page, original.Sentence, "the stale Separable particle sentence is not served")
	fresh := s.progressByLemma(plan.Items[6].Item.CanonicalLemma)
	assert.Equal(t, fresh.ID, pageProgressID(t, page), "the fresh due review is served after the returning word is checked")
}

// TestStudyCorrectionCheckContinuesToTheNextPlannedWord holds that a word the
// correction check changed leaves the next planned word checked too, so no card
// with a stale Separable particle sentence is served.
func TestStudyCorrectionCheckContinuesToTheNextPlannedWord(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedBook(
		testutil.CorpusWord{Lemma: "fort", UPOS: "ADV", Occurrences: 2},
		testutil.CorpusWord{Lemma: "gut", UPOS: "ADV", Occurrences: 2},
	)
	s.introduceAllGotIt()
	s.clock.Advance(24 * time.Hour)
	for _, lemma := range []string{"fort", "gut"} {
		material := s.material(s.word(lemma).MaterialID)
		tag, err := s.store.Pool().Exec(s.ctx, `
UPDATE corpus_tokens SET dependency='compound:prt'
 WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND sentence_ordinal=$4 AND token_ordinal=$5`,
			s.owner.ID, material.AnalysisRunID, material.CorpusID, material.SentenceOrdinal, material.TokenOrdinal)
		require.NoError(t, err)
		require.EqualValues(t, 1, tag.RowsAffected(), "%s's introducing occurrence becomes a Separable particle", lemma)
	}

	_ = s.page()
	for _, lemma := range []string{"fort", "gut"} {
		assert.True(t, s.word(lemma).Reintroducing, "%s is re-introduced from another Eligible occurrence", lemma)
	}
}
