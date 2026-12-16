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
		{Name: "a placed position is read back, replaced and kept apart from the Study status", Run: studyPriorityScenario},
		{Name: "a Study priority is the learner's own and never adds a study language", Run: studyPriorityOwnerScenario},
		{Name: "a Study status is the learner's own and never adds a study language", Run: studyStatusOwnerScenario},
		{Name: "New words a day defaults to 10, preserves an explicit 0, validates its value and keeps status and priority", Run: studyNewWordsPerDayScenario},
	}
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

	require.NoError(t, store.SetStudyLanguagePriorities(owner, map[string]int{"de": 2}, studyStatusDay))
	require.NoError(t, store.SetStudyNewWordsPerDay(owner, "it", 30, studyStatusDay))
	statuses, err = store.StudyLanguageStatuses(owner)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusAcquiring, statuses["it"], "a new setting row is Acquiring")
	require.NoError(t, store.SetStudyLanguageStatus(owner, "it", domain.StudyStatusMaintaining, studyStatusDay))
	require.NoError(t, store.SetStudyLanguagePriorities(owner, map[string]int{"it": 1}, studyStatusDay))
	value, err = store.StudyNewWordsPerDay(owner, "it")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(30), value, "status and priority upserts preserve the intake")
	positions, err := store.StudyLanguagePriorities(owner)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"de": 2, "it": 1}, positions)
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

func studyPriorityScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store := h.Seeds().Owner(), h.StudyLanguageSettings()
	t.Run("nothing placed has no row", func(t *testing.T) {
		positions, err := store.StudyLanguagePriorities(owner)
		require.NoError(t, err)
		assert.Empty(t, positions)
	})
	require.NoError(t, store.SetStudyLanguageStatus(owner, "de", domain.StudyStatusPaused, studyStatusDay))
	require.NoError(t, store.SetStudyLanguagePriorities(owner, map[string]int{"de": 2, "it": 1}, studyStatusDay))
	t.Run("a placed position is read back", func(t *testing.T) {
		positions, err := store.StudyLanguagePriorities(owner)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"de": 2, "it": 1}, positions)
	})
	require.NoError(t, store.SetStudyLanguagePriorities(owner, map[string]int{"it": 5}, studyStatusDay.Add(time.Minute)))
	t.Run("a language not named keeps its place", func(t *testing.T) {
		positions, err := store.StudyLanguagePriorities(owner)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"de": 2, "it": 5}, positions)
	})
	t.Run("placing keeps an existing status and gives a new one Acquiring", func(t *testing.T) {
		statuses, err := store.StudyLanguageStatuses(owner)
		require.NoError(t, err)
		assert.Equal(t, domain.StudyStatusPaused, domain.StudyStatusOf(statuses, "de"))
		assert.Equal(t, domain.StudyStatusAcquiring, domain.StudyStatusOf(statuses, "it"))
	})
	require.NoError(t, store.SetStudyLanguageStatus(owner, "de", domain.StudyStatusAcquiring, studyStatusDay.Add(2*time.Minute)))
	t.Run("choosing a status never rewrites a position", func(t *testing.T) {
		positions, err := store.StudyLanguagePriorities(owner)
		require.NoError(t, err)
		assert.Equal(t, 2, positions["de"])
	})
	t.Run("a position is positive", func(t *testing.T) {
		assert.Error(t, store.SetStudyLanguagePriorities(owner, map[string]int{"de": 0}, studyStatusDay))
	})
}

func studyPriorityOwnerScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other, store := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyLanguageSettings()
	require.NoError(t, store.SetStudyLanguagePriorities(owner, map[string]int{"fr": 1}, studyStatusDay))
	t.Run("another learner's positions are not visible", func(t *testing.T) {
		positions, err := store.StudyLanguagePriorities(other)
		require.NoError(t, err)
		assert.Empty(t, positions)
	})
	t.Run("a position row never adds a study language", func(t *testing.T) {
		languages, err := h.Classical().ListStudyLanguages(owner)
		require.NoError(t, err)
		for _, language := range languages {
			assert.NotEqual(t, "fr", language.Language)
		}
	})
}
