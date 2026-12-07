package webapp

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func renderPositionSummary(t *testing.T, position *domain.ReadingPosition) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, ReadingPositionSummary(position, time.Date(2026, time.March, 2, 11, 0, 0, 0, time.UTC)).Render(context.Background(), &out))
	return out.String()
}

func TestReadingPositionSummaryQuotesTheAnchoredSentence(t *testing.T) {
	t.Parallel()
	position := &domain.ReadingPosition{
		Fraction: 0.43, Source: domain.PositionSourceProgressSync, DeviceName: "Palma", RecordedAt: time.Date(2026, time.March, 2, 9, 0, 0, 0, time.UTC),
		Chapter: &domain.ChapterAnchor{UnitID: "u", Title: "Zweites Kapitel", Ordinal: 2, UnitCount: 3},
	}
	t.Run("an anchored sentence is quoted under the chapter line", func(t *testing.T) {
		position.Sentence = &domain.PositionSentence{Text: "Wer reitet so spät?", Ordinal: 1, Precision: domain.PositionPrecisionExact}
		html := renderPositionSummary(t, position)
		require.Regexp(t, `</p>\s*<blockquote class="reading-position__sentence" data-reading-sentence>Wer reitet so spät\?</blockquote>`, html)
	})
	t.Run("a long sentence is shortened at a word with an ellipsis", func(t *testing.T) {
		position.Sentence = &domain.PositionSentence{Text: strings.Repeat("Erlkönig ", 40), Ordinal: 1, Precision: domain.PositionPrecisionExact}
		require.Regexp(t, `data-reading-sentence>(Erlkönig )*Erlkönig…</blockquote>`, renderPositionSummary(t, position))
	})
	t.Run("a sentence is escaped", func(t *testing.T) {
		position.Sentence = &domain.PositionSentence{Text: "<b>x</b>", Precision: domain.PositionPrecisionExact}
		require.NotContains(t, renderPositionSummary(t, position), "<b>x</b>")
	})
	t.Run("without an anchored sentence only the chapter line shows", func(t *testing.T) {
		position.Sentence = nil
		html := renderPositionSummary(t, position)
		require.Contains(t, html, "data-reading-chapter")
		require.NotContains(t, html, "data-reading-sentence")
	})
}

// sentenceBooks is a MyBooksStore whose Book detail read carries a Reading
// position anchored to a sentence, as the Postgres store returns it.
type sentenceBooks struct{ MyBooksStore }

func (sentenceBooks) GetBookDetailWithChapter(context.Context, string, string) (domain.MyBook, error) {
	return domain.MyBook{ReadingPosition: &domain.ReadingPosition{
		Fraction: 0.43, Source: domain.PositionSourceProgressSync, DeviceName: "Palma", RecordedAt: time.Date(2026, time.March, 2, 9, 0, 0, 0, time.UTC),
		Chapter:  &domain.ChapterAnchor{UnitID: "u", Title: "Zweites Kapitel", Ordinal: 2, UnitCount: 3},
		Sentence: &domain.PositionSentence{Text: "Wer reitet so spät?", Ordinal: 1, Precision: domain.PositionPrecisionExact},
	}}, nil
}

func TestTheCurrentReadingHeroShowsTheChapterButNotTheSentence(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{Store: StoreDependencies{MyBooks: sentenceBooks{}}, Clock: time.Now}}
	book := readingBookView{BookID: "book-1"}

	require.NoError(t, h.addReadingPosition(t.Context(), "owner", &book))

	html := renderPositionSummary(t, book.Position)
	require.Contains(t, html, "data-reading-chapter")
	require.NotContains(t, html, "data-reading-sentence")
}

// classicalSentenceBooks is a MyBooksStore whose Book detail read carries the
// anchored sentence of a classical Book, which has no chapter to show.
type classicalSentenceBooks struct{ MyBooksStore }

func (classicalSentenceBooks) GetBookDetailWithChapter(context.Context, string, string) (domain.MyBook, error) {
	return domain.MyBook{ReadingPosition: &domain.ReadingPosition{
		Fraction: 0.43, Source: domain.PositionSourceProgressSync, DeviceName: "Palma", RecordedAt: time.Date(2026, time.March, 2, 9, 0, 0, 0, time.UTC),
		Sentence: &domain.PositionSentence{Text: "λέγει Κῦρος", Ordinal: 1, Precision: domain.PositionPrecisionExact},
	}}, nil
}

func TestTheCurrentReadingHeroShowsAClassicalPositionsSentence(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{Store: StoreDependencies{MyBooks: classicalSentenceBooks{}}, Clock: time.Now}}
	book := readingBookView{BookID: "book-1"}

	require.NoError(t, h.addReadingPosition(t.Context(), "owner", &book))

	html := renderPositionSummary(t, book.Position)
	require.NotContains(t, html, "data-reading-chapter", "a classical Book's file has no chapter")
	require.Contains(t, html, "data-reading-sentence", "the anchored sentence is the position the hero carries")
}
