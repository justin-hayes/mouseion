//go:build integration

package webapp

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newProductionReportsHarness is a German harness whose Book holds two
// occurrences of "haus", so a Review context and a replacement material
// sentence exist beside the word's introducing material. Its frequency table
// puts "haus" in the Production band and plans no new words.
func newProductionReportsHarness(t *testing.T) *studyHarness {
	t.Helper()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), dictionary: germanFormsIndex(t)})
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {"haus": 4.2}}))
	s.clock.Set(berlinTime(t, 25, 9))
	s.seedBook("production", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 0, s.clock.Now()))
	return s
}

// seedUsedProductionReviewContext stores a used Review context for the word: at
// the word's material occurrence itself when sameOccurrence, otherwise at
// another real occurrence of the word. It marks the context used by grading a
// recognition review with it.
func (s *studyHarness) seedUsedProductionReviewContext(word domain.StudyProgress, sameOccurrence bool) domain.ReviewContext {
	s.t.Helper()
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, word.MaterialID)
	require.NoError(s.t, err)
	bookID, runID, corpusID := material.BookID, material.AnalysisRunID, material.CorpusID
	sentenceOrdinal, tokenOrdinal := material.SentenceOrdinal, material.TokenOrdinal
	surface, sentence := material.TargetWord, material.Sentence
	if !sameOccurrence {
		err = s.store.Pool().QueryRow(s.ctx, `
SELECT cai.book_id::text, cs.analysis_run_id::text, cs.corpus_id::text, cs.sentence_ordinal, ct.token_ordinal, ct.surface, cs.sentence_text
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id = cai.owner_id AND cs.analysis_run_id = cai.analysis_run_id AND cs.corpus_id = cai.corpus_id
  JOIN corpus_tokens ct ON ct.owner_id = cs.owner_id AND ct.analysis_run_id = cs.analysis_run_id AND ct.corpus_id = cs.corpus_id
   AND ct.sentence_ordinal = cs.sentence_ordinal
 WHERE cai.owner_id = $1 AND ct.canonical_lemma = $2 AND ct.upos = $3
   AND NOT (cai.book_id = $4 AND cs.analysis_run_id = $5 AND cs.corpus_id = $6 AND cs.sentence_ordinal = $7 AND ct.token_ordinal = $8)
 ORDER BY cai.book_id, cs.sentence_ordinal, ct.token_ordinal
 LIMIT 1`,
			s.owner.ID, word.CanonicalLemma, word.UPOS,
			material.BookID, material.AnalysisRunID, material.CorpusID, material.SentenceOrdinal, material.TokenOrdinal).
			Scan(&bookID, &runID, &corpusID, &sentenceOrdinal, &tokenOrdinal, &surface, &sentence)
		require.NoError(s.t, err, "another occurrence of %s exists", word.CanonicalLemma)
	}
	require.NoError(s.t, s.store.RecordStudyReviewContext(s.ctx, s.owner.ID, domain.ReviewContextRecord{
		ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: bookID, AnalysisRunID: runID, CorpusID: corpusID,
		SentenceOrdinal: sentenceOrdinal, TokenOrdinal: tokenOrdinal,
		Sentence: sentence, TargetWord: surface, Gloss: "a house", SentenceTranslation: "A house stands there.",
		SentenceTranslationTargets: []string{"house"},
		Form:                       domain.StudyContextForm{Surface: surface}, RankingStep: 3,
	}))
	contexts, err := s.store.ListStudyReviewContexts(s.ctx, s.owner.ID, "de", word.ID)
	require.NoError(s.t, err)
	require.Len(s.t, contexts, 1)
	context := contexts[0]
	now := s.clock.Now()
	after := word.Memory
	after.Reps++
	after.LastReview = now
	require.NoError(s.t, s.store.RecordStudyGrade(s.ctx, s.owner.ID, domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: word.Memory.Reps, MaterialID: word.MaterialID, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now, StudyDay: domain.StudyDay(now), After: after,
		ContextKind: domain.ReviewContextReview, ReviewContextID: context.ID,
	}))
	return context
}

// useProductionMaterialSentence records a Production grade on the word's
// material outside Today's plan, so the material is the richer used sentence
// and the next Production card shows a used Review context when one exists. Its
// Production memory is due before the next Study day.
func (s *studyHarness) useProductionMaterialSentence(word domain.StudyProgress) {
	s.t.Helper()
	now := s.clock.Now()
	reviewedAt := now.AddDate(0, 0, -3)
	require.NoError(s.t, s.store.RecordStudyProductionGrade(s.ctx, s.owner.ID, domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, MaterialID: word.MaterialID, Grade: domain.StudyGradeAgain,
		ReviewedAt: reviewedAt, StudyDay: domain.StudyDay(reviewedAt),
		After: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(-time.Hour), Stability: 30, Difficulty: 5,
			ScheduledDays: 30, Reps: 1, LastReview: reviewedAt,
		},
		ContextKind: domain.ReviewContextIntroducing,
	}))
}

// productionReportFormOnPage serves Today and reads the Production card's
// rendered report form.
func (s *studyHarness) productionReportFormOnPage() url.Values {
	s.t.Helper()
	page := getAs(s.t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(s.t, page, `id="study-production-heading"`)
	return productionReportFormFromPage(s.t, page)
}

// productionSentenceText reads the Production card's sentence as plain text,
// dropping the hidden blank marker and the target markup.
func productionSentenceText(t *testing.T, page string) string {
	t.Helper()
	match := regexp.MustCompile(`(?s)<p id="study-production-sentence"[^>]*>(.*?)</p>`).FindStringSubmatch(page)
	require.NotNil(t, match, "the page renders the Production card sentence")
	text := regexp.MustCompile(`<span class="sr-only">Blank</span>`).ReplaceAllString(match[1], "")
	text = regexp.MustCompile(`<[^>]*>`).ReplaceAllString(text, "")
	return html.UnescapeString(text)
}

// activeProductionPlanItem returns the Active Production plan entry for haus.
func (s *studyHarness) activeProductionPlanItem(plan domain.StudyDayPlan) (domain.StudyDayPlanItem, bool) {
	s.t.Helper()
	for _, item := range plan.Items {
		if (item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction) &&
			item.Item.CanonicalLemma == "haus" && item.Active() {
			return item, true
		}
	}
	return domain.StudyDayPlanItem{}, false
}

// firstProductionPlanItem returns the plan entry of kind for haus, active or
// tombstoned.
func (s *studyHarness) firstProductionPlanItem(plan domain.StudyDayPlan) (domain.StudyDayPlanItem, bool) {
	s.t.Helper()
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanFirstProduction && item.Item.CanonicalLemma == "haus" {
			return item, true
		}
	}
	return domain.StudyDayPlanItem{}, false
}

// TestStudyProductionReportWrongWordOnEachSentenceSource covers Wrong word from
// a Production card showing the Study material and one showing a used Review
// context: the stored report, the hold, the plan entry's removal and kept
// Production state, and Reported words/Remediation/Dismiss.
func TestStudyProductionReportWrongWordOnEachSentenceSource(t *testing.T) {
	t.Parallel()

	t.Run("on the Study material", func(t *testing.T) {
		t.Parallel()
		s := newProductionReportsHarness(t)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		original := s.material(word.MaterialID)
		form := s.productionReportFormOnPage()
		require.Equal(t, "introducing", form.Get("context_kind"))
		require.Empty(t, form.Get("context_id"))

		response := s.post("/study/reports", form)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/study?finished=today&language=de", response.Header().Get("Location"), "the report emptied the plan")

		reports := s.openReports()
		require.Len(t, reports, 1)
		report := reports[0]
		assert.Equal(t, domain.StudyReportWrongWord, report.Kind)
		assert.Equal(t, word.ID, report.ProgressID)
		assert.Equal(t, word.MaterialID, report.MaterialID)
		assert.Equal(t, original.Source(), report.Source)
		assert.Equal(t, original.Sentence, report.Sentence)
		assert.Equal(t, original.Gloss, report.Gloss)
		assert.Equal(t, original.SentenceTranslation, report.SentenceTranslation)
		held := s.progressByID(word.ID)
		assert.True(t, held.Held, "the word is held")
		assert.Equal(t, word.Memory, held.Memory, "the report grades nothing")
		assert.Empty(t, s.reviewLog(word.ID), "no review-log row is written")
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		_, ok := s.activeProductionPlanItem(plan)
		assert.False(t, ok, "the Production entry leaves active")
		listed, ok := s.firstProductionPlanItem(plan)
		require.True(t, ok)
		assert.Equal(t, domain.StudyDayPlanRemovedHeld, listed.RemovedReason)
		assert.True(t, listed.CompletedAt.IsZero(), "the report fakes no grade")
		_, exists := s.productionProgress(word.ID)
		assert.False(t, exists, "the report writes no Production progress")

		// Reported words lists the word; remediation opens; Dismiss ends it.
		reportedPage := getAs(t, s.h, "/de/study/reports", s.cookies).Body.String()
		assert.Contains(t, reportedPage, "Repair this word")
		remediation := getAs(t, s.h, "/study/reports/"+report.ID+"/remediation", s.cookies)
		assert.Equal(t, http.StatusOK, remediation.Code)
		dismiss := s.post("/study/reports/"+report.ID+"/dismiss", url.Values{"language": {"de"}})
		require.Equal(t, http.StatusSeeOther, dismiss.Code)
		assert.Equal(t, "/study?finished=reports&language=de", dismiss.Header().Get("Location"))
		ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, report.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.StudyReportEndDismissed, ended.EndReason)
		assert.False(t, s.progressByID(word.ID).Held)
	})

	t.Run("on a used Review context", func(t *testing.T) {
		t.Parallel()
		s := newProductionReportsHarness(t)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		context := s.seedUsedProductionReviewContext(word, false)
		getAs(t, s.h, "/de/study", s.cookies)
		s.useProductionMaterialSentence(word)
		productionBefore, ok := s.productionProgress(word.ID)
		require.True(t, ok)
		logsBefore := s.productionLog(word.ID)
		reviewBefore := s.reviewLog(word.ID)

		form := s.productionReportFormOnPage()
		require.Equal(t, "review-context", form.Get("context_kind"))
		require.Equal(t, context.ID, form.Get("context_id"))
		response := s.post("/study/reports", form)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/study?finished=today&language=de", response.Header().Get("Location"), "the report emptied the plan")

		reports := s.openReports()
		require.Len(t, reports, 1)
		report := reports[0]
		assert.Equal(t, context.Source(), report.Source, "the report copies the Review context's occurrence")
		assert.Equal(t, context.Sentence, report.Sentence)
		assert.Equal(t, word.MaterialID, report.MaterialID, "the report still names the word's material")
		held := s.progressByID(word.ID)
		assert.True(t, held.Held)
		assert.Equal(t, reviewBefore, s.reviewLog(word.ID), "the report writes no review-log row")
		productionAfter, ok := s.productionProgress(word.ID)
		require.True(t, ok, "Production progress is kept")
		assert.Equal(t, productionBefore, productionAfter)
		assert.Equal(t, logsBefore, s.productionLog(word.ID), "the Production log is kept")
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		item, ok := s.firstProductionPlanItem(plan)
		require.True(t, ok)
		assert.Equal(t, domain.StudyDayPlanRemovedHeld, item.RemovedReason)
		assert.True(t, item.CompletedAt.IsZero())
	})
}

// TestStudyProductionReportUnsuitableMaterialReintroducesAndUndoes covers an
// Unsuitable-context report on a Production card showing the Study material:
// the material is superseded, the plan entry leaves reintroduced, Production
// progress is kept, and Undo restores the material while undoable.
func TestStudyProductionReportUnsuitableMaterialReintroducesAndUndoes(t *testing.T) {
	t.Parallel()
	s := newProductionReportsHarness(t)
	word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	original := s.material(word.MaterialID)
	getAs(t, s.h, "/de/study", s.cookies)
	s.useProductionMaterialSentence(word)
	beforeProgress := s.progressByID(word.ID)
	productionBefore, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	logsBefore := s.productionLog(word.ID)
	reviewBefore := s.reviewLog(word.ID)

	form := s.productionReportFormOnPage()
	form.Set("kind", "unsuitable_context")
	form.Set("note", "wrong sense")
	response := s.post("/study/reports", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	require.True(t, strings.HasPrefix(location, "/de/study?reported="), location)

	reports := s.unsuitableReports()
	require.Len(t, reports, 1)
	report := reports[0]
	assert.Equal(t, "wrong sense", report.Note)
	assert.Equal(t, original.Source(), report.Source)
	assert.Equal(t, word.MaterialID, report.PreviousMaterialID)
	reported := s.progressByID(word.ID)
	assert.False(t, reported.Held, "an Unsuitable-context report does not hold the word")
	assert.True(t, reported.Reintroducing, "the material is replaced")
	assert.Equal(t, beforeProgress.Memory, reported.Memory, "the report grades nothing and moves no recognition due")
	assert.Equal(t, reviewBefore, s.reviewLog(word.ID), "no review-log row is written")
	productionAfter, ok := s.productionProgress(word.ID)
	require.True(t, ok, "Production progress is kept")
	assert.Equal(t, productionBefore, productionAfter)
	assert.Equal(t, logsBefore, s.productionLog(word.ID), "the Production log is kept")
	retired, err := s.store.ListRetiredStudyOccurrencesOfWord(s.ctx, s.owner.ID, word.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{original.Source()}, retired, "the reported sentence is retired")
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	item, ok := s.firstProductionPlanItem(plan)
	require.True(t, ok)
	assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, item.RemovedReason)
	assert.True(t, item.CompletedAt.IsZero())
	assert.Zero(t, plan.Remaining(), "the removed entry leaves the count")

	// The reported card is shown once more with Undo; Undo restores the material.
	shown := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, shown, `id="study-reported"`)
	assert.Contains(t, shown, `id="study-reported-undo"`)
	undo := s.post("/study/reports/"+report.ID+"/undo", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, "/de/study?answer=1", undo.Header().Get("Location"))
	ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, report.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
	restored := s.progressByID(word.ID)
	assert.Equal(t, word.MaterialID, restored.MaterialID, "the word returns to the material it had")
	assert.Equal(t, original.Sentence, s.material(restored.MaterialID).Sentence)
	assert.False(t, restored.Reintroducing)
	retired, err = s.store.ListRetiredStudyOccurrencesOfWord(s.ctx, s.owner.ID, word.StudyItem)
	require.NoError(t, err)
	assert.Empty(t, retired, "Undo unretires the sentence")
	productionRestored, ok := s.productionProgress(word.ID)
	require.True(t, ok, "Undo keeps Production progress")
	assert.Equal(t, productionBefore, productionRestored)
	assert.Equal(t, logsBefore, s.productionLog(word.ID))
}

// TestStudyProductionReportReintroductionTiming proves a Production-only word
// whose recognition review is not due keeps no Production plan entry or card on
// the reported Study day after its replacement material lands, and gets its
// Production entry again with the replacement sentence on the next Study day
// while its recognition due time is untouched.
func TestStudyProductionReportReintroductionTiming(t *testing.T) {
	t.Parallel()
	s := newProductionReportsHarness(t)
	word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	original := s.material(word.MaterialID)
	originalDue := word.Memory.Due
	require.True(t, domain.IsStudyMature(word))
	s.page()
	form := s.productionReportFormOnPage()
	form.Set("kind", "unsuitable_context")
	response := s.post("/study/reports", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	require.Len(t, s.unsuitableReports(), 1, "the material report was stored")
	require.True(t, s.progressByID(word.ID).Reintroducing, "the word waits for replacement material")

	// The replacement material lands, and the reported day serves no Production
	// card and holds no active Production plan entry.
	s.prepareKeepingPlan()
	page := s.page()
	word = s.progressByID(word.ID)
	require.NotEqual(t, word.MaterialID, original.ID, "the word moves to its replacement material")
	replacement := s.material(word.MaterialID)
	assert.True(t, originalDue.Equal(word.Memory.Due), "recognition due is unchanged")
	dayPlan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	_, active := s.activeProductionPlanItem(dayPlan)
	assert.False(t, active, "the reported Study day keeps no active Production plan entry")
	assert.NotContains(t, page, `id="study-production-heading"`, "the reported Study day serves no Production card")

	// The next Study day plans the word's Production entry again with the
	// replacement sentence, still leaving recognition due time untouched.
	s.clock.Advance(24 * time.Hour)
	nextDay := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, nextDay, `id="study-production-heading"`, "the next Study day serves the Production card")
	assert.Equal(t, replacement.Sentence, productionSentenceText(t, nextDay))
	nextForm := productionReportFormFromPage(t, nextDay)
	assert.Equal(t, replacement.ID, nextForm.Get("material"), "the card shows the replacement material")
	nextPlan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	item, ok := s.activeProductionPlanItem(nextPlan)
	require.True(t, ok, "the next Study day plans the Production entry again")
	assert.Equal(t, domain.StudyDayPlanFirstProduction, item.Kind)
	word = s.progressByID(word.ID)
	assert.True(t, originalDue.Equal(word.Memory.Due), "recognition due is still unchanged")
}

// TestStudyProductionReportUnsuitableReviewContextRetiresAndUndoes covers an
// Unsuitable-context report on a Production card showing a used Review
// context: the context retires, the material is untouched, the plan entry
// leaves reintroduced, Production progress is kept, and Undo unretires it.
func TestStudyProductionReportUnsuitableReviewContextRetiresAndUndoes(t *testing.T) {
	t.Parallel()
	s := newProductionReportsHarness(t)
	word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	context := s.seedUsedProductionReviewContext(word, false)
	getAs(t, s.h, "/de/study", s.cookies)
	s.useProductionMaterialSentence(word)
	productionBefore, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	logsBefore := s.productionLog(word.ID)
	reviewBefore := s.reviewLog(word.ID)

	form := s.productionReportFormOnPage()
	require.Equal(t, "review-context", form.Get("context_kind"))
	require.Equal(t, context.ID, form.Get("context_id"))
	form.Set("kind", "unsuitable_context")
	response := s.post("/study/reports", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	require.True(t, strings.HasPrefix(location, "/de/study?reported="), location)

	reports := s.unsuitableReports()
	require.Len(t, reports, 1)
	report := reports[0]
	assert.Equal(t, context.Source(), report.Source)
	assert.Equal(t, word.MaterialID, report.MaterialID, "the report still names the word's material")
	assert.Empty(t, report.PreviousMaterialID, "a Review-context report restores no material")
	reported := s.progressByID(word.ID)
	assert.False(t, reported.Held)
	assert.False(t, reported.Reintroducing, "a Review-context report starts no re-introduction")
	assert.Equal(t, word.MaterialID, reported.MaterialID)
	assert.Equal(t, reviewBefore, s.reviewLog(word.ID), "the report writes no review-log row")
	contexts, err := s.store.ListStudyReviewContexts(s.ctx, s.owner.ID, "de", word.ID)
	require.NoError(t, err)
	require.Len(t, contexts, 1)
	assert.True(t, contexts[0].Retired, "the Review context is retired")
	assert.False(t, contexts[0].Ready())
	productionAfter, ok := s.productionProgress(word.ID)
	require.True(t, ok, "Production progress is kept")
	assert.Equal(t, productionBefore, productionAfter)
	assert.Equal(t, logsBefore, s.productionLog(word.ID), "the Production log is kept")
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	item, ok := s.firstProductionPlanItem(plan)
	require.True(t, ok)
	assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, item.RemovedReason)
	assert.True(t, item.CompletedAt.IsZero())

	// The reported card shows with Undo; Undo makes the sentence usable again.
	shown := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, shown, `id="study-reported"`)
	assert.Contains(t, shown, `id="study-reported-undo"`)
	undo := s.post("/study/reports/"+report.ID+"/undo", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, report.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
	contexts, err = s.store.ListStudyReviewContexts(s.ctx, s.owner.ID, "de", word.ID)
	require.NoError(t, err)
	require.Len(t, contexts, 1)
	assert.False(t, contexts[0].Retired, "Undo unretires the Review context")
	productionRestored, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	assert.Equal(t, productionBefore, productionRestored)
	assert.Equal(t, logsBefore, s.productionLog(word.ID))
}

// TestStudyProductionReportRetiredSentencesAreNeverChosenAgainForProduction
// checks a retired Review context and a retired material sentence are never
// chosen for production again after Next, and a cross-role retirement is
// reversed by Undo.
func TestStudyProductionReportRetiredSentencesAreNeverChosenAgainForProduction(t *testing.T) {
	t.Parallel()

	t.Run("Next retires the context and production never chooses it again", func(t *testing.T) {
		t.Parallel()
		s := newProductionReportsHarness(t)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		original := s.material(word.MaterialID)
		context := s.seedUsedProductionReviewContext(word, false)
		getAs(t, s.h, "/de/study", s.cookies)
		s.useProductionMaterialSentence(word)
		form := s.productionReportFormOnPage()
		require.Equal(t, context.ID, form.Get("context_id"))
		form.Set("kind", "unsuitable_context")
		require.Equal(t, http.StatusSeeOther, s.post("/study/reports", form).Code)
		report := s.unsuitableReports()[0]
		next := s.post("/study/reports/"+report.ID+"/next", url.Values{"language": {"de"}})
		require.Equal(t, http.StatusSeeOther, next.Code)
		ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, report.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.StudyReportEndRetired, ended.EndReason)
		contexts, err := s.store.ListStudyReviewContexts(s.ctx, s.owner.ID, "de", word.ID)
		require.NoError(t, err)
		require.Len(t, contexts, 1)
		assert.True(t, contexts[0].Retired, "a retired context stays retired")

		// The next Study day's Production card uses the material, never the
		// retired Review context's sentence.
		s.clock.Advance(24 * time.Hour)
		page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, page, `id="study-production-heading"`)
		assert.Equal(t, original.Sentence, productionSentenceText(t, page))
		chosen := productionReportFormFromPage(t, page)
		assert.Equal(t, "introducing", chosen.Get("context_kind"), "the retired Review context is never chosen again for production")
		assert.Empty(t, chosen.Get("context_id"))
		_, ok := s.productionProgress(word.ID)
		require.True(t, ok, "Production progress is kept")
	})

	t.Run("a material whose sentence was retired through a Review context is never chosen", func(t *testing.T) {
		t.Parallel()
		s := newProductionReportsHarness(t)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		context := s.seedUsedProductionReviewContext(word, true)
		material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, word.MaterialID)
		require.NoError(t, err)
		assert.Equal(t, material.Source(), context.Source(), "the context and material share one sentence")
		getAs(t, s.h, "/de/study", s.cookies)
		s.useProductionMaterialSentence(word)
		form := s.productionReportFormOnPage()
		require.Equal(t, "review-context", form.Get("context_kind"))
		require.Equal(t, context.ID, form.Get("context_id"))
		form.Set("kind", "unsuitable_context")
		require.Equal(t, http.StatusSeeOther, s.post("/study/reports", form).Code)
		report := s.unsuitableReports()[0]
		assert.Equal(t, material.Source(), report.Source)
		assert.False(t, s.progressByID(word.ID).Reintroducing, "the material row stays current")
		next := s.post("/study/reports/"+report.ID+"/next", url.Values{"language": {"de"}})
		require.Equal(t, http.StatusSeeOther, next.Code)

		// The material's sentence is retired by occurrence, so the word has no
		// Production sentence left and the next Study day plans none.
		retired, err := s.store.ListRetiredStudyOccurrencesOfWord(s.ctx, s.owner.ID, word.StudyItem)
		require.NoError(t, err)
		assert.Contains(t, retired, material.Source())
		s.clock.Advance(24 * time.Hour)
		page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		assert.NotContains(t, page, `id="study-production-heading"`, "no Production card is served with no usable sentence")
		nextPlan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		_, ok := s.activeProductionPlanItem(nextPlan)
		assert.False(t, ok, "the next Study day plans no Production entry without a usable sentence")
	})

	t.Run("Undo makes a cross-role retired sentence usable again", func(t *testing.T) {
		t.Parallel()
		s := newProductionReportsHarness(t)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		context := s.seedUsedProductionReviewContext(word, true)
		s.page()
		s.useProductionMaterialSentence(word)
		material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, word.MaterialID)
		require.NoError(t, err)
		form := s.productionReportFormOnPage()
		require.Equal(t, "review-context", form.Get("context_kind"))
		require.Equal(t, context.ID, form.Get("context_id"))
		form.Set("kind", "unsuitable_context")
		require.Equal(t, http.StatusSeeOther, s.post("/study/reports", form).Code)
		report := s.unsuitableReports()[0]
		undo := s.post("/study/reports/"+report.ID+"/undo", url.Values{"language": {"de"}})
		require.Equal(t, http.StatusSeeOther, undo.Code)
		contexts, err := s.store.ListStudyReviewContexts(s.ctx, s.owner.ID, "de", word.ID)
		require.NoError(t, err)
		require.Len(t, contexts, 1)
		assert.False(t, contexts[0].Retired)
		retired, err := s.store.ListRetiredStudyOccurrencesOfWord(s.ctx, s.owner.ID, word.StudyItem)
		require.NoError(t, err)
		assert.Empty(t, retired, "Undo makes the material's sentence usable again")
		assert.Equal(t, material.Source(), context.Source())
	})
}

// TestStudyProductionReportCrossingStudyDayIsSaved shows a Production card at
// 04:59 Berlin and reports it at 05:00, for both report kinds, with the word in
// the new day's plan and not in it. The report is saved, the old plan is
// unchanged, the new plan holds no active entry for the word, and Undo works
// for an Unsuitable-context report.
func TestStudyProductionReportCrossingStudyDayIsSaved(t *testing.T) {
	t.Parallel()
	const (
		oldDay = "2026-11-26"
		newDay = "2026-11-27"
	)
	extraLemmas := []string{"buch", "maus", "tisch", "stuhl", "fenster"}

	for _, tc := range []struct {
		name string
		kind domain.StudyReportKind
	}{
		{name: "Wrong word", kind: domain.StudyReportWrongWord},
		{name: "Unsuitable context on the Study material", kind: domain.StudyReportUnsuitableContext},
	} {
		for _, inNewPlan := range []bool{true, false} {
			planState := "word in the new plan"
			if !inNewPlan {
				planState = "word not in the new plan"
			}
			t.Run(tc.name+", "+planState, func(t *testing.T) {
				t.Parallel()
				s := newProductionReportsHarness(t)
				word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
				// 04:59 Berlin on 27 November is still the 26 November Study day.
				s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
				page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
				require.Contains(t, page, `id="study-production-heading"`)
				form := productionReportFormFromPage(t, page)
				require.Equal(t, oldDay, form.Get("study_day"))
				if tc.kind == domain.StudyReportUnsuitableContext {
					form.Set("kind", "unsuitable_context")
					form.Set("note", "wrong sense")
				}
				if !inNewPlan {
					words := make([]testutil.CorpusWord, 0, len(extraLemmas))
					for _, lemma := range extraLemmas {
						words = append(words, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
					}
					s.seedBook("crossing-extra", words...)
					for _, lemma := range extraLemmas {
						extra := s.seedProductionWordFor(lemma, "the "+lemma, "Here stands the "+lemma+" in the sentence.")
						_, err := s.store.SetStudyProductionChoice(s.ctx, s.owner.ID, "de", extra.ID, domain.StudyProductionInclude, s.clock.Now())
						require.NoError(t, err)
					}
				}
				oldPlan := s.dayPlan("de", oldDay)
				require.GreaterOrEqual(t, len(planProductionItems(oldPlan)), 1, "the old plan holds the card's Production entry")

				s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
				response := s.post("/study/reports", form)
				require.Equal(t, http.StatusSeeOther, response.Code)

				reports, err := s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", tc.kind)
				require.NoError(t, err)
				require.Len(t, reports, 1, "the report is saved across the Study day change")
				report := reports[0]
				assert.Equal(t, tc.kind, report.Kind)
				assert.Equal(t, word.ID, report.ProgressID)
				assert.Equal(t, word.MaterialID, report.MaterialID)
				assert.Equal(t, oldPlan, s.dayPlan("de", oldDay), "the old plan is unchanged")

				reported := s.progressByID(word.ID)
				assert.Equal(t, word.Memory, reported.Memory, "the report grades nothing")
				if tc.kind == domain.StudyReportWrongWord {
					assert.True(t, reported.Held, "the reported card's wrong word is held")
				} else {
					assert.True(t, reported.Reintroducing, "the report replaces the reported material")
					assert.False(t, reported.Held)
				}

				newPlan := s.dayPlan("de", newDay)
				_, active := s.activeProductionPlanItem(newPlan)
				assert.False(t, active, "the word has no active Production entry in the new plan")
				if inNewPlan {
					entry, found := s.firstProductionPlanItem(newPlan)
					require.True(t, found, "the new plan held the word")
					assert.False(t, entry.Active())
					assert.True(t, entry.CompletedAt.IsZero(), "the report fakes no grade")
					wantReason := domain.StudyDayPlanRemovedHeld
					if tc.kind == domain.StudyReportUnsuitableContext {
						wantReason = domain.StudyDayPlanRemovedReintroduced
					}
					assert.Equal(t, wantReason, entry.RemovedReason)
				} else {
					for _, item := range planProductionItems(newPlan) {
						assert.NotEqual(t, word.StudyItem, item.Item, "the new plan does not hold the word")
					}
					assert.Len(t, planProductionItems(newPlan), len(extraLemmas), "five included words fill the new plan's first Production attempts")
				}

				if tc.kind == domain.StudyReportUnsuitableContext {
					assert.True(t, strings.HasPrefix(response.Header().Get("Location"), "/de/study?reported="), response.Header().Get("Location"))
					undo := s.post("/study/reports/"+report.ID+"/undo", url.Values{"language": {"de"}})
					require.Equal(t, http.StatusSeeOther, undo.Code)
					ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, report.ID)
					require.NoError(t, err)
					assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
					restored := s.progressByID(word.ID)
					assert.Equal(t, word.MaterialID, restored.MaterialID, "Undo restores the reported material")
					assert.False(t, restored.Reintroducing)
					assert.Equal(t, oldPlan, s.dayPlan("de", oldDay))
					afterUndo := s.dayPlan("de", newDay)
					_, activeAfter := s.activeProductionPlanItem(afterUndo)
					assert.False(t, activeAfter, "Undo does not restore a removed plan entry")
					if inNewPlan {
						entry, found := s.firstProductionPlanItem(afterUndo)
						require.True(t, found)
						assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, entry.RemovedReason)
					}
				}
			})
		}
	}

	t.Run("Unsuitable context on a used Review context leaves the recognition entry", func(t *testing.T) {
		t.Parallel()
		s := newProductionReportsHarness(t)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		context := s.seedUsedProductionReviewContext(word, false)
		getAs(t, s.h, "/de/study", s.cookies)
		s.useProductionMaterialSentence(word)
		newDayStart := time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)
		s.exec(`UPDATE study_progress SET due=$2, last_review=$3 WHERE owner_id=$1 AND id=$4`,
			s.owner.ID, newDayStart, time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), word.ID)

		// 04:59 Berlin on 27 November is still the 26 November Study day.
		s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
		form := s.productionReportFormOnPage()
		require.Equal(t, oldDay, form.Get("study_day"))
		require.Equal(t, "review-context", form.Get("context_kind"))
		require.Equal(t, context.ID, form.Get("context_id"))
		form.Set("kind", "unsuitable_context")
		oldPlan := s.dayPlan("de", oldDay)
		_, oldReview := planItemForLemmaKind(oldPlan, "haus", domain.StudyDayPlanReview)
		assert.False(t, oldReview, "the old plan has no recognition review entry")
		require.GreaterOrEqual(t, len(planProductionItems(oldPlan)), 1, "the old plan holds the card's Production entry")

		s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
		response := s.post("/study/reports", form)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.True(t, strings.HasPrefix(response.Header().Get("Location"), "/de/study?reported="), response.Header().Get("Location"))

		reports := s.unsuitableReports()
		require.Len(t, reports, 1)
		report := reports[0]
		assert.Equal(t, context.Source(), report.Source)
		assert.Equal(t, word.MaterialID, report.MaterialID)
		assert.Equal(t, oldPlan, s.dayPlan("de", oldDay), "the old plan is unchanged")
		reported := s.progressByID(word.ID)
		assert.False(t, reported.Held)
		assert.False(t, reported.Reintroducing, "a Review-context report leaves the material alone")
		assert.Equal(t, word.MaterialID, reported.MaterialID)
		contexts, err := s.store.ListStudyReviewContexts(s.ctx, s.owner.ID, "de", word.ID)
		require.NoError(t, err)
		require.Len(t, contexts, 1)
		assert.True(t, contexts[0].Retired, "the reported Review context is retired")

		newPlan := s.dayPlan("de", newDay)
		_, active := s.activeProductionPlanItem(newPlan)
		assert.False(t, active, "the new plan has no active Production entry for the word")
		var productionEntry domain.StudyDayPlanItem
		var productionFound bool
		for _, item := range planProductionItems(newPlan) {
			if item.Item.CanonicalLemma == "haus" {
				productionEntry, productionFound = item, true
			}
		}
		require.True(t, productionFound, "the new plan held the word's Production entry")
		assert.False(t, productionEntry.Active())
		assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, productionEntry.RemovedReason)
		reviewEntry, reviewFound := planItemForLemmaKind(newPlan, "haus", domain.StudyDayPlanReview)
		require.True(t, reviewFound, "the new plan holds the recognition review entry")
		assert.True(t, reviewEntry.Active(), "the recognition review entry stays active (ADR 0157 §12)")
		assert.Equal(t, 1, newPlan.Remaining(), "only the recognition review still counts")
	})
}

// TestStudyProductionReportRejectsACueWhoseContextOrStateChanged covers stale
// Production state and a tampered or mismatched cue over the real route.
func TestStudyProductionReportRejectsACueWhoseContextOrStateChanged(t *testing.T) {
	t.Parallel()
	s := newProductionReportsHarness(t)
	word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	getAs(t, s.h, "/de/study", s.cookies)
	form := s.productionReportFormOnPage()
	require.NotEmpty(t, form.Get("cue_token"))

	// A form whose fields disagree with its signed token is a bad request.
	mismatch := url.Values{}
	for key, values := range form {
		mismatch[key] = append([]string(nil), values...)
	}
	mismatch.Set("material", "00000000-0000-4000-8000-000000000001")
	assert.Equal(t, http.StatusBadRequest, s.post("/study/reports", mismatch).Code)
	tampered := url.Values{}
	for key, values := range form {
		tampered[key] = append([]string(nil), values...)
	}
	tampered.Set("cue_token", tamperedSignature(t, form.Get("cue_token")))
	assert.Equal(t, http.StatusBadRequest, s.post("/study/reports", tampered).Code)

	// A Production grade on the material changes the Production rep count while
	// the plan entry stays active, so the rendered form is stale.
	s.useProductionMaterialSentence(word)
	stale := s.post("/study/reports", form)
	require.Equal(t, http.StatusSeeOther, stale.Code)
	assert.Equal(t, "/de/study", stale.Header().Get("Location"))
	assert.Empty(t, s.openReports(), "a stale form writes no report")
}

// TestStudyProductionReportReviewContextLeavesRecognitionReviewActive proves
// an Unsuitable-context report of a used Review context on a Production card
// removes only the word's Production plan entry: the recognition review entry
// stays active and serveable, the material is unchanged and the word is not
// re-introduced (ADR 0157 §12).
func TestStudyProductionReportReviewContextLeavesRecognitionReviewActive(t *testing.T) {
	t.Parallel()
	s := newProductionReportsHarness(t)
	word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	context := s.seedUsedProductionReviewContext(word, false)
	s.useProductionMaterialSentence(word)
	now := s.clock.Now()
	_, err := s.store.Pool().Exec(s.ctx,
		`UPDATE study_progress SET due = $1, last_review = $2 WHERE owner_id = $3 AND id = $4`,
		now.Add(-time.Hour), now.Add(-48*time.Hour), s.owner.ID, word.ID)
	require.NoError(t, err)
	word = s.progressByID(word.ID)
	s.page()
	plan := s.dayPlan("de", domain.StudyDay(now))
	var reviewItem, productionItem domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Item.CanonicalLemma != "haus" {
			continue
		}
		if item.Kind == domain.StudyDayPlanReview {
			reviewItem = item
		}
		if item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction {
			productionItem = item
		}
	}
	require.NotEmpty(t, reviewItem.ID, "the plan holds the recognition review entry")
	require.NotEmpty(t, productionItem.ID, "the plan holds the Production entry")
	productionProgress, ok := s.productionProgress(word.ID)
	require.True(t, ok)

	cue, err := s.h.signStudyProductionReportCue(s.owner.ID, studyPageView{
		Language: "de", StudyDay: domain.StudyDay(now),
		Production: &studyProductionCardView{
			ProgressID: word.ID, StudyReps: word.Memory.Reps, Reps: productionProgress.Memory.Reps,
			MaterialID: word.MaterialID, ContextKind: string(domain.ReviewContextReview), ContextID: context.ID,
			PlanKind: string(productionItem.Kind),
		},
	}, domain.StudyProductionSentence{
		ContextKind: domain.ReviewContextReview, ReviewContextID: context.ID,
		BookID: context.BookID, CorpusID: context.CorpusID,
		SentenceOrdinal: context.SentenceOrdinal, TokenOrdinal: context.TokenOrdinal,
	})
	require.NoError(t, err)
	form := url.Values{
		"language": {"de"}, "source": {"production"}, "kind": {"unsuitable_context"}, "note": {""},
		"study_day": {domain.StudyDay(now)},
		"progress":  {word.ID}, "reps": {strconv.FormatInt(word.Memory.Reps, 10)},
		"production_reps": {strconv.FormatInt(productionProgress.Memory.Reps, 10)},
		"material":        {word.MaterialID}, "context_kind": {"review-context"}, "context_id": {context.ID},
		"plan_kind": {string(productionItem.Kind)}, "cue_token": {cue},
	}
	response := s.post("/study/reports", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.True(t, strings.HasPrefix(response.Header().Get("Location"), "/de/study?reported="), response.Header().Get("Location"))
	reports := s.unsuitableReports()
	require.Len(t, reports, 1)
	assert.Equal(t, context.Source(), reports[0].Source)
	assert.Equal(t, word.MaterialID, reports[0].MaterialID)

	storedPlan := s.dayPlan("de", domain.StudyDay(now))
	for _, item := range storedPlan.Items {
		if item.ID == productionItem.ID {
			assert.False(t, item.Active())
			assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, item.RemovedReason)
		}
		if item.ID == reviewItem.ID {
			assert.True(t, item.Active(), "the recognition review entry stays active")
		}
	}
	reported := s.progressByID(word.ID)
	assert.Equal(t, word.MaterialID, reported.MaterialID, "the material is unchanged")
	assert.False(t, reported.Reintroducing, "a Review-context report re-introduces nothing")
	assert.Equal(t, 1, storedPlan.Remaining(), "the active recognition review still counts in Today's plan")
}
