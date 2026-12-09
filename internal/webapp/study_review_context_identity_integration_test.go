//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Review context belongs to a token. When the token stops identifying the
// word, its unused agreeing context is removed, as Study material is (ADR 0157
// §10, ADR 0154).

func TestStudyLemmaCorrectionOfAReviewContextsTokenRemovesIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	context := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))
	correctedAt := s.progressByID(word.ID).CorrectedAt

	s.decide(s.material(word.MaterialID).BookID, context.TargetWord, context.SentenceOrdinal, "correct", "hof")

	_, stored := s.contextByID(context.ID)
	assert.False(t, stored, "the token now belongs to another word, so its context is removed")
	assert.Equal(t, correctedAt, s.progressByID(word.ID).CorrectedAt, "the word was not re-introduced")
	assert.False(t, s.word("haus").Corrected())
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "the next Mature review does not show the other word's sentence")
}

func TestStudyOccurrenceExclusionOfAReviewContextsTokenRemovesIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	context := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))

	s.decide(s.material(word.MaterialID).BookID, context.TargetWord, context.SentenceOrdinal, "exclude", "")

	_, stored := s.contextByID(context.ID)
	assert.False(t, stored, "an excluded token is not an occurrence of the word")
}

func TestStudyAnalysisUpdateThatRelemmatizesAReviewContextsTokenRemovesIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	contexts := s.seedReviewContexts(word, 2)
	changed, kept := contexts[0], contexts[1]
	require.NotEqual(t, changed.SentenceOrdinal, kept.SentenceOrdinal)

	newRun := s.republish(s.material(word.MaterialID).BookID, "hof", changed.SentenceOrdinal)

	_, stored := s.contextByID(changed.ID)
	assert.False(t, stored, "the update gave the token another lemma")
	relocated := s.reviewedContext(kept.ID)
	assert.Equal(t, newRun, relocated.AnalysisRunID, "a token that keeps its lemma is still relocated")
	assert.Equal(t, kept.Sentence, relocated.Sentence)
}

func TestStudyUsedReviewContextOnACorrectedTokenStaysAsHistory(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	context := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	require.Equal(t, context.ID, card.Context.ID)
	s.gradeShown(card, "got-it")

	s.decide(s.material(word.MaterialID).BookID, context.TargetWord, context.SentenceOrdinal, "correct", "hof")

	assert.True(t, s.reviewedContext(context.ID).Used, "a used context is history and is kept")
}

func TestStudyDisagreeingReviewContextOnACorrectedTokenIsKept(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	agreeing := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))
	material := s.material(word.MaterialID)
	rows, err := s.store.Pool().Query(s.ctx, `
		SELECT t.sentence_ordinal, t.token_ordinal, t.surface, cs.sentence_text
		  FROM corpus_tokens t
		  JOIN corpus_sentences cs ON cs.owner_id = t.owner_id AND cs.analysis_run_id = t.analysis_run_id
		   AND cs.corpus_id = t.corpus_id AND cs.sentence_ordinal = t.sentence_ordinal
		 WHERE t.owner_id = $1 AND t.analysis_run_id = $2 AND t.corpus_id = $3
		   AND t.canonical_lemma = $4 AND t.upos = $5
		   AND t.sentence_ordinal NOT IN ($6, $7)
		 ORDER BY t.sentence_ordinal, t.token_ordinal LIMIT 1`,
		s.owner.ID, material.AnalysisRunID, material.CorpusID, word.CanonicalLemma, word.UPOS, material.SentenceOrdinal, agreeing.SentenceOrdinal)
	require.NoError(t, err)
	require.True(t, rows.Next(), "the Book holds another occurrence")
	var ordinal, token int64
	var surface, sentence string
	require.NoError(t, rows.Scan(&ordinal, &token, &surface, &sentence))
	rows.Close()
	require.NoError(t, s.store.RecordStudyReviewContext(s.ctx, s.owner.ID, domain.ReviewContextRecord{
		ProgressID: word.ID, Agreement: domain.LearnedMeaningDisagrees, Reason: domain.LearnedMeaningReasonDifferentMeaning,
		BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
		SentenceOrdinal: ordinal, TokenOrdinal: token,
		Sentence: sentence, TargetWord: surface, Gloss: "another meaning", SentenceTranslation: "A translation.",
		Form: domain.StudyContextForm{Surface: surface}, RankingStep: 3,
	}))
	disagreeing := s.reviewContextAtOrdinal(word, ordinal, token)

	s.decide(material.BookID, surface, ordinal, "correct", "hof")

	assert.Equal(t, domain.LearnedMeaningDisagrees, s.reviewedContext(disagreeing.ID).Agreement, "a disagreeing context is evidence and is kept")
}

// A decision on a shared span applies to its first word only (ADR 0150), so
// one recorded on the span leaves a context on a later word of it alone.
func TestStudyDecisionOnASharedSpanLeavesAContextOnItsLaterWordAlone(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	context := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))
	require.Positive(t, context.TokenOrdinal, "the context's token has a word before it")
	material := s.material(word.MaterialID)

	// The word before the context's token shares its span, as a Multiword
	// token's words do.
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE corpus_tokens p SET start_offset=t.start_offset, end_offset=t.end_offset
		  FROM corpus_tokens t
		 WHERE p.owner_id=$1 AND p.analysis_run_id=$2 AND p.corpus_id=$3 AND p.sentence_ordinal=$4 AND p.token_ordinal=$5 - 1
		   AND t.owner_id=p.owner_id AND t.analysis_run_id=p.analysis_run_id AND t.corpus_id=p.corpus_id
		   AND t.sentence_ordinal=p.sentence_ordinal AND t.token_ordinal=$5`,
		s.owner.ID, context.AnalysisRunID, context.CorpusID, context.SentenceOrdinal, context.TokenOrdinal)
	require.NoError(t, err)
	_, stored := s.contextByID(context.ID)
	require.True(t, stored, "sharing the span alone does not remove the context")
	for name, decision := range map[string]string{"a Lemma correction": `'hof', false`, "an exclusion": `NULL, true`} {
		t.Run(name, func(t *testing.T) {
			_, err = s.store.Pool().Exec(s.ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,excluded)
			SELECT t.owner_id, $5, t.corpus_id, t.analysis_run_id, cs.unit_id, t.start_offset, t.end_offset, `+decision+`
			  FROM corpus_tokens t
			  JOIN corpus_sentences cs ON cs.owner_id=t.owner_id AND cs.analysis_run_id=t.analysis_run_id
			   AND cs.corpus_id=t.corpus_id AND cs.sentence_ordinal=t.sentence_ordinal
			 WHERE t.owner_id=$1 AND t.analysis_run_id=$2 AND t.corpus_id=$3 AND t.sentence_ordinal=$4 AND t.token_ordinal=$6
			ON CONFLICT (owner_id, book_id, analysis_run_id, source_document_id, start_offset, end_offset)
			DO UPDATE SET canonical_lemma=EXCLUDED.canonical_lemma, excluded=EXCLUDED.excluded`,
				s.owner.ID, context.AnalysisRunID, context.CorpusID, context.SentenceOrdinal, material.BookID, context.TokenOrdinal)
			require.NoError(t, err)

			_, stored = s.contextByID(context.ID)
			require.True(t, stored, "a decision recorded for the span's first word does not reach its later word")
		})
	}
}
