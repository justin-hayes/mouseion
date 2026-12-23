//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// planEntriesForLemma lists every planned entry (active or tombstoned) of a
// lemma, so a test can check a mark neither removed nor duplicated one.
func planEntriesForLemma(plan domain.StudyDayPlan, lemma string) []domain.StudyDayPlanItem {
	var entries []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Item.CanonicalLemma == lemma {
			entries = append(entries, item)
		}
	}
	return entries
}

func planHasReviewEntryForLemma(plan domain.StudyDayPlan, lemma string) bool {
	_, ok := planItemForLemmaKind(plan, lemma, domain.StudyDayPlanReview)
	return ok
}

// markProductionSnapshot is the Production and Study state a mark must leave
// untouched.
type markProductionSnapshot struct {
	production      domain.ProductionProgress
	hasProduction   bool
	productionLogs  []domain.StudyProductionReviewLog
	studyMemory     domain.StudyMemory
	studyReviewLogs []domain.StudyReviewLog
}

func snapshotMarkProduction(t *testing.T, s *studyHarness, word domain.StudyProgress) markProductionSnapshot {
	t.Helper()
	production, hasProduction := s.productionProgress(word.ID)
	return markProductionSnapshot{
		production: production, hasProduction: hasProduction,
		productionLogs: s.productionLog(word.ID),
		studyMemory:    word.Memory, studyReviewLogs: s.reviewLog(word.ID),
	}
}

func (snap markProductionSnapshot) requireProductionStateUnchanged(t *testing.T, s *studyHarness, word domain.StudyProgress) {
	t.Helper()
	production, hasProduction := s.productionProgress(word.ID)
	assert.Equal(t, snap.hasProduction, hasProduction, "Production progress presence")
	assert.Equal(t, snap.production, production, "Production progress")
	assert.Equal(t, snap.productionLogs, s.productionLog(word.ID), "Production review log")
}

func (snap markProductionSnapshot) requireProductionUnchanged(t *testing.T, s *studyHarness, word domain.StudyProgress) {
	t.Helper()
	snap.requireProductionStateUnchanged(t, s, word)
	assert.Equal(t, snap.studyMemory, s.progressByID(word.ID).Memory, "Study progress memory")
	assert.Equal(t, snap.studyReviewLogs, s.reviewLog(word.ID), "Study review log")
}

// seedShownProductionUnderMark seeds a Mature word with a recognition review
// and a due Production review in today's plan, serving its Production card
// before any mark and returning the word, both entries and the Production
// grade form the shown card rendered. A second word's earlier review is graded
// first so the Production card is served while the word's own recognition entry
// is still active.
func (s *studyHarness) seedShownProductionUnderMark() (domain.StudyProgress, domain.StudyDayPlanItem, domain.StudyDayPlanItem, url.Values) {
	s.t.Helper()
	now := s.clock.Now()
	word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
	other := s.seedProductionWordFor("buch", "a book", "Here stands the book in the sentence.")
	s.makeRecognitionCardDue(word.ID)
	s.makeRecognitionCardDue(other.ID)
	s.exec(`UPDATE study_progress SET due=$2 WHERE owner_id=$1 AND id=$3`, s.owner.ID, now.Add(-30*time.Minute), word.ID)
	s.exec(`UPDATE study_progress SET due=$2 WHERE owner_id=$1 AND id=$3`, s.owner.ID, now.Add(-2*time.Hour), other.ID)
	s.seedDueProductionReview(word, now.Add(-time.Hour))

	first := getAs(s.t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(s.t, first, `id="study-card-heading"`)
	require.Equal(s.t, other.ID, pageProgressID(s.t, first), "the other word's earlier review is served first")
	require.Equal(s.t, http.StatusSeeOther, s.gradePlanCard(first).Code)

	shown := getAs(s.t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(s.t, shown, `id="study-production-heading"`)
	require.Equal(s.t, word.ID, pageProgressID(s.t, shown), "the Production card is served while the recognition entry is active")
	gradeForm := productionGradeForm(s.t, shown, "got-it")
	plan := s.dayPlan("de", domain.StudyDay(now))
	reviewEntry := homeReviewEntry(s.t, plan, "haus")
	productionEntry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
	require.True(s.t, ok, "the word's Production review is planned")
	require.False(s.t, productionEntry.ShownAt.IsZero(), "the Production entry is shown before the mark")
	return s.progressByID(word.ID), productionEntry, reviewEntry, gradeForm
}

// verifyMarkPreservesProductionAndGrades asserts the common outcome of a mark
// over a word with active recognition and Production entries: the recognition
// entry leaves with marked_known, the Production entry stays active at its
// shown state, a same-day recompute neither removes nor duplicates it, Today
// grades the Production card writing only Production state, and that grade
// closes the mark's Undo window. gradeForm is the form a card rendered before
// the mark; when nil (a mark from a recognition card, where no Production card
// was shown before the mark), the form Today renders afterwards is submitted.
func (s *studyHarness) verifyMarkPreservesProductionAndGrades(t *testing.T, word domain.StudyProgress, productionEntry, reviewEntry domain.StudyDayPlanItem, batchID string, markAt time.Time, snap markProductionSnapshot, gradeForm url.Values) {
	t.Helper()
	studyDay := domain.StudyDay(markAt)
	plan := s.dayPlan("de", studyDay)
	removed := planItemByID(plan, reviewEntry.ID)
	require.NotNil(t, removed)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason)
	assert.True(t, markAt.Equal(removed.RemovedAt))
	assert.Equal(t, reviewEntry.Position, removed.Position, "the removed recognition entry keeps its position")
	kept := planItemByID(plan, productionEntry.ID)
	require.NotNil(t, kept)
	assert.True(t, kept.Active(), "the Production entry stays active")
	assert.True(t, productionEntry.ShownAt.Equal(kept.ShownAt), "its shown state is preserved")
	assert.Equal(t, productionEntry.Position, kept.Position)
	assert.Len(t, planEntriesForLemma(plan, word.CanonicalLemma), 2, "the mark creates no duplicate entry")

	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
	assert.Equal(t, word.StudyItem, discards[0].StudyItem)
	assert.True(t, s.progressByID(word.ID).Held, "the marked word is held")
	snap.requireProductionUnchanged(t, s, word)

	// Recompute the same day: the mark leaves the active Production entry and
	// creates no duplicate.
	require.NoError(t, s.store.SetStudyStatusAndReplan(s.ctx, s.owner.ID, "de", domain.StudyStatusMaintaining, markAt.Add(time.Minute)))
	recomputed := s.dayPlan("de", studyDay)
	recomputedProduction := planItemByID(recomputed, productionEntry.ID)
	require.NotNil(t, recomputedProduction)
	assert.True(t, recomputedProduction.Active(), "a same-day recompute keeps the Production entry active")
	assert.True(t, productionEntry.ShownAt.Equal(recomputedProduction.ShownAt), "and keeps its shown state")
	assert.Len(t, planEntriesForLemma(recomputed, word.CanonicalLemma), 2, "a same-day recompute creates no duplicate entry")
	recomputedReview := planItemByID(recomputed, reviewEntry.ID)
	require.NotNil(t, recomputedReview)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, recomputedReview.RemovedReason)

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`, "Today still serves the Production card")
	require.Equal(t, word.ID, pageProgressID(t, page))
	if gradeForm == nil {
		gradeForm = productionGradeForm(t, page, "got-it")
	}
	response := s.post("/study/production/grades", gradeForm)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())

	productionAfter, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	assert.Greater(t, productionAfter.Memory.Reps, snap.production.Memory.Reps, "the Production grade writes Production progress")
	assert.Len(t, s.productionLog(word.ID), len(snap.productionLogs)+1, "and one Production history row")
	assert.Equal(t, snap.studyMemory, s.progressByID(word.ID).Memory, "the Production grade writes no Study progress")
	assert.Equal(t, snap.studyReviewLogs, s.reviewLog(word.ID), "the Production grade writes no Study review log")
	finalPlan := s.dayPlan("de", studyDay)
	completed := planItemByID(finalPlan, productionEntry.ID)
	require.NotNil(t, completed)
	assert.False(t, completed.CompletedAt.IsZero(), "the Production plan entry completes")

	_, undoable, err := s.store.StudyKnownMarkBatchUndoable(s.ctx, s.owner.ID, batchID)
	require.NoError(t, err)
	assert.False(t, undoable, "a subsequent Production grade closes the mark's Undo window")
	undo := s.post("/study/known-marks/batches/"+batchID+"/undo", url.Values{"language": {"de"}, "back": {"/de/study"}})
	assert.Equal(t, http.StatusConflict, undo.Code, "the mark can no longer be undone")
	assert.Len(t, s.discards(), 1, "the mark stands")
}

// TestStudyMarkKnownPreservesTodaysProduction covers a single Book mark, a
// bulk Book mark and a recognition-review mark for a word with active
// recognition and Production entries: only recognition leaves, the Production
// entry keeps its identity and shown state, Today grades it writing only
// Production state and history, that grade closes the mark's Undo window, and
// a same-day recompute neither removes nor duplicates it (ADR 0207 §§1–2).
func TestStudyMarkKnownPreservesTodaysProduction(t *testing.T) {
	t.Parallel()

	t.Run("a single Book mark preserves and grades today's shown Production card", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		word, productionEntry, reviewEntry, gradeForm := s.seedShownProductionUnderMark()
		bookID := firstBookID(t, s)
		snap := snapshotMarkProduction(t, s, word)
		markAt := s.clock.Now()

		location := s.markKnownFromBook(bookID, word.StudyItem)
		batchID := location.Query().Get("known_batch")
		require.NotEmpty(t, batchID)
		assert.Equal(t, "/de/corpus/vocabulary", location.Path)
		assert.Equal(t, []string{bookID}, location.Query()["book"])
		s.verifyMarkPreservesProductionAndGrades(t, word, productionEntry, reviewEntry, batchID, markAt, snap, gradeForm)
	})

	t.Run("a bulk Book mark preserves and grades today's shown Production card", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		word, productionEntry, reviewEntry, gradeForm := s.seedShownProductionUnderMark()
		bookID := firstBookID(t, s)
		snap := snapshotMarkProduction(t, s, word)
		markAt := s.clock.Now()

		response := s.post("/study/known-marks", s.bookBulkKnownMarkForm(bookID, []domain.StudyItem{word.StudyItem}))
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		batchID := location.Query().Get("known_batch")
		require.NotEmpty(t, batchID)
		s.verifyMarkPreservesProductionAndGrades(t, word, productionEntry, reviewEntry, batchID, markAt, snap, gradeForm)
	})

	t.Run("a recognition-review mark preserves the Production entry and Today then grades it", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		now := s.clock.Now()
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		s.makeRecognitionCardDue(word.ID)
		s.seedDueProductionReview(word, now.Add(-time.Hour))
		word = s.progressByID(word.ID)

		front := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		require.Contains(t, front, `id="study-card-heading"`, "the recognition review is served first")
		require.Equal(t, word.ID, pageProgressID(t, front))
		plan := s.dayPlan("de", domain.StudyDay(now))
		reviewEntry := homeReviewEntry(t, plan, "haus")
		productionEntry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
		require.True(t, ok)
		snap := snapshotMarkProduction(t, s, word)

		answer := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		action, fields := renderedFormFor(t, answer, `id="study-mark-known"`)
		require.Equal(t, "/study/known-marks/card", action)
		markAt := s.clock.Now()
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		batchID := location.Query().Get("known_batch")
		require.NotEmpty(t, batchID)
		// The recognition card, not the Production card, was open before this
		// mark; Today serves the Production card afterwards.
		s.verifyMarkPreservesProductionAndGrades(t, word, productionEntry, reviewEntry, batchID, markAt, snap, nil)
	})
}

// TestStudyMarkedKnownProductionOnNextStudyDay covers the next day's plan for
// a Marked known word: an eligible Mature word gets its due Production review
// or first attempt, its recognition review is omitted, and every other
// Production prerequisite still withholds the card (ADR 0207 §§1–2). The
// withholding cases are checked at this Study web seam because spec #4335's
// Testing Decisions and ticket #4339 acceptance require them here; the pure
// eligibility rules are covered at the domain seam in study_production_test.go.
func TestStudyMarkedKnownProductionOnNextStudyDay(t *testing.T) {
	t.Parallel()

	t.Run("a due Production review is planned and served, and recognition is omitted", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		now := s.clock.Now()
		tomorrow := domain.NextStudyDayStart(now)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		s.exec(`UPDATE study_progress SET due=$2, last_review=$3 WHERE owner_id=$1 AND id=$4`,
			s.owner.ID, tomorrow.Add(time.Hour), now.Add(-48*time.Hour), word.ID)
		s.seedDueProductionReview(word, tomorrow.Add(time.Hour))
		bookID := firstBookID(t, s)
		s.markKnownFromBook(bookID, word.StudyItem)

		s.clock.Set(tomorrow.Add(2 * time.Hour))
		page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		entry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
		require.True(t, ok, "the due Production review is planned next day")
		assert.True(t, entry.Active())
		assert.False(t, planHasReviewEntryForLemma(plan, word.CanonicalLemma), "the recognition review is omitted")
		require.Contains(t, page, `id="study-production-heading"`)
		require.Equal(t, word.ID, pageProgressID(t, page))
		require.Contains(t, page, "Haus")
	})

	t.Run("a Mature word gets its first Production attempt, and recognition is omitted", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		now := s.clock.Now()
		tomorrow := domain.NextStudyDayStart(now)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		s.exec(`UPDATE study_progress SET due=$2, last_review=$3 WHERE owner_id=$1 AND id=$4`,
			s.owner.ID, tomorrow.Add(time.Hour), now.Add(-48*time.Hour), word.ID)
		bookID := firstBookID(t, s)
		s.markKnownFromBook(bookID, word.StudyItem)

		s.clock.Set(tomorrow.Add(2 * time.Hour))
		page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		entry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanFirstProduction)
		require.True(t, ok, "the Mature marked word gets its first Production attempt")
		assert.True(t, entry.Active())
		assert.False(t, planHasReviewEntryForLemma(plan, word.CanonicalLemma), "the recognition review is omitted")
		require.Contains(t, page, `id="study-production-heading"`)
		require.Equal(t, word.ID, pageProgressID(t, page))
	})

	t.Run("a word marked before maturity gets no Production card", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		now := s.clock.Now()
		tomorrow := domain.NextStudyDayStart(now)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		s.exec(`UPDATE study_progress SET scheduled_days=1, due=$2, last_review=$3 WHERE owner_id=$1 AND id=$4`,
			s.owner.ID, tomorrow.Add(time.Hour), now.Add(-48*time.Hour), word.ID)
		_, err := s.store.SetStudyProductionChoice(s.ctx, s.owner.ID, "de", word.ID, domain.StudyProductionInclude, now)
		require.NoError(t, err)
		bookID := firstBookID(t, s)
		s.markKnownFromBook(bookID, word.StudyItem)

		s.clock.Set(tomorrow.Add(2 * time.Hour))
		require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, getAs(t, s.h, "/de/study", s.cookies).Code)
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		assert.Empty(t, planProductionItems(plan), "an immature marked word gets no Production entry")
		assert.False(t, planHasReviewEntryForLemma(plan, word.CanonicalLemma), "nor a recognition review")
	})

	t.Run("an open Wrong-word report layered over a mark blocks Production", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		now := s.clock.Now()
		tomorrow := domain.NextStudyDayStart(now)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		s.exec(`UPDATE study_progress SET due=$2, last_review=$3 WHERE owner_id=$1 AND id=$4`,
			s.owner.ID, tomorrow.Add(time.Hour), now.Add(-48*time.Hour), word.ID)
		bookID := firstBookID(t, s)
		s.markKnownFromBook(bookID, word.StudyItem)
		_, err := s.store.CreateStudyReport(s.ctx, s.owner.ID, domain.StudyReportRecord{
			ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps,
			Kind: domain.StudyReportWrongWord, Note: "wrong word", CreatedAt: now.Add(time.Minute),
		})
		require.NoError(t, err)

		s.clock.Set(tomorrow.Add(2 * time.Hour))
		require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, getAs(t, s.h, "/de/study", s.cookies).Code)
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		assert.Empty(t, planProductionItems(plan), "the open Wrong-word report still blocks Production")
		assert.False(t, planHasReviewEntryForLemma(plan, word.CanonicalLemma))
	})

	t.Run("a word with no usable Production sentence gets no Production card", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		now := s.clock.Now()
		tomorrow := domain.NextStudyDayStart(now)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		s.exec(`UPDATE study_material SET sentence_ordinal=9999, token_ordinal=9999 WHERE owner_id=$1 AND id=$2`, s.owner.ID, word.MaterialID)
		_, err := s.store.SetStudyProductionChoice(s.ctx, s.owner.ID, "de", word.ID, domain.StudyProductionInclude, now)
		require.NoError(t, err)
		bookID := firstBookID(t, s)
		s.markKnownFromBook(bookID, word.StudyItem)

		s.clock.Set(tomorrow.Add(2 * time.Hour))
		require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, getAs(t, s.h, "/de/study", s.cookies).Code)
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		assert.Empty(t, planProductionItems(plan), "without a usable sentence Production skips the card")
		assert.False(t, planHasReviewEntryForLemma(plan, word.CanonicalLemma))
	})
}

// TestStudyMarkKnownUndoLeavesProductionAlone verifies Mark Undo and Unmark
// Undo affect only their recognition entries and recognition due shift while
// keeping Production progress, history and active plan entries intact (ADR
// 0207 §3).
func TestStudyMarkKnownUndoLeavesProductionAlone(t *testing.T) {
	t.Parallel()

	t.Run("Undo of a mark restores only its recognition entry", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		word, productionEntry, reviewEntry, _ := s.seedShownProductionUnderMark()
		bookID := firstBookID(t, s)
		snap := snapshotMarkProduction(t, s, word)
		markAt := s.clock.Now()
		location := s.markKnownFromBook(bookID, word.StudyItem)
		batchID := location.Query().Get("known_batch")
		require.NotEmpty(t, batchID)

		afterMark := s.dayPlan("de", domain.StudyDay(markAt))
		require.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, planItemByID(afterMark, reviewEntry.ID).RemovedReason)
		require.True(t, planItemByID(afterMark, productionEntry.ID).Active())

		undo := s.post("/study/known-marks/batches/"+batchID+"/undo", url.Values{"language": {"de"}, "back": {"/de/study"}})
		require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
		restored := s.dayPlan("de", domain.StudyDay(markAt))
		restoredReview := planItemByID(restored, reviewEntry.ID)
		require.NotNil(t, restoredReview)
		assert.True(t, restoredReview.Active(), "Undo restores the recognition entry")
		assert.Equal(t, reviewEntry.Position, restoredReview.Position)
		kept := planItemByID(restored, productionEntry.ID)
		require.NotNil(t, kept)
		assert.True(t, kept.Active(), "Undo leaves the Production entry active")
		assert.True(t, productionEntry.ShownAt.Equal(kept.ShownAt), "with its shown state")
		assert.Equal(t, productionEntry.Position, kept.Position)
		snap.requireProductionUnchanged(t, s, word)
	})

	t.Run("Undo of an unmark restores the due shift and leaves Production alone", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		now := s.clock.Now()
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		s.makeRecognitionCardDue(word.ID)
		s.seedDueProductionReview(word, now.Add(-time.Hour))
		word = s.progressByID(word.ID)
		bookID := firstBookID(t, s)
		snap := snapshotMarkProduction(t, s, word)
		plan := func() domain.StudyDayPlan {
			require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, getAs(t, s.h, "/de/study", s.cookies).Code)
			return s.dayPlan("de", domain.StudyDay(now))
		}()
		productionEntry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
		require.True(t, ok)

		s.markKnownFromBook(bookID, word.StudyItem)
		s.clock.Advance(30 * time.Minute)
		action, fields := s.bookKnownMarkForm(bookID, word.StudyItem, "/study/known-marks/unmark")
		unmark := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, unmark.Code, unmark.Body.String())
		location, err := url.Parse(unmark.Header().Get("Location"))
		require.NoError(t, err)
		batchID := location.Query().Get("known_batch")
		require.NotEmpty(t, batchID)
		shifted := s.progressByID(word.ID)
		assert.True(t, word.Memory.Due.Add(30*time.Minute).Equal(shifted.Memory.Due), "Unmark shifts only the recognition due date")
		snap.requireProductionStateUnchanged(t, s, word)

		page := getAs(t, s.h, location.RequestURI(), s.cookies).Body.String()
		undoAction, undoFields := renderedFormFor(t, page, `id="vocabulary-known-mark-undo"`)
		undo := s.post(undoAction, undoFields)
		require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())

		restored := s.progressByID(word.ID)
		assert.True(t, word.Memory.Due.Equal(restored.Memory.Due), "Undo of Unmark reverses the recognition due shift")
		discards := s.discards()
		require.Len(t, discards, 1)
		assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
		keptPlan := s.dayPlan("de", domain.StudyDay(now))
		kept := planItemByID(keptPlan, productionEntry.ID)
		require.NotNil(t, kept)
		assert.True(t, kept.Active(), "Undo of Unmark leaves the Production entry active")
		assert.Equal(t, productionEntry.Position, kept.Position)
		snap.requireProductionUnchanged(t, s, word)
	})
}

// TestStudyMarkedKnownProductionDiscardTransitions covers Discard and Report
// on a Marked known word's Production card and marking a Discarded word known
// from Book detail: Discard replaces the mark and stops both tracks, its
// same-day Undo restores the mark and the Production entry it removed, a
// report is accepted on the marked Production card and blocks Production, and
// a word marked from a Discarded state keeps today's removed Production entry
// out of Today while qualifying for a Production card next day (ADR 0207 §3).
func TestStudyMarkedKnownProductionDiscardTransitions(t *testing.T) {
	t.Parallel()

	t.Run("Discard from the marked Production card replaces the mark and its Undo restores the Production entry", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		now := s.clock.Now()
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		s.seedDueProductionReview(word, now.Add(-time.Hour))
		bookID := firstBookID(t, s)
		markLocation := s.markKnownFromBook(bookID, word.StudyItem)
		batchID := markLocation.Query().Get("known_batch")
		require.NotEmpty(t, batchID)
		markRows := s.discards()
		require.Len(t, markRows, 1)
		markRow := markRows[0]
		markAt := markRow.DiscardedAt
		snap := snapshotMarkProduction(t, s, word)

		s.clock.Advance(10 * time.Minute)
		discardAt := s.clock.Now()
		plan := func() domain.StudyDayPlan {
			require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, getAs(t, s.h, "/de/study", s.cookies).Code)
			return s.dayPlan("de", domain.StudyDay(now))
		}()
		productionEntry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
		require.True(t, ok)

		page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, page, `id="study-production-heading"`, "the marked word's Production card is served")
		require.Contains(t, page, `id="study-discard"`, "Discard is offered on a recognition-only held Production card")
		require.Contains(t, page, `id="study-report"`, "Report is offered on a recognition-only held Production card")
		assert.NotContains(t, page, `id="study-mark-known"`)
		action, fields := renderedFormFor(t, page, `id="study-discard"`)
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
		offerLocation, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)

		discards := s.discards()
		require.Len(t, discards, 1)
		discard := discards[0]
		assert.Equal(t, markRow.ID, discard.ID, "the Discard replaces the Marked known row in place")
		assert.Equal(t, domain.StudyDiscardDiscarded, discard.Disposition)
		assert.True(t, markAt.Equal(discard.DiscardedAt), "the original hold start stays")
		assert.True(t, markRow.DispositionAt.Equal(discard.ReplacedMarkAt))
		discardedPlan := s.dayPlan("de", domain.StudyDay(now))
		removed := planItemByID(discardedPlan, productionEntry.ID)
		require.NotNil(t, removed)
		assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason, "the Discard stops Production too")
		assert.True(t, discardAt.Equal(removed.RemovedAt), "at the Discard's own action time, not the older hold start")
		assert.Equal(t, productionEntry.Position, removed.Position)
		snap.requireProductionUnchanged(t, s, word)
		_, undoable, err := s.store.StudyDiscardUndoable(s.ctx, s.owner.ID, discard.ID)
		require.NoError(t, err)
		assert.True(t, undoable)

		offer := getAs(t, s.h, offerLocation.RequestURI(), s.cookies).Body.String()
		require.Contains(t, offer, `id="study-discarded"`)
		undoAction, undoFields := renderedFormFor(t, offer, `id="study-discarded"`)
		undo := s.post(undoAction, undoFields)
		require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())

		restoredRows := s.discards()
		require.Len(t, restoredRows, 1)
		assert.Equal(t, markRow.ID, restoredRows[0].ID)
		assert.Equal(t, domain.StudyDiscardMarkedKnown, restoredRows[0].Disposition, "Undo restores the mark")
		assert.True(t, markAt.Equal(restoredRows[0].DiscardedAt))
		assert.True(t, markRow.DispositionAt.Equal(restoredRows[0].DispositionAt))
		restoredPlan := s.dayPlan("de", domain.StudyDay(now))
		restoredProduction := planItemByID(restoredPlan, productionEntry.ID)
		require.NotNil(t, restoredProduction)
		assert.True(t, restoredProduction.Active(), "Undo restores the Production entry the Discard removed")
		assert.True(t, restoredProduction.RemovedAt.IsZero())
		assert.Equal(t, productionEntry.Position, restoredProduction.Position)
		snap.requireProductionUnchanged(t, s, word)
		reopened := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, reopened, `id="study-production-heading"`, "the restored Production card is served again")
		require.Contains(t, reopened, `id="study-discard"`, "and still offers Discard on the marked Production card")
	})

	t.Run("Report is accepted on the marked Production card and blocks Production", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		now := s.clock.Now()
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		s.seedDueProductionReview(word, now.Add(-time.Hour))
		bookID := firstBookID(t, s)
		s.markKnownFromBook(bookID, word.StudyItem)
		plan := func() domain.StudyDayPlan {
			require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, getAs(t, s.h, "/de/study", s.cookies).Code)
			return s.dayPlan("de", domain.StudyDay(now))
		}()
		productionEntry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
		require.True(t, ok)

		page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, page, `id="study-production-heading"`)
		form := productionReportFormFromPage(t, page)
		response := s.post("/study/reports", form)
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
		reports := s.openReports()
		require.Len(t, reports, 1)
		assert.Equal(t, domain.StudyReportWrongWord, reports[0].Kind)
		after := s.dayPlan("de", domain.StudyDay(now))
		removed := planItemByID(after, productionEntry.ID)
		require.NotNil(t, removed)
		assert.Equal(t, domain.StudyDayPlanRemovedHeld, removed.RemovedReason, "the Wrong-word report removes the shown card as held")
		assert.True(t, s.progressByID(word.ID).Held)
		rows := s.discards()
		require.Len(t, rows, 1)
		assert.Equal(t, domain.StudyDiscardMarkedKnown, rows[0].Disposition, "the mark row stays beside the report")
	})

	t.Run("marking a Discarded word from Book detail keeps today's removed Production entry and plans it next day", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		now := s.clock.Now()
		tomorrow := domain.NextStudyDayStart(now)
		word := s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
		s.seedDueProductionReview(word, now.Add(-time.Hour))
		bookID := firstBookID(t, s)
		page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, page, `id="study-production-heading"`)
		plan := s.dayPlan("de", domain.StudyDay(now))
		productionEntry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
		require.True(t, ok)

		discardAt := s.clock.Now()
		action, fields := renderedFormFor(t, page, `id="study-discard"`)
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
		rows := s.discards()
		require.Len(t, rows, 1)
		discarded := rows[0]
		require.Equal(t, domain.StudyDiscardDiscarded, discarded.Disposition)
		discardedPlan := s.dayPlan("de", domain.StudyDay(now))
		removed := planItemByID(discardedPlan, productionEntry.ID)
		require.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason)

		markLocation := s.markKnownFromBook(bookID, word.StudyItem)
		assert.Equal(t, "/de/corpus/vocabulary", markLocation.Path)
		assert.Equal(t, []string{bookID}, markLocation.Query()["book"])
		rows = s.discards()
		require.Len(t, rows, 1)
		assert.Equal(t, discarded.ID, rows[0].ID, "the single Book mark replaces the Discard")
		assert.Equal(t, domain.StudyDiscardMarkedKnown, rows[0].Disposition)
		assert.True(t, discardAt.Equal(rows[0].DiscardedAt), "the hold starts at the Discard")
		today := s.dayPlan("de", domain.StudyDay(now))
		stillRemoved := planItemByID(today, productionEntry.ID)
		require.NotNil(t, stillRemoved)
		assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, stillRemoved.RemovedReason, "the removed Production entry stays out of today")
		assert.True(t, discardAt.Equal(stillRemoved.RemovedAt))
		todayPage := getAs(t, s.h, "/de/study", s.cookies)
		assert.NotContains(t, []int{http.StatusInternalServerError}, todayPage.Code)
		assert.NotContains(t, todayPage.Body.String(), `id="study-production-heading"`)

		s.clock.Set(tomorrow.Add(2 * time.Hour))
		nextPage := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		nextPlan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		nextEntry, ok := planItemForLemmaKind(nextPlan, "haus", domain.StudyDayPlanProductionReview)
		require.True(t, ok, "the next plan allows the Discarded-then-marked word's Production entry")
		assert.True(t, nextEntry.Active())
		assert.False(t, planHasReviewEntryForLemma(nextPlan, word.CanonicalLemma), "its recognition review stays omitted")
		require.Contains(t, nextPage, `id="study-production-heading"`)
		require.Equal(t, word.ID, pageProgressID(t, nextPage))
	})
}

// TestStudyMarkedKnownSkipsReviewContextPreparation verifies that an otherwise
// eligible Marked known word gets no new recognition Review contexts while
// Production can use a previously used one (ADR 0207 §§1–2). Spec #4335's
// Testing Decisions require this preparation assertion at the Study service
// web seam.
func TestStudyMarkedKnownSkipsReviewContextPreparation(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	now := s.clock.Now()
	_, err := s.store.SetStudyProductionChoice(s.ctx, s.owner.ID, "de", word.ID, domain.StudyProductionInclude, now)
	require.NoError(t, err)
	context := s.seedReviewContext(word)

	// Grade the recognition review with the context, so the word keeps a used
	// Review context and otherwise needs a new one prepared for its next review.
	after := word.Memory
	after.State, after.ScheduledDays = domain.StudyStateReview, domain.MatureDays
	after.Due, after.LastReview, after.Reps = domain.NextStudyDayStart(now).Add(time.Hour), now, after.Reps+1
	require.NoError(t, s.store.RecordStudyGrade(s.ctx, s.owner.ID, domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now, StudyDay: domain.StudyDay(now), After: after,
		ContextKind: domain.ReviewContextReview, ReviewContextID: context.ID,
	}))
	word = s.progressByID(word.ID)
	contextsBefore := s.reviewContexts()
	require.Len(t, contextsBefore, 1)
	require.True(t, contextsBefore[0].Used, "the context has been used by a recognition review")

	bookID := firstBookID(t, s)
	s.clearPlanJobs()
	callsBefore := s.provider.Calls()
	s.markKnownFromBook(bookID, word.StudyItem)
	assert.Equal(t, callsBefore, s.provider.Calls(), "marking known calls no provider")

	// Today excludes the held word from Review-context preparation.
	require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, getAs(t, s.h, "/de/study", s.cookies).Code)
	assert.Zero(t, s.reviewContextJobs(), "a Marked known word gets no Review-context preparation job")
	assert.Equal(t, callsBefore, s.provider.Calls(), "no provider is asked for the held word")
	assert.Equal(t, contextsBefore, s.reviewContexts(), "no new Review context is stored for the held word")

	// Production still uses the previously used context without preparing a new
	// one. Move the Study material off its occurrence, so only that context
	// supplies a usable Production sentence.
	s.exec(`UPDATE study_material SET sentence_ordinal=9999, token_ordinal=9999 WHERE owner_id=$1 AND id=$2`, s.owner.ID, word.MaterialID)
	tomorrow := domain.NextStudyDayStart(now)
	s.clock.Set(tomorrow.Add(2 * time.Hour))
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`, "Production can use the previously used Review context")
	require.Equal(t, word.ID, pageProgressID(t, page))
	require.Contains(t, page, `name="context_kind" value="review-context"`)
	require.Contains(t, page, `name="context_id" value="`+context.ID+`"`)
	assert.Zero(t, s.reviewContextJobs(), "serving Production prepares no new recognition Review context for the held word")
	assert.Equal(t, contextsBefore, s.reviewContexts())
	assert.Equal(t, callsBefore, s.provider.Calls())
}
