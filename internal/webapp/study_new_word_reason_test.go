package webapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// placementStudyStore places every word where the test says and counts reads of
// the language-wide reading signals, which an introduction card must not make.
type placementStudyStore struct {
	StudyStore
	placement    domain.StudyPlacement
	err          error
	placed       []domain.StudyItem
	signalsReads int
}

func (s *placementStudyStore) StudyPlacement(_ context.Context, _ string, item domain.StudyItem) (domain.StudyPlacement, error) {
	s.placed = append(s.placed, item)
	return s.placement, s.err
}

func (s *placementStudyStore) StudyReadingSignals(context.Context, string, string) (domain.StudyReadingSignals, error) {
	s.signalsReads++
	return domain.StudyReadingSignals{}, nil
}

// reasonBooks is the library the reason names its Book from.
type reasonBooks struct {
	MyBooksStore
	books map[string]domain.Book
	err   error
}

func (b reasonBooks) GetBookDetail(_ context.Context, _ string, bookID string) (domain.MyBook, error) {
	if b.err != nil {
		return domain.MyBook{}, b.err
	}
	book, ok := b.books[bookID]
	if !ok {
		return domain.MyBook{}, domain.ErrNotFound
	}
	return domain.MyBook{Book: book}, nil
}

func newWordReasonHandler(study *placementStudyStore, books reasonBooks) *Handler {
	return &Handler{services: Services{Store: StoreDependencies{Study: study, MyBooks: books}}}
}

var newWordReasonLibrary = reasonBooks{books: map[string]domain.Book{
	"book-reading":  {ID: "book-reading", Title: "Study reading", LanguageTag: "de"},
	"book-other":    {ID: "book-other", Title: "Study other", LanguageTag: "de"},
	"book-untagged": {ID: "book-untagged", Title: "Untagged"},
}}

// newWordReason is the reason loadNewWordReason gives a German word placed as
// the test says, with the question side rendered.
func newWordReason(t *testing.T, placement domain.StudyPlacement) (*studyCardReason, string) {
	t.Helper()
	study := &placementStudyStore{placement: placement}
	card := &studyCardView{Introduction: true}
	progress := domain.StudyProgress{StudyItem: domain.WordItem("de", "anfang", "NOUN", "")}
	require.NoError(t, newWordReasonHandler(study, newWordReasonLibrary).loadNewWordReason(t.Context(), "owner", "de", progress, card))
	assert.Zero(t, study.signalsReads, "an introduction card places its one word; it reads no language-wide reading signals")
	if card.Reason == nil {
		return nil, ""
	}
	view := studySessionCardView()
	view.Card.ShowAnswer = false
	view.Card.Reason = card.Reason
	return card.Reason, renderStudyPage(t, view)
}

// An introduction in a reading tier says why Study offered the word (spec
// #3261): the upcoming count and the Book, in the Book's language, with the
// language-wide Lookup count when tier 1 combines the two.
func TestStudyNewWordReasonSaysWhyAReadingTierOfferedTheWord(t *testing.T) {
	t.Parallel()

	t.Run("a word upcoming in the Current reading names that Book", func(t *testing.T) {
		t.Parallel()
		reason, page := newWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 3, BookID: "book-reading"})
		require.NotNil(t, reason)
		assert.Contains(t, page, `Coming up 3× in <em lang="de">Study reading</em>`)
		assert.NotContains(t, page, "you looked this up", "no Lookup count is claimed without one")
	})

	t.Run("an upcoming word looked up gives both counts", func(t *testing.T) {
		t.Parallel()
		_, page := newWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingLookedUp, UpcomingCount: 1, LookupCount: 1, BookID: "book-reading"})
		assert.Contains(t, page, `Coming up 1× in <em lang="de">Study reading</em>`)
		assert.Contains(t, page, "· you looked this up 1×")
	})

	t.Run("a word upcoming in another Started Book names that Book", func(t *testing.T) {
		t.Parallel()
		_, page := newWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingOther, UpcomingCount: 2, BookID: "book-other"})
		assert.Contains(t, page, `Coming up 2× in <em lang="de">Study other</em>`)
		assert.NotContains(t, page, "Study reading")
	})

	t.Run("a word looked up repeatedly names no Book", func(t *testing.T) {
		t.Parallel()
		_, page := newWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierLookedUp, LookupCount: 2})
		assert.Contains(t, page, "You looked this up 2×")
		assert.NotContains(t, page, "Coming up")
	})

	t.Run("a Book with no language tag takes the card's language", func(t *testing.T) {
		t.Parallel()
		reason, _ := newWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 2, BookID: "book-untagged"})
		require.NotNil(t, reason)
		assert.Equal(t, "de", reason.Language)
	})
}

// The reason sits in the card's header, on the question side, so it shows
// before the answer and stays when the answer is shown.
func TestStudyNewWordReasonIsOnTheQuestionSide(t *testing.T) {
	t.Parallel()
	_, question := newWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 3, BookID: "book-reading"})
	reasonAt := strings.Index(question, "data-study-reason")
	backAt := strings.Index(question, `<div class="study-card__back" data-study-answer hidden>`)
	require.Positive(t, reasonAt)
	require.Positive(t, backAt, "the answer is rendered hidden before Show answer")
	assert.Less(t, reasonAt, backAt, "the reason is on the question side, outside the hidden answer")

	view := studySessionCardView()
	view.Card.Reason = &studyCardReason{Count: 3, BookTitle: "Study reading", Language: "de"}
	assert.Contains(t, renderStudyPage(t, view), "Coming up 3× in", "the reason stays when the answer is shown")
}

func TestStudyNewWordReasonIsLeftOffWhenNoReadingExplainsTheWord(t *testing.T) {
	t.Parallel()

	t.Run("a frequency-order word", func(t *testing.T) {
		t.Parallel()
		reason, _ := newWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierFrequency})
		assert.Nil(t, reason)
	})

	t.Run("a Book that has left the library", func(t *testing.T) {
		t.Parallel()
		reason, _ := newWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 3, BookID: "book-gone"})
		assert.Nil(t, reason, "the card still shows, without a reason")
	})

	t.Run("an Idiom is never placed", func(t *testing.T) {
		t.Parallel()
		study := &placementStudyStore{placement: domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 3, BookID: "book-reading"}}
		card := &studyCardView{Introduction: true}
		progress := domain.StudyProgress{StudyItem: domain.IdiomItem("de", "ins gras beissen")}
		require.NoError(t, newWordReasonHandler(study, newWordReasonLibrary).loadNewWordReason(t.Context(), "owner", "de", progress, card))
		assert.Nil(t, card.Reason)
		assert.Empty(t, study.placed, "Idioms take no part in the reading tiers (ADR 0156)")
	})
}

func TestStudyNewWordReasonReturnsAFailedRead(t *testing.T) {
	t.Parallel()
	failure := errors.New("database unavailable")
	progress := domain.StudyProgress{StudyItem: domain.WordItem("de", "anfang", "NOUN", "")}

	placementFails := newWordReasonHandler(&placementStudyStore{err: failure}, newWordReasonLibrary)
	require.ErrorIs(t, placementFails.loadNewWordReason(t.Context(), "owner", "de", progress, &studyCardView{}), failure)

	bookFails := newWordReasonHandler(
		&placementStudyStore{placement: domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 3, BookID: "book-reading"}},
		reasonBooks{err: failure})
	require.ErrorIs(t, bookFails.loadNewWordReason(t.Context(), "owner", "de", progress, &studyCardView{}), failure)
}
