//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func firstBookID(t *testing.T, s *studyHarness) string {
	t.Helper()
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	return books[0].ID
}

// bookListBack builds a retired Book word-list address at the current evidence
// revision, for the Book-back validation tests #4392 replaces.
func (s *studyHarness) bookListBack(bookID, language string, query url.Values) string {
	s.t.Helper()
	page, err := s.store.ListVocabularyBrowsePage(s.ctx, s.owner.ID, language, domain.VocabularyBrowseQuery{
		CurrentBookID: bookID, Sort: "occurrences", Page: 1,
	})
	require.NoError(s.t, err)
	values := url.Values{}
	for key, vals := range query {
		for _, value := range vals {
			values.Add(key, value)
		}
	}
	values.Set("rev", page.CorpusRevision)
	return bookDetailURL(bookID) + "?" + values.Encode()
}

func (s *studyHarness) bookListMarkForm(bookID, language string, query url.Values, word domain.StudyItem) url.Values {
	s.t.Helper()
	key := browseRowKey(word.UPOS, word.CanonicalLemma, word.LexicalDiscriminator)
	return knownMarkForm(s.cookies[0].Value, language, key, s.bookListBack(bookID, language, query))
}

func (s *studyHarness) bookListBulkForm(bookID string, query url.Values, words ...domain.StudyItem) url.Values {
	s.t.Helper()
	keys := make([]string, 0, len(words))
	for _, word := range words {
		keys = append(keys, browseRowKey(word.UPOS, word.CanonicalLemma, word.LexicalDiscriminator))
	}
	fields := knownMarkFormWords(s.cookies[0].Value, "de", s.bookListBack(bookID, "de", query), keys...)
	fields.Set("scope", "page")
	return fields
}

// A Book list's Mark as known and Unmark are bound to the Book, language,
// filter, page and evidence revision the list was served at (ADR 0206 §8):
// a stale revision, a word on another page or Book, another Book's language,
// and a mixed valid/invalid batch refuse the whole submission and write
// nothing.
func TestStudyBookKnownMarkIsBoundToTheServedBookListPageAndRevision(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookA := s.seedBook("reading", studyWordPair()...)
	bookB := s.seedBook("other", testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 1})
	italian := s.seedBookIn("it", "italian", testutil.CorpusWord{Lemma: "casa", UPOS: "NOUN", Occurrences: 1})

	haus := domain.WordItem("de", "haus", "NOUN", "")
	buch := domain.WordItem("de", "buch", "NOUN", "")
	tisch := domain.WordItem("de", "tisch", "NOUN", "")

	t.Run("a stale revision refuses everything", func(t *testing.T) {
		fields := s.bookListMarkForm(bookA.ID, "de", nil, haus)
		back, err := url.Parse(fields.Get("back"))
		require.NoError(t, err)
		query := back.Query()
		query.Set("rev", "stale-revision")
		back.RawQuery = query.Encode()
		fields.Set("back", back.String())
		response := s.post("/study/known-marks", fields)
		assert.Equal(t, http.StatusConflict, response.Code)
		assert.Contains(t, response.Body.String(), "This word list changed since the page was loaded.")
		assert.Empty(t, s.discards())
	})
	t.Run("a mixed batch with a word off the filtered page writes nothing", func(t *testing.T) {
		fields := s.bookListBulkForm(bookA.ID, url.Values{"q": {"haus"}}, haus, buch)
		response := s.post("/study/known-marks", fields)
		assert.Equal(t, http.StatusConflict, response.Code)
		assert.Contains(t, response.Body.String(), "A selected word is not on this page of the list any more.")
		assert.Empty(t, s.discards(), "the valid word in the mixed batch is not written")
	})
	t.Run("a mixed batch with an unknown word writes nothing", func(t *testing.T) {
		fields := s.bookListBulkForm(bookA.ID, nil, haus, domain.WordItem("de", "nirgendwo", "NOUN", ""))
		response := s.post("/study/known-marks", fields)
		assert.Equal(t, http.StatusConflict, response.Code)
		assert.Empty(t, s.discards())
	})
	t.Run("a word from another Book against this Book's list writes nothing", func(t *testing.T) {
		fields := s.bookListMarkForm(bookB.ID, "de", nil, tisch)
		fields.Set("word", browseRowKey(haus.UPOS, haus.CanonicalLemma, haus.LexicalDiscriminator))
		response := s.post("/study/known-marks", fields)
		assert.Equal(t, http.StatusConflict, response.Code)
		assert.Empty(t, s.discards())
	})
	t.Run("a Book in another language is refused before writing", func(t *testing.T) {
		fields := s.bookListMarkForm(italian.ID, "it", nil, domain.WordItem("it", "casa", "NOUN", ""))
		fields.Set("language", "de")
		response := s.post("/study/known-marks", fields)
		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "belongs to a Book in another language.")
		assert.Empty(t, s.discards())
	})
	t.Run("an empty bulk selection explains what to do", func(t *testing.T) {
		fields := s.bookListBulkForm(bookA.ID, nil)
		response := s.post("/study/known-marks", fields)
		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "Select at least one word.")
		assert.Contains(t, response.Body.String(), `id="known-mark-refused-back"`)
		assert.Empty(t, s.discards())
	})
	t.Run("more than a page of words is refused with a way back", func(t *testing.T) {
		fields := s.bookListBulkForm(bookA.ID, nil)
		for i := range domain.VocabularyBrowsePageSize + 1 {
			fields.Add("word", "NOUN:wort"+strconv.Itoa(i))
		}
		response := s.post("/study/known-marks", fields)
		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "Select at most 25 words")
		assert.Contains(t, response.Body.String(), `id="known-mark-refused-back"`)
		assert.Empty(t, s.discards())
	})
}

// A bulk Mark skips every Discarded row even when every checked row is
// Discarded: it reports the skipped count without creating a batch or Undo,
// and no row changes (ADR 0206 §6, §8).
func TestStudyBookBulkMarkReportsAllDiscardedRowsSkippedWithoutABatch(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	bookID := firstBookID(t, s)
	s.page()
	for range 2 {
		card := s.currentCard()
		response := s.post("/study/discards", s.discardForm(card))
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	}
	require.Len(t, s.discards(), 2)

	words := []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
		domain.WordItem("de", "buch", "NOUN", ""),
	}
	lone := s.post("/study/known-marks", s.bookBulkKnownMarkForm(bookID, words[:1]))
	require.Equal(t, http.StatusSeeOther, lone.Code, lone.Body.String())
	loneLocation, err := url.Parse(lone.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "No words to mark. 1 Discarded word skipped", loneLocation.Query().Get("message"), "the bulk control skips even one checked Discarded row")
	assert.Empty(t, loneLocation.Query().Get("known_batch"), "all-skipped creates no batch")
	lonePage := getAs(t, s.h, loneLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, lonePage.Code)
	assert.Contains(t, lonePage.Body.String(), "No words to mark. 1 Discarded word skipped")
	assert.NotContains(t, lonePage.Body.String(), `id="vocabulary-known-mark-undo"`, "all-skipped offers no Undo")

	response := s.post("/study/known-marks", s.bookBulkKnownMarkForm(bookID, words))
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "No words to mark. 2 Discarded words skipped", location.Query().Get("message"))
	assert.Empty(t, location.Query().Get("known_batch"), "all-skipped creates no batch")
	page := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "No words to mark. 2 Discarded words skipped")
	assert.NotContains(t, body, `id="vocabulary-known-mark-undo"`, "all-skipped offers no Undo")
	stored := s.discards()
	require.Len(t, stored, 2)
	for _, discard := range stored {
		assert.Equal(t, domain.StudyDiscardDiscarded, discard.Disposition)
	}
}

// A stale Book detail receipt shows neither its old notice nor its Undo, while
// the rows remain visible (ADR 0206 §8).
func TestStudyBookMarkStaleReceiptShowsNoNoticeOrUndo(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	bookID := firstBookID(t, s)
	haus := domain.WordItem("de", "haus", "NOUN", "")
	buch := domain.WordItem("de", "buch", "NOUN", "")
	first := s.markKnownFromBook(bookID, haus)
	firstBatch := first.Query().Get("known_batch")
	require.NotEmpty(t, firstBatch)
	firstNotice := first.Query().Get("message")
	require.NotEmpty(t, firstNotice)
	s.markKnownFromBook(bookID, buch)

	stale := getAs(t, s.h, vocabularyBookWordsURL(bookID, url.Values{"known_batch": {firstBatch}, "message": {firstNotice}}), s.cookies)
	require.Equal(t, http.StatusOK, stale.Code)
	body := stale.Body.String()
	assert.NotContains(t, body, firstNotice, "a stale receipt does not show its notice")
	assert.NotContains(t, body, `id="vocabulary-known-mark-undo"`, "a stale receipt offers no Undo")
	assert.Contains(t, body, `data-study-state>Marked known</span>`)
}

// Marking a planned word known, unmarking it and marking it again leaves the
// first mark's plan tombstone in place when the second mark's Undo runs: Undo
// reverses exactly the second action, which removed nothing (ADR 0206 §4, §8).
func TestStudyUnmarkRemarkUndoLeavesTheFirstMarksPlanTombstone(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	bookID := firstBookID(t, s)
	studyDay := domain.StudyDay(s.clock.Now())
	s.page()
	planBefore := s.dayPlan("de", studyDay)
	target := planBefore.Items[0]
	require.Equal(t, domain.StudyDayPlanNewWord, target.Kind)
	originalPosition := target.Position

	s.markKnownFromBook(bookID, target.Item)
	afterFirst := planItemForLemma(t, s.dayPlan("de", studyDay), target.Item.CanonicalLemma)
	require.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, afterFirst.RemovedReason)
	require.False(t, afterFirst.RemovedAt.IsZero())
	automaticTombstone := afterFirst.RemovedAt

	action, fields := s.bookKnownMarkForm(bookID, target.Item, "/study/known-marks/unmark")
	unmark := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, unmark.Code, unmark.Body.String())
	afterUnmark := planItemForLemma(t, s.dayPlan("de", studyDay), target.Item.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, afterUnmark.RemovedReason, "an Unmark leaves the first mark's tombstone")
	assert.True(t, automaticTombstone.Equal(afterUnmark.RemovedAt))

	action, fields = s.bookKnownMarkForm(bookID, target.Item, "/study/known-marks")
	second := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, second.Code, second.Body.String())
	secondLocation, err := url.Parse(second.Header().Get("Location"))
	require.NoError(t, err)
	secondBatch := secondLocation.Query().Get("known_batch")
	require.NotEmpty(t, secondBatch)

	undo := s.post("/study/known-marks/batches/"+secondBatch+"/undo", url.Values{
		"language": {"de"}, "back": {fields.Get("back")},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
	afterUndo := planItemForLemma(t, s.dayPlan("de", studyDay), target.Item.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, afterUndo.RemovedReason, "undoing the second mark restores no plan entry the first mark removed")
	assert.True(t, automaticTombstone.Equal(afterUndo.RemovedAt), "the first mark's removal time stands")
	assert.Equal(t, originalPosition, afterUndo.Position)
	assert.Empty(t, s.discards())
	page := getAs(t, s.h, vocabularyBookWordsURL(bookID, nil), s.cookies).Body.String()
	assert.Contains(t, renderedBookWordRow(t, page, target.Item.CanonicalLemma), `data-study-state>In study</span>`, "undoing the second mark leaves the word in study, not marked")
}

// Undoing a mark puts its Daily plan entry back in its place without moving
// another entry shown since (ADR 0206 §4, §8).
func TestStudyUndoingAMarkRestoresItsEntryInPlaceWithAnotherCardShown(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	bookID := firstBookID(t, s)
	studyDay := domain.StudyDay(s.clock.Now())
	s.page()
	card := s.currentCard()
	before := s.dayPlan("de", studyDay)
	var target, shown domain.StudyDayPlanItem
	for _, item := range before.Items {
		if item.Item.CanonicalLemma == card.CanonicalLemma {
			shown = item
		} else {
			target = item
		}
	}
	require.NotEmpty(t, target.ID)
	require.NotEmpty(t, shown.ID)
	require.False(t, shown.ShownAt.IsZero(), "the served card is shown")
	require.True(t, target.ShownAt.IsZero(), "the other entry is unshown")

	location := s.markKnownFromBook(bookID, target.Item)
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID)
	afterMark := s.dayPlan("de", studyDay)
	markedEntry := planItemForLemma(t, afterMark, target.Item.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, markedEntry.RemovedReason)
	stillShown := planItemForLemma(t, afterMark, shown.Item.CanonicalLemma)
	assert.Equal(t, shown.Position, stillShown.Position)
	assert.True(t, shown.ShownAt.Equal(stillShown.ShownAt))
	assert.Equal(t, 1, afterMark.Remaining())

	page := getAs(t, s.h, location.RequestURI(), s.cookies).Body.String()
	undoAction, undoFields := renderedFormFor(t, page, `id="vocabulary-known-mark-undo"`)
	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	restored := s.dayPlan("de", studyDay)
	targetEntry := planItemForLemma(t, restored, target.Item.CanonicalLemma)
	assert.True(t, targetEntry.Active())
	assert.True(t, targetEntry.RemovedAt.IsZero())
	assert.Equal(t, target.Position, targetEntry.Position, "the entry returns in its own place")
	shownAfter := planItemForLemma(t, restored, shown.Item.CanonicalLemma)
	assert.Equal(t, shown.Position, shownAfter.Position, "the shown entry does not move")
	assert.True(t, shown.ShownAt.Equal(shownAfter.ShownAt), "the shown entry stays shown")
	assert.Equal(t, 2, restored.Remaining())
}

// Undo of an Unmark restores the mark and moves the studied word's due date
// back by the shift the Unmark applied (ADR 0206 §5, §8).
func TestStudyUndoingAnUnmarkRestoresTheMarkAndDueDate(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.introduceAllGotIt()
	target := s.word("haus")
	s.setReviewDue("buch", berlinTime(t, 30, 9), s.clock.Now())
	bookID := firstBookID(t, s)

	s.markKnownFromBook(bookID, target.StudyItem)
	s.clock.Advance(30 * time.Hour)
	action, fields := s.bookKnownMarkForm(bookID, target.StudyItem, "/study/known-marks/unmark")
	unmark := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, unmark.Code, unmark.Body.String())
	shifted := s.progressByID(target.ID)
	require.True(t, target.Memory.Due.Add(30*time.Hour).Equal(shifted.Memory.Due), "Unmark shifted the due date")
	location, err := url.Parse(unmark.Header().Get("Location"))
	require.NoError(t, err)

	page := getAs(t, s.h, location.RequestURI(), s.cookies).Body.String()
	undoAction, undoFields := renderedFormFor(t, page, `id="vocabulary-known-mark-undo"`)
	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))

	after := s.progressByID(target.ID)
	assert.True(t, after.Held, "Undo re-holds the word")
	assert.True(t, target.Memory.Due.Equal(after.Memory.Due), "Undo subtracts the recorded due shift")
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
	assert.Equal(t, target.StudyItem, discards[0].StudyItem)
	bookPage := getAs(t, s.h, vocabularyBookWordsURL(bookID, nil), s.cookies).Body.String()
	assert.Contains(t, renderedBookWordRow(t, bookPage, target.CanonicalLemma), `data-study-state>Marked known</span>`)
}

// A marked-out new word does not count against New words a day when the setting
// is lowered, while still not being replaced; raising the setting fills the
// remaining slots around it (ADR 0206 §4).
func TestStudyMarkedKnownNewWordDoesNotCountAgainstNewWordsADay(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedReadyWords(15)
	bookID := firstBookID(t, s)
	studyDay := domain.StudyDay(s.clock.Now())
	s.page()
	before := s.dayPlan("de", studyDay)
	var target domain.StudyDayPlanItem
	for _, item := range before.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.Active() && item.ShownAt.IsZero() {
			target = item
			break
		}
	}
	require.NotEmpty(t, target.ID)
	s.markKnownFromBook(bookID, target.Item)

	response := s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"5"}})
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	lowered := s.dayPlan("de", studyDay)
	active := func(plan domain.StudyDayPlan) []domain.StudyDayPlanItem {
		var items []domain.StudyDayPlanItem
		for _, item := range plan.Items {
			if item.Kind == domain.StudyDayPlanNewWord && item.Active() {
				items = append(items, item)
			}
		}
		return items
	}
	assert.Len(t, active(lowered), 5, "five active new words besides the marked-out one")
	markedTombstones := 0
	for _, item := range replanNewWordItems(lowered) {
		if item.RemovedReason == domain.StudyDayPlanRemovedMarkedKnown {
			markedTombstones++
			assert.Equal(t, target.Item, item.Item)
		}
	}
	assert.Equal(t, 1, markedTombstones, "the marked-out entry stays as a tombstone")
	identitiesBefore := map[domain.StudyItem]bool{}
	for _, item := range replanNewWordItems(lowered) {
		assert.False(t, identitiesBefore[item.Item], "the plan has no duplicate identity")
		identitiesBefore[item.Item] = true
	}
	// Saving the same setting keeps the marked-out slot unreplaced.
	require.Equal(t, http.StatusSeeOther, s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"5"}}).Code)
	same := s.dayPlan("de", studyDay)
	assert.Len(t, active(same), 5)
	assert.Equal(t, identitiesBefore, func() map[domain.StudyItem]bool {
		got := map[domain.StudyItem]bool{}
		for _, item := range replanNewWordItems(same) {
			got[item.Item] = true
		}
		return got
	}())

	// Raising the setting fills every slot it names; the marked-out word still
	// holds none and is never replaced.
	require.Equal(t, http.StatusSeeOther, s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"20"}}).Code)
	raised := s.dayPlan("de", studyDay)
	assert.Len(t, active(raised), 14, "every remaining eligible candidate fills a slot besides the marked-out word")
	for _, item := range replanNewWordItems(raised) {
		if item.Item == target.Item {
			assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, item.RemovedReason)
		}
	}
}

// A word marked known between reserving its ordinary material and working the
// material job asks the provider for nothing and stays pending; unmarking it
// makes Study prepare it again (ADR 0206 §4).
func TestStudyMaterialReservedBeforeAMarkIsNotPreparedUntilUnmarked(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	bookID := firstBookID(t, s)
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	counts, err := s.store.CountStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Equal(t, 1, counts.Preparing, "the reserved material waits to be prepared")
	require.Zero(t, s.provider.Calls())

	haus := domain.WordItem("de", "haus", "NOUN", "")
	s.markKnownFromBook(bookID, haus)
	require.NoError(t, s.prepareJobs("de"))
	counts, err = s.store.CountStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, 1, counts.Preparing, "the held word's material stays pending with no provider work")
	assert.Zero(t, counts.Ready)
	assert.Zero(t, s.provider.Calls(), "no provider is asked for a held word")

	action, fields := s.bookKnownMarkForm(bookID, haus, "/study/known-marks/unmark")
	unmark := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, unmark.Code, unmark.Body.String())
	s.page()
	require.NoError(t, s.prepareJobs("de"))
	counts, err = s.store.CountStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, 1, counts.Ready, "after Unmark the pending material is prepared again")
	assert.Positive(t, s.provider.Calls())
}

// A card Mark as known binds to the card actually shown: a second viable but
// unshown recognition card, progress of another language, an unknown card and
// a stale Production card are refused without writing (ADR 0206 §10).
func TestStudyKnownMarkCardBindingThroughRouter(t *testing.T) {
	t.Parallel()
	t.Run("a second viable but unshown recognition card is ignored", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		s.introduceAllGotIt()
		s.clock.Set(berlinTime(t, 26, 9))
		page := s.page()
		require.True(t, pageHasCard(page), "Today shows the first review")
		shownID := pageProgressID(t, page)
		var unshown domain.StudyProgress
		for _, progress := range s.progress() {
			if progress.ID != shownID {
				unshown = progress
			}
		}
		require.NotEmpty(t, unshown.ID, "a second review is due but not shown")
		form := url.Values{
			"language": {"de"}, "progress": {unshown.ID},
			"reps": {strconv.FormatInt(unshown.Memory.Reps, 10)}, "material": {unshown.MaterialID},
			"plan_kind": {string(domain.StudyDayPlanReview)},
		}
		response := s.post("/study/known-marks/card", form)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		assert.Empty(t, s.discards(), "the unshown card writes nothing")
	})
	t.Run("progress of another language is not found", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.seedBookIn("it", "italian", testutil.CorpusWord{Lemma: "casa", UPOS: "NOUN", Occurrences: 1})
		italian := s.seedProductionWordIn("it", "casa", "NOUN", "house", "The house stands here.", nil)
		form := url.Values{
			"language": {"de"}, "progress": {italian.ID},
			"reps": {strconv.FormatInt(italian.Memory.Reps, 10)}, "material": {italian.MaterialID},
		}
		response := s.post("/study/known-marks/card", form)
		assert.Equal(t, http.StatusNotFound, response.Code)
		assert.Empty(t, s.discards())
	})
	t.Run("an unknown card is not found", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		form := url.Values{
			"language": {"de"}, "progress": {"00000000-0000-4000-8000-000000000001"},
			"reps": {"0"}, "material": {"00000000-0000-4000-8000-000000000002"},
		}
		response := s.post("/study/known-marks/card", form)
		assert.Equal(t, http.StatusNotFound, response.Code)
		assert.Empty(t, s.discards())
	})
	t.Run("a stale Production-origin form is ignored", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		word := s.seedProductionWord()
		s.seedDueProductionReview(word, s.clock.Now().Add(-time.Hour))
		front := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		require.Contains(t, front, `id="study-production-heading"`)
		planBefore := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		entry, ok := planItemForLemmaKind(planBefore, "haus", domain.StudyDayPlanProductionReview)
		require.True(t, ok, "the Production review is planned")
		require.False(t, entry.ShownAt.IsZero(), "the rendered Production card is shown")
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
		assert.Empty(t, s.discards(), "the stale Production-origin form writes nothing")
		var events int
		require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_known_mark_event WHERE owner_id=$1`, s.owner.ID).Scan(&events))
		assert.Zero(t, events, "no mark event is written")
		planAfter := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		entryAfter := planItemByID(planAfter, entry.ID)
		require.NotNil(t, entryAfter)
		assert.True(t, entryAfter.Active(), "the card's active plan entry is unchanged")
		assert.Empty(t, entryAfter.RemovedReason)
		assert.True(t, entry.ShownAt.Equal(entryAfter.ShownAt), "the shown time is unchanged")
	})
}
