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
		{Name: "a Production grade rechecks withdrawn, held, superseded, corrected and reported words under the locked Study progress", Run: productionStaleStateScenario},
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

// productionStaleStateScenario checks the stale conditions a Production grade
// rechecks under the locked Study progress row: a withdrawn word, a held
// Wrong-word report, a material superseded by a report or correction
// (including after the replacement completes and across the next Study day)
// are all refused with no Production progress or log row, while a real
// same-word refresh still counts for the material shown.
func productionStaleStateScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	at := studyReportDay
	planStore, choices, production := h.StudyDayPlan(), h.StudyProductionChoices(), h.StudyProduction()
	corrections, reports := h.StudyCorrections(), h.StudyReports()
	lemmas := []string{"withdrawn", "held", "superseded", "corrected", "reported"}
	words := make(map[string]domain.StudyProgress, len(lemmas))
	for _, lemma := range lemmas {
		word := matureProductionPlanWord(t, h, owner, lemma)
		_, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, at)
		require.NoError(t, err)
		words[lemma] = word
	}
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, at)
	require.NoError(t, err)
	require.Len(t, plan.Items, len(lemmas))
	entries := make(map[string]domain.StudyDayPlanItem, len(lemmas))
	for _, lemma := range lemmas {
		entry := planEntry(t, plan, lemma)
		assert.Equal(t, domain.StudyDayPlanFirstProduction, entry.Kind)
		entries[lemma] = entry
	}
	refuse := func(name string, word domain.StudyProgress, record domain.StudyProductionGradeRecord) {
		t.Helper()
		require.ErrorIs(t, production.RecordStudyProductionGrade(owner, record), domain.ErrStudyStale, name)
		rows, err := production.ListStudyProduction(owner, Language)
		require.NoError(t, err)
		for _, row := range rows {
			assert.NotEqual(t, word.ID, row.ProgressID, "%s writes no Production progress", name)
		}
	}
	grade := func(word domain.StudyProgress, materialID string, reviewedAt time.Time, studyDay string, entry *domain.StudyDayPlanItem) domain.StudyProductionGradeRecord {
		record := domain.StudyProductionGradeRecord{
			ProgressID: word.ID, ExpectedReps: 0, MaterialID: materialID, Grade: domain.StudyGradeGotIt,
			ReviewedAt: reviewedAt, StudyDay: studyDay, After: productionAfter(reviewedAt, 1),
		}
		if entry != nil {
			record.PlanID, record.PlanItemID, record.PlanItemKind = plan.ID, entry.ID, entry.Kind
		}
		return record
	}

	// A withdrawn word is stale.
	withdrawn := words["withdrawn"]
	require.NoError(t, corrections.SetStudyWordWithdrawn(owner, withdrawn.ID, true, at.Add(time.Minute)))
	refuse("a withdrawn word", withdrawn, grade(withdrawn, withdrawn.MaterialID, at.Add(2*time.Minute), "2026-11-25", nil))

	// A word held by an open Wrong-word report is stale.
	held := words["held"]
	_, err = reports.CreateStudyReport(owner, reportRecord(held, domain.StudyReportWrongWord, "wrong"))
	require.NoError(t, err)
	refuse("a held word", held, grade(held, held.MaterialID, at.Add(2*time.Minute), "2026-11-25", nil))

	// Current material superseded by a report or correction: the active plan
	// entry stays active, and the Production grade naming the superseded
	// material is refused without counting or completing it.
	superseded := words["superseded"]
	require.NoError(t, corrections.SupersedeStudyMaterial(owner, superseded.MaterialID))
	supersededEntry := entries["superseded"]
	refuse("a superseded word", superseded, grade(superseded, superseded.MaterialID, at.Add(2*time.Minute), "2026-11-25", &supersededEntry))
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 0, stored.AnswerCount, "a superseded material counts no Production answer")
	assert.True(t, planEntryByID(t, stored, supersededEntry.ID).Active(), "a superseded material completes no Production entry")

	// A correction completes its replacement and marks the word corrected: the
	// old material stays refused even while the active plan entry is waiting,
	// and across the next Study day.
	corrected := words["corrected"]
	require.NoError(t, corrections.SupersedeStudyMaterial(owner, corrected.MaterialID))
	replacement, created, err := h.Study().ReserveStudyMaterial(owner, corrected.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, replacement, studyReadyContent()))
	require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, at.Add(2*time.Hour)))
	correctedEntry := entries["corrected"]
	refuse("a corrected word's old material", corrected, grade(corrected, corrected.MaterialID, at.Add(3*time.Hour), "2026-11-25", &correctedEntry))
	refuse("a corrected word's old material across the Study day", corrected, grade(corrected, corrected.MaterialID, at.Add(24*time.Hour), "2026-11-26", nil))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 0, stored.AnswerCount, "a corrected word's old material counts no Production answer")
	assert.True(t, planEntryByID(t, stored, correctedEntry.ID).Active(), "a corrected word's old material completes no Production entry")

	// An Unsuitable-context report replaces the material the same way, so its
	// old material stays refused after the replacement completes and across
	// the next Study day.
	reported := words["reported"]
	_, err = reports.CreateStudyReport(owner, reportRecord(reported, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	replacement, created, err = h.Study().ReserveStudyMaterial(owner, reported.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, replacement, studyReadyContent()))
	require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, at.Add(2*time.Hour)))
	refuse("a reported word's old material", reported, grade(reported, reported.MaterialID, at.Add(3*time.Hour), "2026-11-25", nil))
	refuse("a reported word's old material across the Study day", reported, grade(reported, reported.MaterialID, at.Add(24*time.Hour), "2026-11-26", nil))

	rows, err := production.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, rows, "no refused Production grade creates Production progress")
}
