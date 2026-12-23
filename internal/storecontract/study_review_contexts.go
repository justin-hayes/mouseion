package storecontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyReviewContextScenarios pin the Review-context transitions both stores
// share (ADR 0157, ADR 0088 decision 2): which contexts a Mature card shows,
// what using one does, and when a stale or retired context stops being shown.
func studyReviewContextScenarios() []Scenario {
	return []Scenario{
		{Name: "a Mature review uses the oldest ready Review context once and the next one follows", Run: reviewContextRotationScenario},
		{Name: "a Review context whose sentence an Analysis update changed is removed and its occurrence is assessable again", Run: reviewContextSentenceChangeScenario},
		{Name: "a Review context judged against an earlier Learned meaning is removed and its occurrence is assessable again", Run: reviewContextMeaningChangeScenario},
		{Name: "a report on a Review-context card retires its sentence for the next card", Run: reviewContextReportScenario},
		{Name: "a retired sentence is never chosen as a Review context", Run: reviewContextRetiredSentenceScenario},
		{Name: "a Mature review uses a word's Review contexts in rank order before age", Run: reviewContextRankOrderScenario},
		{Name: "an unused Review context on a separable particle is removed", Run: reviewContextParticleRemovedScenario},
		{Name: "a used Review context on a separable particle is kept", Run: reviewContextParticleUsedScenario},
		{Name: "a Review context whose token a Lemma correction no longer identifies is removed", Run: reviewContextIdentityChangeScenario},
	}
}

// matureReviewContextWord introduces a word and grades it onto a 30-day
// schedule, so its next review rotates to a Review context (ADR 0157 §2).
func matureReviewContextWord(t *testing.T, h Harness, owner string, identity domain.StudyItem) domain.StudyProgress {
	t.Helper()
	word := introducedStudyWord(t, h, owner, identity)
	after := domain.StudyMemory{
		State: domain.StudyStateReview, Due: studyReportDay.Add(30 * 24 * time.Hour),
		Stability: 30, Difficulty: 5.1, ScheduledDays: 30, Reps: 1, LastReview: studyReportDay,
	}
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: word.ID, Grade: domain.StudyGradeGotIt, ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: after,
	}))
	word.Memory = after
	return word
}

// reviewContextRecord builds a ready Review context at one real occurrence of
// the word. The sentence and target word come from the Book's analysis, as
// preparation would store them.
func reviewContextRecord(t *testing.T, h Harness, owner string, word domain.StudyProgress, ref domain.StudyOccurrenceRef) domain.ReviewContextRecord {
	t.Helper()
	held, err := h.StudyCorrections().StudyOccurrenceSentence(owner, ref)
	require.NoError(t, err)
	return domain.ReviewContextRecord{
		ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: ref.BookID, AnalysisRunID: ref.AnalysisRunID, CorpusID: ref.CorpusID,
		SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
		Sentence: held.Text, TargetWord: "Weg", Gloss: "a way", SentenceTranslation: "A translation.",
		SentenceTranslationTargets: []string{"way"},
		Form:                       domain.StudyContextForm{Surface: "Weg", Features: "Case=Nom|Number=Sing"},
		RankingStep:                3,
	}
}

// storedReviewContexts reads one word's Review contexts after the store's
// usability rules.
func storedReviewContexts(t *testing.T, h Harness, owner string, word domain.StudyProgress) []domain.ReviewContext {
	t.Helper()
	contexts, err := h.StudyProgress().ListStudyReviewContexts(owner, Language, word.ID)
	require.NoError(t, err)
	return contexts
}

// reviewContextRefs returns the word's occurrences in the seeded review Book.
func reviewContextRefs(t *testing.T, h Harness, owner string) []domain.StudyOccurrenceRef {
	t.Helper()
	occurrences, err := h.StudyCorrections().ListStudyOccurrences(owner, studyNoun("weg"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(occurrences), 2, "the review Book holds two occurrences")
	return occurrences
}

func reviewContextRotationScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, progress := h.Seeds().Owner(), h.StudyProgress()
	seedReviewBook(t, h)
	word := matureReviewContextWord(t, h, owner, studyNoun("weg"))
	occurrences := reviewContextRefs(t, h, owner)
	first, second := reviewContextRecord(t, h, owner, word, occurrences[0]), reviewContextRecord(t, h, owner, word, occurrences[1])
	first.MatchedTokenOrdinals = []int{1, 3}
	require.NoError(t, progress.RecordStudyReviewContext(owner, first))
	require.NoError(t, progress.RecordStudyReviewContext(owner, second))

	contexts := storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 2, "both assessed occurrences are ready")
	assert.Equal(t, []int{1, 3}, contexts[0].MatchedTokenOrdinals, "a separable verb's marked tokens are stored with its context")
	assert.Empty(t, contexts[1].MatchedTokenOrdinals, "any other word's context marks its verb alone")

	due := word.Memory.Due
	card, err := progress.NextStudyCard(owner, Language, due)
	require.NoError(t, err)
	require.NotNil(t, card.Context, "a Mature review with a ready context rotates")
	used := *card.Context
	assert.Equal(t, first.SentenceOrdinal, used.SentenceOrdinal, "the oldest ready context comes first")
	assert.True(t, used.Ready())

	after := word.Memory
	after.Due, after.Reps, after.LastReview = due.Add(24*time.Hour), after.Reps+1, due
	require.NoError(t, progress.RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: word.ID, Grade: domain.StudyGradeGotIt, ReviewedAt: due, StudyDay: domain.StudyDay(due),
		ExpectedReps: word.Memory.Reps, ContextKind: domain.ReviewContextReview, ReviewContextID: used.ID, After: after,
	}))

	contexts = storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 2)
	for _, context := range contexts {
		assert.Equal(t, context.ID == used.ID, context.Used, "the shown context is used and the other is not")
		assert.Equal(t, context.ID == used.ID, !context.Ready(), "a used context is never ready again")
	}

	card, err = progress.NextStudyCard(owner, Language, after.Due)
	require.NoError(t, err)
	require.NotNil(t, card.Context, "the next ready context follows")
	assert.Equal(t, second.SentenceOrdinal, card.Context.SentenceOrdinal)

	// A context is the learner's and the word's: another learner or another
	// word reads none.
	other, err := progress.ListStudyReviewContexts(h.Seeds().OtherOwner(), Language, word.ID)
	require.NoError(t, err)
	assert.Empty(t, other)
	unrelated, err := progress.ListStudyReviewContexts(owner, Language, uuid.NewString())
	require.NoError(t, err)
	assert.Empty(t, unrelated)

	// The occurrence is assessed once, and a reason that does not give its
	// agreement is refused.
	require.ErrorIs(t, progress.RecordStudyReviewContext(owner, first), domain.ErrReviewContextNotStored, "the occurrence is assessed once")
	badReason := reviewContextRecord(t, h, owner, word, occurrences[0])
	badReason.Agreement, badReason.Reason = domain.LearnedMeaningAgrees, domain.LearnedMeaningReasonDifferentMeaning
	require.Error(t, progress.RecordStudyReviewContext(owner, badReason), "a reason that does not give its agreement is refused")
	foreign := reviewContextRecord(t, h, owner, word, occurrences[0])
	foreign.ProgressID = uuid.NewString()
	require.ErrorIs(t, progress.RecordStudyReviewContext(owner, foreign), domain.ErrNotFound, "another word is not the learner's")
}

func reviewContextSentenceChangeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, bookID, progress := h.Seeds().Owner(), seedReviewBook(t, h), h.StudyProgress()
	word := matureReviewContextWord(t, h, owner, studyNoun("weg"))
	occurrences := reviewContextRefs(t, h, owner)
	require.NoError(t, progress.RecordStudyReviewContext(owner, reviewContextRecord(t, h, owner, word, occurrences[0])))
	require.Len(t, storedReviewContexts(t, h, owner, word), 1)

	// An Analysis update keeps the token's locator but gives its sentence new
	// text; the stored sentence is no longer the one holding the token.
	const changed = "Der Weg ist jetzt ein anderer Satz."
	h.Seeds().SeedStudySentenceChange(t, owner, bookID, occurrences[0].SentenceOrdinal, changed)
	assert.Empty(t, storedReviewContexts(t, h, owner, word), "a changed sentence is removed, not kept")

	// The occurrence is assessable again: the unique occurrence index is free.
	moved := occurrences[0]
	held, err := h.StudyCorrections().StudyOccurrenceSentence(owner, moved)
	require.NoError(t, err)
	reassessed := reviewContextRecord(t, h, owner, word, moved)
	reassessed.Sentence = held.Text
	require.NoError(t, progress.RecordStudyReviewContext(owner, reassessed))
	contexts := storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)
	assert.Equal(t, changed, contexts[0].Sentence, "the reassessed context holds the new sentence")
}

func reviewContextMeaningChangeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, material, corrections := h.Seeds().Owner(), h.Study(), h.StudyCorrections()
	seedReviewBook(t, h)
	word := matureReviewContextWord(t, h, owner, studyNoun("weg"))
	occurrences := reviewContextRefs(t, h, owner)
	require.NoError(t, h.StudyProgress().RecordStudyReviewContext(owner, reviewContextRecord(t, h, owner, word, occurrences[0])))

	original, err := material.GetStudyMaterial(owner, word.MaterialID)
	require.NoError(t, err)
	refresh, created, err := corrections.ReserveStudyRefresh(owner, word.StudyItem, original.ID, original.Source())
	require.NoError(t, err)
	require.True(t, created)
	content := studyReadyContent()
	content.BookID, content.AnalysisRunID, content.CorpusID = original.BookID, original.AnalysisRunID, original.CorpusID
	content.SentenceOrdinal, content.TokenOrdinal, content.Sentence = original.SentenceOrdinal, original.TokenOrdinal, original.Sentence
	content.Gloss = "a different way"
	require.NoError(t, material.RecordStudyMaterialReady(owner, refresh, content))
	// The meaning change is later than the context was judged, so it is stale.
	require.NoError(t, corrections.CompleteStudyRefreshes(owner, Language, time.Now().UTC().Add(time.Hour)))
	assert.Empty(t, storedReviewContexts(t, h, owner, word), "a context judged against the earlier meaning is removed")

	// The same occurrence can be assessed again: the unique occurrence index is
	// free, so the reassessment stores a new row rather than refusing it.
	reassessed := reviewContextRecord(t, h, owner, word, occurrences[0])
	reassessed.Gloss = "a different way"
	require.NoError(t, h.StudyProgress().RecordStudyReviewContext(owner, reassessed))
}

func reviewContextReportScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
	seedReviewBook(t, h)
	word := matureReviewContextWord(t, h, owner, studyNoun("weg"))
	occurrences := reviewContextRefs(t, h, owner)
	require.NoError(t, progress.RecordStudyReviewContext(owner, reviewContextRecord(t, h, owner, word, occurrences[0])))
	contexts := storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)
	shown := contexts[0]

	// A report made on the Review-context card names the context; the store
	// retires that sentence for the word and leaves the word's material alone
	// (ADR 0157 §12).
	report, err := reports.CreateStudyReport(owner, domain.StudyReportRecord{
		ProgressID: word.ID, MaterialID: word.MaterialID, ContextKind: domain.ReviewContextReview, ReviewContextID: shown.ID,
		ExpectedReps: word.Memory.Reps, Kind: domain.StudyReportUnsuitableContext, CreatedAt: studyReportDay.Add(time.Hour),
	})
	require.NoError(t, err)
	assert.Equal(t, word.MaterialID, report.MaterialID, "the report still names the word's material")
	assert.Equal(t, shown.Source(), report.Source, "the report copies the context's occurrence")
	assert.Equal(t, shown.Sentence, report.Sentence)
	assert.Equal(t, shown.Gloss, report.Gloss)
	assert.Empty(t, report.PreviousMaterialID, "a Review-context report has no material to restore")
	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.False(t, listed[0].Held, "an Unsuitable-context report does not hold the word")
	assert.False(t, listed[0].Reintroducing, "no re-introduction is started")
	assert.Equal(t, word.MaterialID, listed[0].MaterialID)
	requireSameMemory(t, word.Memory, listed[0].Memory)

	contexts = storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1, "a retired context stays as evidence")
	assert.True(t, contexts[0].Retired)
	assert.False(t, contexts[0].Ready())
	card, err := progress.NextStudyCard(owner, Language, word.Memory.Due)
	require.NoError(t, err)
	assert.Nil(t, card.Context, "a retired sentence is never shown again")

	// Undo unretires the sentence and leaves the word's material alone, so the
	// next review uses the context again.
	require.NoError(t, reports.UndoStudyReport(owner, report.ID, studyReportDay.Add(2*time.Hour)))
	ended, err := reports.GetStudyReport(owner, report.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
	contexts = storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)
	assert.False(t, contexts[0].Retired, "Undo makes the sentence usable again")
	card, err = progress.NextStudyCard(owner, Language, word.Memory.Due)
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	assert.Equal(t, shown.ID, card.Context.ID, "the undone context is shown again")

	// A Wrong-word report on a Review-context card holds the word, and names
	// the context's occurrence while still naming the word's material.
	wrong, err := reports.CreateStudyReport(owner, domain.StudyReportRecord{
		ProgressID: word.ID, MaterialID: word.MaterialID, ContextKind: domain.ReviewContextReview, ReviewContextID: shown.ID,
		ExpectedReps: word.Memory.Reps, Kind: domain.StudyReportWrongWord, CreatedAt: studyReportDay.Add(3 * time.Hour),
	})
	require.NoError(t, err)
	assert.True(t, wrong.Held())
	assert.Equal(t, shown.Source(), wrong.Source, "the report copies the context's occurrence")
	assert.Equal(t, shown.Sentence, wrong.Sentence)
	assert.Equal(t, shown.Gloss, wrong.Gloss)
	assert.Equal(t, word.MaterialID, wrong.MaterialID, "the report still names the word's material")
	listed, err = progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.True(t, listed[0].Held)
	requireSameMemory(t, word.Memory, listed[0].Memory)
}

// reviewContextRetiredSentenceScenario checks that a sentence an
// Unsuitable-context report retired is never chosen as a Review context
// (ADR 0157 §12).
func reviewContextRetiredSentenceScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
	seedReviewBook(t, h)
	word := matureReviewContextWord(t, h, owner, studyNoun("weg"))
	occurrences := reviewContextRefs(t, h, owner)

	// A Review context waits at the first occurrence and another at the second.
	first := reviewContextRecord(t, h, owner, word, occurrences[0])
	require.NoError(t, progress.RecordStudyReviewContext(owner, first))
	next := reviewContextRecord(t, h, owner, word, occurrences[1])
	require.NoError(t, progress.RecordStudyReviewContext(owner, next))

	// A report made on the first context retires its sentence.
	var retiredID string
	for _, item := range storedReviewContexts(t, h, owner, word) {
		if item.SentenceOrdinal == first.SentenceOrdinal {
			retiredID = item.ID
		}
	}
	require.NotEmpty(t, retiredID)
	_, err := reports.CreateStudyReport(owner, domain.StudyReportRecord{
		ProgressID: word.ID, MaterialID: word.MaterialID, ContextKind: domain.ReviewContextReview, ReviewContextID: retiredID,
		ExpectedReps: word.Memory.Reps, Kind: domain.StudyReportUnsuitableContext, CreatedAt: studyReportDay.Add(time.Hour),
	})
	require.NoError(t, err)

	// The next Mature review uses the other occurrence.
	card, err := progress.NextStudyCard(owner, Language, word.Memory.Due)
	require.NoError(t, err)
	require.NotNil(t, card.Context, "a retired sentence is not chosen")
	assert.Equal(t, next.SentenceOrdinal, card.Context.SentenceOrdinal)
	assert.True(t, card.Context.Ready())
}

// reviewContextRankOrderScenario checks that a word's ready contexts are used
// by ranking step before age (ADR 0157 §8, amended 2026-12-06): a seed pass
// stores several copies at once, and the best-ranked is shown first.
func reviewContextRankOrderScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, progress := h.Seeds().Owner(), h.StudyProgress()
	seedReviewBook(t, h)
	word := matureReviewContextWord(t, h, owner, studyNoun("weg"))
	occurrences := reviewContextRefs(t, h, owner)
	older, better := reviewContextRecord(t, h, owner, word, occurrences[0]), reviewContextRecord(t, h, owner, word, occurrences[1])
	better.RankingStep = 1
	require.NoError(t, progress.RecordStudyReviewContext(owner, older))
	require.NoError(t, progress.RecordStudyReviewContext(owner, better))

	card, err := progress.NextStudyCard(owner, Language, word.Memory.Due)
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	assert.Equal(t, better.SentenceOrdinal, card.Context.SentenceOrdinal, "the lower step is used first, though it is newer")
	assert.Equal(t, 1, card.Context.RankingStep)
}

// reviewContextFortOccurrence seeds a Book holding one eligible occurrence of
// the adverb "fort" and returns its ref. A scenario turns its token into a
// separable particle with an Analysis update.
func reviewContextFortOccurrence(t *testing.T, h Harness, owner string) (string, domain.StudyOccurrenceRef) {
	t.Helper()
	bookID := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "advmod"},
	}})
	found, err := h.LemmaReview().ListLemmaReviewOccurrences(owner, bookID, "fort")
	require.NoError(t, err)
	require.Len(t, found, 1)
	return bookID, reviewContextOccurrenceRef(found[0])
}

// reviewContextOccurrenceRef is the occurrence ref a lemma-review occurrence
// names, with its locator.
func reviewContextOccurrenceRef(occurrence domain.LemmaReviewOccurrence) domain.StudyOccurrenceRef {
	return domain.StudyOccurrenceRef{
		BookID: occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
		UnitID: occurrence.SourceDocumentID, StartOffset: occurrence.StartOffset, EndOffset: occurrence.EndOffset,
	}
}

// reviewContextParticleRecord builds a ready Review context for the adverb
// "fort" at the occurrence.
func reviewContextParticleRecord(t *testing.T, h Harness, owner string, word domain.StudyProgress, ref domain.StudyOccurrenceRef) domain.ReviewContextRecord {
	t.Helper()
	record := reviewContextRecord(t, h, owner, word, ref)
	record.TargetWord, record.Gloss, record.Form.Surface = "fort", "away", "fort"
	return record
}

// reviewContextParticleRemovedScenario holds that an unused agreeing Review
// context whose current token domain.OccurrenceEligible rejects (a separable
// verb particle) is removed as stale, freeing its occurrence to be assessed
// again (ADR 0157 §10, ADR 0180 §1-2).
func reviewContextParticleRemovedScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, progress := h.Seeds().Owner(), h.StudyProgress()
	bookID, ref := reviewContextFortOccurrence(t, h, owner)
	word := matureReviewContextWord(t, h, owner, studyWord(Language, "fort", "ADV"))
	record := reviewContextParticleRecord(t, h, owner, word, ref)
	require.NoError(t, progress.RecordStudyReviewContext(owner, record))
	require.Len(t, storedReviewContexts(t, h, owner, word), 1, "the context is ready while the token is eligible")

	// An Analysis update turns the token into a separable particle.
	seedStudyOccurrenceDependency(t, h, owner, bookID, ref.SentenceOrdinal, domain.SeparablePrefixDependency)
	assert.Empty(t, storedReviewContexts(t, h, owner, word), "an unused context on a separable particle is removed")

	// The occurrence is assessable again: the unique occurrence index is free.
	require.NoError(t, progress.RecordStudyReviewContext(owner, record))
	assert.Empty(t, storedReviewContexts(t, h, owner, word))
}

// reviewContextParticleUsedScenario holds that a used Review context stays as
// history even when its token becomes a separable particle (ADR 0157 §10).
func reviewContextParticleUsedScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, progress := h.Seeds().Owner(), h.StudyProgress()
	bookID, ref := reviewContextFortOccurrence(t, h, owner)
	word := matureReviewContextWord(t, h, owner, studyWord(Language, "fort", "ADV"))
	require.NoError(t, progress.RecordStudyReviewContext(owner, reviewContextParticleRecord(t, h, owner, word, ref)))
	contexts := storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)
	used := contexts[0]

	due := word.Memory.Due
	after := word.Memory
	after.Due, after.Reps, after.LastReview = due.Add(24*time.Hour), after.Reps+1, due
	require.NoError(t, progress.RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: word.ID, Grade: domain.StudyGradeGotIt, ReviewedAt: due, StudyDay: domain.StudyDay(due),
		ExpectedReps: word.Memory.Reps, ContextKind: domain.ReviewContextReview, ReviewContextID: used.ID, After: after,
	}))

	// An Analysis update turns the token into a separable particle.
	seedStudyOccurrenceDependency(t, h, owner, bookID, ref.SentenceOrdinal, domain.SeparablePrefixDependency)

	contexts = storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1, "a used context on a separable particle stays as history")
	assert.Equal(t, used.ID, contexts[0].ID)
	assert.True(t, contexts[0].Used)
}

// reviewContextIdentityChangeScenario holds that an unused agreeing Review
// context whose token no longer identifies the word is removed, as both stores
// apply StudyOccurrenceIdentifies (ADR 0157 §10).
func reviewContextIdentityChangeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, progress := h.Seeds().Owner(), h.StudyProgress()
	bookID := seedReviewBook(t, h)
	word := matureReviewContextWord(t, h, owner, studyNoun("weg"))
	occurrence := reviewOccurrence(t, h, bookID, 0)
	record := reviewContextRecord(t, h, owner, word, reviewContextOccurrenceRef(occurrence))
	require.NoError(t, progress.RecordStudyReviewContext(owner, record))
	require.Len(t, storedReviewContexts(t, h, owner, word), 1)

	corrected := reviewProposal(h, bookID, "correct", "pfad", occurrence)
	require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
	assert.Empty(t, storedReviewContexts(t, h, owner, word), "a token that belongs to another lemma is removed")

	// The occurrence is assessable again: the unique occurrence index is free.
	require.NoError(t, progress.RecordStudyReviewContext(owner, record))
	assert.Empty(t, storedReviewContexts(t, h, owner, word))
}
