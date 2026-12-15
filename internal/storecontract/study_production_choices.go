package storecontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// StudyProductionChoiceStore is the Production choice surface under test (ADR
// 0192 §3-§5). A choice is keyed by the word's vocabulary identity in one
// study language and owned by one learner; the latest choice wins.
//
// ListStudyProductionChoices is the learner's choices in the language, keyed
// by identity; another learner's or another language's choices are absent.
// SetStudyProductionChoice takes the word's Study progress as the card does:
// a missing, foreign or other-language progress is domain.ErrNotFound, and an
// Idiom or a choice other than include or exclude is
// domain.ErrInvalidStudyProductionChoice. It returns the stored row and the
// choice it replaced, empty when there was none; a same-value repeat is a
// no-op with Changed false, moving no chosen_at or updated_at. Replacing a
// choice keeps the same row and strictly advances updated_at.
type StudyProductionChoiceStore interface {
	ListStudyProductionChoices(owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error)
	SetStudyProductionChoice(owner, language, progressID string, choice domain.StudyProductionChoice, chosenAt time.Time) (domain.StudyProductionChoiceChange, error)
}

func studyProductionChoiceScenarios() []Scenario {
	return []Scenario{
		{Name: "setting a Production choice stores it for the word's identity", Run: productionChoiceSetScenario},
		{Name: "replacing a Production choice keeps the latest and a same-value repeat changes nothing", Run: productionChoiceReplaceScenario},
		{Name: "Production choices belong to their learner and study language", Run: productionChoiceScopeScenario},
		{Name: "Production choices separate identities by part of speech and lexical discriminator", Run: productionChoiceIdentityScenario},
		{Name: "a Production choice refuses an Idiom and an invalid choice", Run: productionChoiceInvalidScenario},
	}
}

func productionChoiceSetScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	at := studyReportDay

	change, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, at)
	require.NoError(t, err)
	assert.True(t, change.Changed)
	assert.NotEmpty(t, change.Current.ID)
	assert.Equal(t, word.StudyItem, change.Current.StudyItem)
	assert.Equal(t, domain.StudyProductionInclude, change.Current.Choice)
	assert.True(t, at.Equal(change.Current.ChosenAt), "chosen %v, want %v", change.Current.ChosenAt, at)
	assert.False(t, change.Current.CreatedAt.IsZero())
	assert.False(t, change.Current.UpdatedAt.IsZero())
	assert.Empty(t, change.PreviousChoice, "there was no choice before")
	assert.True(t, change.PreviousChosenAt.IsZero())

	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, domain.StudyProductionInclude, listed[word.StudyItem])

	// The language is normalized on both reads and writes.
	normalized, err := choices.ListStudyProductionChoices(owner, "DE")
	require.NoError(t, err)
	assert.Equal(t, listed, normalized)
}

func productionChoiceReplaceScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	firstAt := studyReportDay

	first, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, firstAt)
	require.NoError(t, err)
	require.True(t, first.Changed)

	secondAt := firstAt.Add(time.Hour)
	second, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionExclude, secondAt)
	require.NoError(t, err)
	assert.True(t, second.Changed)
	assert.Equal(t, first.Current.ID, second.Current.ID, "the word keeps its one row")
	assert.Equal(t, domain.StudyProductionExclude, second.Current.Choice, "the latest choice wins")
	assert.Equal(t, domain.StudyProductionInclude, second.PreviousChoice)
	assert.True(t, firstAt.Equal(second.PreviousChosenAt))
	assert.True(t, secondAt.Equal(second.Current.ChosenAt))
	assert.True(t, second.Current.UpdatedAt.After(first.Current.UpdatedAt), "an effective change advances updated_at")
	assert.True(t, first.Current.CreatedAt.Equal(second.Current.CreatedAt), "created_at is kept")

	// Repeating the same choice changes nothing, not even its times.
	repeatAt := secondAt.Add(time.Hour)
	repeat, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionExclude, repeatAt)
	require.NoError(t, err)
	assert.False(t, repeat.Changed)
	assert.Equal(t, second.Current, repeat.Current, "a same-value repeat changes no time")
	assert.Equal(t, domain.StudyProductionExclude, repeat.PreviousChoice)
	assert.True(t, secondAt.Equal(repeat.PreviousChosenAt))

	// Replacing again returns to include, still on the same row.
	thirdAt := repeatAt.Add(time.Hour)
	third, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, thirdAt)
	require.NoError(t, err)
	assert.True(t, third.Changed)
	assert.Equal(t, first.Current.ID, third.Current.ID)
	assert.Equal(t, domain.StudyProductionInclude, third.Current.Choice)
	assert.Equal(t, domain.StudyProductionExclude, third.PreviousChoice)
	assert.True(t, secondAt.Equal(third.PreviousChosenAt))
	assert.True(t, third.Current.UpdatedAt.After(second.Current.UpdatedAt))

	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, domain.StudyProductionInclude, listed[word.StudyItem])
}

func productionChoiceScopeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other, choices := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyProductionChoices()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))

	_, err := choices.SetStudyProductionChoice(other, Language, word.ID, domain.StudyProductionInclude, studyReportDay)
	require.ErrorIs(t, err, domain.ErrNotFound, "another learner's word is not found")
	_, err = choices.SetStudyProductionChoice(owner, "it", word.ID, domain.StudyProductionInclude, studyReportDay)
	require.ErrorIs(t, err, domain.ErrNotFound, "another language's word is not found")
	_, err = choices.SetStudyProductionChoice(owner, Language, "not-a-uuid", domain.StudyProductionInclude, studyReportDay)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = choices.SetStudyProductionChoice(owner, Language, uuid.NewString(), domain.StudyProductionInclude, studyReportDay)
	require.ErrorIs(t, err, domain.ErrNotFound)

	_, err = choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, studyReportDay)
	require.NoError(t, err)
	mine, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	assert.Len(t, mine, 1)
	theirs, err := choices.ListStudyProductionChoices(other, Language)
	require.NoError(t, err)
	assert.Empty(t, theirs, "another learner reads no choices")
	elsewhere, err := choices.ListStudyProductionChoices(owner, "it")
	require.NoError(t, err)
	assert.Empty(t, elsewhere, "another language reads no choices")
}

func productionChoiceIdentityScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	noun := introducedStudyWord(t, h, owner, studyNoun("haus"))
	verb := introducedStudyWord(t, h, owner, domain.WordItem(Language, "haus", "VERB", ""))
	discriminated := introducedStudyWord(t, h, owner, domain.WordItem(Language, "haus", "NOUN", "source:1"))

	at := studyReportDay
	nounChange, err := choices.SetStudyProductionChoice(owner, Language, noun.ID, domain.StudyProductionInclude, at)
	require.NoError(t, err)
	verbChange, err := choices.SetStudyProductionChoice(owner, Language, verb.ID, domain.StudyProductionExclude, at)
	require.NoError(t, err)
	discriminatedChange, err := choices.SetStudyProductionChoice(owner, Language, discriminated.ID, domain.StudyProductionInclude, at)
	require.NoError(t, err)
	assert.NotEqual(t, nounChange.Current.ID, verbChange.Current.ID, "another part of speech is its own word")
	assert.NotEqual(t, nounChange.Current.ID, discriminatedChange.Current.ID, "another lexical discriminator is its own word")

	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 3)
	assert.Equal(t, domain.StudyProductionInclude, listed[noun.StudyItem])
	assert.Equal(t, domain.StudyProductionExclude, listed[verb.StudyItem])
	assert.Equal(t, domain.StudyProductionInclude, listed[discriminated.StudyItem])
}

func productionChoiceInvalidScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	idiom := introducedStudyWord(t, h, owner, domain.IdiomItem(Language, "haus"))
	word := introducedStudyWord(t, h, owner, studyNoun("baum"))

	_, err := choices.SetStudyProductionChoice(owner, Language, idiom.ID, domain.StudyProductionInclude, studyReportDay)
	require.ErrorIs(t, err, domain.ErrInvalidStudyProductionChoice, "an Idiom gets no Production choice")
	_, err = choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionChoice("maybe"), studyReportDay)
	require.ErrorIs(t, err, domain.ErrInvalidStudyProductionChoice, "a choice other than include or exclude is refused")
	_, err = choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionChoice(""), studyReportDay)
	require.ErrorIs(t, err, domain.ErrInvalidStudyProductionChoice, "the empty choice is not a stored choice")
	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, listed)
}
