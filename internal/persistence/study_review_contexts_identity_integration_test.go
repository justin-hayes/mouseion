//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Review context belongs to a token. When the token stops identifying the
// word, its unused agreeing context is removed, as Study material is (ADR 0157
// §10, ADR 0154). These hold the SQL behaviour; the fixture store keeps its own
// identity rules.

// reviewContextOccurrence is one stored occurrence of the seeded word, in the
// Book's current analysis.
type reviewContextOccurrence struct {
	sentenceOrdinal, tokenOrdinal int64
	sentence, surface             string
	start, end                    int64
}

// reviewContextIdentitySeed is one German Book holding "haus" twice, and a
// Mature word for it with a Review context on each occurrence.
type reviewContextIdentitySeed struct {
	ctx         context.Context
	store       *PostgresStore
	owner       string
	book        domain.Book
	source      domain.SourceMaterial
	unit        string
	run, corpus string
	progressID  string
	materialID  string
	contexts    []domain.ReviewContext
	occurrences []reviewContextOccurrence
}

// newReviewContextIdentitySeed seeds one book, its analysis, a Mature word and
// a ready Review context at both of the word's occurrences.
func newReviewContextIdentitySeed(t *testing.T, name string) *reviewContextIdentitySeed {
	t.Helper()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, name)
	require.NoError(t, err)
	unit := domain.EPUBUnitID(0, "chapter")
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Identity", "review-context-identity", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Das Haus steht. Ein Haus am See.", 0, 32),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, reviewContextIdentitySentences(unit))
	var run, corpus string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT analysis_run_id::text, corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`,
		owner.ID, book.ID).Scan(&run, &corpus))

	var materialID, progressID string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state) VALUES ($1, 'de', 'haus', 'NOUN', 'pending') RETURNING id::text`,
		owner.ID).Scan(&materialID))
	require.NoError(t, store.Pool().QueryRow(ctx,
		`INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
		 VALUES ($1, 'de', 'haus', 'NOUN', $2, $3, 'a house', 'review', $4, 30, 5, 30, 1, $3) RETURNING id::text`,
		owner.ID, materialID, time.Now().Add(-48*time.Hour), time.Now().Add(time.Hour)).Scan(&progressID))

	seed := &reviewContextIdentitySeed{
		ctx: ctx, store: store, owner: owner.ID, book: book, source: source, unit: unit,
		run: run, corpus: corpus, progressID: progressID, materialID: materialID,
		occurrences: []reviewContextOccurrence{
			{sentenceOrdinal: 0, tokenOrdinal: 1, sentence: "Das Haus steht.", surface: "Haus", start: 4, end: 8},
			{sentenceOrdinal: 1, tokenOrdinal: 1, sentence: "Ein Haus am See.", surface: "Haus", start: 20, end: 24},
		},
	}
	for _, occurrence := range seed.occurrences {
		seed.record(t, occurrence, domain.LearnedMeaningAgrees, domain.LearnedMeaningReasonSameMeaning)
	}
	seed.contexts = seed.contextsNow(t)
	require.Len(t, seed.contexts, 2)
	return seed
}

// record stores one assessed occurrence of the seeded word.
func (s *reviewContextIdentitySeed) record(t *testing.T, occurrence reviewContextOccurrence, agreement domain.LearnedMeaningAgreement, reason domain.LearnedMeaningReason) {
	t.Helper()
	require.NoError(t, s.store.RecordStudyReviewContext(s.ctx, s.owner, domain.ReviewContextRecord{
		ProgressID: s.progressID, Agreement: agreement, Reason: reason,
		BookID: s.book.ID, AnalysisRunID: s.run, CorpusID: s.corpus,
		SentenceOrdinal: occurrence.sentenceOrdinal, TokenOrdinal: occurrence.tokenOrdinal,
		Sentence: occurrence.sentence, TargetWord: occurrence.surface, Gloss: "a house", SentenceTranslation: "A translation.",
		SentenceTranslationTargets: []string{"translation"},
		Form:                       domain.StudyContextForm{Surface: occurrence.surface}, RankingStep: 3,
	}))
}

// contextsNow reads the word's Review contexts after the store's usability
// rules.
func (s *reviewContextIdentitySeed) contextsNow(t *testing.T) []domain.ReviewContext {
	t.Helper()
	contexts, err := s.store.ListStudyReviewContexts(s.ctx, s.owner, "de", "")
	require.NoError(t, err)
	return contexts
}

// contextAt returns the stored context on the occurrence.
func (s *reviewContextIdentitySeed) contextAt(t *testing.T, occurrence reviewContextOccurrence) domain.ReviewContext {
	t.Helper()
	for _, item := range s.contextsNow(t) {
		if item.SentenceOrdinal == occurrence.sentenceOrdinal && item.TokenOrdinal == occurrence.tokenOrdinal {
			return item
		}
	}
	t.Fatalf("no review context at sentence %d token %d", occurrence.sentenceOrdinal, occurrence.tokenOrdinal)
	return domain.ReviewContext{}
}

// decide records a Lemma correction or an Occurrence exclusion on the span.
func (s *reviewContextIdentitySeed) decide(t *testing.T, occurrence reviewContextOccurrence, lemma string, excluded bool) {
	t.Helper()
	var canonical, profile, version any = lemma, "de", "1"
	if excluded {
		canonical, profile, version = nil, nil, nil
	}
	_, err := s.store.Pool().Exec(s.ctx, `
		INSERT INTO occurrence_lemma_corrections
			(owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset,
			 canonical_lemma, normalization_profile, normalization_version, excluded)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		s.owner, s.book.ID, s.corpus, s.run, s.unit, occurrence.start, occurrence.end, canonical, profile, version, excluded)
	require.NoError(t, err)
}

// use records that a graded review showed the context.
func (s *reviewContextIdentitySeed) use(t *testing.T, contextID string) {
	t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `
		INSERT INTO study_review_log
			(owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind, review_context_id)
		VALUES ($1, $2, $3, 'got-it', $4::timestamptz, $4::date, '{"state":"review"}'::jsonb, '{"state":"review"}'::jsonb, 'review-context', $5)`,
		s.owner, s.progressID, s.materialID, time.Now().Add(-time.Hour), contextID)
	require.NoError(t, err)
}

// reanalyse makes another analysis of the same Book current, built by the
// supplied sentences. The Book's stored token offsets are reused, so the
// locator still finds each occurrence.
func (s *reviewContextIdentitySeed) reanalyse(t *testing.T, sentences []concordanceSentence) string {
	t.Helper()
	var run, corpus string
	var revisionID, snapshotID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT current_content_revision_id::text, current_snapshot_id::text FROM source_materials WHERE owner_id=$1 AND id=$2`,
		s.owner, s.source.ID).Scan(&revisionID, &snapshotID))
	require.NoError(t, s.store.PutArtifact(s.ctx, domain.NormalizedArtifact{
		ContentHash: s.source.ContentHash, Language: "de", SchemaVersion: "1", NormalizationProfile: "de",
		NormalizationVersion: "1", AnalyzerName: "test", AnalyzerVersion: "2",
	}, nil))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
		INSERT INTO analysis_runs(owner_id, source_material_id, content_revision_id, snapshot_id,
			analyzer_name, analyzer_version, config_identity, state, completed_at)
		VALUES ($1, $2, $3, $4, 'test', '2', $5, 'completed', now()) RETURNING id::text`,
		s.owner, s.source.ID, revisionID, snapshotID, s.source.ID+"-reanalysis").Scan(&run))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
		INSERT INTO corpora(owner_id, source_material_id, artifact_hash, status, analysis_run_id)
		VALUES ($1, $2, $3, 'complete', $4) RETURNING id::text`,
		s.owner, s.source.ID, s.source.ContentHash, run).Scan(&corpus))
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE analysis_runs SET corpus_id=$1 WHERE owner_id=$2 AND id=$3`, corpus, s.owner, run)
	require.NoError(t, err)
	_, err = s.store.Pool().Exec(s.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, s.owner, s.book.ID)
	require.NoError(t, err)
	_, err = s.store.Pool().Exec(s.ctx, `
		INSERT INTO book_current_analyses(owner_id, book_id, source_material_id, analysis_run_id)
		VALUES ($1, $2, $3, $4)`, s.owner, s.book.ID, s.source.ID, run)
	require.NoError(t, err)
	insertConcordanceSentences(t, s.ctx, s.store, s.owner, run, corpus, sentences)
	return run
}

// reviewContextIdentitySentences is the seeded analysis: two sentences of the
// seeded word, at fixed unit offsets an Analysis update can keep.
func reviewContextIdentitySentences(unit string) []concordanceSentence {
	return []concordanceSentence{
		{UnitID: unit, Ordinal: 0, Start: 0, End: 15, Text: "Das Haus steht.", Tokens: []concordanceToken{
			{Surface: "Das", Lemma: "das", Upos: "DET", Start: 0, End: 3},
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Start: 4, End: 8},
			{Surface: "steht", Lemma: "stehen", Upos: "VERB", Start: 9, End: 14},
		}},
		{UnitID: unit, Ordinal: 1, Start: 16, End: 32, Text: "Ein Haus am See.", Tokens: []concordanceToken{
			{Surface: "Ein", Lemma: "ein", Upos: "DET", Start: 16, End: 19},
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Start: 20, End: 24},
			{Surface: "am", Lemma: "an", Upos: "ADP", Start: 25, End: 27},
			{Surface: "See", Lemma: "see", Upos: "NOUN", Start: 28, End: 31},
		}},
	}
}

func TestStudyLemmaCorrectionOfAReviewContextsTokenRemovesIt(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-correction")
	occurrence := s.occurrences[1]
	reviewContext := s.contextAt(t, occurrence)

	s.decide(t, occurrence, "hof", false)

	_, kept := storedContext(s.contextsNow(t), reviewContext.ID)
	assert.False(t, kept, "the token now belongs to another word, so its context is removed")
}

func TestStudyOccurrenceExclusionOfAReviewContextsTokenRemovesIt(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-exclusion")
	occurrence := s.occurrences[1]
	reviewContext := s.contextAt(t, occurrence)

	s.decide(t, occurrence, "", true)

	_, stored := storedContext(s.contextsNow(t), reviewContext.ID)
	assert.False(t, stored, "an excluded token is not an occurrence of the word")
}

func TestStudyAnalysisUpdateThatRelemmatizesAReviewContextsTokenRemovesIt(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-relemmatised")
	changed, kept := s.contextAt(t, s.occurrences[1]), s.contextAt(t, s.occurrences[0])

	// The update gives the second occurrence's token another lemma and keeps
	// the first as it was.
	sentences := reviewContextIdentitySentences(s.unit)
	sentences[1].Tokens[1].Lemma = "hof"
	run := s.reanalyse(t, sentences)

	contexts := s.contextsNow(t)
	_, stored := storedContext(contexts, changed.ID)
	assert.False(t, stored, "the update gave the token another lemma")
	relocated, ok := storedContext(contexts, kept.ID)
	require.True(t, ok)
	assert.Equal(t, run, relocated.AnalysisRunID, "a token that keeps its lemma is still relocated")
	assert.Equal(t, kept.Sentence, relocated.Sentence)
}

func TestStudyAnalysisUpdateThatKeepsAReviewContextsSentenceKeepsItUsable(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-relocated")
	before := s.contextAt(t, s.occurrences[1])

	// The update keeps every spaced token's offsets but moves the sentences to
	// later ordinals, as a real reanalysis may.
	sentences := reviewContextIdentitySentences(s.unit)
	sentences = append([]concordanceSentence{{UnitID: s.unit, Ordinal: 0, Start: 40, End: 53, Text: "Noch ein Satz."}}, sentences...)
	for i := range sentences[1:] {
		sentences[i+1].Ordinal++
	}
	run := s.reanalyse(t, sentences)

	after, ok := storedContext(s.contextsNow(t), before.ID)
	require.True(t, ok, "a context whose sentence is unchanged stays usable")
	assert.Equal(t, run, after.AnalysisRunID, "the context names the new run")
	assert.Equal(t, before.SentenceOrdinal+1, after.SentenceOrdinal, "the same token moved with the new run")
	assert.Equal(t, before.Sentence, after.Sentence, "the sentence itself is unchanged")
}

func TestStudyMeaningChangeRetiresUnusedReviewContexts(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-meaning")
	reviewContext := s.contextAt(t, s.occurrences[1])

	// A refresh changed the Learned meaning after the context was judged.
	_, err := s.store.Pool().Exec(s.ctx,
		`UPDATE study_progress SET learned_meaning='a different house', meaning_refreshed_at=$2 WHERE owner_id=$1 AND id=$3`,
		s.owner, time.Now().Add(time.Minute), s.progressID)
	require.NoError(t, err)

	_, stored := storedContext(s.contextsNow(t), reviewContext.ID)
	assert.False(t, stored, "a context judged against the earlier meaning is removed")

	// The freed occurrence is assessable again.
	s.record(t, s.occurrences[1], domain.LearnedMeaningAgrees, domain.LearnedMeaningReasonSameMeaning)
}

func TestStudyCorrectedReintroductionRetiresUnusedReviewContexts(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-corrected")
	occurrence := s.occurrences[1]
	reviewContext := s.contextAt(t, occurrence)

	// A corrected re-introduction changed the Learned meaning and the
	// correction time without setting a meaning-refresh time.
	_, err := s.store.Pool().Exec(s.ctx,
		`UPDATE study_progress SET learned_meaning='a corrected house', corrected_at=$2 WHERE owner_id=$1 AND id=$3`,
		s.owner, time.Now().Add(time.Minute), s.progressID)
	require.NoError(t, err)

	_, stored := storedContext(s.contextsNow(t), reviewContext.ID)
	assert.False(t, stored, "a corrected re-introduction removes a context judged against the earlier meaning")
	progress, err := s.store.GetStudyProgress(s.ctx, s.owner, s.progressID)
	require.NoError(t, err)
	assert.True(t, progress.Corrected())

	// The freed occurrence is assessable again.
	s.record(t, occurrence, domain.LearnedMeaningAgrees, domain.LearnedMeaningReasonSameMeaning)
}

func TestStudyReviewContextWhoseTokenTheCurrentAnalysisNoLongerHoldsIsRemoved(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-token-gone")
	occurrence := s.occurrences[1]
	reviewContext := s.contextAt(t, occurrence)

	_, err := s.store.Pool().Exec(s.ctx,
		`DELETE FROM corpus_tokens WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND sentence_ordinal=$4 AND token_ordinal=$5`,
		s.owner, s.run, s.corpus, occurrence.sentenceOrdinal, occurrence.tokenOrdinal)
	require.NoError(t, err)

	_, stored := storedContext(s.contextsNow(t), reviewContext.ID)
	assert.False(t, stored, "a token the current analysis does not hold makes the context stale")
}

func TestStudyUsedReviewContextStaysAsHistoryAcrossAnAnalysisUpdate(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-used")
	occurrence := s.occurrences[1]
	reviewContext := s.contextAt(t, occurrence)
	s.use(t, reviewContext.ID)

	// A correction on the used context's token leaves it as history.
	s.decide(t, occurrence, "hof", false)
	after, stored := storedContext(s.contextsNow(t), reviewContext.ID)
	require.True(t, stored, "a used context on a corrected token stays as history")
	assert.True(t, after.Used, "a used context stays used")

	// The update changes the used context's stored sentence, which would retire
	// an unused context.
	sentences := reviewContextIdentitySentences(s.unit)
	sentences[1].Text = "Ein anderes Haus am See."
	sentences[1].Tokens[1].Surface = "Haus"
	s.reanalyse(t, sentences)

	after, stored = storedContext(s.contextsNow(t), reviewContext.ID)
	require.True(t, stored, "a used context stays as history")
	assert.True(t, after.Used, "a used context stays used")
	assert.Equal(t, reviewContext.Sentence, after.Sentence, "a used context's sentence is unchanged")
}

func TestStudyDisagreeingReviewContextOnACorrectedTokenIsKept(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-disagreeing")
	occurrence := s.occurrences[1]
	// Replace the seed's agreeing context with the disagreeing evidence.
	_, err := s.store.Pool().Exec(s.ctx, `DELETE FROM study_review_context WHERE owner_id=$1`, s.owner)
	require.NoError(t, err)
	s.record(t, occurrence, domain.LearnedMeaningDisagrees, domain.LearnedMeaningReasonDifferentMeaning)
	reviewContext := s.contextAt(t, occurrence)
	require.Equal(t, domain.LearnedMeaningDisagrees, reviewContext.Agreement)

	s.decide(t, occurrence, "hof", false)

	after, stored := storedContext(s.contextsNow(t), reviewContext.ID)
	require.True(t, stored, "a disagreeing context is evidence and is kept")
	assert.Equal(t, domain.LearnedMeaningDisagrees, after.Agreement)
}

// A decision on a shared span applies to its first word only (ADR 0150), so one
// recorded on the span leaves a context on a later word of it alone.
func TestStudyDecisionOnASharedSpanLeavesAContextOnItsLaterWordAlone(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-shared-span")
	occurrence := s.occurrences[1]
	reviewContext := s.contextAt(t, occurrence)
	require.Positive(t, occurrence.tokenOrdinal, "the context's token has a word before it")

	// The word before the context's token shares its span, as a Multiword
	// token's words do.
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE corpus_tokens p SET start_offset=t.start_offset, end_offset=t.end_offset
		  FROM corpus_tokens t
		 WHERE p.owner_id=$1 AND p.analysis_run_id=$2 AND p.corpus_id=$3 AND p.sentence_ordinal=$4 AND p.token_ordinal=$5 - 1
		   AND t.owner_id=p.owner_id AND t.analysis_run_id=p.analysis_run_id AND t.corpus_id=p.corpus_id
		   AND t.sentence_ordinal=p.sentence_ordinal AND t.token_ordinal=$5`,
		s.owner, s.run, s.corpus, occurrence.sentenceOrdinal, occurrence.tokenOrdinal)
	require.NoError(t, err)
	for name, decision := range map[string]struct {
		lemma    string
		excluded bool
	}{
		"a Lemma correction": {"hof", false},
		"an exclusion":       {"", true},
	} {
		t.Run(name, func(t *testing.T) {
			s.decide(t, occurrence, decision.lemma, decision.excluded)
			_, stored := storedContext(s.contextsNow(t), reviewContext.ID)
			require.True(t, stored, "a decision recorded for the span's first word does not reach its later word")
			_, err := s.store.Pool().Exec(s.ctx, `DELETE FROM occurrence_lemma_corrections WHERE owner_id=$1`, s.owner)
			require.NoError(t, err)
		})
	}
}

// storedContext finds one stored Review context by ID.
func storedContext(contexts []domain.ReviewContext, id string) (domain.ReviewContext, bool) {
	for _, item := range contexts {
		if item.ID == id {
			return item, true
		}
	}
	return domain.ReviewContext{}, false
}
