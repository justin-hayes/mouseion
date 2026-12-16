package study

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// preScreenedOccurrence is a Read-text occurrence of a word in a Book of the
// language.
func preScreenedOccurrence(sentence int64) domain.StudyOccurrenceRef {
	return domain.StudyOccurrenceRef{
		BookID: "reading", AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: sentence, TokenOrdinal: 1,
	}
}

// preScreenedWord is a Pre-screened word met in Read text.
func preScreenedWord(item domain.StudyItem, occurrences ...domain.StudyOccurrenceRef) domain.StudyPreScreenedWord {
	return domain.StudyPreScreenedWord{StudyItem: item, Occurrences: occurrences}
}

// A Pre-screened word the learner has met in Read text enters study as Already
// known with source priming, and its first material is prepared from Read text
// in the same plan (ADR 0190 §5–§6).
func TestPlanningEntersAPreScreenedWordMetInReadText(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	store := &planStore{
		statuses:    acquiring(),
		preScreened: []domain.StudyPreScreenedWord{preScreenedWord(haus, preScreenedOccurrence(1))},
	}
	service, _ := newPrimerPlanner(t, store)

	plan(t, service)

	assert.Equal(t, []domain.StudyItem{haus}, store.entered, "the met word enters study")
	require.Len(t, store.progress, 1)
	assert.Equal(t, haus, store.progress[0].StudyItem)
	assert.True(t, store.progress[0].AwaitingFirstMaterial)
	assert.Equal(t, []string{"haus"}, store.lemmas(), "the first material is prepared from Read text in the same plan")
}

// A Pre-screened word with no Encounter stays pre-screened with no expiry, a
// looked-up Pre-screened word met in Read text enters regardless of the
// Lookup, and a word already in study is untouched (ADR 0190 §5, ADR 0194 §4).
func TestPlanningEntersAMetPreScreenedWordAndLeavesUnmetOrStudiedAlone(t *testing.T) {
	t.Parallel()
	haus, hund, tisch := germanNoun("haus"), germanNoun("hund"), germanNoun("tisch")
	store := &planStore{
		statuses: acquiring(),
		progress: []domain.StudyProgress{{StudyItem: tisch}},
		preScreened: []domain.StudyPreScreenedWord{
			preScreenedWord(haus),
			preScreenedWord(hund, preScreenedOccurrence(1)),
			preScreenedWord(tisch, preScreenedOccurrence(1)),
		},
	}
	service, _ := newPrimerPlanner(t, store)

	plan(t, service)

	assert.Equal(t, []domain.StudyItem{hund}, store.entered,
		"the met Pre-screened word enters; the unmet and studied words are left alone")
	require.Len(t, store.progress, 2)
	assert.Equal(t, tisch, store.progress[0].StudyItem)
	assert.Equal(t, hund, store.progress[1].StudyItem)
}

// A Pre-screened word enters a Maintaining language too: Priming adds no review
// work of its own, and the entry follows the reading (ADR 0190 §4–§5).
func TestPlanningEntersAPreScreenedWordInAMaintainingLanguage(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	store := &planStore{
		statuses:    map[string]domain.StudyStatus{"de": domain.StudyStatusMaintaining},
		preScreened: []domain.StudyPreScreenedWord{preScreenedWord(haus, preScreenedOccurrence(1))},
	}
	service, _ := newPrimerPlanner(t, store)

	plan(t, service)

	assert.Equal(t, []domain.StudyItem{haus}, store.entered)
}

// A Primer material whose sentence is the one the learner read serves the first
// review: entering keeps it, and the first-material lane does not prepare it
// again (ADR 0179 §8, ADR 0190 §5).
func TestPlanningKeepsAPrimerMaterialWhoseSentenceWasRead(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	occurrence := preScreenedOccurrence(1)
	material := domain.StudyMaterial{
		ID: "primer-haus", StudyItem: haus, State: domain.StudyMaterialReady,
		BookID: occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
	}
	store := &planStore{
		statuses:     acquiring(),
		material:     []domain.StudyMaterial{material},
		keptMaterial: map[domain.StudyItem]bool{haus: true},
		preScreened:  []domain.StudyPreScreenedWord{preScreenedWord(haus, occurrence)},
	}
	service, _ := newPrimerPlanner(t, store)

	plan(t, service)

	assert.Equal(t, []domain.StudyItem{haus}, store.entered)
	assert.Empty(t, store.superseded, "the read-sentence material is kept")
	assert.Empty(t, store.reservedWords, "the kept material needs no replacement")
}

// A Primer material prepared from a different sentence is prepared again from
// Read text before the first review, as a screened word's is (ADR 0190 §5,
// ADR 0179 §8).
func TestPlanningRepreparesAPrimerMaterialFromAnotherSentence(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	read := preScreenedOccurrence(1)
	unread := preScreenedOccurrence(9)
	material := domain.StudyMaterial{
		ID: "primer-haus", StudyItem: haus, State: domain.StudyMaterialReady,
		BookID: unread.BookID, AnalysisRunID: unread.AnalysisRunID, CorpusID: unread.CorpusID,
		SentenceOrdinal: unread.SentenceOrdinal, TokenOrdinal: unread.TokenOrdinal,
	}
	store := &planStore{
		statuses:    acquiring(),
		material:    []domain.StudyMaterial{material},
		preScreened: []domain.StudyPreScreenedWord{preScreenedWord(haus, read)},
	}
	service, _ := newPrimerPlanner(t, store)

	plan(t, service)

	assert.Equal(t, []domain.StudyItem{haus}, store.entered)
	assert.Equal(t, []string{"primer-haus"}, store.superseded, "the unread sentence's material is replaced")
	assert.Equal(t, []string{"haus"}, store.lemmas(), "the first material is prepared from Read text")
}

// Re-running planning is idempotent: a word already in study is left alone
// (ADR 0190 §5).
func TestPlanningIsIdempotentForAnEnteredPreScreenedWord(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	store := &planStore{
		statuses:    acquiring(),
		preScreened: []domain.StudyPreScreenedWord{preScreenedWord(haus, preScreenedOccurrence(1))},
	}
	service, _ := newPrimerPlanner(t, store)

	plan(t, service)
	plan(t, service)

	assert.Equal(t, []domain.StudyItem{haus}, store.entered, "the second plan enters nothing")
	assert.Len(t, store.progress, 1)
}

// The entry writes once for the word, at the shared spread's first due day.
func TestPlanningSpreadsAPreScreenedEntranceToTheNextStudyDay(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	store := &planStore{
		statuses:    acquiring(),
		preScreened: []domain.StudyPreScreenedWord{preScreenedWord(haus, preScreenedOccurrence(1))},
	}
	service, _ := newPrimerPlanner(t, store)
	now := service.now()

	plan(t, service)

	require.Len(t, store.progress, 1)
	assert.True(t, domain.NextStudyDayStart(now).Equal(store.progress[0].Memory.Due))
}

// A failed entry read fails the plan instead of silently skipping a claim.
func TestPlanningFailsWhenThePreScreenedReadFails(t *testing.T) {
	t.Parallel()
	readErr := assert.AnError
	store := &planStore{statuses: acquiring(), preScreenedErr: readErr}
	service, _ := newPrimerPlanner(t, store)

	require.ErrorIs(t, service.PlanPreparation(t.Context(), "owner", "de"), readErr)
}

// A failed entry write fails the plan.
func TestPlanningFailsWhenThePreScreenedEntryFails(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	writeErr := assert.AnError
	store := &planStore{
		statuses:    acquiring(),
		preScreened: []domain.StudyPreScreenedWord{preScreenedWord(haus, preScreenedOccurrence(1))},
		enteredErr:  writeErr,
	}
	service, _ := newPrimerPlanner(t, store)

	require.ErrorIs(t, service.PlanPreparation(t.Context(), "owner", "de"), writeErr)
}

// Re-running planning leaves an entered Pre-screened word alone: it already
// has Study progress, so it is not entered again and its claim and progress
// stay (ADR 0190 §5, ADR 0194 §4).
func TestPlanningLeavesAnEnteredWordAloneWhenPlanningAgain(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	store := &planStore{
		statuses: acquiring(),
		progress: []domain.StudyProgress{{StudyItem: haus}},
		preScreened: []domain.StudyPreScreenedWord{
			preScreenedWord(haus, preScreenedOccurrence(1)),
		},
	}
	service, _ := newPrimerPlanner(t, store)
	before := append([]domain.StudyProgress(nil), store.progress...)

	plan(t, service)

	assert.Empty(t, store.entered, "the entered claim is not entered again")
	assert.Equal(t, before, store.progress, "re-entry leaves the claim and its progress untouched")
}
