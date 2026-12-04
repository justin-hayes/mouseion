//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) boostBook(book domain.Book) (location string, status int) {
	s.t.Helper()
	response := s.post("/books/"+book.ID+"/boost", url.Values{"return_to": {"/books/" + book.ID}})
	return response.Header().Get("Location"), response.Code
}

func (s *studyHarness) boosts(book domain.Book) []domain.BoostProgress {
	s.t.Helper()
	boosts, err := s.store.ListStudyBoostsForBook(s.ctx, s.owner.ID, book.ID, nil)
	require.NoError(s.t, err)
	return boosts
}

func (s *studyHarness) bookPage(book domain.Book) string {
	s.t.Helper()
	return getAs(s.t, s.h, "/books/"+book.ID, s.cookies).Body.String()
}

// Boosting a Book takes no confirmation: the Book's words are recorded at once,
// the page returns with how many, and its detail lists the Boost with progress.
func TestBoostBookRecordsItsWordsAndListsThemOnBookDetail(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 1})
	assert.NotContains(t, s.bookPage(book), "data-book-boost", "no Boost yet")

	location, status := s.boostBook(book)
	assert.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/books/"+book.ID+"?message=Boosted+3+words.", location)
	boosts := s.boosts(book)
	require.Len(t, boosts, 1)
	assert.Equal(t, domain.BoostProgress{ID: boosts[0].ID, Language: "de", BookID: book.ID, CreatedAt: boosts[0].CreatedAt, Done: 0, Total: 3}, boosts[0])

	page := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, page, "Boosted 3 words.")
	assert.Contains(t, page, "0 of 3")
}

func TestBoostBookNeverListsADiscardedWord(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.take()
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	require.Len(t, s.progress(), 1)

	book := s.seedBook("later",
		testutil.CorpusWord{Lemma: card.CanonicalLemma, UPOS: card.UPOS, Occurrences: 9},
		testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "kind", UPOS: "NOUN", Occurrences: 1})
	location, status := s.boostBook(book)
	assert.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/books/"+book.ID+"?message=Boosted+2+words.", location, "the discarded word, though the most frequent, is skipped for the next ones")
}

func TestBoostBookIsRefusedWhenNothingIsLeftAndRecordsNothing(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)

	location, status := s.boostBook(book)
	assert.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/books/"+book.ID+"?error=Every+word+of+this+Book+is+already+in+study.", location)
	assert.Len(t, s.boosts(book), 1, "a refusal records nothing")
	assert.Contains(t, getAs(t, s.h, location, s.cookies).Body.String(), "Every word of this Book is already in study.")
}

func TestBoostBookIsRefusedWhenTheBookIsNotInReading(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.NoError(t, s.store.RemoveBookFromMyBooks(s.ctx, s.owner.ID, book.ID))

	location, status := s.boostBook(book)
	assert.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/reading?error=This+Book+is+not+in+Reading.", location, "the Book's page is gone, so Reading shows the reason")
	assert.Contains(t, getAs(t, s.h, location, s.cookies).Body.String(), "This Book is not in Reading.")
	assert.Empty(t, s.boosts(book))
}

func TestBoostBookNeedsACSRFTokenAndAKnownBook(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	response := perform(t, s.h, http.MethodPost, "/books/"+book.ID+"/boost", url.Values{}, s.cookies)
	assert.Equal(t, http.StatusForbidden, response.Code)
	assert.Empty(t, s.boosts(book), "a forged request records nothing")

	assert.Equal(t, http.StatusNotFound, s.post("/books/00000000-0000-0000-0000-000000000000/boost", url.Values{}).Code)
}

// A Boost follows the language's idiom switch: with it on the Book's ready Idiom
// is listed with its words; with it off the Boost lists words only.
func TestBoostBookListsIdiomsOnlyWhileTheIdiomSwitchIsOn(t *testing.T) {
	t.Parallel()
	s, on := idiomTodayHarness(t)
	var book domain.Book
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT id::text, owner_id::text, title FROM books WHERE owner_id=$1 AND title='Study reading'`, s.owner.ID).Scan(&book.ID, &book.OwnerID, &book.Title))

	on.Store(false)
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	boosts := s.boosts(book)
	require.Len(t, boosts, 1)
	assert.Equal(t, 2, boosts[0].Total, "words only while the switch is off")

	on.Store(true)
	location, status := s.boostBook(book)
	assert.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/books/"+book.ID+"?message=Boosted+1+word.", location, "the Idiom is the only item left")
	var idioms int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_boost_item WHERE owner_id=$1 AND item_kind='idiom' AND canonical_lemma='mit dem haus'`, s.owner.ID).Scan(&idioms))
	assert.Equal(t, 1, idioms)
}

// Boosting from the hero takes no confirmation and returns to Reading with the
// same message and refusal as Book detail; the hero then lists the Boost's
// progress.
func TestReadingHeroBoostsTheCurrentReadingAndReturnsToReading(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("hero",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, book.ID)

	page := getAs(t, s.h, "/de/reading", s.cookies).Body.String()
	assert.Contains(t, page, `action="/books/`+book.ID+`/boost"`, "the hero offers Boost")
	assert.NotContains(t, page, "data-current-reading-boost", "no active Boost, no progress line")

	// The hero's form carries no return_to, so the action returns to Reading.
	boosted := s.post("/books/"+book.ID+"/boost", url.Values{})
	require.Equal(t, http.StatusSeeOther, boosted.Code)
	location := boosted.Header().Get("Location")
	assert.Equal(t, "/de/reading?message=Boosted+2+words.", location)
	page = getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, page, "Boosted 2 words.")
	assert.Contains(t, page, "Boost: 0 of 2")

	refused := s.post("/books/"+book.ID+"/boost", url.Values{})
	require.Equal(t, http.StatusSeeOther, refused.Code)
	location = refused.Header().Get("Location")
	assert.Equal(t, "/de/reading?error=Every+word+of+this+Book+is+already+in+study.", location)
	assert.Contains(t, getAs(t, s.h, location, s.cookies).Body.String(), "Every word of this Book is already in study.")
	assert.Len(t, s.boosts(book), 1, "a refusal records nothing")
}

// A Book in Reading offers Boost whatever its state, so the refusal for a Book
// with no Book language or no current analysis is shown with its reason.
func TestBoostBookShowsTheReasonForABookWithoutALanguage(t *testing.T) {
	t.Parallel()
	assertBoostBookRefusedWithReason(t,
		`UPDATE books SET language_state='unknown', language_tag=NULL WHERE owner_id=$1 AND id=$2`,
		"This Book has no language yet.")
}

func TestBoostBookShowsTheReasonForABookWithoutACurrentAnalysis(t *testing.T) {
	t.Parallel()
	assertBoostBookRefusedWithReason(t,
		`DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`,
		"This Book has no completed analysis yet.")
}

// assertBoostBookRefusedWithReason seeds a Book in Reading, applies breakBook
// (bound to the owner and Book IDs), and checks that Boost is still offered but
// refused with reason and records nothing.
func assertBoostBookRefusedWithReason(t *testing.T, breakBook, reason string) {
	t.Helper()
	s := newStudyHarness(t)
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	_, err := s.store.Pool().Exec(s.ctx, breakBook, s.owner.ID, book.ID)
	require.NoError(t, err)
	assert.Contains(t, s.bookPage(book), "data-boost-book", "the action is offered for every Book in Reading")

	location, status := s.boostBook(book)
	assert.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/books/"+book.ID+"?error="+url.QueryEscape(reason), location)
	assert.Contains(t, getAs(t, s.h, location, s.cookies).Body.String(), reason)
	assert.Empty(t, s.boosts(book))
}

// Boosting is allowed in a language that is not Acquiring; the message says the
// Boost is waiting.
func TestBoostMessageSaysWaitingWhenTheLanguageIsNotAcquiring(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("waiting", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	// The stored display name is not shown: the learner sees the English name.
	_, err := s.store.PutSupportedLanguage(s.ctx, "de", "Deutsch")
	require.NoError(t, err)
	s.setStatus(domain.StudyStatusMaintaining)

	location, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/books/"+book.ID+"?message=Boosted+1+word.+Waiting%3A+German+is+Maintaining.", location)
	require.Len(t, s.boosts(book), 1)
}

// A Calibre-pushed language is stored under its code, with no display name; the
// waiting message still names it in English.
func TestBoostMessageNamesACodeStoredLanguageInEnglish(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("waiting", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	s.setStatus(domain.StudyStatusMaintaining)

	location, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/books/"+book.ID+"?message=Boosted+1+word.+Waiting%3A+German+is+Maintaining.", location)
}

// A Classical language is named in English in the waiting message.
func TestBoostMessageNamesAClassicalLanguageInEnglish(t *testing.T) {
	t.Parallel()
	s := newGreekStudyHarness(t)
	book := s.seedBookIn("grc", "anabasis", testutil.CorpusWord{Lemma: greekStudyLemma, UPOS: "NOUN", Occurrences: 3})
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "grc", domain.StudyStatusMaintaining, s.clock.Now()))

	location, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/books/"+book.ID+"?message=Boosted+1+word.+Waiting%3A+Ancient+Greek+is+Maintaining.", location)
}

// nameGerman gives German its display name, as a deployment's supported
// languages do.
func (s *studyHarness) nameGerman() {
	s.t.Helper()
	_, err := s.store.PutSupportedLanguage(s.ctx, "de", "German")
	require.NoError(s.t, err)
}

// The Current reading hero's Boost returns to Reading with the same waiting
// message.
func TestReadingHeroBoostMessageSaysWaitingWhenTheLanguageIsNotAcquiring(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("hero", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	s.nameGerman()
	s.setStatus(domain.StudyStatusPaused)

	boosted := s.post("/books/"+book.ID+"/boost", url.Values{})
	require.Equal(t, http.StatusSeeOther, boosted.Code)
	location := boosted.Header().Get("Location")
	assert.Equal(t, "/de/reading?message=Boosted+1+word.+Waiting%3A+German+is+Paused.", location)
	assert.Contains(t, getAs(t, s.h, location, s.cookies).Body.String(), "Waiting: German is Paused.")
}
