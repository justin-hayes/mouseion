//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) knownMarkForm(word domain.StudyItem, back string) url.Values {
	return url.Values{
		"language": {"de"},
		"word":     {browseRowKey(word.UPOS, word.CanonicalLemma, word.LexicalDiscriminator)},
		"back":     {back},
	}
}

func (s *studyHarness) knownMarkBulkForm(words []domain.StudyItem, back string) url.Values {
	keys := make([]string, 0, len(words))
	for _, word := range words {
		keys = append(keys, browseRowKey(word.UPOS, word.CanonicalLemma, word.LexicalDiscriminator))
	}
	return url.Values{"language": {"de"}, "word": keys, "back": {back}}
}

var bookMatureFigurePattern = regexp.MustCompile(`data-comprehension-mature>([^<]+)</dd>`)

func bookMatureFigure(t *testing.T, body string) string {
	t.Helper()
	match := bookMatureFigurePattern.FindStringSubmatch(body)
	require.NotNil(t, match, "Book detail shows the Mature coverage figure")
	return match[1]
}

func (s *studyHarness) requireOneMarkEvent(heldSince time.Time) {
	s.t.Helper()
	s.requireOneMarkEventReplacing(heldSince, false)
}

func (s *studyHarness) requireOneMarkEventReplacingDiscard(heldSince time.Time) {
	s.t.Helper()
	s.requireOneMarkEventReplacing(heldSince, true)
}

func (s *studyHarness) requireOneMarkEventReplacing(heldSince time.Time, wantReplaced bool) {
	s.t.Helper()
	var count int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_known_mark_event WHERE owner_id=$1`, s.owner.ID).Scan(&count))
	require.Equal(s.t, 1, count)
	var action, batchID string
	var recordedHeldSince time.Time
	var replaced, dueShiftNull bool
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT action, batch_id::text, held_since, replaced_discard, due_shift IS NULL
  FROM study_known_mark_event WHERE owner_id=$1`, s.owner.ID).Scan(&action, &batchID, &recordedHeldSince, &replaced, &dueShiftNull))
	assert.Equal(s.t, domain.StudyKnownMarkActionMark, action)
	assert.NotEmpty(s.t, batchID)
	assert.True(s.t, heldSince.Equal(recordedHeldSince), "held since %v, want %v", recordedHeldSince, heldSince)
	assert.Equal(s.t, wantReplaced, replaced)
	assert.True(s.t, dueShiftNull)
}

// Marking a word in today's Daily plan from Words in this book removes its plan
// entry with marked_known without replacing it, serves it no more that day or
// the next, keeps its progress, shows Marked known on the row and in the state
// filter, raises Book detail's coverage figure, and records one mark event
// (ADR 0206 §3, §4, §7).
func TestStudyMarkingAPlannedWordKnownFromWordsInThisBook(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.page()
	require.Len(t, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Items, 2)
	card := s.currentCard()
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	bookID := books[0].ID

	before := bookMatureFigure(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String())
	markedAt := s.clock.Now()
	back := bookDetailURL(bookID) + "?q=" + url.QueryEscape(card.CanonicalLemma)
	response := s.post("/study/known-marks", s.knownMarkForm(card.StudyItem, back))
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, bookDetailURL(bookID), location.Path)
	assert.Equal(t, card.CanonicalLemma, location.Query().Get("q"), "the list position is preserved")
	headword := lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)
	notice := fmt.Sprintf("Marked %s (noun) known everywhere in German.", headword)
	assert.Equal(t, notice, location.Query().Get("message"))

	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	removed := planItemForLemma(t, plan, card.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason)
	assert.True(t, markedAt.Equal(removed.RemovedAt))
	assert.Equal(t, 1, plan.Remaining())
	assert.Len(t, plan.Items, 2, "nothing replaces the removed entry")
	assert.True(t, s.progressByID(card.ID).Held, "a Marked known word in study keeps its progress and is held")

	current := s.currentCard()
	assert.NotEqual(t, card.ID, current.ID, "Today serves the other planned word")
	assert.NotEqual(t, card.CanonicalLemma, current.CanonicalLemma)

	redirectPage := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, redirectPage.Code)
	body := redirectPage.Body.String()
	assert.Contains(t, body, notice)
	row := renderedBookWordRow(t, body, card.CanonicalLemma)
	assert.Contains(t, row, `data-study-state>Marked known</span>`)
	assert.Contains(t, row, `action="/study/known-marks/unmark"`, "a Marked known row offers Unmark")

	filtered := getAs(t, s.h, bookDetailURL(bookID)+"?state=marked-known", s.cookies)
	require.Equal(t, http.StatusOK, filtered.Code)
	assert.Contains(t, filtered.Body.String(), `data-study-state>Marked known</span>`)
	assert.Contains(t, filtered.Body.String(), "1 word in this Book · Marked known")

	after := bookMatureFigure(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String())
	counts := map[string]float64{"haus": 3, "buch": 2}
	wantMature := fmt.Sprintf("%.1f%%", counts[card.CanonicalLemma]/5*100)
	assert.NotEqual(t, before, after, "marking raises the Book's Mature coverage")
	assert.Equal(t, wantMature, after)
	s.requireOneMarkEvent(markedAt)

	// The next day is no different: the Marked known word is not planned.
	s.clock.Set(berlinTime(t, 26, 9))
	nextOpened := getAs(t, s.h, "/de/study", s.cookies)
	assert.NotEqual(t, http.StatusInternalServerError, nextOpened.Code)
	nextPlan, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	for _, item := range nextPlan.Items {
		assert.NotEqual(t, card.StudyItem, item.Item, "a Marked known word is never served again")
	}
	if pageHasCard(nextOpened.Body.String()) {
		match := pageProgressPattern.FindStringSubmatch(nextOpened.Body.String())
		require.NotNil(t, match)
		assert.NotEqual(t, card.ID, match[1])
	}
}

// Marking an In study word known from Words in this book holds it with its
// progress kept and gives it no reviews on the next Study day (ADR 0206 §4).
func TestStudyMarkingAnInStudyWordKnownFromWordsInThisBookGetsNoReviews(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.introduceAllGotIt()
	target := s.word("haus")
	require.Len(t, s.reviewLog(target.ID), 1)
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	bookID := books[0].ID

	markedAt := s.clock.Now()
	response := s.post("/study/known-marks", s.knownMarkForm(target.StudyItem, bookDetailURL(bookID)))
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	progress := s.progressByID(target.ID)
	assert.True(t, progress.Held)
	assert.Equal(t, target.MaterialID, progress.MaterialID, "the material is kept")
	assert.Equal(t, target.LearnedMeaning, progress.LearnedMeaning, "the Learned meaning is kept")
	assert.True(t, target.Memory.Due.Equal(progress.Memory.Due))
	assert.Contains(t, renderedBookWordRow(t, getAs(t, s.h, bookDetailURL(bookID), s.cookies).Body.String(), "haus"), `data-study-state>Marked known</span>`)

	s.clock.Set(berlinTime(t, 26, 9))
	card := s.currentCard()
	assert.NotEqual(t, "haus", card.CanonicalLemma, "the marked in-study word gets no review")
	assert.Len(t, s.reviewLog(target.ID), 1, "a Marked known word writes no review log")
	nextPlan := s.dayPlan("de", "2026-11-26")
	for _, item := range nextPlan.Items {
		assert.NotEqual(t, target.StudyItem, item.Item)
	}
	s.requireOneMarkEvent(markedAt)
}

// Discarding an In study word on its review, waiting a known duration, and
// marking it known from Words in this book replaces its Discard: the row
// shows Marked known and not Discarded, its coverage tokens count as covered
// and stay in the total, the Corpus and overview count no Discard, and the
// mark event records the replacement and the Discard's hold start
// (ADR 0206 §3, §5, §6, §7).
func TestStudyMarkingADiscardedWordKnownReplacesItsDiscard(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(t, 26, 9))

	card := s.currentCard()
	counts := map[string]int64{"haus": 3, "buch": 2}
	occurrences, ok := counts[card.CanonicalLemma]
	require.True(t, ok, "the review is one of the Book's words")
	const total = int64(5)

	discardAt := s.clock.Now()
	response := s.post("/study/discards", s.discardForm(card))
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardDiscarded, discards[0].Disposition)
	assert.True(t, discardAt.Equal(discards[0].DiscardedAt))

	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	bookID := books[0].ID
	detail := bookDetailURL(bookID)

	discarded := getAs(t, s.h, detail, s.cookies).Body.String()
	assert.Contains(t, discarded, `data-study-state>Discarded</span>`)
	assert.Contains(t, discarded, `action="/study/discards/`+discards[0].ID+`/restore"`)
	assert.Equal(t, "0.0%", bookMatureFigure(t, discarded))
	assert.Contains(t, discarded, "0 of "+readingCoverageCount(total-occurrences)+" occurrences", "a Discarded word leaves the total")

	// Wait a known duration; the Discard stays the start of the hold.
	s.clock.Set(discardAt.Add(3 * time.Hour))
	markAt := s.clock.Now()
	response = s.post("/study/known-marks", s.knownMarkForm(card.StudyItem, detail))
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	headword := lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)
	notice := fmt.Sprintf("Marked %s (noun) known everywhere in German.", headword)
	assert.Equal(t, notice, location.Query().Get("message"), "the notice wording is unchanged")

	after := getAs(t, s.h, detail, s.cookies)
	require.Equal(t, http.StatusOK, after.Code)
	body := after.Body.String()
	row := renderedBookWordRow(t, body, card.CanonicalLemma)
	assert.Contains(t, row, `data-study-state>Marked known</span>`)
	assert.NotContains(t, row, `data-study-state>Discarded`)
	assert.NotContains(t, row, `/restore`)
	assert.Contains(t, row, `action="/study/known-marks/unmark"`, "a Marked known row offers Unmark")
	wantMature := fmt.Sprintf("%.1f%%", float64(occurrences)/float64(total)*100)
	assert.Equal(t, wantMature, bookMatureFigure(t, body), "Marked known tokens count as covered")
	assert.Contains(t, body, readingCoverageCount(occurrences)+" of "+readingCoverageCount(total)+" occurrences", "the tokens stay in the total")

	assert.Contains(t, s.detailsPage("de"), `aria-label="Discarded words in German, none"`)
	assert.Contains(t, getAs(t, s.h, "/de/corpus", s.cookies).Body.String(), "Nothing is discarded.")

	stored := s.discards()
	require.Len(t, stored, 1)
	assert.Equal(t, discards[0].ID, stored[0].ID, "the Discard row is replaced in place")
	assert.Equal(t, domain.StudyDiscardMarkedKnown, stored[0].Disposition)
	assert.True(t, discardAt.Equal(stored[0].DiscardedAt), "the hold starts at the Discard")
	assert.True(t, markAt.Equal(stored[0].DispositionAt))
	s.requireOneMarkEventReplacingDiscard(discardAt)
}

// Marking a mixed page of a Book's words known marks every non-Discarded word
// in one batch, skips the Discarded word with a count in the notice, and one
// Undo restores every marked word's prior state while leaving the Discard
// unchanged (ADR 0206 §6, §8).
func TestStudyBulkMarkingWordsKnownSkipsADiscardedWordAndUndoesTheBatch(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	lemmas := []string{"haus", "buch", "lesen", "gehen", "tisch", "fenster"}
	upos := map[string]domain.UPOS{"haus": "NOUN", "buch": "NOUN", "lesen": "VERB", "gehen": "VERB", "tisch": "NOUN", "fenster": "NOUN"}
	seeded := make([]testutil.CorpusWord, 0, len(lemmas))
	for i, lemma := range lemmas {
		seeded = append(seeded, testutil.CorpusWord{Lemma: lemma, UPOS: upos[lemma], Occurrences: len(lemmas) - i})
	}
	book := s.seedBook("reading", seeded...)
	// New words a day holds five of the six words, so one stays Not yet
	// introduced while others become Mature, In study and Discarded.
	require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 5, s.clock.Now()))
	s.page()
	s.prepare("de")
	s.clearTodayPlan()
	s.introduceAllGotIt()
	introduced := map[string]bool{}
	for _, progress := range s.progress() {
		introduced[progress.CanonicalLemma] = true
	}
	var inStudyWords []string
	notIntroduced := ""
	for _, lemma := range lemmas {
		if introduced[lemma] {
			inStudyWords = append(inStudyWords, lemma)
			continue
		}
		notIntroduced = lemma
	}
	require.Len(t, inStudyWords, 5)
	require.NotEmpty(t, notIntroduced)
	matureLemma, inStudyLemma, discardedLemma := inStudyWords[0], inStudyWords[1], inStudyWords[2]
	s.makeMatureIn("de", matureLemma, 30)
	discardedWord := s.word(discardedLemma)
	discardAt := s.clock.Now()
	discard, err := s.store.DiscardStudyItem(s.ctx, s.owner.ID, domain.StudyDiscardRecord{
		ProgressID: discardedWord.ID, MaterialID: discardedWord.MaterialID, ExpectedReps: discardedWord.Memory.Reps, DiscardedAt: discardAt,
	})
	require.NoError(t, err)
	require.Equal(t, domain.StudyDiscardDiscarded, discard.Disposition)
	bookID := book.ID
	detail := bookDetailURL(bookID)
	before := getAs(t, s.h, detail, s.cookies).Body.String()
	assert.Contains(t, renderedBookWordRow(t, before, matureLemma), `data-study-state>Mature</span>`)
	assert.Contains(t, renderedBookWordRow(t, before, inStudyLemma), `data-study-state>In study</span>`)
	assert.Contains(t, renderedBookWordRow(t, before, notIntroduced), `data-study-state>Not yet introduced</span>`)
	assert.Contains(t, renderedBookWordRow(t, before, discardedLemma), `data-study-state>Discarded</span>`)

	words := []domain.StudyItem{
		domain.WordItem("de", matureLemma, upos[matureLemma], ""),
		domain.WordItem("de", inStudyLemma, upos[inStudyLemma], ""),
		domain.WordItem("de", notIntroduced, upos[notIntroduced], ""),
		domain.WordItem("de", discardedLemma, upos[discardedLemma], ""),
	}
	response := s.post("/study/known-marks", s.knownMarkBulkForm(words, detail))
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, bookDetailURL(bookID), location.Path)
	assert.Equal(t, "Marked 3 words known. 1 Discarded words skipped", location.Query().Get("message"))
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID)

	stored := s.discards()
	require.Len(t, stored, 4)
	byLemma := map[string]domain.StudyDiscard{}
	for _, row := range stored {
		byLemma[row.CanonicalLemma] = row
	}
	for _, lemma := range []string{matureLemma, inStudyLemma, notIntroduced} {
		row, ok := byLemma[lemma]
		require.True(t, ok, lemma)
		assert.Equal(t, domain.StudyDiscardMarkedKnown, row.Disposition, lemma)
	}
	skipped, ok := byLemma[discardedLemma]
	require.True(t, ok, "the Discarded word keeps its row")
	assert.Equal(t, discard.ID, skipped.ID, "the Discarded word is unchanged")
	assert.Equal(t, domain.StudyDiscardDiscarded, skipped.Disposition)
	assert.True(t, discardAt.Equal(skipped.DiscardedAt))
	page := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Marked 3 words known. 1 Discarded words skipped")
	assert.Contains(t, body, `id="book-known-mark-undo"`)
	for _, lemma := range []string{matureLemma, inStudyLemma, notIntroduced} {
		assert.Contains(t, renderedBookWordRow(t, body, lemma), `data-study-state>Marked known</span>`, lemma)
	}
	assert.Contains(t, renderedBookWordRow(t, body, discardedLemma), `data-study-state>Discarded</span>`)

	undo := s.post("/study/known-marks/batches/"+batchID+"/undo", url.Values{"language": {"de"}, "back": {detail}})
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, bookDetailURL(bookID), undoLocation.Path)
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
	after := s.discards()
	require.Len(t, after, 1, "Undo removes the marks and leaves the Discard")
	assert.Equal(t, discard.ID, after[0].ID)
	assert.Equal(t, domain.StudyDiscardDiscarded, after[0].Disposition)
	assert.True(t, discardAt.Equal(after[0].DiscardedAt))
	var events int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM study_known_mark_event WHERE owner_id=$1`, s.owner.ID).Scan(&events))
	assert.Zero(t, events, "Undo deletes the batch's events")

	restored := getAs(t, s.h, detail, s.cookies).Body.String()
	assert.Contains(t, renderedBookWordRow(t, restored, matureLemma), `data-study-state>Mature</span>`)
	assert.Contains(t, renderedBookWordRow(t, restored, inStudyLemma), `data-study-state>In study</span>`)
	assert.Contains(t, renderedBookWordRow(t, restored, notIntroduced), `data-study-state>Not yet introduced</span>`)
	assert.Contains(t, renderedBookWordRow(t, restored, discardedLemma), `data-study-state>Discarded</span>`)
}

// Marking a word in today's Daily plan known from Words in this book returns
// to the list with the notice and Undo, and Undo reverses the mark, restoring
// the plan entry in its original place and Today's card (ADR 0206 §8).
func TestStudyMarkingAPlannedWordKnownFromWordsInThisBookCanBeUndone(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.page()
	require.Len(t, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Items, 2)
	card := s.currentCard()
	original := planItemForLemma(t, s.dayPlan("de", domain.StudyDay(s.clock.Now())), card.CanonicalLemma)
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	bookID := books[0].ID
	back := bookDetailURL(bookID) + "?q=" + url.QueryEscape(card.CanonicalLemma)

	response := s.post("/study/known-marks", s.knownMarkForm(card.StudyItem, back))
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID, "the redirect names the batch whose Undo the page offers")
	headword := lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)
	notice := fmt.Sprintf("Marked %s (noun) known everywhere in German.", headword)
	assert.Equal(t, notice, location.Query().Get("message"))
	assert.Equal(t, 1, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Remaining())

	redirectPage := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, redirectPage.Code)
	body := redirectPage.Body.String()
	assert.Contains(t, body, notice)
	assert.Contains(t, body, `id="book-known-mark-undo"`)
	assert.Contains(t, body, `action="/study/known-marks/batches/`+batchID+`/undo"`)
	assert.Contains(t, body, `>Undo</button>`)
	assert.Contains(t, body, `name="back" value="/books/`+bookID+`?q=`+card.CanonicalLemma)

	undo := s.post("/study/known-marks/batches/"+batchID+"/undo", url.Values{
		"language": {"de"}, "back": {back},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, bookDetailURL(bookID), undoLocation.Path)
	assert.Equal(t, card.CanonicalLemma, undoLocation.Query().Get("q"), "the list position is preserved")
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
	assert.Empty(t, undoLocation.Query().Get("known_batch"))

	restored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	entry := planItemForLemma(t, restored, card.CanonicalLemma)
	assert.True(t, entry.RemovedAt.IsZero(), "same-day Undo clears removed_at")
	assert.Empty(t, entry.RemovedReason)
	assert.True(t, entry.Active())
	assert.Equal(t, original.Position, entry.Position, "the entry is back in its place")
	assert.Equal(t, 2, restored.Remaining())
	assert.Empty(t, s.discards(), "the Marked known row is deleted")
	assert.Equal(t, 2, todayRemaining(t, s.page()), "N left returns")
	assert.Equal(t, card.ID, s.currentCard().ID, "the restored entry is served again")
	var events int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM study_known_mark_event WHERE owner_id=$1`, s.owner.ID).Scan(&events))
	assert.Zero(t, events, "Undo deletes the batch's events")

	undonePage := getAs(t, s.h, undoLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, undonePage.Code)
	assert.Contains(t, undonePage.Body.String(), "Undone.")
	assert.NotContains(t, undonePage.Body.String(), `id="book-known-mark-undo"`)
}

// A graded review after a mark closes its Undo window: the Book detail page
// offers no Undo and posting the Undo is refused (ADR 0206 §8).
func TestStudyMarkingAPlannedWordKnownUndoIsGoneAfterAGradedReview(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.page()
	card := s.currentCard()
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	bookID := books[0].ID
	response := s.post("/study/known-marks", s.knownMarkForm(card.StudyItem, bookDetailURL(bookID)))
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID)
	offered := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, offered.Code)
	require.Contains(t, offered.Body.String(), `/study/known-marks/batches/`+batchID+`/undo`)

	other := s.currentCard()
	require.NotEqual(t, card.ID, other.ID)
	s.grade(other, "got-it")

	after := getAs(t, s.h, bookDetailURL(bookID)+"?known_batch="+url.QueryEscape(batchID), s.cookies)
	require.Equal(t, http.StatusOK, after.Code)
	body := after.Body.String()
	assert.NotContains(t, body, `id="book-known-mark-undo"`)
	assert.NotContains(t, body, `/study/known-marks/batches/`+batchID+`/undo`)

	undo := s.post("/study/known-marks/batches/"+batchID+"/undo", url.Values{
		"language": {"de"}, "back": {bookDetailURL(bookID)},
	})
	assert.Equal(t, http.StatusConflict, undo.Code)
	assert.Len(t, s.discards(), 1, "the mark stands")
}

// requireOneUnmarkEvent checks the learner has one unmark event recording the
// held-since time, the moment of the unmark and the due shift applied.
func (s *studyHarness) requireOneUnmarkEvent(heldSince, occurredAt time.Time, dueShift time.Duration) {
	s.t.Helper()
	var count int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_known_mark_event WHERE owner_id=$1 AND action='unmark'`, s.owner.ID).Scan(&count))
	require.Equal(s.t, 1, count)
	var batchID string
	var recordedHeldSince, recordedOccurredAt time.Time
	var replaced bool
	var shift pgtype.Interval
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT batch_id::text, held_since, replaced_discard, due_shift, occurred_at
  FROM study_known_mark_event WHERE owner_id=$1 AND action='unmark'`, s.owner.ID).Scan(&batchID, &recordedHeldSince, &replaced, &shift, &recordedOccurredAt))
	assert.NotEmpty(s.t, batchID)
	assert.True(s.t, heldSince.Equal(recordedHeldSince), "held since %v, want %v", recordedHeldSince, heldSince)
	assert.True(s.t, occurredAt.Equal(recordedOccurredAt), "occurred at %v, want %v", recordedOccurredAt, occurredAt)
	assert.False(s.t, replaced)
	assert.True(s.t, shift.Valid, "a studied word's unmark records the shift applied")
	assert.Equal(s.t, dueShift.Microseconds(), shift.Microseconds)
}

// Unmarking an In study word from Words in this book lifts the hold, moves its
// due date later by the time it was held, makes it due again at that new time,
// shows In study on the row and records one unmark event (ADR 0206 §5, §7).
func TestStudyUnmarkingAnInStudyWordFromWordsInThisBookShiftsItsDueAndResumesIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.introduceAllGotIt()
	target := s.word("haus")
	// Keep the other word out of Today so the unmarked word is the one served
	// when its moved due date arrives.
	s.setReviewDue("buch", berlinTime(t, 30, 9), s.clock.Now())
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	back := bookDetailURL(books[0].ID)

	markedAt := s.clock.Now()
	marked := s.post("/study/known-marks", s.knownMarkForm(target.StudyItem, back))
	require.Equal(t, http.StatusSeeOther, marked.Code, marked.Body.String())
	assert.True(t, s.progressByID(target.ID).Held)

	s.clock.Advance(30 * time.Hour)
	unmarkedAt := s.clock.Now()
	response := s.post("/study/known-marks/unmark", s.knownMarkForm(target.StudyItem, back))
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, back, location.Path)
	headword := lemmadisplay.Format("de", target.CanonicalLemma, target.UPOS)
	notice := fmt.Sprintf("Unmarked %s (noun); Study can offer it again.", headword)
	assert.Equal(t, notice, location.Query().Get("message"))

	progress := s.progressByID(target.ID)
	assert.False(t, progress.Held, "unmarking lifts the hold")
	wantDue := target.Memory.Due.Add(unmarkedAt.Sub(markedAt))
	assert.True(t, wantDue.Equal(progress.Memory.Due), "due %v, want %v", progress.Memory.Due, wantDue)
	assert.Equal(t, target.MaterialID, progress.MaterialID, "the material is kept")
	assert.Equal(t, target.LearnedMeaning, progress.LearnedMeaning, "the Learned meaning is kept")
	assert.Empty(t, s.discards(), "the Marked known row is deleted")

	page := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	row := renderedBookWordRow(t, page.Body.String(), target.CanonicalLemma)
	assert.Contains(t, row, `data-study-state>In study</span>`)
	assert.Contains(t, row, `action="/study/known-marks"`)
	assert.Contains(t, row, `aria-label="Mark as known `+headword+` (noun)"`)
	s.requireOneUnmarkEvent(markedAt, unmarkedAt, unmarkedAt.Sub(markedAt))

	// The moved due date falls on the next Study day, so the word is not served
	// on the day it would have been due before the shift, and is served again
	// when its new due date arrives.
	s.clearTodayPlan()
	assert.False(t, pageHasCard(s.page()), "the word is not served on the day it would have been due before the shift")
	s.clock.Set(wantDue)
	s.clearTodayPlan()
	assert.Equal(t, target.ID, s.currentCard().ID, "the word is served again when its moved due date arrives")
}
