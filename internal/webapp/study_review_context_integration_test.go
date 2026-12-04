//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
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

// seedReviewContext stores one ready Review context of a word directly, so the
// card tests do not depend on preparation.
func (s *studyHarness) seedReviewContext(progress domain.StudyProgress, sentence string, ordinal int64) domain.ReviewContext {
	s.t.Helper()
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, progress.MaterialID)
	require.NoError(s.t, err)
	require.NoError(s.t, s.store.RecordStudyReviewContext(s.ctx, s.owner.ID, domain.ReviewContextRecord{
		ProgressID: progress.ID, Agreement: domain.FluencyAgrees, Reason: domain.FluencyReasonSameMeaning,
		BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
		SentenceOrdinal: ordinal, TokenOrdinal: 0,
		Sentence: sentence, TargetWord: "Haus", Gloss: "a house", SentenceTranslation: "A translation.",
		Form: domain.FluencyForm{Surface: "Haus", Features: "Case=Nom"}, RankingStep: 3,
	}))
	for _, context := range s.reviewContexts() {
		if context.ProgressID == progress.ID && context.SentenceOrdinal == ordinal {
			return context
		}
	}
	s.t.Fatalf("no review context at ordinal %d", ordinal)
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
		ProgressID: progress.ID, Agreement: domain.FluencyAgrees, Reason: domain.FluencyReasonSameMeaning,
		BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
		SentenceOrdinal: ordinal, TokenOrdinal: tokenOrdinal,
		Sentence: sentence.Text, TargetWord: targetWord, Gloss: "a house", SentenceTranslation: "A translation.",
		Form: domain.FluencyForm{Surface: targetWord}, RankingStep: 3,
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
	first := s.seedReviewContext(word, "Ein Haus steht am See.", 50)
	second := s.seedReviewContext(word, "Das schoene Haus ist alt.", 51)

	// The first Mature review uses the oldest ready context.
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	assert.Equal(t, first.ID, card.Context.ID)
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, page, "steht am See.", "the card shows the context's sentence")
	assert.Contains(t, page, `mark class="study-card__target">Haus`, "the context's target is marked")
	assert.Contains(t, page, first.Gloss, "the card shows the context's own Gloss")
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
	assert.NotContains(t, repeatPage, second.Sentence)
	s.gradeShown(repeat, "got-it")

	// Re-maturing resumes rotation at the next context.
	s.makeMature("haus", 30)
	s.makeReviewDue(word.ID)
	card, err = s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context, "rotation resumes after re-maturing")
	assert.Equal(t, second.ID, card.Context.ID, "the next Mature review shows the next context")
	s.gradeShown(card, "got-it")

	// With every context used, the review falls back to the introducing
	// sentence and never waits.
	s.makeReviewDue(word.ID)
	card, err = s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "with none ready the review uses the introducing sentence")
	introduction := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.NotContains(t, introduction, "steht am See.", "with none ready no seeded context is shown")
	assert.NotContains(t, introduction, "Das schoene Haus", "with none ready no seeded context is shown")
	assert.NotContains(t, introduction, "data-study-context-source", "an introducing card has no From line")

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
	assert.Equal(t, []string{first.ID, "", second.ID}, contextIDs)
}

func TestStudyMatureReviewGradingKeepsTheSchedule(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	context := s.seedReviewContext(word, "Ein Haus steht am See.", 60)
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
	requests := len(s.provider.fluencyRequests())

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	assert.Len(t, s.provider.fluencyRequests(), requests, "a page request never calls a provider")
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
			if context.ProgressID == word.ID && context.Agreement == domain.FluencyAgrees && !context.Used {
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
	assert.NotEqual(t, material.Sentence, s.reviewContexts()[0].Sentence, "the context is another sentence")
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
		   AND t.canonical_lemma = $4 AND t.upos = $5 AND cs.sentence_text <> $6
		 ORDER BY t.sentence_ordinal, t.token_ordinal LIMIT 1`,
		s.owner.ID, material.AnalysisRunID, material.CorpusID,
		progress.CanonicalLemma, progress.UPOS, material.Sentence).Scan(&ordinal, &token, &surface, &sentence))
	require.NoError(s.t, s.store.RecordStudyReviewContext(s.ctx, s.owner.ID, domain.ReviewContextRecord{
		ProgressID: progress.ID, Agreement: domain.FluencyAgrees, Reason: domain.FluencyReasonSameMeaning,
		BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
		SentenceOrdinal: ordinal, TokenOrdinal: token,
		Sentence: sentence, TargetWord: surface, Gloss: "a house", SentenceTranslation: "A translation.",
		Form: domain.FluencyForm{Surface: surface}, RankingStep: 3,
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
	for _, context := range s.reviewContexts() {
		if context.ID == id {
			return context
		}
	}
	s.t.Fatalf("no review context %s", id)
	return domain.ReviewContext{}
}

func TestStudyAnalysisUpdateThatChangesAReviewContextsSentenceRetiresIt(t *testing.T) {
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

	retired := s.reviewedContext(context.ID)
	assert.True(t, retired.Stale, "a changed sentence is no longer used")
	assert.False(t, retired.Used, "an unused context is not marked used")
	card, err = s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "the next Mature review does not use the changed sentence")

	// The freed slot is prepared: opening Today replaces it with another
	// sentence, with no provider call on the page.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	testutil.Eventually(t, 60*time.Second, "a replacement Review context", func() (bool, string) {
		for _, item := range s.reviewContexts() {
			if item.ProgressID == word.ID && item.ID != context.ID && item.Agreement == domain.FluencyAgrees && !item.Used && !item.Stale {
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

	retired := s.reviewedContext(context.ID)
	assert.True(t, retired.Stale, "a context judged against the earlier meaning is not used")
	assert.False(t, retired.Used)
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "the next Mature review does not use the earlier meaning's context")

	// A new candidate is checked against the meaning now in force. It may be
	// copied from a Fluency context (which Fluency judged against that meaning),
	// so no provider call is then needed.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	var replacement domain.ReviewContext
	testutil.Eventually(t, 60*time.Second, "a replacement Review context", func() (bool, string) {
		for _, item := range s.reviewContexts() {
			if item.ProgressID == word.ID && item.ID != context.ID && item.Agreement == domain.FluencyAgrees && !item.Used && !item.Stale {
				replacement = item
				return true, ""
			}
		}
		return false, "no replacement is ready"
	})
	assert.False(t, replacement.CreatedAt.Before(refreshed.MeaningRefreshedAt), "the replacement is judged against the new meaning")
	if replacement.SeededFromFluencyContextID == "" {
		requests := s.provider.fluencyRequests()
		require.NotEmpty(t, requests)
		assert.Equal(t, refreshed.LearnedMeaning, requests[len(requests)-1].LearnedMeaning, "the new candidate is checked against the new meaning")
	}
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

	retired := s.reviewedContext(context.ID)
	assert.True(t, retired.Stale, "a corrected re-introduction retires a context judged against the earlier meaning")
	assert.True(t, s.word("haus").Corrected())
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context)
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
	s.seedReviewContext(card.Progress, "Ein Haus steht am See.", 70)

	card, err = s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "a learning review keeps the introducing sentence")
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.NotContains(t, page, "steht am See.", "a learning review keeps the introducing sentence")
	assert.NotContains(t, page, "data-study-context-source")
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
	return s.makeMature("haus", 30)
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
	for _, form := range fluencyForms {
		s.addFluencySentence("reading", form)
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

// A Started Book with no placed anchor is unread in full, so it supplies no
// Review context; the word is reviewed in its introducing sentence (spec #3261).
func TestStudyReviewContextTreatsAStartedBookWithNoAnchorAsUnreadInFull(t *testing.T) {
	t.Parallel()
	s := newReviewContextHarness(t)
	candidates := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	for _, form := range fluencyForms {
		s.addFluencySentence("reading", form)
	}
	// Started with no placed anchor: its whole text is unread.
	s.markStarted(t, candidates)
	// An unrestricted Book supplies the introducing sentence.
	s.seedBook("library", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	word := s.introduceHausForReviewContext()
	s.makeReviewDue(word.ID)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	s.waitForReviewContextPreparation()

	assert.Empty(t, s.reviewContexts(), "no context comes from the wholly unread Started Book")
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Nil(t, card.Context, "the word is reviewed in its introducing sentence, not exhausted")
}

// Only Started Books are restricted: an On hold, Read or To Read Book still
// supplies a Review context even with no Reading position (spec #3261).
func TestStudyReviewContextIgnoresBooksThatAreNotStarted(t *testing.T) {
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
			for _, form := range fluencyForms {
				s.addFluencySentence("candidates", form)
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
			assert.Equal(t, book.ID, contexts[0].BookID, "a Book that is not Started is unrestricted")
		})
	}
}
