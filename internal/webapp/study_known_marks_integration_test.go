//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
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

var bookMatureFigurePattern = regexp.MustCompile(`data-comprehension-mature>([^<]+)</dd>`)

func bookMatureFigure(t *testing.T, body string) string {
	t.Helper()
	match := bookMatureFigurePattern.FindStringSubmatch(body)
	require.NotNil(t, match, "Book detail shows the Mature coverage figure")
	return match[1]
}

func (s *studyHarness) requireOneMarkEvent(heldSince time.Time) {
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
	assert.False(s.t, replaced)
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
	assert.NotContains(t, row, `<form`, "a Marked known row offers no edit in this slice")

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
