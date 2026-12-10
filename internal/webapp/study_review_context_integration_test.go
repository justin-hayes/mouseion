//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) reviewContexts() []domain.ReviewContext {
	s.t.Helper()
	contexts, err := s.store.ListStudyReviewContexts(s.ctx, s.owner.ID, "de", "")
	require.NoError(s.t, err)
	return contexts
}

// seedReviewContexts stores count ready Review contexts at the word's first
// other real occurrences, so the card tests do not depend on preparation and
// the contexts stay usable.
func (s *studyHarness) seedReviewContexts(progress domain.StudyProgress, count int) []domain.ReviewContext {
	s.t.Helper()
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, progress.MaterialID)
	require.NoError(s.t, err)
	rows, err := s.store.Pool().Query(s.ctx, `
		SELECT t.sentence_ordinal, t.token_ordinal, t.surface, cs.sentence_text
		  FROM corpus_tokens t
		  JOIN corpus_sentences cs ON cs.owner_id = t.owner_id AND cs.analysis_run_id = t.analysis_run_id
		   AND cs.corpus_id = t.corpus_id AND cs.sentence_ordinal = t.sentence_ordinal
		 WHERE t.owner_id = $1 AND t.analysis_run_id = $2 AND t.corpus_id = $3
		   AND t.canonical_lemma = $4 AND t.upos = $5
		   AND NOT (t.sentence_ordinal = $6 AND t.token_ordinal = $7)
		 ORDER BY t.sentence_ordinal, t.token_ordinal LIMIT $8`,
		s.owner.ID, material.AnalysisRunID, material.CorpusID, progress.CanonicalLemma, progress.UPOS, material.SentenceOrdinal, material.TokenOrdinal, count)
	require.NoError(s.t, err)
	defer rows.Close()
	var contexts []domain.ReviewContext
	for rows.Next() {
		var ordinal, token int64
		var surface, sentence string
		require.NoError(s.t, rows.Scan(&ordinal, &token, &surface, &sentence))
		require.NoError(s.t, s.store.RecordStudyReviewContext(s.ctx, s.owner.ID, domain.ReviewContextRecord{
			ProgressID: progress.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
			BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
			SentenceOrdinal: ordinal, TokenOrdinal: token,
			Sentence: sentence, TargetWord: surface, Gloss: "a house", SentenceTranslation: "A translation.",
			SentenceTranslationTargets: []string{"translation"},
			Form:                       domain.StudyContextForm{Surface: surface}, RankingStep: 3,
		}))
		contexts = append(contexts, s.reviewContextAtOrdinal(progress, ordinal, token))
	}
	require.NoError(s.t, rows.Err())
	require.Len(s.t, contexts, count)
	return contexts
}

// seedReviewContext stores one ready Review context at the word's first other
// real occurrence.
func (s *studyHarness) seedReviewContext(progress domain.StudyProgress) domain.ReviewContext {
	s.t.Helper()
	return s.seedReviewContexts(progress, 1)[0]
}

// reviewContextAtOrdinal returns one stored Review context of the word.
func (s *studyHarness) reviewContextAtOrdinal(progress domain.StudyProgress, ordinal, token int64) domain.ReviewContext {
	s.t.Helper()
	for _, context := range s.reviewContexts() {
		if context.ProgressID == progress.ID && context.SentenceOrdinal == ordinal && context.TokenOrdinal == token {
			return context
		}
	}
	s.t.Fatalf("no review context at sentence %d token %d", ordinal, token)
	return domain.ReviewContext{}
}

// seedReviewContextAt stores a ready Review context for the word's occurrence
// in the given corpus sentence, as preparation would: the sentence and the
// word's own token are the Book's.
func (s *studyHarness) seedReviewContextAt(progress domain.StudyProgress, ordinal int64) domain.ReviewContext {
	s.t.Helper()
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, progress.MaterialID)
	require.NoError(s.t, err)
	sentences, err := s.store.ListCorpusSentences(s.ctx, s.owner.ID, material.CorpusID, []int64{ordinal})
	require.NoError(s.t, err)
	sentence, ok := sentences[ordinal]
	require.True(s.t, ok, "no corpus sentence at ordinal %d", ordinal)
	tokenOrdinal, targetWord := int64(-1), ""
	for index, token := range sentence.Tokens {
		if token.CanonicalLemma == progress.CanonicalLemma {
			tokenOrdinal, targetWord = int64(index), token.Surface
			break
		}
	}
	require.NotEqual(s.t, int64(-1), tokenOrdinal, "the sentence holds no token of %s", progress.CanonicalLemma)
	require.NoError(s.t, s.store.RecordStudyReviewContext(s.ctx, s.owner.ID, domain.ReviewContextRecord{
		ProgressID: progress.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
		SentenceOrdinal: ordinal, TokenOrdinal: tokenOrdinal,
		Sentence: sentence.Text, TargetWord: targetWord, Gloss: "a house", SentenceTranslation: "A translation.",
		SentenceTranslationTargets: []string{"translation"},
		Form:                       domain.StudyContextForm{Surface: targetWord}, RankingStep: 3,
	}))
	for _, context := range s.reviewContexts() {
		if context.ProgressID == progress.ID && context.SentenceOrdinal == ordinal {
			return context
		}
	}
	s.t.Fatalf("no review context at ordinal %d", ordinal)
	return domain.ReviewContext{}
}

// makeReviewDue makes a word due now and answered before the current Study day,
// as a review due today is.
func (s *studyHarness) makeReviewDue(progressID string) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET due=$2, last_review=$3 WHERE owner_id=$1 AND id=$4`,
		s.owner.ID, s.clock.Now().Add(-time.Hour), s.clock.Now().Add(-48*time.Hour), progressID)
	require.NoError(s.t, err)
}

// gradeShown grades the card with the context the page showed.
func (s *studyHarness) gradeShown(card domain.StudyCard, grade string) {
	s.t.Helper()
	form := url.Values{
		"language": {"de"}, "progress": {card.Progress.ID}, "reps": {strconv.FormatInt(card.Progress.Memory.Reps, 10)}, "grade": {grade},
	}
	if card.Context != nil {
		form.Set("context_kind", string(domain.ReviewContextReview))
		form.Set("context_id", card.Context.ID)
	}
	require.Equal(s.t, http.StatusSeeOther, s.post("/study/grades", form).Code)
}

func TestStudyMatureReviewRotatesThroughReviewContexts(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	contexts := s.seedReviewContexts(word, 2)
	first, second := contexts[0], contexts[1]
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, word.MaterialID)
	require.NoError(t, err)
	require.True(t, domain.IsDistinctForm("de", second.Form.Surface, []string{material.TargetWord}),
		"%q is a Distinct form of %q", second.Form.Surface, material.TargetWord)
	require.False(t, domain.IsDistinctForm("de", first.Form.Surface, []string{material.TargetWord}),
		"%q is the introducing form's shape, not a Distinct one", first.Form.Surface)

	// The first Mature review uses the ready context in a Distinct form, before
	// the regular form that comes first in occurrence order (ADR 0165).
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	assert.Equal(t, second.ID, card.Context.ID)
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	marked := second.Sentence
	if index := strings.Index(marked, second.TargetWord); index >= 0 {
		marked = marked[:index] + `<mark class="study-card__target">` + second.TargetWord + `</mark>` + marked[index+len(second.TargetWord):]
	}
	assert.Contains(t, page, marked, "the card shows the context's sentence with its target marked")
	assert.Contains(t, page, second.Gloss, "the card shows the context's own Gloss")
	assert.Contains(t, page, "From <em lang=\"de\">Study reading</em>", "the answer names the source Book")

	// Again on a Mature review leaves the word relearning: its same-day repeat
	// keeps the introducing sentence, and the second context is still unused.
	s.gradeShown(card, "again")
	s.clock.Set(s.progressByID(word.ID).Memory.Due.Add(time.Minute))
	repeat, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, repeat.Context, "a relearning repeat keeps the introducing sentence")
	repeatPage := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, repeatPage, "nicht mit dem", "the repeat shows the introducing sentence")
	assert.Contains(t, repeatPage, `name="context_kind" value="introducing"`)
	assert.NotContains(t, repeatPage, first.Sentence)
	assert.NotContains(t, repeatPage, second.Sentence)
	s.gradeShown(repeat, "got-it")

	// Re-maturing resumes rotation at the next context: the regular form is
	// still ready, and no other context is.
	s.makeMature()
	s.makeReviewDue(word.ID)
	card, err = s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context, "rotation resumes after re-maturing")
	assert.Equal(t, first.ID, card.Context.ID, "the next Mature review shows the next context")
	s.gradeShown(card, "got-it")

	// With every context used, the review falls back to the introducing
	// sentence and never waits.
	s.makeReviewDue(word.ID)
	card, err = s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "with none ready the review uses the introducing sentence")
	introduction := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.NotContains(t, introduction, first.Sentence, "with none ready no seeded context is shown")
	assert.NotContains(t, introduction, second.Sentence, "with none ready no seeded context is shown")
	assert.Contains(t, introduction, "From <em lang=\"de\">Study reading</em>", "the introducing sentence names the Book it comes from")

	// The log records the kind and the context for the new reviews; the
	// relearning repeat records the introducing sentence.
	logs := s.reviewLog(word.ID)
	require.GreaterOrEqual(t, len(logs), 3)
	var kinds []domain.ReviewContextKind
	var contextIDs []string
	for _, entry := range logs[len(logs)-3:] {
		kinds = append(kinds, entry.ContextKind)
		contextIDs = append(contextIDs, entry.ReviewContextID)
	}
	assert.Equal(t, []domain.ReviewContextKind{domain.ReviewContextReview, domain.ReviewContextIntroducing, domain.ReviewContextReview}, kinds)
	assert.Equal(t, []string{second.ID, "", first.ID}, contextIDs)
}

func TestStudyMatureReviewGradingKeepsTheSchedule(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	context := s.seedReviewContext(word)
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	require.Equal(t, context.ID, card.Context.ID)

	before := card.Progress.Memory
	s.gradeShown(card, "got-it")
	want, err := study.NewScheduler().Schedule(before, domain.StudyGradeGotIt, s.clock.Now())
	require.NoError(t, err)
	after := s.progressByID(word.ID)
	assert.Equal(t, want.State, after.Memory.State, "a Review-context grade schedules exactly as the introducing sentence")
	assert.True(t, want.Due.Equal(after.Memory.Due), "due: want %v, got %v", want.Due, after.Memory.Due)
	assert.InDelta(t, want.Stability, after.Memory.Stability, 1e-9)
	assert.InDelta(t, want.Difficulty, after.Memory.Difficulty, 1e-9)
	assert.Equal(t, want.ScheduledDays, after.Memory.ScheduledDays)
	assert.Equal(t, want.Reps, after.Memory.Reps)
	assert.Equal(t, want.Lapses, after.Memory.Lapses)
	assert.Equal(t, want.RemainingSteps, after.Memory.RemainingSteps)
	assert.True(t, want.LastReview.Equal(after.Memory.LastReview))
}

func TestStudyTodayQueuesReviewContextPreparationWithoutCallingTheProvider(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	s.makeReviewDue(word.ID)
	// No client runs, so only the page request can act.
	requests := len(s.provider.agreementRequests())

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	assert.Len(t, s.provider.agreementRequests(), requests, "a page request never calls a provider")
	var queued int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job WHERE kind='study_prepare_review_context' AND state IN ('available','pending','retryable','scheduled','running')`).Scan(&queued))
	assert.Equal(t, 1, queued, "opening Today queues one Review-context job")
}

func TestStudyTodayQueuesReviewContextPreparationInEveryStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
			word := s.matureHaus()
			s.makeReviewDue(word.ID)
			require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", status, s.clock.Now()))

			require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
			var queued int
			require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job WHERE kind='study_prepare_review_context' AND state IN ('available','pending','retryable','scheduled','running')`).Scan(&queued))
			assert.Equal(t, 1, queued, "review contexts are prepared in every Study status")
		})
	}
}

// reviewContextAt stores one ready Review context of a word at a real
// occurrence, dated at the given time. The occurrence's sentence is another
// sentence of the word, never its introducing one, so an Analysis update to the
// material alone leaves it alone.
func (s *studyHarness) reviewContextAt(progress domain.StudyProgress, createdAt time.Time) domain.ReviewContext {
	s.t.Helper()
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, progress.MaterialID)
	require.NoError(s.t, err)
	var ordinal, token int64
	var sentence, surface string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
		SELECT t.sentence_ordinal, t.token_ordinal, t.surface, cs.sentence_text
		  FROM corpus_tokens t
		  JOIN corpus_sentences cs ON cs.owner_id = t.owner_id AND cs.analysis_run_id = t.analysis_run_id
		   AND cs.corpus_id = t.corpus_id AND cs.sentence_ordinal = t.sentence_ordinal
		 WHERE t.owner_id = $1 AND t.analysis_run_id = $2 AND t.corpus_id = $3
		   AND t.canonical_lemma = $4 AND t.upos = $5
		   AND NOT (t.sentence_ordinal = $6 AND t.token_ordinal = $7)
		 ORDER BY t.sentence_ordinal, t.token_ordinal LIMIT 1`,
		s.owner.ID, material.AnalysisRunID, material.CorpusID,
		progress.CanonicalLemma, progress.UPOS, material.SentenceOrdinal, material.TokenOrdinal).Scan(&ordinal, &token, &surface, &sentence))
	require.NoError(s.t, s.store.RecordStudyReviewContext(s.ctx, s.owner.ID, domain.ReviewContextRecord{
		ProgressID: progress.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
		SentenceOrdinal: ordinal, TokenOrdinal: token,
		Sentence: sentence, TargetWord: surface, Gloss: "a house", SentenceTranslation: "A translation.",
		Form: domain.StudyContextForm{Surface: surface}, RankingStep: 3,
	}))
	_, err = s.store.Pool().Exec(s.ctx, `UPDATE study_review_context SET created_at = $2
		 WHERE owner_id = $1 AND progress_id = $3 AND analysis_run_id = $4 AND sentence_ordinal = $5 AND token_ordinal = $6`,
		s.owner.ID, createdAt, progress.ID, material.AnalysisRunID, ordinal, token)
	require.NoError(s.t, err)
	for _, context := range s.reviewContexts() {
		if context.ProgressID == progress.ID && context.SentenceOrdinal == ordinal && context.TokenOrdinal == token {
			return context
		}
	}
	s.t.Fatalf("no review context at sentence %d token %d", ordinal, token)
	return domain.ReviewContext{}
}

// reviewedContext returns the stored Review context with the given ID.
func (s *studyHarness) reviewedContext(id string) domain.ReviewContext {
	s.t.Helper()
	context, ok := s.contextByID(id)
	require.True(s.t, ok, "no review context %s", id)
	return context
}

// contextByID reports whether a Review context with the ID is still stored.
func (s *studyHarness) contextByID(id string) (domain.ReviewContext, bool) {
	s.t.Helper()
	for _, context := range s.reviewContexts() {
		if context.ID == id {
			return context, true
		}
	}
	return domain.ReviewContext{}, false
}

// newReviewContextHarness is a German harness that prepares Review contexts.
func newReviewContextHarness(t *testing.T) *studyHarness {
	t.Helper()
	return newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
}
