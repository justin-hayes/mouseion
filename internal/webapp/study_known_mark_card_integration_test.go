//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Marking a word known from its introduction card removes its never-graded
// progress and today's plan entry with reason marked_known, offers Undo on the
// next card, and Undo restores the introduction progress and its plan entry in
// place (ADR 0206 §4, §10).
func TestStudyMarkingAnIntroductionCardKnownOffersUndoAndRestoresItInPlace(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.page()
	now := s.clock.Now()
	planBefore := s.dayPlan("de", domain.StudyDay(now))
	require.Len(t, planBefore.Items, 2)
	card := s.currentCard()
	original := planItemForLemma(t, planBefore, card.CanonicalLemma)
	require.Equal(t, int64(0), card.Memory.Reps, "an introduction's progress is never graded")

	answer := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, answer, `id="study-mark-known"`)
	action, fields := renderedFormFor(t, answer, `id="study-mark-known"`)
	require.Equal(t, "/study/known-marks/card", action)
	assert.Equal(t, card.ID, fields.Get("progress"))
	assert.Equal(t, "0", fields.Get("reps"))
	assert.Equal(t, card.MaterialID, fields.Get("material"))
	assert.NotEmpty(t, fields.Get("plan_kind"), "the card form binds to its plan entry")

	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/study", location.Path)
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID, "the redirect names the Undo batch")

	removed := planItemForLemma(t, s.dayPlan("de", domain.StudyDay(now)), card.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason)
	assert.False(t, removed.RemovedAt.IsZero())
	assert.Equal(t, original.Position, removed.Position, "the removed entry keeps its position")
	assert.Equal(t, 1, s.dayPlan("de", domain.StudyDay(now)).Remaining())
	remainingProgress := s.progress()
	for _, progress := range remainingProgress {
		assert.NotEqual(t, card.StudyItem, progress.StudyItem, "the introduction's progress is removed")
	}
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
	assert.Equal(t, card.StudyItem, discards[0].StudyItem)
	assert.Equal(t, card.MaterialID, discards[0].MaterialID, "the removed progress's material is saved")
	assert.True(t, card.IntroducedAt.Equal(discards[0].IntroducedAt), "the introduced time is saved")
	s.requireOneMarkEvent()

	next := getAs(t, s.h, location.RequestURI(), s.cookies).Body.String()
	require.Contains(t, next, `id="study-known-mark"`)
	require.Contains(t, next, `action="/study/known-marks/batches/`+batchID+`/undo"`)
	require.Contains(t, next, `name="back" value="/de/study"`)
	headword := lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)
	require.Contains(t, next, "Marked <strong lang=\"de\">"+headword+"</strong> known.")
	undoAction, undoFields := renderedFormFor(t, next, `id="study-known-mark"`)
	assert.Equal(t, "/study/known-marks/batches/"+batchID+"/undo", undoAction)
	assert.Equal(t, "/de/study", undoFields.Get("back"))

	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/study", undoLocation.Path)
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
	today := getAs(t, s.h, undoLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, today.Code)
	assert.Contains(t, today.Body.String(), `<p id="study-notice" class="study-status" role="status">Undone.</p>`, "the redirected Today shows the Undo notice")

	restoredPlan := s.dayPlan("de", domain.StudyDay(now))
	restored := planItemForLemma(t, restoredPlan, card.CanonicalLemma)
	assert.True(t, restored.RemovedAt.IsZero(), "same-day Undo clears removed_at")
	assert.Empty(t, restored.RemovedReason)
	assert.True(t, restored.Active())
	assert.Equal(t, original.Position, restored.Position, "the entry is restored in its place")
	assert.Equal(t, 2, restoredPlan.Remaining())
	assert.Empty(t, s.discards(), "Undo deletes the Marked known row")

	var restoredProgress *domain.StudyProgress
	for _, progress := range s.progress() {
		if progress.StudyItem == card.StudyItem {
			restored := progress
			restoredProgress = &restored
		}
	}
	require.NotNil(t, restoredProgress, "Undo restores the removed introduction progress")
	assert.Equal(t, card.MaterialID, restoredProgress.MaterialID)
	assert.True(t, card.IntroducedAt.Equal(restoredProgress.IntroducedAt))
	assert.Equal(t, domain.StudyStateNew, restoredProgress.Memory.State)
	assert.Equal(t, int64(0), restoredProgress.Memory.Reps)
	assert.False(t, restoredProgress.Held)
	assert.Equal(t, card.CanonicalLemma, s.currentCard().CanonicalLemma, "Today serves the restored introduction again")
}

// A word marked known from its introduction card is never offered again
// without Undo: its progress stays removed and no later Study day's plan
// includes it (ADR 0206 §4).
func TestStudyMarkingAnIntroductionCardKnownNeverOffersItAgainWithoutUndo(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.page()
	card := s.currentCard()
	answer := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	action, fields := renderedFormFor(t, answer, `id="study-mark-known"`)
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	require.Len(t, s.discards(), 1)

	// The next Study day's plan does not include the held word.
	s.clock.Set(berlinTime(t, 26, 9))
	opened := getAs(t, s.h, "/de/study", s.cookies)
	assert.NotEqual(t, http.StatusInternalServerError, opened.Code)
	nextPlan, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	for _, item := range nextPlan.Items {
		assert.NotEqual(t, card.StudyItem, item.Item, "a Marked known word is never planned again")
	}
	for _, progress := range s.progress() {
		assert.NotEqual(t, card.StudyItem, progress.StudyItem, "the marked introduction keeps no progress")
	}
	if pageHasCard(opened.Body.String()) {
		assert.NotEqual(t, card.StudyItem, s.currentCard().StudyItem, "a Marked known word is never served again")
	}
}

// Marking a word known from its recognition review keeps its Study progress
// and holds it: it gets no reviews or grades, writes no review log, removes
// today's plan entry with marked_known and offers Undo on the next Today
// (ADR 0206 §5, §10).
func TestStudyMarkingARecognitionReviewKnownKeepsProgressAndHoldsIt(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	s.makeRecognitionCardDue(word.ID)
	before := s.progressByID(word.ID)
	require.False(t, before.Held)

	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, back, `id="study-mark-known"`)
	action, fields := renderedFormFor(t, back, `id="study-mark-known"`)
	require.Equal(t, "/study/known-marks/card", action)
	assert.Equal(t, word.ID, fields.Get("progress"))
	assert.Equal(t, "6", fields.Get("reps"), "the form carries the Study rep count")
	assert.Equal(t, word.MaterialID, fields.Get("material"))
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/study", location.Path)
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID)

	after := s.progressByID(word.ID)
	assert.True(t, after.Held, "the marked review word is held")
	assert.Equal(t, before.MaterialID, after.MaterialID, "the material is kept")
	assert.Equal(t, before.LearnedMeaning, after.LearnedMeaning, "the Learned meaning is kept")
	assert.Equal(t, before.Memory.Reps, after.Memory.Reps, "the Study progress is kept")
	assert.True(t, before.Memory.Due.Equal(after.Memory.Due), "the due date is kept")
	assert.Empty(t, s.reviewLog(word.ID), "a mark is never a grade")
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	removed := planItemForLemma(t, plan, "haus")
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason)
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
	assert.Equal(t, word.StudyItem, discards[0].StudyItem)

	offer := getAs(t, s.h, location.RequestURI(), s.cookies).Body.String()
	require.Contains(t, offer, `id="study-known-mark"`)
	headword := lemmadisplay.Format("de", word.CanonicalLemma, word.UPOS)
	require.Contains(t, offer, "Marked <strong lang=\"de\">"+headword+"</strong> known.")
	require.Contains(t, offer, `action="/study/known-marks/batches/`+batchID+`/undo"`)
}

// A Mark as known posted from a recognition card whose sentence was refreshed
// while it was on screen is saved, offered Undo on the next card, and Undo
// restores the recognition plan entry in place (ADR 0193 §B3).
func TestStudyKnownMarkAfterARefreshIsSaved(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.clock.Set(berlinTime(t, 25, 22))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9))
	page := s.page()
	word := s.progressByLemma("haus")
	require.Equal(t, word.ID, pageProgressID(t, page))

	answer := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, answer, `id="study-mark-known"`)
	action, fields := renderedFormFor(t, answer, `id="study-mark-known"`)
	require.Equal(t, "/study/known-marks/card", action)
	shownMaterial := fields.Get("material")
	require.NotEmpty(t, shownMaterial)
	original := s.material(shownMaterial)

	// An Analysis update changes the word's sentence while its card is on
	// screen; preparation refreshes the word's material.
	s.provider.answerGloss(wholeSentence, "a dwelling (gloss)")
	newRun := s.republish(bookID)
	s.changeSentenceText(newRun, original.Sentence, wholeSentence)
	s.prepareKeepingPlan()
	s.page()
	refreshed := s.word("haus")
	require.NotEqual(t, shownMaterial, refreshed.MaterialID, "the word moved onto refreshed material")
	require.Equal(t, wholeSentence, s.material(refreshed.MaterialID).Sentence)

	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/study", location.Path)
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID, "the shown card's mark is saved with an Undo batch")

	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
	assert.Equal(t, word.StudyItem, discards[0].StudyItem)
	held := s.word("haus")
	assert.True(t, held.Held, "the marked word is held")
	assert.Equal(t, refreshed.MaterialID, held.MaterialID, "the mark keeps the refreshed material")

	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	removed := planItemForLemma(t, plan, "haus")
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason)
	assert.False(t, removed.RemovedAt.IsZero())

	next := getAs(t, s.h, location.RequestURI(), s.cookies).Body.String()
	require.Contains(t, next, `id="study-known-mark"`)
	undoAction, undoFields := renderedFormFor(t, next, `id="study-known-mark"`)
	assert.Equal(t, "/study/known-marks/batches/"+batchID+"/undo", undoAction)
	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/study", undoLocation.Path)
	assert.Empty(t, s.discards(), "Undo deletes the Marked known row")
	restored := s.word("haus")
	assert.False(t, restored.Held, "Undo lifts the hold")
	restoredPlan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	entry := planItemForLemma(t, restoredPlan, "haus")
	assert.True(t, entry.Active(), "Undo restores the recognition plan entry")
	assert.True(t, entry.RemovedAt.IsZero())
	assert.Empty(t, entry.RemovedReason)
}

// A Mark as known from a recognition card shown before 05:00 is saved when
// posted after 05:00, whether the new day's plan holds the word or not. It
// removes the word's active recognition entry from the new day's plan and
// leaves the old plan unchanged, and Undo works on the new Study day (ADR 0193
// §B1, §B2, §B4).
func TestStudyKnownMarkCrossingStudyDayIsSaved(t *testing.T) {
	t.Parallel()

	t.Run("a word in the new day's plan", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		s.take()
		s.setReviewDue("haus", time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
		s.setReviewDue("buch", time.Date(2026, 11, 26, 11, 0, 0, 0, time.UTC), time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC))
		// 04:59 Berlin on 27 November is still the 26 November Study day.
		s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
		page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, page, `id="study-mark-known"`)
		action, fields := renderedFormFor(t, page, `id="study-mark-known"`)
		assert.Equal(t, "/study/known-marks/card", action)
		assert.Equal(t, "2026-11-26", fields.Get("study_day"))
		word := s.progressByLemma("haus")
		assert.Equal(t, word.ID, fields.Get("progress"))
		oldPlan := s.dayPlan("de", "2026-11-26")
		require.Len(t, oldPlan.Items, 2)

		s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
		discards := s.discards()
		require.Len(t, discards, 1)
		assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
		assert.Equal(t, word.StudyItem, discards[0].StudyItem)
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "/de/study", location.Path)
		batchID := location.Query().Get("known_batch")
		require.NotEmpty(t, batchID, "the redirect names the new day's Undo batch")
		assert.True(t, s.progressByID(word.ID).Held, "the marked word is held")
		assert.Equal(t, oldPlan, s.dayPlan("de", "2026-11-26"), "the old plan is unchanged")

		newPlan := s.dayPlan("de", "2026-11-27")
		newEntry := planItemForLemma(t, newPlan, "haus")
		assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, newEntry.RemovedReason)
		assert.False(t, newEntry.Active(), "the word has no active recognition entry in the new plan")

		undo := s.post("/study/known-marks/batches/"+batchID+"/undo", url.Values{"language": {"de"}, "back": {"/de/study"}})
		require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
		undoLocation, err := url.Parse(undo.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "/de/study", undoLocation.Path)
		assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
		assert.Empty(t, s.discards(), "Undo deletes the Marked known row")
		assert.False(t, s.progressByID(word.ID).Held, "Undo lifts the hold")
		restored := planItemForLemma(t, s.dayPlan("de", "2026-11-27"), "haus")
		assert.True(t, restored.Active(), "same-day Undo restores the new plan's entry")
		assert.True(t, restored.RemovedAt.IsZero())
		assert.Empty(t, restored.RemovedReason)
	})

	t.Run("a word not in the new day's plan", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		// 04:59 Berlin on 27 November is still the 26 November Study day.
		s.clock.Set(time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC))
		page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, page, `id="study-mark-known"`)
		action, fields := renderedFormFor(t, page, `id="study-mark-known"`)
		assert.Equal(t, "/study/known-marks/card", action)
		assert.Equal(t, "2026-11-26", fields.Get("study_day"))
		card := s.progressByID(pageProgressID(t, page))
		require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 0, s.clock.Now()))
		oldPlan := s.dayPlan("de", "2026-11-26")

		s.clock.Set(time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
		discards := s.discards()
		require.Len(t, discards, 1)
		assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
		assert.Equal(t, card.StudyItem, discards[0].StudyItem)
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "/de/study", location.Path)
		batchID := location.Query().Get("known_batch")
		require.NotEmpty(t, batchID, "the redirect names the new day's Undo batch")
		assert.Equal(t, oldPlan, s.dayPlan("de", "2026-11-26"), "the old plan is unchanged")
		assert.Empty(t, s.progress(), "the introduction's never-graded progress is removed")
		for _, item := range s.dayPlan("de", "2026-11-27").Items {
			if item.Item == card.StudyItem {
				assert.False(t, item.Active(), "the word has no active recognition entry in the new plan")
			}
		}

		undo := s.post("/study/known-marks/batches/"+batchID+"/undo", url.Values{"language": {"de"}, "back": {"/de/study"}})
		require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
		undoLocation, err := url.Parse(undo.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "/de/study", undoLocation.Path)
		assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
		assert.Empty(t, s.discards(), "Undo deletes the Marked known row")
		restored := s.progressByLemma(card.CanonicalLemma)
		assert.Equal(t, card.StudyItem, restored.StudyItem, "Undo restores the introduction progress")
		assert.Equal(t, card.MaterialID, restored.MaterialID)
		assert.False(t, restored.Held)
		assert.Equal(t, oldPlan, s.dayPlan("de", "2026-11-26"), "Undo on the new day leaves the old plan as it stood")
	})
}

// A Production review card offers no Mark as known action, and a stale form
// from an old Production card redirects to Today without writing a mark, mark
// event or plan change or offering Undo (ADR 0207 §1).
func TestStudyProductionReviewOffersNoMarkAsKnownAndIgnoresStaleForm(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	s.seedDueProductionReview(word, s.clock.Now().Add(-time.Hour))
	before := s.progressByID(word.ID)
	productionBefore, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	logsBefore := s.productionLog(word.ID)
	require.NotEmpty(t, logsBefore)

	shown := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, shown, `id="study-production-heading"`, "Today shows the Production card")
	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, back, `id="study-production-heading"`)
	assert.NotContains(t, back, `id="study-mark-known"`)
	assert.NotContains(t, back, `action="/study/known-marks/card"`)
	planBefore := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	entry, ok := planItemForLemmaKind(planBefore, "haus", domain.StudyDayPlanProductionReview)
	require.True(t, ok, "the Production review is planned")
	require.False(t, entry.ShownAt.IsZero(), "the served Production card is shown")

	form := url.Values{
		"language": {"de"}, "progress": {word.ID},
		"reps":            {strconv.FormatInt(word.Memory.Reps, 10)},
		"material":        {word.MaterialID},
		"production_reps": {"1"},
		"plan_kind":       {string(entry.Kind)},
		"source":          {"production"},
	}
	response := s.post("/study/known-marks/card", form)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/study", location.Path)
	assert.Empty(t, location.Query().Get("known_batch"), "no Undo offer")

	after := s.progressByID(word.ID)
	assert.False(t, after.Held, "the stale form does not hold the word")
	assert.Equal(t, before.Memory.Reps, after.Memory.Reps)
	assert.True(t, before.Memory.Due.Equal(after.Memory.Due))
	assert.Empty(t, s.discards(), "no mark row is written")
	assert.Empty(t, s.reviewLog(word.ID), "a mark is never a grade")
	var events int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_known_mark_event WHERE owner_id=$1`, s.owner.ID).Scan(&events))
	assert.Zero(t, events, "no mark event is written")
	productionAfter, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	assert.Equal(t, productionBefore, productionAfter)
	assert.Equal(t, logsBefore, s.productionLog(word.ID))

	planAfter := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	entryAfter := planItemByID(planAfter, entry.ID)
	require.NotNil(t, entryAfter)
	assert.True(t, entryAfter.Active(), "the Production plan entry stays active")
	assert.Empty(t, entryAfter.RemovedReason)
}
