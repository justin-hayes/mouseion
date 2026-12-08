//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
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
			Form: domain.StudyContextForm{Surface: surface}, RankingStep: 3,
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
		Form: domain.StudyContextForm{Surface: targetWord}, RankingStep: 3,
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
	// Stop the workers so only the page request can do anything.
	require.NoError(t, s.client.Stop(s.ctx))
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
			require.NoError(t, s.client.Stop(s.ctx))

			require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
			var queued int
			require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job WHERE kind='study_prepare_review_context' AND state IN ('available','pending','retryable','scheduled','running')`).Scan(&queued))
			assert.Equal(t, 1, queued, "review contexts are prepared in every Study status")
		})
	}
}

func TestStudyTodayPreparesOneReviewContextAhead(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	s.makeReviewDue(word.ID)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	testutil.Eventually(t, 60*time.Second, "one Review context", func() (bool, string) {
		ready := 0
		for _, context := range s.reviewContexts() {
			if context.ProgressID == word.ID && context.Agreement == domain.LearnedMeaningAgrees && !context.Used {
				ready++
			}
		}
		return ready >= 1, "the context is still being prepared"
	})
	assert.Eventually(t, func() bool {
		return len(s.reviewContexts()) == 1
	}, 5*time.Second, 50*time.Millisecond, "preparation keeps one ahead, not a batch")
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, word.MaterialID)
	require.NoError(t, err)
	context := s.reviewContexts()[0]
	assert.NotEqual(t, material.Sentence, context.Sentence, "the context is another sentence")
	assert.True(t, domain.IsDistinctForm("de", context.Form.Surface, []string{material.TargetWord}),
		"preparation prefers a Distinct form: %q against %q", context.Form.Surface, material.TargetWord)

	// The Book holds regular-shaped occurrences too, so the prepared form was
	// chosen over a non-Distinct alternative, not merely the only one present.
	rows, err := s.store.Pool().Query(s.ctx, `
		SELECT DISTINCT t.surface
		  FROM corpus_tokens t
		 WHERE t.owner_id = $1 AND t.analysis_run_id = $2 AND t.corpus_id = $3
		   AND t.canonical_lemma = $4 AND t.upos = $5
		   AND NOT (t.sentence_ordinal = $6 AND t.token_ordinal = $7)`,
		s.owner.ID, material.AnalysisRunID, material.CorpusID, word.CanonicalLemma, word.UPOS, material.SentenceOrdinal, material.TokenOrdinal)
	require.NoError(t, err)
	t.Cleanup(rows.Close)
	regular := false
	for rows.Next() {
		var surface string
		require.NoError(t, rows.Scan(&surface))
		if !domain.IsDistinctForm("de", surface, []string{material.TargetWord}) {
			regular = true
		}
	}
	require.NoError(t, rows.Err())
	assert.True(t, regular, "the Book holds a regular-form occurrence for the ranking to pass over")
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

func TestStudyAnalysisUpdateThatChangesAReviewContextsSentenceRemovesIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	context := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	require.Equal(t, context.ID, card.Context.ID, "the context is ready before the update")

	// An Analysis update keeps every sentence where it is, then the sentence
	// holding the context's token changes.
	newRun := s.republish(s.material(word.MaterialID).BookID, "")
	s.changeSentenceAt(newRun, context.SentenceOrdinal+10, wholeSentence)

	_, stored := s.contextByID(context.ID)
	assert.False(t, stored, "a changed sentence is removed, freeing its occurrence")
	card, err = s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "the next Mature review does not use the changed sentence")

	// The freed occurrence can be assessed again: the unique occurrence index
	// no longer has a row for it.
	require.NoError(t, s.store.RecordStudyReviewContext(s.ctx, s.owner.ID, domain.ReviewContextRecord{
		ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: context.BookID, AnalysisRunID: context.AnalysisRunID, CorpusID: context.CorpusID,
		SentenceOrdinal: context.SentenceOrdinal, TokenOrdinal: context.TokenOrdinal,
		Sentence: context.Sentence, TargetWord: context.TargetWord, Gloss: "a house", SentenceTranslation: "A translation.",
		Form: context.Form, RankingStep: 3,
	}), "the removed occurrence is assessable again")

	// The freed slot is prepared: opening Today replaces it with another
	// sentence, with no provider call on the page.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	testutil.Eventually(t, 60*time.Second, "a replacement Review context", func() (bool, string) {
		for _, item := range s.reviewContexts() {
			if item.ProgressID == word.ID && item.ID != context.ID && item.Agreement == domain.LearnedMeaningAgrees && !item.Used && !item.Stale {
				return true, ""
			}
		}
		return false, "the freed slot is still empty"
	})
}

func TestStudyAnalysisUpdateThatKeepsAReviewContextsSentenceKeepsItUsable(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	context := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))

	// An Analysis update that keeps every sentence as it was.
	newRun := s.republish(s.material(word.MaterialID).BookID, "")

	relocated := s.reviewedContext(context.ID)
	assert.False(t, relocated.Stale, "an unchanged sentence stays usable")
	assert.Equal(t, newRun, relocated.AnalysisRunID, "the context names the new run")
	assert.Equal(t, context.SentenceOrdinal+10, relocated.SentenceOrdinal, "the same token moved with the new run")
	assert.Equal(t, context.Sentence, relocated.Sentence, "the sentence itself is unchanged")

	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	assert.Equal(t, context.ID, card.Context.ID, "the next Mature review uses the relocated context")
}

func TestStudyMeaningChangeRetiresUnusedReviewContexts(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	context := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))

	// A refresh changes the Learned meaning after the context was created.
	original := s.material(word.MaterialID)
	s.provider.answerGloss(wholeSentence, "a house (gloss)")
	newRun := s.republish(original.BookID, "")
	s.changeSentenceText(newRun, original.Sentence, wholeSentence)
	refreshed := s.waitForRefresh(word.MaterialID)
	require.NotZero(t, refreshed.MeaningRefreshedAt)
	require.NotEqual(t, original.Gloss, refreshed.LearnedMeaning)

	_, stored := s.contextByID(context.ID)
	assert.False(t, stored, "a context judged against the earlier meaning is removed, freeing its occurrence")

	s.makeReviewDue(word.ID)
	// A new candidate is checked against the meaning now in force: it is
	// prepared from the Corpus, so the provider is asked.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	var replacement domain.ReviewContext
	testutil.Eventually(t, 60*time.Second, "a replacement Review context", func() (bool, string) {
		for _, item := range s.reviewContexts() {
			if item.ProgressID == word.ID && item.ID != context.ID && item.Agreement == domain.LearnedMeaningAgrees && !item.Used && !item.Stale {
				replacement = item
				return true, ""
			}
		}
		return false, "no replacement is ready"
	})
	assert.False(t, replacement.CreatedAt.Before(refreshed.MeaningRefreshedAt), "the replacement is judged against the new meaning")
	requests := s.provider.agreementRequests()
	require.NotEmpty(t, requests)
	assert.Equal(t, refreshed.LearnedMeaning, requests[len(requests)-1].LearnedMeaning, "the new candidate is checked against the new meaning")
}

func TestStudyCorrectedReintroductionRetiresUnusedReviewContexts(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	context := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))

	// A corrected re-introduction changes the Learned meaning and the
	// correction time without setting a meaning-refresh time.
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET learned_meaning = $2, corrected_at = $3 WHERE owner_id = $1 AND id = $4`,
		s.owner.ID, "a corrected house", s.clock.Now().Add(time.Minute), word.ID)
	require.NoError(t, err)

	_, stored := s.contextByID(context.ID)
	assert.False(t, stored, "a corrected re-introduction removes a context judged against the earlier meaning")
	assert.True(t, s.word("haus").Corrected())
	require.NoError(t, s.store.RecordStudyReviewContext(s.ctx, s.owner.ID, domain.ReviewContextRecord{
		ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: context.BookID, AnalysisRunID: context.AnalysisRunID, CorpusID: context.CorpusID,
		SentenceOrdinal: context.SentenceOrdinal, TokenOrdinal: context.TokenOrdinal,
		Sentence: context.Sentence, TargetWord: context.TargetWord, Gloss: "a corrected house", SentenceTranslation: "A translation.",
		Form: context.Form, RankingStep: 3,
	}), "the occurrence is assessable again after the correction")
}

func TestStudyReviewContextOfABookThatLeftReadingIsNotShown(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	context := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))
	require.NoError(t, s.store.RemoveBookFromMyBooks(s.ctx, s.owner.ID, context.BookID))

	stored := s.reviewedContext(context.ID)
	assert.True(t, stored.Stale, "the context is kept but stale while its Book is out of Reading")
	assert.False(t, stored.Used)
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "a Book that left Reading supplies no Review context")
}

func TestStudyReviewContextWhoseTokenTheCurrentAnalysisNoLongerHoldsIsRemoved(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	context := s.reviewContextAt(word, s.clock.Now().Add(-time.Minute))
	_, err := s.store.Pool().Exec(s.ctx, `DELETE FROM corpus_tokens
		 WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND sentence_ordinal=$4 AND token_ordinal=$5`,
		s.owner.ID, context.AnalysisRunID, context.CorpusID, context.SentenceOrdinal, context.TokenOrdinal)
	require.NoError(t, err)

	_, stored := s.contextByID(context.ID)
	assert.False(t, stored, "a token the current analysis does not hold makes the context stale, so it is removed")
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context)
}

func TestStudyMatureReviewSkipsAContextInAStartedBooksUnreadPart(t *testing.T) {
	t.Parallel()
	s := newReviewContextHarness(t)
	word := s.matureHaus()
	material := s.material(word.MaterialID)
	detail, err := s.store.GetBookDetail(s.ctx, s.owner.ID, material.BookID)
	require.NoError(t, err)
	book := detail.Book
	s.makeReviewDue(word.ID)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	s.waitForReviewContextPreparation()
	contexts := s.reviewContexts()
	require.NotEmpty(t, contexts)
	context := contexts[0]
	require.Equal(t, book.ID, context.BookID, "the unstarted Book supplied the context")

	// The Book was To Read at preparation; the learner now starts it with the
	// context's sentence still ahead.
	s.markStarted(t, book)
	s.anchorReadingPosition(t, book, context.SentenceOrdinal)

	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "a context from the unread part is not shown at review time")
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.NotContains(t, page, context.Sentence, "the unread sentence never reaches the card")
}

func TestStudyUsedReviewContextStaysAsHistoryAcrossAnAnalysisUpdate(t *testing.T) {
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

	used := s.reviewedContext(context.ID)
	require.True(t, used.Used)
	before := s.reviewLog(word.ID)

	// The Analysis update changes the used context's stored sentence, which
	// would retire an unused context.
	newRun := s.republish(s.material(word.MaterialID).BookID, "")
	s.changeSentenceAt(newRun, context.SentenceOrdinal+10, wholeSentence)

	after := s.reviewedContext(context.ID)
	assert.True(t, after.Used, "a used context stays used")
	assert.False(t, after.Stale, "a used context is history, never retired")
	assert.Equal(t, used.Sentence, after.Sentence, "a used context's sentence is unchanged")
	assert.Equal(t, before, s.reviewLog(word.ID), "the review-log rows are unchanged")
}

func TestStudyLearningReviewKeepsTheIntroducingSentence(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	context := s.seedReviewContext(card.Progress)

	card, err = s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "a learning review keeps the introducing sentence")
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.NotContains(t, page, context.Sentence, "a learning review keeps the introducing sentence")
	assert.Contains(t, page, "From <em lang=\"de\">Study reading</em>", "the introducing sentence names the Book it comes from")
}

// newReviewContextHarness is a German harness that prepares Review contexts.
func newReviewContextHarness(t *testing.T) *studyHarness {
	t.Helper()
	return newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
}

// introduceHausForReviewContext takes the one new word and makes it Mature, as
// weeks of reviews would, so its next due review prepares a Review context.
func (s *studyHarness) introduceHausForReviewContext() domain.StudyProgress {
	s.t.Helper()
	s.startStudy()
	testutil.Eventually(s.t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	s.clock.Set(berlinTime(s.t, 25, 9, 0))
	require.Equal(s.t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	s.grade(s.currentCard(), "got-it")
	return s.makeMature()
}

// liveReviewContextJobs counts the Review-context preparation jobs River has
// not finished.
func (s *studyHarness) liveReviewContextJobs() int {
	s.t.Helper()
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','retryable','scheduled','running')`,
		(study.PrepareReviewContextArgs{}).Kind()).Scan(&n))
	return n
}

// waitForReviewContextPreparation waits until every queued Review-context job
// has finished, including one that finds nothing to store.
func (s *studyHarness) waitForReviewContextPreparation() {
	s.t.Helper()
	testutil.Eventually(s.t, 60*time.Second, "Review-context preparation to finish", func() (bool, string) {
		return s.liveReviewContextJobs() == 0, "Review-context jobs remain"
	})
}

// recordReviewContextBookStatus records a KOReader status for the Book, so the
// reading projection places it in that status's bucket.
func (s *studyHarness) recordReviewContextBookStatus(t *testing.T, book domain.Book, status domain.BookStatus) {
	t.Helper()
	digest := fmt.Sprintf("reviewcontext%032x", time.Now().UnixNano())
	device, err := s.store.CreateDevice(s.ctx, s.owner.ID, "Palma", "review-context-"+digest, "keyhash")
	require.NoError(t, err)
	observed := time.Now().UTC()
	receipt, err := s.store.RecordBookStatuses(s.ctx, s.owner.ID, device.ID, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: digest, Title: book.Title, Authors: "Study"}},
		Statuses: []domain.BookStatusReport{{
			Digest: digest, Status: status, StatusDate: observed.Format(time.DateOnly), ObservedAt: observed,
		}},
	}, observed)
	require.NoError(t, err)
	require.Equal(t, 1, receipt.Accepted)
	require.NoError(t, s.store.LinkUnlinkedDocument(s.ctx, s.owner.ID, digest, book.ID))
}

// A better-ranked form after the Started Book's Reading position is never
// chosen; the Review context comes only from the read part (spec #3261).
func TestStudyReviewContextNeverComesFromTheUnreadPartOfAStartedBook(t *testing.T) {
	t.Parallel()
	s := newReviewContextHarness(t)
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	for _, form := range contextForms {
		s.addContextSentence("reading", form)
	}
	// Read: sentences 0 and 1. Unread: sentence 2 onward, where the better
	// ranked forms lie.
	s.seedCurrentReadingPosition(t, reading, 2)
	word := s.introduceHausForReviewContext()
	s.makeReviewDue(word.ID)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	s.waitForReviewContextPreparation()

	contexts := s.reviewContexts()
	require.Len(t, contexts, 1)
	assert.Equal(t, reading.ID, contexts[0].BookID)
	assert.Less(t, contexts[0].SentenceOrdinal, int64(2), "the context comes only from the read part")
	assert.Equal(t, "haus", contexts[0].TargetWord, "a better-ranked form after the position is passed over")
}

// A Book with no counting Read span supplies no Review context; a Book with one
// supplies the introducing sentence, whatever its bucket (spec #3349).
func TestStudyReviewContextTreatsABookWithNoSpansAsHavingNoReadText(t *testing.T) {
	t.Parallel()
	s := newReviewContextHarness(t)
	candidates := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	for _, form := range contextForms {
		s.addContextSentence("reading", form)
	}
	// No counting span: the Book has no Read text.
	s.clearBookReadText(t, candidates)
	s.markStarted(t, candidates)
	// A Book with a counting span supplies the introducing sentence.
	s.seedBook("library", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	word := s.introduceHausForReviewContext()
	s.makeReviewDue(word.ID)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	s.waitForReviewContextPreparation()

	assert.Empty(t, s.reviewContexts(), "no context comes from the Book with no Read text")
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "the word is reviewed in its introducing sentence, not exhausted")
}

// A counting Read span supplies a Review context in every bucket: Started, On
// hold, Read and To Read are no longer treated differently (spec #3349).
func TestStudyReviewContextUsesAReadSentenceInEveryBucket(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		status domain.BookStatus
	}{
		{"On hold", domain.BookStatusAbandoned},
		{"Read", domain.BookStatusComplete},
		{"To Read", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := newReviewContextHarness(t)
			book := s.seedBook("candidates", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
			for _, form := range contextForms {
				s.addContextSentence("candidates", form)
			}
			if test.status != "" {
				s.recordReviewContextBookStatus(t, book, test.status)
			}
			word := s.introduceHausForReviewContext()
			s.makeReviewDue(word.ID)

			require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
			s.waitForReviewContextPreparation()

			contexts := s.reviewContexts()
			require.Len(t, contexts, 1)
			assert.Equal(t, book.ID, contexts[0].BookID, "a counting Read span makes the sentence available in every bucket")
		})
	}
}
