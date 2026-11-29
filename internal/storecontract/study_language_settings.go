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
	}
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
	statuses, err := store.StudyLanguageStatuses(other)
	require.NoError(t, err)
	assert.Empty(t, statuses, "another learner's statuses are not visible")

	languages, err := h.Classical().ListStudyLanguages(owner)
	require.NoError(t, err)
	for _, language := range languages {
		assert.NotEqual(t, "fr", language.Language, "a status row never adds a study language")
	}
}
