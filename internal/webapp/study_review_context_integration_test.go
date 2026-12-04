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
