package storecontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fluencyRecord(progressID string, ordinal int64, agreement domain.FluencyAgreement) domain.FluencyContextRecord {
	reason := domain.FluencyReasonSameMeaning
	if agreement == domain.FluencyDisagrees {
		reason = domain.FluencyReasonDifferentMeaning
	}
	record := domain.FluencyContextRecord{
		ProgressID: progressID, Agreement: agreement, Reason: reason,
		BookID: uuid.NewString(), AnalysisRunID: "00000000-0000-4000-8000-000000000001", CorpusID: uuid.NewString(),
		SentenceOrdinal: ordinal, TokenOrdinal: 1,
		Sentence: "Das Haus ist alt.", TargetWord: "Haus",
		Form: domain.FluencyForm{Surface: "Haus", Features: "Case=Nom|Number=Sing"},
	}
	record.Gloss, record.SentenceTranslation, record.SentenceTranslationTargets = "a building", "The house is old.", []string{"house"}
	if agreement == domain.FluencyDisagrees {
		record.Gloss, record.SentenceTranslation, record.SentenceTranslationTargets = "a company", "The firm is old.", []string{"firm"}
	}
	return record
}

// gradedStudyWord introduces a word and returns its progress.
func introducedStudyWord(t *testing.T, h Harness, owner string, identity domain.StudyItem) domain.StudyProgress {
	t.Helper()
	materialID := readyStudyWord(t, h.Study(), owner, identity)
	introduced, err := h.StudyProgress().TakeStudyBatch(owner, Language, "2026-11-25", time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC), 3, []domain.StudyBatchItem{{StudyItem: identity, MaterialID: materialID}})
	require.NoError(t, err)
	require.Len(t, introduced, 1)
	return introduced[0]
}

func studyFluencyScenarios() []Scenario {
	return []Scenario{
		{Name: "a word keeps at most five agreeing Fluency contexts, one per occurrence", Run: fluencyContextLimitScenario},
		{Name: "a Fluency context refuses a reason that does not give its agreement", Run: fluencyReasonScenario},
		{Name: "a Fluency context of a word the learner does not have is refused", Run: fluencyForeignContextScenario},
		{Name: "a Fluency response is appended and changes no Study progress or review log", Run: fluencyResponseScenario},
		{Name: "a Fluency context whose sentence an Analysis update changed is hidden and frees its slot, and its responses stay", Run: fluencySentenceChangeScenario},
		{Name: "a Fluency context whose sentence is unchanged names the new analysis", Run: fluencySentenceRelocateScenario},
		{Name: "a Fluency context judged against an earlier Learned meaning is hidden and frees its slot", Run: fluencyMeaningChangeScenario},
	}
}

// fluencySentenceRelocateScenario checks that a context whose sentence an
// Analysis update kept is still shown and moves onto the new analysis (ADR 0154).
func fluencySentenceRelocateScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, bookID, fluency, corrections := h.Seeds().Owner(), seedReviewBook(t, h), h.StudyFluency(), h.StudyCorrections()
	word := introducedStudyWord(t, h, owner, studyNoun("weg"))
	occurrences, err := corrections.ListStudyOccurrences(owner, studyNoun("weg"))
	require.NoError(t, err)
	require.NotEmpty(t, occurrences)
	held, err := corrections.StudyOccurrenceSentence(owner, occurrences[0])
	require.NoError(t, err)
	record := fluencyRecord(word.ID, occurrences[0].SentenceOrdinal, domain.FluencyAgrees)
	record.BookID, record.AnalysisRunID, record.CorpusID = occurrences[0].BookID, occurrences[0].AnalysisRunID, occurrences[0].CorpusID
	record.TokenOrdinal, record.Sentence = occurrences[0].TokenOrdinal, held.Text
	require.NoError(t, fluency.RecordStudyFluencyContext(owner, record))

	// The same sentence is republished in a new run, with the same text.
	h.Seeds().SeedStudySentenceChange(t, owner, bookID, occurrences[0].SentenceOrdinal, held.Text)
	moved, err := corrections.StudyOccurrenceSentence(owner, occurrences[0])
	require.NoError(t, err)
	require.NotEqual(t, occurrences[0].AnalysisRunID, moved.Occurrence.AnalysisRunID)
	contexts := mustFluencyContexts(t, fluency, owner)
	require.Len(t, contexts, 1, "the unchanged sentence is still shown")
	assert.Equal(t, moved.Occurrence.AnalysisRunID, contexts[0].AnalysisRunID, "the context names the new analysis")
	assert.Equal(t, moved.Occurrence.SentenceOrdinal, contexts[0].SentenceOrdinal)
	assert.Equal(t, held.Text, contexts[0].Sentence, "its content is kept")
}

// fluencyMeaningChangeScenario checks that a refresh which changed the Learned
// meaning hides contexts judged against the earlier one, so preparation fills
// their slots (ADR 0154 Consequences).
func fluencyMeaningChangeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, material, fluency, corrections := h.Seeds().Owner(), h.Study(), h.StudyFluency(), h.StudyCorrections()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	require.NoError(t, fluency.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, 1, domain.FluencyAgrees)))
	original, err := material.GetStudyMaterial(owner, word.MaterialID)
	require.NoError(t, err)
	refresh, created, err := corrections.ReserveStudyRefresh(owner, word.StudyItem, original.ID, original.Source())
	require.NoError(t, err)
	require.True(t, created)
	content := studyReadyContent()
	content.BookID, content.AnalysisRunID, content.CorpusID = original.BookID, original.AnalysisRunID, original.CorpusID
	content.SentenceOrdinal, content.TokenOrdinal, content.Sentence = original.SentenceOrdinal, original.TokenOrdinal, original.Sentence
	content.Gloss = "a different building"
	require.NoError(t, material.RecordStudyMaterialReady(owner, refresh, content))
	// The change is later than the context was judged, so its agreement is stale.
	require.NoError(t, corrections.CompleteStudyRefreshes(owner, Language, time.Now().UTC().Add(time.Hour)))

	assert.Empty(t, mustFluencyContexts(t, fluency, owner), "a context judged against the earlier meaning is no longer shown")
	require.NoError(t, fluency.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, 2, domain.FluencyAgrees)), "the hidden context's slot is free")
}

// fluencySentenceChangeScenario checks that a context stored in a fragment is
// no longer shown once the same token sits in a whole sentence, that its slot
// can be refilled, and that its answers stay (ADR 0154 §6).
func fluencySentenceChangeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, fluency, corrections := h.Seeds().Owner(), h.StudyFluency(), h.StudyCorrections()
	bookID := seedReviewBook(t, h)
	word := introducedStudyWord(t, h, owner, studyNoun("weg"))
	occurrences, err := corrections.ListStudyOccurrences(owner, studyNoun("weg"))
	require.NoError(t, err)
	require.Len(t, occurrences, 2)
	fragment := occurrences[0]
	held, err := corrections.StudyOccurrenceSentence(owner, fragment)
	require.NoError(t, err)

	inFragment := fluencyRecord(word.ID, fragment.SentenceOrdinal, domain.FluencyAgrees)
	inFragment.BookID, inFragment.AnalysisRunID, inFragment.CorpusID = fragment.BookID, fragment.AnalysisRunID, fragment.CorpusID
	inFragment.TokenOrdinal, inFragment.Sentence, inFragment.TargetWord = fragment.TokenOrdinal, held.Text, "Weg"
	require.NoError(t, fluency.RecordStudyFluencyContext(owner, inFragment))
	for i := int64(1); i <= 4; i++ {
		require.NoError(t, fluency.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, fragment.SentenceOrdinal+10+i, domain.FluencyAgrees)))
	}
	require.ErrorIs(t, fluency.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, fragment.SentenceOrdinal+20, domain.FluencyAgrees)), domain.ErrFluencyContextNotStored, "the word has its five")
	var dropped string
	for _, item := range mustFluencyContexts(t, fluency, owner) {
		if item.BookID == fragment.BookID && item.SentenceOrdinal == fragment.SentenceOrdinal {
			dropped = item.ID
		}
	}
	require.NotEmpty(t, dropped)
	require.NoError(t, fluency.RecordStudyFluencyResponse(owner, domain.FluencyResponseRecord{ContextID: dropped, Response: domain.FluencyRecognised, RespondedAt: studyReportDay}))

	// An Analysis update makes the sentence whole, keeping the token's locator.
	const whole = "Die Zeitgenossen des Wegs sind heute da."
	h.Seeds().SeedStudySentenceChange(t, owner, bookID, fragment.SentenceOrdinal, whole)

	contexts := mustFluencyContexts(t, fluency, owner)
	require.Len(t, contexts, 4, "the context from the fragment is no longer shown")
	shown := make([]string, 0, len(contexts))
	for _, item := range contexts {
		shown = append(shown, item.ID)
	}
	assert.NotContains(t, shown, dropped)
	count, err := fluency.CountStudyFluencyResponses(owner, dropped)
	require.NoError(t, err)
	assert.Equal(t, 1, count, "an earlier response stays with the dropped context")

	// The hidden context does not count towards the limit: its slot refills.
	require.NoError(t, fluency.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, fragment.SentenceOrdinal+21, domain.FluencyAgrees)), "the hidden context's slot is free")
	require.ErrorIs(t, fluency.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, fragment.SentenceOrdinal+22, domain.FluencyAgrees)), domain.ErrFluencyContextNotStored)
	assert.Len(t, mustFluencyContexts(t, fluency, owner), 5)
}

func mustFluencyContexts(t *testing.T, store StudyFluencyStore, owner string) []domain.FluencyContext {
	t.Helper()
	contexts, err := store.ListStudyFluencyContexts(owner, Language)
	require.NoError(t, err)
	return contexts
}

func fluencyReasonScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store := h.Seeds().Owner(), h.StudyFluency()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))

	for ordinal, reason := range []domain.FluencyReason{domain.FluencyReasonDifferentMeaning, domain.FluencyReasonIdiomatic, domain.FluencyReasonNotThisLemma, domain.FluencyReasonUndefendable, domain.FluencyReasonLiteralUse, domain.FluencyReasonAmbiguous} {
		record := fluencyRecord(word.ID, int64(ordinal+1), domain.FluencyDisagrees)
		record.Reason = reason
		require.NoError(t, store.RecordStudyFluencyContext(owner, record), reason)
	}
	mismatched := fluencyRecord(word.ID, 10, domain.FluencyAgrees)
	mismatched.Reason = domain.FluencyReasonIdiomatic
	require.Error(t, store.RecordStudyFluencyContext(owner, mismatched), "a disagreeing reason cannot agree")
	unknown := fluencyRecord(word.ID, 11, domain.FluencyDisagrees)
	unknown.Reason = "maybe"
	require.Error(t, store.RecordStudyFluencyContext(owner, unknown), "an unknown reason is refused")

	contexts, err := store.ListStudyFluencyContexts(owner, Language)
	require.NoError(t, err)
	var reasons []domain.FluencyReason
	for _, item := range contexts {
		reasons = append(reasons, item.Reason)
	}
	assert.ElementsMatch(t, []domain.FluencyReason{domain.FluencyReasonDifferentMeaning, domain.FluencyReasonIdiomatic, domain.FluencyReasonNotThisLemma, domain.FluencyReasonUndefendable, domain.FluencyReasonLiteralUse, domain.FluencyReasonAmbiguous}, reasons)
}

func fluencyContextLimitScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store := h.Seeds().Owner(), h.StudyFluency()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))

	for ordinal := int64(1); ordinal <= domain.FluencyContextsPerWord; ordinal++ {
		require.NoError(t, store.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, ordinal, domain.FluencyAgrees)))
	}
	require.ErrorIs(t, store.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, 6, domain.FluencyAgrees)), domain.ErrFluencyContextNotStored, "a sixth agreeing context is refused")
	require.ErrorIs(t, store.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, 1, domain.FluencyDisagrees)), domain.ErrFluencyContextNotStored, "an occurrence is assessed once")
	require.NoError(t, store.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, 7, domain.FluencyDisagrees)), "a disagreeing occurrence is kept and does not count toward the five")

	contexts, err := store.ListStudyFluencyContexts(owner, Language)
	require.NoError(t, err)
	require.Len(t, contexts, 6)
	agreeing := 0
	for _, item := range contexts {
		assert.Equal(t, word.ID, item.ProgressID)
		assert.True(t, item.LastResponseAt.IsZero(), "an unanswered context has no response time")
		assert.Empty(t, item.Responses, "an unanswered context has no answers")
		if item.Agreement == domain.FluencyDisagrees {
			assert.Equal(t, domain.FluencyReasonDifferentMeaning, item.Reason, "a disagreeing context keeps its reason")
			assert.Equal(t, "a company", item.Gloss, "a disagreeing context keeps its Gloss as evidence")
			assert.Equal(t, "The firm is old.", item.SentenceTranslation)
			assert.Equal(t, []string{"firm"}, item.SentenceTranslationTargets)
		}
		if item.Agreement == domain.FluencyAgrees {
			assert.Equal(t, domain.FluencyReasonSameMeaning, item.Reason)
			agreeing++
			assert.Equal(t, "a building", item.Gloss)
			assert.Equal(t, []string{"house"}, item.SentenceTranslationTargets)
			assert.Equal(t, domain.FluencyForm{Surface: "Haus", Features: "Case=Nom|Number=Sing"}, item.Form)
			assert.Equal(t, "Das Haus ist alt.", item.Sentence)
		}
	}
	assert.Equal(t, domain.FluencyContextsPerWord, agreeing)

	none, err := store.ListStudyFluencyContexts(h.Seeds().OtherOwner(), Language)
	require.NoError(t, err)
	assert.Empty(t, none, "contexts belong to their learner")
	italian, err := store.ListStudyFluencyContexts(owner, "it")
	require.NoError(t, err)
	assert.Empty(t, italian, "contexts are scoped to the study language")
}

func fluencyForeignContextScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store := h.Seeds().Owner(), h.StudyFluency()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	require.ErrorIs(t, store.RecordStudyFluencyContext(h.Seeds().OtherOwner(), fluencyRecord(word.ID, 1, domain.FluencyAgrees)), domain.ErrNotFound)
	require.ErrorIs(t, store.RecordStudyFluencyContext(owner, fluencyRecord(uuid.NewString(), 1, domain.FluencyAgrees)), domain.ErrNotFound)
}

func fluencyResponseScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store, progressStore := h.Seeds().Owner(), h.StudyFluency(), h.StudyProgress()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt, ReviewedAt: time.Date(2026, 11, 25, 8, 5, 0, 0, time.UTC), StudyDay: "2026-11-25",
		After: domain.StudyMemory{State: domain.StudyStateReview, Due: time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC), Stability: 25, Difficulty: 5, ScheduledDays: 25, Reps: 1, LastReview: time.Date(2026, 11, 25, 8, 5, 0, 0, time.UTC)},
	}))
	require.NoError(t, store.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, 1, domain.FluencyAgrees)))
	require.NoError(t, store.RecordStudyFluencyContext(owner, fluencyRecord(word.ID, 2, domain.FluencyDisagrees)))
	contexts, err := store.ListStudyFluencyContexts(owner, Language)
	require.NoError(t, err)
	var agreeing, disagreeing domain.FluencyContext
	for _, item := range contexts {
		if item.Agreement == domain.FluencyAgrees {
			agreeing = item
		} else {
			disagreeing = item
		}
	}
	progressBefore, err := progressStore.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	logBefore, err := progressStore.ListStudyReviewLog(owner, word.ID)
	require.NoError(t, err)

	first := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	require.NoError(t, store.RecordStudyFluencyResponse(owner, domain.FluencyResponseRecord{ContextID: agreeing.ID, Response: domain.FluencyNotRecognised, RespondedAt: first}))
	require.NoError(t, store.RecordStudyFluencyResponse(owner, domain.FluencyResponseRecord{ContextID: agreeing.ID, Response: domain.FluencyRecognised, RespondedAt: first.Add(time.Minute)}))

	count, err := store.CountStudyFluencyResponses(owner, agreeing.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, count, "responses are appended, never replaced")
	contexts, err = store.ListStudyFluencyContexts(owner, Language)
	require.NoError(t, err)
	for _, item := range contexts {
		if item.ID == agreeing.ID {
			assert.True(t, first.Add(time.Minute).Equal(item.LastResponseAt), "the context reports its latest answer")
			require.Len(t, item.Responses, 2, "the context reports every answer")
			assert.Equal(t, domain.FluencyNotRecognised, item.Responses[0].Response)
			assert.True(t, first.Equal(item.Responses[0].At), "answers come oldest first")
			assert.Equal(t, domain.FluencyRecognised, item.Responses[1].Response)
			assert.True(t, first.Add(time.Minute).Equal(item.Responses[1].At))
		}
	}
	progressAfter, err := progressStore.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, progressBefore, progressAfter, "Fluency never changes Study progress")
	logAfter, err := progressStore.ListStudyReviewLog(owner, word.ID)
	require.NoError(t, err)
	assert.Equal(t, logBefore, logAfter, "Fluency never writes the review log")

	require.ErrorIs(t, store.RecordStudyFluencyResponse(owner, domain.FluencyResponseRecord{ContextID: disagreeing.ID, Response: domain.FluencyRecognised, RespondedAt: first}), domain.ErrNotFound, "a context that disagrees is never shown, so never answered")
	require.ErrorIs(t, store.RecordStudyFluencyResponse(h.Seeds().OtherOwner(), domain.FluencyResponseRecord{ContextID: agreeing.ID, Response: domain.FluencyRecognised, RespondedAt: first}), domain.ErrNotFound)
	require.ErrorIs(t, store.RecordStudyFluencyResponse(owner, domain.FluencyResponseRecord{ContextID: uuid.NewString(), Response: domain.FluencyRecognised, RespondedAt: first}), domain.ErrNotFound)
	require.Error(t, store.RecordStudyFluencyResponse(owner, domain.FluencyResponseRecord{ContextID: agreeing.ID, Response: "again", RespondedAt: first}))
}
