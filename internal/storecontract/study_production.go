package storecontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyProductionScenarios pin the Production progress and log transitions both
// stores share (ADR 0166 decision 8, ADR 0088 decision 2): a first grade
// creating the memory, later grades updating it, the log naming its sentence,
// and the deletion of a word's Study progress taking its Production progress
// with it. The append-only trigger has no contract seam: it is SQL behavior,
// tested by the migration's integration test.
func studyProductionScenarios() []Scenario {
	return []Scenario{
		{Name: "a first production grade creates Production progress and its log row", Run: productionFirstGradeScenario},
		{Name: "a later production grade updates Production progress and appends its log row", Run: productionLaterGradeScenario},
		{Name: "a production log row names its context or is refused", Run: productionContextScenario},
		{Name: "a production log's last use is read per sentence", Run: productionSentenceUsesScenario},
		{Name: "Production progress goes with the word's deleted Study progress", Run: productionCascadeScenario},
	}
}

// productionAfter is the memory a production grade computes: on a same-day
// step, one production grade recorded.
func productionAfter(at time.Time, reps int64) domain.StudyMemory {
	return domain.StudyMemory{
		State: domain.StudyStateLearning, Due: at.Add(10 * time.Minute),
		Stability: 1.2, Difficulty: 5, RemainingSteps: 1, Reps: reps, LastReview: at,
	}
}

// matureProductionWord is a word on a Mature schedule that a Production card
// may grade.
func matureProductionWord(t *testing.T, h Harness, owner string) domain.StudyProgress {
	t.Helper()
	return matureReviewContextWord(t, h, owner, studyNoun("weg"))
}

func productionFirstGradeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, production := h.Seeds().Owner(), h.StudyProduction()
	word := matureProductionWord(t, h, owner)
	at, after := studyReportDay, productionAfter(studyReportDay, 1)
	first := domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: at, StudyDay: "2026-11-25", After: after,
	}
	require.NoError(t, production.RecordStudyProductionGrade(owner, first))

	rows, err := production.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, word.ID, rows[0].ProgressID, "the progress belongs to the word")
	assert.Equal(t, domain.StudyStateLearning, rows[0].Memory.State)
	assert.InDelta(t, 1.2, rows[0].Memory.Stability, 1e-9)
	assert.EqualValues(t, 1, rows[0].Memory.Reps)
	assert.True(t, after.Due.Equal(rows[0].Memory.Due))

	logs, err := production.ListStudyProductionReviewLog(owner, rows[0].ID)
	require.NoError(t, err)
	require.Len(t, logs, 1)
	assert.Equal(t, domain.StudyGradeGotIt, logs[0].Grade)
	assert.Equal(t, word.MaterialID, logs[0].MaterialID, "the log records the word's Study material")
	assert.Equal(t, domain.ReviewContextIntroducing, logs[0].ContextKind)
	assert.Empty(t, logs[0].ReviewContextID)
	assert.Equal(t, domain.StudyStateNew, logs[0].Before.State, "the first grade starts from a new memory")
	assert.EqualValues(t, 0, logs[0].Before.Reps)
	assert.Equal(t, domain.StudyStateLearning, logs[0].After.State)
	assert.True(t, after.Due.Equal(logs[0].After.Due))

	other, err := production.ListStudyProduction(h.Seeds().OtherOwner(), Language)
	require.NoError(t, err)
	assert.Empty(t, other, "another learner reads no Production progress")
	another, err := production.ListStudyProduction(owner, "it")
	require.NoError(t, err)
	assert.Empty(t, another, "another language reads none")

	require.ErrorIs(t, production.RecordStudyProductionGrade(owner, first), domain.ErrStudyStale, "a replayed first grade is stale")
	foreign := first
	foreign.ProgressID = uuid.NewString()
	require.ErrorIs(t, production.RecordStudyProductionGrade(owner, foreign), domain.ErrNotFound, "another learner's word is not found")
}

func productionLaterGradeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, production := h.Seeds().Owner(), h.StudyProduction()
	word := matureProductionWord(t, h, owner)
	first := domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeAgain,
		ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: productionAfter(studyReportDay, 1),
	}
	require.NoError(t, production.RecordStudyProductionGrade(owner, first))
	rows, err := production.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	productionID := rows[0].ID

	// A later grade moves the memory and logs the state it replaced.
	laterAt := studyReportDay.Add(20 * time.Minute)
	after := productionAfter(laterAt, 2)
	later := domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 1, Grade: domain.StudyGradeGotIt,
		ReviewedAt: laterAt, StudyDay: "2026-11-25", After: after,
	}
	require.NoError(t, production.RecordStudyProductionGrade(owner, later))
	rows, err = production.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.EqualValues(t, 2, rows[0].Memory.Reps, "the later grade updated the same row")
	assert.True(t, after.Due.Equal(rows[0].Memory.Due))

	logs, err := production.ListStudyProductionReviewLog(owner, productionID)
	require.NoError(t, err)
	require.Len(t, logs, 2, "each grade appends its own row")
	assert.Equal(t, domain.StudyGradeAgain, logs[0].Grade)
	assert.Equal(t, domain.StudyGradeGotIt, logs[1].Grade)
	assert.EqualValues(t, 1, logs[1].Before.Reps, "the later grade records the memory it replaced")
	assert.True(t, productionAfter(studyReportDay, 1).Due.Equal(logs[1].Before.Due))

	stale := later
	stale.ReviewedAt, stale.StudyDay = later.ReviewedAt.Add(time.Minute), "2026-11-25"
	stale.After = productionAfter(stale.ReviewedAt, 3)
	require.ErrorIs(t, production.RecordStudyProductionGrade(owner, stale), domain.ErrStudyStale, "a replayed grade is stale")

	foreign := later
	foreign.ProgressID = uuid.NewString()
	require.ErrorIs(t, production.RecordStudyProductionGrade(owner, foreign), domain.ErrNotFound)
}

func productionContextScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, production := h.Seeds().Owner(), h.StudyProduction()
	seedReviewBook(t, h)
	word := matureProductionWord(t, h, owner)
	occurrences := reviewContextRefs(t, h, owner)
	require.NoError(t, h.StudyProgress().RecordStudyReviewContext(owner, reviewContextRecord(t, h, owner, word, occurrences[0])))
	contexts := storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)

	first := domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: productionAfter(studyReportDay, 1),
	}
	require.NoError(t, production.RecordStudyProductionGrade(owner, first))
	rows, err := production.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	require.Len(t, rows, 1)

	// A Review-context row naming the word's own context is recorded, as the
	// rotation ticket will write it.
	withContext := first
	withContext.ExpectedReps = 1
	withContext.ReviewedAt = studyReportDay.Add(time.Minute)
	withContext.After = productionAfter(withContext.ReviewedAt, 2)
	withContext.ContextKind, withContext.ReviewContextID = domain.ReviewContextReview, contexts[0].ID
	require.NoError(t, production.RecordStudyProductionGrade(owner, withContext))
	logs, err := production.ListStudyProductionReviewLog(owner, rows[0].ID)
	require.NoError(t, err)
	require.Len(t, logs, 2)
	assert.Equal(t, domain.ReviewContextReview, logs[1].ContextKind)
	assert.Equal(t, contexts[0].ID, logs[1].ReviewContextID)

	// A Review-context row must name the word's context; a context that is not
	// the word's, or a kind that does not carry its context, is refused.
	foreignContext := withContext
	foreignContext.ExpectedReps = 2
	foreignContext.ReviewedAt = withContext.ReviewedAt.Add(time.Minute)
	foreignContext.ReviewContextID = uuid.NewString()
	require.ErrorIs(t, production.RecordStudyProductionGrade(owner, foreignContext), domain.ErrStudyStale, "a context that is not the word's is refused")

	noContext := withContext
	noContext.ExpectedReps = 2
	noContext.ReviewContextID = ""
	require.Error(t, production.RecordStudyProductionGrade(owner, noContext), "a Review-context row must name its context")

	anIntroducingContext := withContext
	anIntroducingContext.ExpectedReps = 2
	anIntroducingContext.ContextKind, anIntroducingContext.ReviewContextID = domain.ReviewContextIntroducing, contexts[0].ID
	require.Error(t, production.RecordStudyProductionGrade(owner, anIntroducingContext), "an introducing row names no context")
}

// productionSentenceUsesScenario reads each sentence's last production use from
// the log: the material under introducing, a Review context under its own id,
// with a later grade moving only that sentence's use. The card's rotation reads
// this (ADR 0166 decision 3).
func productionSentenceUsesScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, production := h.Seeds().Owner(), h.StudyProduction()
	seedReviewBook(t, h)
	word := matureProductionWord(t, h, owner)
	occurrences := reviewContextRefs(t, h, owner)
	require.NoError(t, h.StudyProgress().RecordStudyReviewContext(owner, reviewContextRecord(t, h, owner, word, occurrences[0])))
	contexts := storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)

	at := studyReportDay
	first := domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: at, StudyDay: "2026-11-25", After: productionAfter(at, 1),
	}
	require.NoError(t, production.RecordStudyProductionGrade(owner, first))
	rows, err := production.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	productionID := rows[0].ID

	uses, err := production.ListStudyProductionSentenceUses(owner, Language)
	require.NoError(t, err)
	materialUses := uses[productionID]
	require.Len(t, materialUses, 1)
	assert.Equal(t, domain.ReviewContextIntroducing, materialUses[0].ContextKind)
	assert.Empty(t, materialUses[0].ReviewContextID)
	assert.True(t, at.Equal(materialUses[0].LastUsedAt), "the first card used the material at its review time")

	// A Review-context grade records its own use, and the material's first use
	// stays the older one.
	contextAt := at.Add(20 * time.Minute)
	withContext := first
	withContext.ExpectedReps, withContext.ReviewedAt = 1, contextAt
	withContext.After = productionAfter(contextAt, 2)
	withContext.ContextKind, withContext.ReviewContextID = domain.ReviewContextReview, contexts[0].ID
	require.NoError(t, production.RecordStudyProductionGrade(owner, withContext))

	// A later grade of the same context moves that context's use, and nothing
	// else's.
	lastAt := contextAt.Add(20 * time.Minute)
	again := withContext
	again.ExpectedReps, again.ReviewedAt = 2, lastAt
	again.After = productionAfter(lastAt, 3)
	require.NoError(t, production.RecordStudyProductionGrade(owner, again))

	uses, err = production.ListStudyProductionSentenceUses(owner, Language)
	require.NoError(t, err)
	wordUses := uses[productionID]
	require.Len(t, wordUses, 2, "one use per sentence, whatever its grades")
	byKind := map[domain.ReviewContextKind]domain.StudyProductionSentenceUse{}
	for _, use := range wordUses {
		byKind[use.ContextKind] = use
	}
	material, ok := byKind[domain.ReviewContextIntroducing]
	require.True(t, ok)
	assert.Empty(t, material.ReviewContextID)
	assert.True(t, at.Equal(material.LastUsedAt), "the material keeps its last use")
	context, ok := byKind[domain.ReviewContextReview]
	require.True(t, ok)
	assert.Equal(t, contexts[0].ID, context.ReviewContextID)
	assert.True(t, lastAt.Equal(context.LastUsedAt), "a context's later grade moves its last use")

	other, err := production.ListStudyProductionSentenceUses(h.Seeds().OtherOwner(), Language)
	require.NoError(t, err)
	assert.Empty(t, other, "another learner reads no uses")
	another, err := production.ListStudyProductionSentenceUses(owner, "it")
	require.NoError(t, err)
	assert.Empty(t, another, "another language reads none")
}

// productionCascadeScenario holds that deleting a word's Study progress takes
// its Production progress and log with it, as the foreign keys require. A
// Wrong-word report of a word with no graded recognition review deletes that
// progress.
func productionCascadeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, production := h.Seeds().Owner(), h.StudyProduction()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	at := studyReportDay
	require.NoError(t, production.RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: at, StudyDay: "2026-11-25", After: productionAfter(at, 1),
	}))
	rows, err := production.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	productionID := rows[0].ID

	_, err = h.StudyReports().CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, "wrong"))
	require.NoError(t, err)

	rows, err = production.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, rows, "the word's Production progress goes with its Study progress")
	logs, err := production.ListStudyProductionReviewLog(owner, productionID)
	require.NoError(t, err)
	assert.Empty(t, logs, "its production review log goes too")
}
