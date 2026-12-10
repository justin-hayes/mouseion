package webapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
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

// reasonBooks is the library the reason names its Book from. A Book it does
// not hold is not found.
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

var newWordReasonWord = domain.StudyProgress{StudyItem: domain.WordItem("de", "anfang", "NOUN", "")}

// loadedNewWordReason is the reason loadNewWordReason gives a German word placed
// as the test says, after checking it read no language-wide reading signals.
func loadedNewWordReason(t *testing.T, placement domain.StudyPlacement) *studyCardReason {
	t.Helper()
	study := &placementStudyStore{placement: placement}
	card := &studyCardView{Introduction: true}
	require.NoError(t, newWordReasonHandler(study, newWordReasonLibrary).loadNewWordReason(t.Context(), "owner", "de", newWordReasonWord, card))
	require.Zero(t, study.signalsReads, "an introduction card places its one word; it reads no language-wide reading signals")
	return card.Reason
}

// renderedNewWordReason renders an introduction card carrying the reason, on
// the question side or with the answer shown.
func renderedNewWordReason(t *testing.T, reason *studyCardReason, showAnswer bool) string {
	t.Helper()
	view := studySessionCardView()
	view.Card.ShowAnswer = showAnswer
	view.Card.Reason = reason
	return renderStudyPage(t, view)
}

// An introduction in a reading tier says why Study offered the word (spec
// #3261): the upcoming count and the Book, in the Book's language, with the
// language-wide Lookup count when tier 1 combines the two.
func TestStudyNewWordReasonSaysWhyAReadingTierOfferedTheWord(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		placement domain.StudyPlacement
		shown     []string
		notShown  []string
	}{
		{
			name:      "a word upcoming in the Current reading names that Book",
			placement: domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 3, BookID: "book-reading"},
			shown:     []string{`Coming up 3× in <em lang="de">Study reading</em>`},
			notShown:  []string{"you looked this up"},
		},
		{
			name:      "an upcoming word looked up gives both counts",
			placement: domain.StudyPlacement{Tier: domain.StudyTierUpcomingLookedUp, UpcomingCount: 1, LookupCount: 1, BookID: "book-reading"},
			shown:     []string{`Coming up 1× in <em lang="de">Study reading</em>`, "· you looked this up 1×"},
		},
		{
			name:      "a word upcoming in another Started Book names that Book",
			placement: domain.StudyPlacement{Tier: domain.StudyTierUpcomingOther, UpcomingCount: 2, BookID: "book-other"},
			shown:     []string{`Coming up 2× in <em lang="de">Study other</em>`},
			notShown:  []string{"Study reading"},
		},
		{
			name:      "a word looked up repeatedly names no Book",
			placement: domain.StudyPlacement{Tier: domain.StudyTierLookedUp, LookupCount: 2},
			shown:     []string{"You looked this up 2×"},
			notShown:  []string{"Coming up"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reason := loadedNewWordReason(t, tc.placement)
			require.NotNil(t, reason)
			page := renderedNewWordReason(t, reason, false)
			for _, text := range tc.shown {
				require.Contains(t, page, text)
			}
			for _, text := range tc.notShown {
				require.NotContains(t, page, text)
			}
		})
	}

	t.Run("an empty language tag takes the card's language", func(t *testing.T) {
		t.Parallel()
		reason := loadedNewWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 2, BookID: "book-untagged"})
		require.NotNil(t, reason)
		require.Equal(t, "de", reason.Language)
	})
}

// The reason sits in the card's header, on the question side, so it shows
// before the answer and stays when the answer is shown.
func TestStudyNewWordReasonIsOnTheQuestionSide(t *testing.T) {
	t.Parallel()
	reason := loadedNewWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 3, BookID: "book-reading"})
	require.NotNil(t, reason)

	t.Run("the reason shows before the hidden answer", func(t *testing.T) {
		t.Parallel()
		question := renderedNewWordReason(t, reason, false)
		reasonAt := strings.Index(question, "data-study-reason")
		backAt := strings.Index(question, `<div class="study-card__back" data-study-answer hidden>`)
		require.Positive(t, reasonAt)
		require.Positive(t, backAt, "the answer is rendered hidden before Show answer")
		require.Less(t, reasonAt, backAt, "the reason is on the question side, outside the hidden answer")
	})

	t.Run("the reason stays when the answer is shown", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, renderedNewWordReason(t, reason, true), "Coming up 3× in")
	})
}

func TestStudyNewWordReasonIsLeftOffWhenNoReadingExplainsTheWord(t *testing.T) {
	t.Parallel()

	t.Run("a frequency-order word", func(t *testing.T) {
		t.Parallel()
		require.Nil(t, loadedNewWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierFrequency}))
		page := renderedNewWordReason(t, nil, false)
		require.Contains(t, page, "New word")
		require.NotContains(t, page, "data-study-reason", "the card shows no reading reason")
	})

	t.Run("a placed Book that is not found", func(t *testing.T) {
		t.Parallel()
		require.Nil(t, loadedNewWordReason(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 3, BookID: "book-missing"}),
			"the card still shows, without a reason")
	})

	t.Run("an Idiom is never placed", func(t *testing.T) {
		t.Parallel()
		study := &placementStudyStore{placement: domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 3, BookID: "book-reading"}}
		card := &studyCardView{Introduction: true}
		progress := domain.StudyProgress{StudyItem: domain.IdiomItem("de", "ins gras beissen")}
		require.NoError(t, newWordReasonHandler(study, newWordReasonLibrary).loadNewWordReason(t.Context(), "owner", "de", progress, card))
		require.Nil(t, card.Reason)
		require.Empty(t, study.placed, "Idioms take no part in the reading tiers (ADR 0156)")
	})
}

func TestStudyNewWordReasonReturnsAFailedRead(t *testing.T) {
	t.Parallel()
	failure := errors.New("database unavailable")

	t.Run("a failed placement read", func(t *testing.T) {
		t.Parallel()
		h := newWordReasonHandler(&placementStudyStore{err: failure}, newWordReasonLibrary)
		require.ErrorIs(t, h.loadNewWordReason(t.Context(), "owner", "de", newWordReasonWord, &studyCardView{}), failure)
	})

	t.Run("a failed Book read", func(t *testing.T) {
		t.Parallel()
		h := newWordReasonHandler(
			&placementStudyStore{placement: domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 3, BookID: "book-reading"}},
			reasonBooks{err: failure})
		require.ErrorIs(t, h.loadNewWordReason(t.Context(), "owner", "de", newWordReasonWord, &studyCardView{}), failure)
	})
}
