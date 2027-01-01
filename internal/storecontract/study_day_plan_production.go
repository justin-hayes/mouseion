package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// studyDayPlanProductionScenario states which Production cards a daily plan
// holds (ADR 0192 §2-3, ADR 0193 §3): due Production reviews, first attempts
// ordered by choice then language frequency up to five, exclusions and
// out-of-band words left out, words without a usable sentence left out, and a
// Paused language with none.
func studyDayPlanProductionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay.Add(time.Hour)
	planStore, choiceStore := h.StudyDayPlan(), h.StudyProductionChoices()

	// A due Production review is planned, a later-day one is not.
	reviewDue := matureProductionPlanWord(t, h, owner, "reviewdue")
	_, err := choiceStore.SetStudyProductionChoice(owner, Language, reviewDue.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	recordDueProductionReview(t, h, owner, reviewDue, now)

	reviewLater := matureProductionPlanWord(t, h, owner, "reviewlater")
	_, err = choiceStore.SetStudyProductionChoice(owner, Language, reviewLater.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	laterReviewedAt := now.AddDate(0, 0, -3)
	require.NoError(t, h.StudyProduction().RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
		ProgressID: reviewLater.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: laterReviewedAt, StudyDay: domain.StudyDay(laterReviewedAt),
		After: domain.StudyMemory{
			State: domain.StudyStateReview, Due: domain.NextStudyDayStart(now),
			Stability: 5, Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: laterReviewedAt,
		},
	}))

	// Include choices come before in-band words with no choice, even when the
	// include word's language frequency is lower: zisterne is below the band
	// and koffer is inside it.
	zisterne := matureProductionPlanWord(t, h, owner, "zisterne")
	_, err = choiceStore.SetStudyProductionChoice(owner, Language, zisterne.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	matureProductionPlanWord(t, h, owner, "koffer")

	// An exclude choice is never planned; an out-of-band word without one is
	// not either.
	tisch := matureProductionPlanWord(t, h, owner, "tisch")
	_, err = choiceStore.SetStudyProductionChoice(owner, Language, tisch.ID, domain.StudyProductionExclude, now)
	require.NoError(t, err)
	matureProductionPlanWord(t, h, owner, "regentin")

	// A word whose ready material cannot be blanked and has no other usable
	// sentence is not planned. PostgreSQL refuses an agreeing Review context
	// without a translation, so this case keeps only its unblankable material;
	// the missing-translation case is proved in the domain tests. A control
	// word with a translated used Review context is planned.
	control, controlRefs := productionPlanMatureSurfaceWord(t, h, owner, Language, "fenster", "fensters", "fenster")
	_, err = choiceStore.SetStudyProductionChoice(owner, Language, control.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	productionPlanUsedReviewContext(t, h, owner, Language, "fenster", control, productionPlanOccurrence(t, controlRefs, 1), "The window.")

	noSentence, _ := productionPlanMatureSurfaceWord(t, h, owner, Language, "garten", "gartens")
	_, err = choiceStore.SetStudyProductionChoice(owner, Language, noSentence.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)

	// Reporting that used Review context as unsuitable retires the word's only
	// usable sentence, so the word is not planned while its control is.
	retired, retiredRefs := productionPlanMatureSurfaceWord(t, h, owner, Language, "spiegel", "spiegels", "spiegel")
	_, err = choiceStore.SetStudyProductionChoice(owner, Language, retired.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	retiredContextID, retired := productionPlanUsedReviewContext(t, h, owner, Language, "spiegel", retired, productionPlanOccurrence(t, retiredRefs, 1), "The mirror.")
	retiredReport := reportRecord(retired, domain.StudyReportUnsuitableContext, "")
	retiredReport.ContextKind, retiredReport.ReviewContextID = domain.ReviewContextReview, retiredContextID
	_, err = h.StudyReports().CreateStudyReport(owner, retiredReport)
	require.NoError(t, err)

	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)

	t.Run("a due Production review is planned and a later-day one is not", func(t *testing.T) {
		var productionReviews []string
		for _, item := range productionPlanEntries(plan) {
			if item.Kind == domain.StudyDayPlanProductionReview {
				productionReviews = append(productionReviews, item.Item.CanonicalLemma)
			}
		}
		require.Equal(t, []string{"reviewdue"}, productionReviews, "only the due Production review is planned as production-review")
	})

	t.Run("include words come first and unusable, retired, excluded and out-of-band words are left out", func(t *testing.T) {
		require.Equal(t, []string{"fenster", "zisterne", "koffer"}, productionPlanFirstProductionLemmas(plan),
			"include words first; unusable, retired, excluded and out-of-band words left out")
	})

	t.Run("the five most frequent include words are planned in frequency order", func(t *testing.T) {
		// Include words are ordered by language frequency, and of six include
		// words only the five most frequent are planned. insel > katze > vogel >
		// stuhl > koffer > regentin differs from alphabetical order, and the
		// lowest-frequency word (regentin) is neither seeded last nor last
		// alphabetically, so taking five before sorting fails too.
		other := h.Seeds().OtherOwner()
		for _, lemma := range []string{"regentin", "insel", "katze", "vogel", "stuhl", "koffer"} {
			word := matureProductionPlanWord(t, h, other, lemma)
			_, err := choiceStore.SetStudyProductionChoice(other, Language, word.ID, domain.StudyProductionInclude, now)
			require.NoError(t, err)
		}
		orderedPlan, err := planStore.EnsureStudyDayPlan(other, Language, now)
		require.NoError(t, err)
		require.Equal(t, []string{"insel", "katze", "vogel", "stuhl", "koffer"},
			productionPlanFirstProductionLemmas(orderedPlan),
			"the five most frequent include words in frequency order; regentin is the sixth and left out")
	})

	t.Run("a Paused language plans no Production entries", func(t *testing.T) {
		// A Paused language plans neither a due Production review nor first
		// attempts, even though its mature include words would otherwise be planned.
		other := h.Seeds().OtherOwner()
		pausedReview := matureProductionPlanWord(t, h, other, "brief")
		_, err := choiceStore.SetStudyProductionChoice(other, Language, pausedReview.ID, domain.StudyProductionInclude, now)
		require.NoError(t, err)
		nextDay := now.AddDate(0, 0, 1)
		recordDueProductionReview(t, h, other, pausedReview, nextDay)
		require.NoError(t, h.StudyLanguageSettings().SetStudyLanguageStatus(other, Language, domain.StudyStatusPaused, nextDay))
		pausedPlan, err := planStore.EnsureStudyDayPlan(other, Language, nextDay)
		require.NoError(t, err)
		require.Empty(t, productionPlanEntries(pausedPlan), "a Paused language plans no Production entries")
	})
}

// productionPlanMatureSurfaceWord seeds one mature word whose Book has the
// given occurrence surface forms, and whose ready material sentence is the
// first occurrence's surface with the canonical lemma as its target word. A
// surface that does not hold the lemma standing whole gives material that
// cannot be blanked.
func productionPlanMatureSurfaceWord(t *testing.T, h Harness, owner, language, lemma string, surfaces ...string) (domain.StudyProgress, []domain.StudyOccurrenceRef) {
	t.Helper()
	identity := studyWord(language, lemma, "NOUN")
	occurrences := make([]OccurrenceSeed, 0, len(surfaces))
	for _, surface := range surfaces {
		occurrences = append(occurrences, OccurrenceSeed{Surface: surface, Lemma: lemma, UPOS: "NOUN"})
	}
	h.Seeds().SeedBook(t, owner, BookSeed{Language: language, Occurrences: occurrences})
	refs, err := h.StudyCorrections().ListStudyOccurrences(owner, identity)
	require.NoError(t, err)
	require.Len(t, refs, len(surfaces))
	materialRef := productionPlanOccurrence(t, refs, 0)
	sentence, err := h.StudyCorrections().StudyOccurrenceSentence(owner, materialRef)
	require.NoError(t, err)
	materialID, created, err := h.Study().ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, materialID, domain.StudyMaterialReadyContent{
		BookID: materialRef.BookID, AnalysisRunID: materialRef.AnalysisRunID, CorpusID: materialRef.CorpusID,
		SentenceOrdinal: materialRef.SentenceOrdinal, TokenOrdinal: materialRef.TokenOrdinal,
		Sentence: sentence.Text, TargetWord: lemma, Gloss: "a " + lemma, SentenceTranslation: "The " + lemma + ".",
	}))
	introduced := seedIntroducedStudyWord(t, h, owner, identity, materialID, studyReportDay)
	after := domain.StudyMemory{
		State: domain.StudyStateReview, Due: studyReportDay.Add(30 * 24 * time.Hour),
		Stability: 30, Difficulty: 5.1, ScheduledDays: 30, Reps: 1, LastReview: studyReportDay,
	}
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: introduced.ID, ExpectedReps: introduced.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: after,
	}))
	introduced.Memory = after
	return introduced, refs
}

func productionPlanOccurrence(t *testing.T, refs []domain.StudyOccurrenceRef, sentenceOrdinal int64) domain.StudyOccurrenceRef {
	t.Helper()
	for _, ref := range refs {
		if ref.SentenceOrdinal == sentenceOrdinal {
			return ref
		}
	}
	t.Fatalf("no occurrence at sentence %d among %+v", sentenceOrdinal, refs)
	return domain.StudyOccurrenceRef{}
}

// productionPlanUsedReviewContext stores a Review context for a word and
// grades a review on it, making it used. It returns the context's ID and the
// word's progress after that grade.
func productionPlanUsedReviewContext(t *testing.T, h Harness, owner, language, lemma string, word domain.StudyProgress, ref domain.StudyOccurrenceRef, translation string) (string, domain.StudyProgress) {
	t.Helper()
	sentence, err := h.StudyCorrections().StudyOccurrenceSentence(owner, ref)
	require.NoError(t, err)
	require.NoError(t, h.StudyProgress().RecordStudyReviewContext(owner, domain.ReviewContextRecord{
		ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: ref.BookID, AnalysisRunID: ref.AnalysisRunID, CorpusID: ref.CorpusID,
		SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
		Sentence: sentence.Text, TargetWord: lemma, Gloss: "a " + lemma,
		SentenceTranslation: translation, SentenceTranslationTargets: []string{lemma},
		Form: domain.StudyContextForm{Surface: sentence.Text}, RankingStep: 3,
	}))
	contexts, err := h.StudyProgress().ListStudyReviewContexts(owner, language, word.ID)
	require.NoError(t, err)
	require.Len(t, contexts, 1)
	context := contexts[0]
	reviewedAt := studyReportDay.Add(-48 * time.Hour)
	after := domain.StudyMemory{
		State: domain.StudyStateReview, Due: studyReportDay.Add(30 * 24 * time.Hour),
		Stability: 30, Difficulty: 5.1, ScheduledDays: 30, Reps: word.Memory.Reps + 1, LastReview: reviewedAt,
	}
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: reviewedAt, StudyDay: domain.StudyDay(reviewedAt),
		ContextKind: domain.ReviewContextReview, ReviewContextID: context.ID, After: after,
	}))
	word.Memory = after
	return context.ID, word
}

func productionPlanEntries(plan domain.StudyDayPlan) []domain.StudyDayPlanItem {
	entries := make([]domain.StudyDayPlanItem, 0, len(plan.Items))
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction {
			entries = append(entries, item)
		}
	}
	return entries
}

func productionPlanFirstProductionLemmas(plan domain.StudyDayPlan) []string {
	var lemmas []string
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanFirstProduction {
			lemmas = append(lemmas, item.Item.CanonicalLemma)
		}
	}
	return lemmas
}
