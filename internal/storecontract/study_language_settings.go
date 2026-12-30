package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var studyStatusDay = time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)

func studyLanguageSettingScenarios() []Scenario {
	return []Scenario{
		{Name: "a language with no chosen Study status is absent, and choosing one replaces the last", Run: studyStatusChooseScenario},
		{Name: "a Study status is the learner's own and never adds a study language", Run: studyStatusOwnerScenario},
		{Name: "the latest recognition or Production review is read per language and is the learner's own", Run: studyLanguageLastStudiedScenario},
		{Name: "New words a day defaults to 10, preserves an explicit 0, validates its value and keeps status", Run: studyNewWordsPerDayScenario},
		{Name: "a setting or status change returns the effective previous value read under the same lock", Run: studyLanguageSettingPreviousValueScenario},
	}
}

func studyLanguageSettingPreviousValueScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
	settings, planStore := h.StudyLanguageSettings(), h.StudyDayPlan()

	previous, err := settings.ChangeStudyNewWordsPerDay(owner, Language, 5, studyStatusDay)
	require.NoError(t, err)
	assert.Equal(t, domain.DefaultStudyNewWordsPerDay, previous, "an absent setting reads as 10")
	previous, err = settings.ChangeStudyNewWordsPerDay(owner, Language, 5, studyStatusDay.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(5), previous, "saving the same value returns the prior setting")
	previous, err = settings.ChangeStudyNewWordsPerDay(owner, Language, 0, studyStatusDay.Add(2*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(5), previous, "lowering returns the prior setting")

	require.NoError(t, settings.SetStudyLanguageStatus(other, Language, domain.StudyStatusPaused, studyStatusDay))
	previous, err = settings.ChangeStudyNewWordsPerDay(other, Language, 30, studyStatusDay.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, domain.DefaultStudyNewWordsPerDay, previous, "a NULL setting reads as 10")

	status, err := planStore.ChangeStudyStatus(owner, Language, domain.StudyStatusMaintaining, studyStatusDay)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusAcquiring, status, "an absent status reads as Acquiring")
	status, err = planStore.ChangeStudyStatus(owner, Language, domain.StudyStatusPaused, studyStatusDay.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusMaintaining, status, "the previous status is returned")
	status, err = planStore.ChangeStudyStatus(owner, Language, domain.StudyStatusAcquiring, studyStatusDay.Add(2*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusPaused, status, "moving back returns the prior status")
}

func studyNewWordsPerDayScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other, store := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyLanguageSettings()
	value, err := store.StudyNewWordsPerDay(owner, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.DefaultStudyNewWordsPerDay, value, "a language with no row reads as 10")

	require.NoError(t, store.SetStudyLanguageStatus(owner, "de", domain.StudyStatusPaused, studyStatusDay))
	value, err = store.StudyNewWordsPerDay(owner, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.DefaultStudyNewWordsPerDay, value, "a NULL setting reads as 10")

	require.NoError(t, store.SetStudyNewWordsPerDay(owner, "de", 0, studyStatusDay.Add(time.Minute)))
	value, err = store.StudyNewWordsPerDay(owner, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(0), value, "an explicit 0 is preserved")
	statuses, err := store.StudyLanguageStatuses(owner)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusPaused, statuses["de"], "setting the intake leaves the status alone")

	require.NoError(t, store.SetStudyNewWordsPerDay(owner, "it", 30, studyStatusDay))
	statuses, err = store.StudyLanguageStatuses(owner)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusAcquiring, statuses["it"], "a new setting row is Acquiring")
	require.NoError(t, store.SetStudyLanguageStatus(owner, "it", domain.StudyStatusMaintaining, studyStatusDay))
	value, err = store.StudyNewWordsPerDay(owner, "it")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(30), value, "a status upsert preserves the intake")
	require.NoError(t, store.SetStudyLanguageStatus(owner, "de", domain.StudyStatusAcquiring, studyStatusDay.Add(2*time.Minute)))
	value, err = store.StudyNewWordsPerDay(owner, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(0), value, "a status change preserves the intake")

	require.Error(t, store.SetStudyNewWordsPerDay(owner, "de", 7, studyStatusDay))
	value, err = store.StudyNewWordsPerDay(owner, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(0), value, "an invalid value changes nothing")

	otherValue, err := store.StudyNewWordsPerDay(other, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.DefaultStudyNewWordsPerDay, otherValue, "another learner's setting is not visible")
}

func studyStatusChooseScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store := h.Seeds().Owner(), h.StudyLanguageSettings()
	statuses, err := store.StudyLanguageStatuses(owner)
	require.NoError(t, err)
	assert.Empty(t, statuses, "nothing chosen is Acquiring and has no row")

	require.NoError(t, store.SetStudyLanguageStatus(owner, "de", domain.StudyStatusPaused, studyStatusDay))
	require.NoError(t, store.SetStudyLanguageStatus(owner, "it", domain.StudyStatusMaintaining, studyStatusDay))
	statuses, err = store.StudyLanguageStatuses(owner)
	require.NoError(t, err)
	assert.Equal(t, map[string]domain.StudyStatus{"de": domain.StudyStatusPaused, "it": domain.StudyStatusMaintaining}, statuses)

	require.NoError(t, store.SetStudyLanguageStatus(owner, "de", domain.StudyStatusAcquiring, studyStatusDay.Add(time.Minute)))
	statuses, err = store.StudyLanguageStatuses(owner)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusAcquiring, statuses["de"])
	assert.Equal(t, domain.StudyStatusMaintaining, statuses["it"], "another language's status is left alone")
}

func studyStatusOwnerScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other, store := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyLanguageSettings()
	require.NoError(t, store.SetStudyLanguageStatus(owner, "fr", domain.StudyStatusPaused, studyStatusDay))
	t.Run("another learner's statuses are not visible", func(t *testing.T) {
		statuses, err := store.StudyLanguageStatuses(other)
		require.NoError(t, err)
		assert.Empty(t, statuses)
	})
	t.Run("a status row never adds a study language", func(t *testing.T) {
		languages, err := h.Classical().ListStudyLanguages(owner)
		require.NoError(t, err)
		for _, language := range languages {
			assert.NotEqual(t, "fr", language.Language)
		}
	})
}

func studyLanguageLastStudiedScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other, store := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyLanguageSettings()

	utc := func(times map[string]time.Time) map[string]time.Time {
		out := make(map[string]time.Time, len(times))
		for language, at := range times {
			out[language] = at.UTC()
		}
		return out
	}
	last, err := store.StudyLanguageLastStudied(owner)
	require.NoError(t, err)
	assert.Empty(t, last, "a language with no review is absent")

	base := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	recognition := domain.StudyMemory{
		State: domain.StudyStateReview, Due: base.Add(24 * time.Hour),
		Stability: 3, Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: base,
	}
	seedWord := func(identity domain.StudyItem) domain.StudyProgress {
		material := readyStudyWord(t, h.Study(), owner, identity)
		return seedIntroducedStudyWord(t, h, owner, identity, material, base)
	}
	haus := seedWord(studyNoun("haus"))
	tisch := seedWord(studyNoun("tisch"))
	casa := seedWord(studyWord("it", "casa", "NOUN"))

	firstRecognition := base.Add(time.Hour)
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: haus.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: firstRecognition, StudyDay: "2026-11-25", After: recognition,
	}))
	last, err = store.StudyLanguageLastStudied(owner)
	require.NoError(t, err)
	assert.Equal(t, map[string]time.Time{"de": firstRecognition}, utc(last), "a recognition review sets the language's last studied time")

	secondRecognition := base.Add(90 * time.Minute)
	secondAfter := recognition
	secondAfter.LastReview = secondRecognition
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: tisch.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: secondRecognition, StudyDay: "2026-11-25", After: secondAfter,
	}))
	last, err = store.StudyLanguageLastStudied(owner)
	require.NoError(t, err)
	assert.Equal(t, secondRecognition, last["de"].UTC(), "the language's latest recognition review wins")

	productionAt := base.Add(2 * time.Hour)
	require.NoError(t, h.StudyProduction().RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
		ProgressID: haus.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: productionAt, StudyDay: "2026-11-25", After: productionAfter(productionAt, 1),
	}))
	laterRecognition := base.Add(3 * time.Hour)
	laterAfter := recognition
	laterAfter.LastReview = laterRecognition
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: casa.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: laterRecognition, StudyDay: "2026-11-25", After: laterAfter,
	}))
	last, err = store.StudyLanguageLastStudied(owner)
	require.NoError(t, err)
	assert.Equal(t, map[string]time.Time{"de": productionAt, "it": laterRecognition}, utc(last),
		"a Production review counts and the later of a language's reviews wins")

	otherLast, err := store.StudyLanguageLastStudied(other)
	require.NoError(t, err)
	assert.Empty(t, otherLast, "another learner's reviews are not visible")
}
