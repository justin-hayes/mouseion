//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// bookKnownMarkForm loads the Vocabulary list with the Book selected and
// returns the rendered row control's action and fields for word, so a test
// posts the form the list actually rendered, bound to its current evidence
// revision.
func (s *studyHarness) bookKnownMarkForm(bookID string, word domain.StudyItem, wantAction string) (string, url.Values) {
	s.t.Helper()
	return s.vocabularyKnownMarkForm(bookID, nil, word, wantAction)
}

// bookBulkKnownMarkForm loads the Book's Vocabulary list and returns its
// rendered bulk form's fields with words checked, so a test posts the bulk
// control the list rendered against the page and evidence revision it showed.
func (s *studyHarness) bookBulkKnownMarkForm(bookID string, words []domain.StudyItem) url.Values {
	s.t.Helper()
	return s.bookBulkKnownMarkFormAt(bookID, nil, words)
}

// bookBulkKnownMarkFormAt is bookBulkKnownMarkForm for the list at query.
func (s *studyHarness) bookBulkKnownMarkFormAt(bookID string, query url.Values, words []domain.StudyItem) url.Values {
	s.t.Helper()
	page := getAs(s.t, s.h, vocabularyBookWordsURL(bookID, query), s.cookies).Body.String()
	_, fields := renderedFormFor(s.t, page, `id="vocabulary-known-mark-bulk"`)
	fields.Del("word")
	for _, word := range words {
		fields.Add("word", browseRowKey(word.UPOS, word.CanonicalLemma, word.LexicalDiscriminator))
	}
	return fields
}

// vocabularyKnownMarkForm loads the Vocabulary list for Book (with the Book
// selected and query applied) and returns the rendered row control's action
// and fields for word, so a test posts the form the list actually rendered,
// bound to its current evidence revision.
func (s *studyHarness) vocabularyKnownMarkForm(bookID string, query url.Values, word domain.StudyItem, wantAction string) (string, url.Values) {
	s.t.Helper()
	page := getAs(s.t, s.h, vocabularyBookWordsURL(bookID, query), s.cookies).Body.String()
	key := browseRowKey(word.UPOS, word.CanonicalLemma, word.LexicalDiscriminator)
	action, fields := renderedFormFor(s.t, page, `name="word" value="`+key+`"`)
	require.Equal(s.t, wantAction, action)
	return action, fields
}

// vocabularyBulkKnownMarkForm loads the Book's Vocabulary list and returns its
// rendered bulk form's fields with words checked, so a test posts the bulk
// control the list rendered against the page and evidence revision it showed.
func (s *studyHarness) vocabularyBulkKnownMarkForm(bookID string, words []domain.StudyItem) url.Values {
	s.t.Helper()
	page := getAs(s.t, s.h, vocabularyBookWordsURL(bookID, nil), s.cookies).Body.String()
	_, fields := renderedFormFor(s.t, page, `id="vocabulary-known-mark-bulk"`)
	fields.Del("word")
	for _, word := range words {
		fields.Add("word", browseRowKey(word.UPOS, word.CanonicalLemma, word.LexicalDiscriminator))
	}
	return fields
}

// vocabularyBookCoverage reads the Book's coverage counts from the durable
// Vocabulary Browse inventory counts and Study progress the Reading and Book
// pages show.
func vocabularyBookCoverage(t *testing.T, s *studyHarness, bookID string) domain.MyBook {
	t.Helper()
	browse, err := s.store.ListMyBooksBrowse(s.ctx, s.owner.ID, "", "de", "", false, 0, 25)
	require.NoError(t, err)
	for _, book := range browse.Items {
		if book.Book.ID == bookID {
			return book
		}
	}
	require.FailNow(t, "Book not found in the learner's books", bookID)
	return domain.MyBook{}
}

// vocabularyBookMatureFigure is the Book's Mature coverage percentage as the
// Book detail page's key figure shows it.
func vocabularyBookMatureFigure(t *testing.T, s *studyHarness, bookID string) string {
	t.Helper()
	return myBookComprehension(vocabularyBookCoverage(t, s, bookID)).MatureText
}

// knownMarkEvidence reads the language's Study evidence page, where the
// remaining mark and unmark events are listed newest first.
func (s *studyHarness) knownMarkEvidence() string {
	s.t.Helper()
	page := getAs(s.t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(s.t, http.StatusOK, page.Code, page.Body.String())
	return page.Body.String()
}

func (s *studyHarness) requireOneMarkEvent() {
	s.t.Helper()
	body := s.knownMarkEvidence()
	assert.Equal(s.t, 1, strings.Count(body, "data-study-known-mark"))
	assert.Contains(s.t, body, "<td>Marked known</td>")
	assert.NotContains(s.t, body, "Marked known (was Discarded)")
}

func (s *studyHarness) requireOneMarkEventReplacingDiscard() {
	s.t.Helper()
	body := s.knownMarkEvidence()
	assert.Equal(s.t, 1, strings.Count(body, "data-study-known-mark"))
	assert.Contains(s.t, body, "<td>Marked known (was Discarded)</td>")
}

// Marking a word in today's Daily plan from Vocabulary with the Book selected
// removes its plan entry with marked_known without replacing it, serves it no
// more that day or the next, keeps its progress, shows Marked known on the row
// and in the state filter, raises the Book's coverage figure, and records one
// mark event (ADR 0206 §3, §4, §7).
func TestStudyMarkingAPlannedWordKnownFromVocabulary(t *testing.T) {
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

	before := vocabularyBookMatureFigure(t, s, bookID)
	markedAt := s.clock.Now()
	action, fields := s.vocabularyKnownMarkForm(bookID, url.Values{"q": {card.CanonicalLemma}}, card.StudyItem, "/study/known-marks")
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", location.Path)
	assert.Equal(t, bookID, location.Query().Get("book"))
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

	redirectPage := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, redirectPage.Code, redirectPage.Body.String())
	body := redirectPage.Body.String()
	assert.Contains(t, body, notice)
	row := renderedVocabularyRow(t, body, card.CanonicalLemma)
	assert.Contains(t, row, `data-study-state>Marked known</span>`)
	assert.Contains(t, row, `action="/study/known-marks/unmark"`, "a Marked known row offers Unmark")

	current := s.currentCard()
	assert.NotEqual(t, card.ID, current.ID, "Today serves the other planned word")
	assert.NotEqual(t, card.CanonicalLemma, current.CanonicalLemma)

	filtered := getAs(t, s.h, vocabularyBookWordsURL(bookID, url.Values{"state": {"marked-known"}}), s.cookies)
	require.Equal(t, http.StatusOK, filtered.Code)
	assert.Contains(t, filtered.Body.String(), `data-study-state>Marked known</span>`)
	assert.Equal(t, "1 word · Page 1 of 1 · Marked known", vocabularyFilterHeadingText(filtered.Body.String()))

	after := vocabularyBookMatureFigure(t, s, bookID)
	counts := map[string]float64{"haus": 3, "buch": 2}
	wantMature := fmt.Sprintf("%.1f%%", counts[card.CanonicalLemma]/5*100)
	assert.NotEqual(t, before, after, "marking raises the Book's Mature coverage")
	assert.Equal(t, wantMature, after)
	s.requireOneMarkEvent()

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

// Marking an In study word known from Vocabulary with the Book selected holds
// it with its progress kept and gives it no reviews on the next Study day
// (ADR 0206 §4).
func TestStudyMarkingAnInStudyWordKnownFromVocabularyGetsNoReviews(t *testing.T) {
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

	action, fields := s.vocabularyKnownMarkForm(bookID, nil, target.StudyItem, "/study/known-marks")
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	progress := s.progressByID(target.ID)
	assert.True(t, progress.Held)
	assert.Equal(t, target.MaterialID, progress.MaterialID, "the material is kept")
	assert.Equal(t, target.LearnedMeaning, progress.LearnedMeaning, "the Learned meaning is kept")
	assert.True(t, target.Memory.Due.Equal(progress.Memory.Due))
	list := getAs(t, s.h, vocabularyBookWordsURL(bookID, nil), s.cookies).Body.String()
	assert.Contains(t, renderedVocabularyRow(t, list, "haus"), `data-study-state>Marked known</span>`)

	s.clock.Set(berlinTime(t, 26, 9))
	card := s.currentCard()
	assert.NotEqual(t, "haus", card.CanonicalLemma, "the marked in-study word gets no review")
	assert.Len(t, s.reviewLog(target.ID), 1, "a Marked known word writes no review log")
	nextPlan := s.dayPlan("de", "2026-11-26")
	for _, item := range nextPlan.Items {
		assert.NotEqual(t, target.StudyItem, item.Item)
	}
	s.requireOneMarkEvent()
}

// Discarding an In study word on its review, waiting a known duration, and
// marking it known from Vocabulary with the Book selected replaces its
// Discard: the row shows Marked known and not Discarded, its coverage tokens
// count as covered and stay in the total, the Corpus and overview count no
// Discard, and the mark event records the replacement and the Discard's hold
// start (ADR 0206 §3, §5, §6, §7).
func TestStudyMarkingADiscardedWordKnownFromVocabularyReplacesItsDiscard(t *testing.T) {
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
	list := vocabularyBookWordsURL(bookID, nil)

	discarded := getAs(t, s.h, list, s.cookies).Body.String()
	discardedRow := renderedVocabularyRow(t, discarded, card.CanonicalLemma)
	assert.Contains(t, discardedRow, `data-study-state>Discarded</span>`)
	assert.Contains(t, discardedRow, `action="/study/discards/`+discards[0].ID+`/restore"`)
	discardedCoverage := vocabularyBookCoverage(t, s, bookID)
	assert.Equal(t, "0.0%", myBookComprehension(discardedCoverage).MatureText)
	assert.Equal(t, "0 of "+readingCoverageCount(total-occurrences)+" occurrences", bookMatureOccurrencesText(discardedCoverage), "a Discarded word leaves the total")

	// Wait a known duration; the Discard stays the start of the hold.
	s.clock.Set(discardAt.Add(3 * time.Hour))
	action, fields := s.vocabularyKnownMarkForm(bookID, nil, card.StudyItem, "/study/known-marks")
	response = s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", location.Path)
	assert.Equal(t, bookID, location.Query().Get("book"))
	headword := lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)
	notice := fmt.Sprintf("Marked %s (noun) known everywhere in German.", headword)
	assert.Equal(t, notice, location.Query().Get("message"), "the notice wording is unchanged")

	after := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, after.Code)
	body := after.Body.String()
	row := renderedVocabularyRow(t, body, card.CanonicalLemma)
	assert.Contains(t, row, `data-study-state>Marked known</span>`)
	assert.NotContains(t, row, `data-study-state>Discarded`)
	assert.NotContains(t, row, `/restore`)
	assert.Contains(t, row, `action="/study/known-marks/unmark"`, "a Marked known row offers Unmark")
	covered := vocabularyBookCoverage(t, s, bookID)
	wantMature := fmt.Sprintf("%.1f%%", float64(occurrences)/float64(total)*100)
	assert.Equal(t, wantMature, myBookComprehension(covered).MatureText, "Marked known tokens count as covered")
	assert.Equal(t, readingCoverageCount(occurrences)+" of "+readingCoverageCount(total)+" occurrences", bookMatureOccurrencesText(covered), "the tokens stay in the total")

	assert.Contains(t, s.detailsPage("de"), `aria-label="Discarded words in German, none"`)
	assert.Contains(t, getAs(t, s.h, "/de/corpus/held", s.cookies).Body.String(), "Nothing is discarded.")

	stored := s.discards()
	require.Len(t, stored, 1)
	assert.Equal(t, discards[0].ID, stored[0].ID, "the Discard row is replaced in place")
	assert.Equal(t, domain.StudyDiscardMarkedKnown, stored[0].Disposition)
	assert.True(t, discardAt.Equal(stored[0].DiscardedAt), "the hold starts at the Discard")
	assert.False(t, stored[0].DispositionAt.IsZero(), "the mark records when it took its disposition")
	assert.False(t, stored[0].DispositionAt.Before(discards[0].DispositionAt), "the mark's disposition time is not before the Discard's")
	s.requireOneMarkEventReplacingDiscard()
}

// Marking a mixed page of a Book's Vocabulary words known marks every
// non-Discarded word in one batch, skips the Discarded word with a count in
// the notice, and one Undo restores every marked word's prior state while
// leaving the Discard unchanged (ADR 0206 §6, §8).
func TestStudyBulkMarkingWordsKnownFromVocabularySkipsADiscardedWordAndUndoesTheBatch(t *testing.T) {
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
	list := vocabularyBookWordsURL(bookID, nil)
	before := getAs(t, s.h, list, s.cookies).Body.String()
	assert.Contains(t, renderedVocabularyRow(t, before, matureLemma), `data-study-state>Mature</span>`)
	assert.Contains(t, renderedVocabularyRow(t, before, inStudyLemma), `data-study-state>In study</span>`)
	assert.Contains(t, renderedVocabularyRow(t, before, notIntroduced), `data-study-state>Not yet introduced</span>`)
	assert.Contains(t, renderedVocabularyRow(t, before, discardedLemma), `data-study-state>Discarded</span>`)

	words := []domain.StudyItem{
		domain.WordItem("de", matureLemma, upos[matureLemma], ""),
		domain.WordItem("de", inStudyLemma, upos[inStudyLemma], ""),
		domain.WordItem("de", notIntroduced, upos[notIntroduced], ""),
		domain.WordItem("de", discardedLemma, upos[discardedLemma], ""),
	}
	response := s.post("/study/known-marks", s.vocabularyBulkKnownMarkForm(bookID, words))
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", location.Path)
	assert.Equal(t, bookID, location.Query().Get("book"))
	assert.Equal(t, "Marked 3 words known. 1 Discarded word skipped", location.Query().Get("message"))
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
	assert.Contains(t, body, "Marked 3 words known. 1 Discarded word skipped")
	assert.Contains(t, body, `id="vocabulary-known-mark-undo"`)
	for _, lemma := range []string{matureLemma, inStudyLemma, notIntroduced} {
		assert.Contains(t, renderedVocabularyRow(t, body, lemma), `data-study-state>Marked known</span>`, lemma)
	}
	assert.Contains(t, renderedVocabularyRow(t, body, discardedLemma), `data-study-state>Discarded</span>`)

	undo := s.post("/study/known-marks/batches/"+batchID+"/undo", url.Values{"language": {"de"}, "back": {list}})
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", undoLocation.Path)
	assert.Equal(t, bookID, undoLocation.Query().Get("book"))
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
	after := s.discards()
	require.Len(t, after, 1, "Undo removes the marks and leaves the Discard")
	assert.Equal(t, discard.ID, after[0].ID)
	assert.Equal(t, domain.StudyDiscardDiscarded, after[0].Disposition)
	assert.True(t, discardAt.Equal(after[0].DiscardedAt))

	restored := getAs(t, s.h, list, s.cookies).Body.String()
	assert.Contains(t, renderedVocabularyRow(t, restored, matureLemma), `data-study-state>Mature</span>`)
	assert.Contains(t, renderedVocabularyRow(t, restored, inStudyLemma), `data-study-state>In study</span>`)
	assert.Contains(t, renderedVocabularyRow(t, restored, notIntroduced), `data-study-state>Not yet introduced</span>`)
	assert.Contains(t, renderedVocabularyRow(t, restored, discardedLemma), `data-study-state>Discarded</span>`)
}

// Marking a word in today's Daily plan known from Vocabulary with the Book
// selected returns to the list with the notice and Undo, and Undo reverses the
// mark, restoring the plan entry in its original place and Today's card
// (ADR 0206 §8).
func TestStudyMarkingAPlannedWordKnownFromVocabularyCanBeUndone(t *testing.T) {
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
	action, fields := s.vocabularyKnownMarkForm(bookID, url.Values{"q": {card.CanonicalLemma}}, card.StudyItem, "/study/known-marks")
	back := fields.Get("back")

	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", location.Path)
	assert.Equal(t, bookID, location.Query().Get("book"))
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
	assert.Contains(t, body, `id="vocabulary-known-mark-undo"`)
	assert.Contains(t, body, `action="/study/known-marks/batches/`+batchID+`/undo"`)
	assert.Contains(t, body, `>Undo</button>`)
	assert.Contains(t, body, `name="back" value="/de/corpus/vocabulary?book=`+bookID+`&amp;q=`+card.CanonicalLemma)
	undoAction, undoFields := renderedFormFor(t, body, `id="vocabulary-known-mark-undo"`)
	assert.Equal(t, "/study/known-marks/batches/"+batchID+"/undo", undoAction)
	assert.Equal(t, back, undoFields.Get("back"))

	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", undoLocation.Path)
	assert.Equal(t, bookID, undoLocation.Query().Get("book"))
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

	undonePage := getAs(t, s.h, undoLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, undonePage.Code)
	assert.Contains(t, undonePage.Body.String(), "Undone.")
	assert.NotContains(t, undonePage.Body.String(), `id="vocabulary-known-mark-undo"`)
}

// A graded review after a mark closes its Undo window: the Vocabulary list
// offers no Undo and posting the Undo is refused (ADR 0206 §8).
func TestStudyMarkingAPlannedWordKnownFromVocabularyUndoIsGoneAfterAGradedReview(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.page()
	card := s.currentCard()
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	bookID := books[0].ID
	action, fields := s.vocabularyKnownMarkForm(bookID, nil, card.StudyItem, "/study/known-marks")
	response := s.post(action, fields)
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

	list := vocabularyBookWordsURL(bookID, url.Values{"known_batch": {batchID}})
	after := getAs(t, s.h, list, s.cookies)
	require.Equal(t, http.StatusOK, after.Code)
	body := after.Body.String()
	assert.NotContains(t, body, `id="vocabulary-known-mark-undo"`)
	assert.NotContains(t, body, `/study/known-marks/batches/`+batchID+`/undo`)

	undo := s.post("/study/known-marks/batches/"+batchID+"/undo", url.Values{
		"language": {"de"}, "back": {vocabularyURL("de", vocabularyAddress{Books: []string{bookID}})},
	})
	assert.Equal(t, http.StatusConflict, undo.Code)
	assert.Len(t, s.discards(), 1, "the mark stands")
}

// requireOneUnmarkEvent checks the Study evidence page lists the Unmarked
// event beside the standing mark.
func (s *studyHarness) requireOneUnmarkEvent() {
	s.t.Helper()
	body := s.knownMarkEvidence()
	assert.Equal(s.t, 1, strings.Count(body, "<td>Unmarked</td>"))
	assert.Equal(s.t, 2, strings.Count(body, "data-study-known-mark"))
}

// Unmarking an In study word from Vocabulary with the Book selected lifts the
// hold, moves its due date later by the time it was held, makes it due again
// at that new time, shows In study on the row and records one unmark event
// (ADR 0206 §5, §7).
func TestStudyUnmarkingAnInStudyWordFromVocabularyShiftsItsDueAndResumesIt(t *testing.T) {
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
	bookID := books[0].ID

	markedAt := s.clock.Now()
	markAction, markFields := s.vocabularyKnownMarkForm(bookID, nil, target.StudyItem, "/study/known-marks")
	marked := s.post(markAction, markFields)
	require.Equal(t, http.StatusSeeOther, marked.Code, marked.Body.String())
	assert.True(t, s.progressByID(target.ID).Held)

	s.clock.Advance(30 * time.Hour)
	unmarkedAt := s.clock.Now()
	unmarkAction, unmarkFields := s.vocabularyKnownMarkForm(bookID, nil, target.StudyItem, "/study/known-marks/unmark")
	response := s.post(unmarkAction, unmarkFields)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", location.Path)
	assert.Equal(t, bookID, location.Query().Get("book"))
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
	row := renderedVocabularyRow(t, page.Body.String(), target.CanonicalLemma)
	assert.Contains(t, row, `data-study-state>In study</span>`)
	assert.Contains(t, row, `action="/study/known-marks"`)
	assert.Contains(t, row, `aria-label="Mark as known for recognition `+headword+` (noun)"`)
	s.requireOneUnmarkEvent()

	// The moved due date falls on the next Study day, so the word is not served
	// on the day it would have been due before the shift, and is served again
	// when its new due date arrives.
	s.clearTodayPlan()
	assert.False(t, pageHasCard(s.page()), "the word is not served on the day it would have been due before the shift")
	s.clock.Set(wantDue)
	s.clearTodayPlan()
	assert.Equal(t, target.ID, s.currentCard().ID, "the word is served again when its moved due date arrives")
}

// Mark, bulk Mark, Unmark and Undo forms left open from the retired Book word
// list are refused before anything is written: each answers 400 with the
// word-list refusal message and Corpus as the current destination, and leaves
// the word, its progress, the held rows and the batch unchanged (ADR 0208 §5;
// ADR 0206 §§7-9).
func TestBookDetailMarkFormsAreRefused(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.take()
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	bookID := books[0].ID
	bookBack := bookDetailURL(bookID)
	haus := s.word("haus").StudyItem
	buch := s.word("buch").StudyItem
	hausKey := browseRowKey(haus.UPOS, haus.CanonicalLemma, haus.LexicalDiscriminator)
	buchKey := browseRowKey(buch.UPOS, buch.CanonicalLemma, buch.LexicalDiscriminator)

	markEvents := func() int {
		return strings.Count(s.knownMarkEvidence(), "data-study-known-mark")
	}
	refused := func(t *testing.T, path string, form url.Values) {
		t.Helper()
		beforeProgress, beforeDiscards, beforeEvents := s.progress(), s.discards(), markEvents()
		response := s.post(path, form)
		require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		body := response.Body.String()
		assert.Empty(t, response.Header().Get("Location"))
		assert.Contains(t, body, "This form did not come from a word list in this language. Nothing was changed.")
		assert.Contains(t, body, `data-navigation-context="corpus"`)
		assert.Contains(t, body, `id="known-mark-refused-back"`)
		assert.Contains(t, body, `href="/de/corpus/held#study-known-marks-heading"`)
		assert.Equal(t, beforeProgress, s.progress(), "the word and its progress are unchanged")
		assert.Equal(t, beforeDiscards, s.discards(), "the held rows are unchanged")
		assert.Equal(t, beforeEvents, markEvents(), "no mark or unmark event is recorded")
	}

	t.Run("a single Mark", func(t *testing.T) {
		refused(t, "/study/known-marks", url.Values{
			"language": {"de"}, "back": {bookBack}, "word": {hausKey}, "scope": {"row"},
		})
	})
	t.Run("a bulk Mark", func(t *testing.T) {
		refused(t, "/study/known-marks", url.Values{
			"language": {"de"}, "back": {bookBack}, "word": {hausKey, buchKey}, "scope": {"page"},
		})
	})

	markAction, markFields := s.vocabularyKnownMarkForm(bookID, nil, haus, "/study/known-marks")
	marked := s.post(markAction, markFields)
	require.Equal(t, http.StatusSeeOther, marked.Code, marked.Body.String())
	markedLocation, err := url.Parse(marked.Header().Get("Location"))
	require.NoError(t, err)
	batchID := markedLocation.Query().Get("known_batch")
	require.NotEmpty(t, batchID)
	require.True(t, s.progressByID(s.word("haus").ID).Held, "the Vocabulary Mark holds the word")

	t.Run("an Unmark", func(t *testing.T) {
		refused(t, "/study/known-marks/unmark", url.Values{
			"language": {"de"}, "back": {bookBack}, "word": {hausKey}, "scope": {"row"},
		})
	})
	t.Run("an Undo", func(t *testing.T) {
		refused(t, "/study/known-marks/batches/"+batchID+"/undo", url.Values{
			"language": {"de"}, "back": {bookBack},
		})
		_, undoable, err := s.store.StudyKnownMarkBatchUndoable(s.ctx, s.owner.ID, batchID)
		require.NoError(t, err)
		assert.True(t, undoable, "the refused Undo leaves the batch undoable")
	})
	t.Run("an Undo of a closed batch", func(t *testing.T) {
		other := s.currentCard()
		s.grade(other, "got-it")
		_, undoable, err := s.store.StudyKnownMarkBatchUndoable(s.ctx, s.owner.ID, batchID)
		require.NoError(t, err)
		require.False(t, undoable, "a later Study action closes the Undo window")
		refused(t, "/study/known-marks/batches/"+batchID+"/undo", url.Values{
			"language": {"de"}, "back": {bookBack},
		})
		_, undoable, err = s.store.StudyKnownMarkBatchUndoable(s.ctx, s.owner.ID, batchID)
		require.NoError(t, err)
		assert.False(t, undoable, "the refused Undo leaves the batch closed")
	})
	require.True(t, s.progressByID(s.word("haus").ID).Held, "the word stays Marked known")
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
}
