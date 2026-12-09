package webapp

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/studycard"
	"github.com/stretchr/testify/require"
)

// idiomStudyPage renders an Idiom card whose front is the given sentence and
// matched forms, the way Study builds one.
func idiomStudyPage(sentence string, forms []string) studyPageView {
	const translation = "the idiom's translation"
	face := cardFace{Translation: translation, TranslationHTML: studycard.HighlightEnglishTargets(translation, nil, "")}
	face.markIdiom(sentence, forms)
	return studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		Card: &studyCardView{cardFace: face},
	}
}

func TestStudyIdiomCardShowsItsSentenceAsSourceLines(t *testing.T) {
	t.Parallel()

	t.Run("a multi-line Idiom card renders one block per source line", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, idiomStudyPage("Er geht\nmit dem Haus.", []string{"mit", "dem", "Haus"}))

		require.Equal(t, 2, strings.Count(page, `class="study-card__source-line"`), "one block per source line")
		require.Contains(t, page, `<span class="study-card__source-line">Er geht</span>`)
		require.Contains(t, page, `<span class="study-card__source-line"><mark class="study-card__target"><strong>mit</strong></mark> <mark class="study-card__target"><strong>dem</strong></mark> <mark class="study-card__target"><strong>Haus</strong></mark>.</span>`)
	})

	t.Run("matched words on either side of a break stay in their own line", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, idiomStudyPage("Er geht mit\ndem Haus.", []string{"mit", "dem", "Haus"}))

		require.Equal(t, 2, strings.Count(page, `class="study-card__source-line"`))
		require.Contains(t, page, `<span class="study-card__source-line">Er geht <mark class="study-card__target"><strong>mit</strong></mark></span>`)
		require.Contains(t, page, `<span class="study-card__source-line"><mark class="study-card__target"><strong>dem</strong></mark> <mark class="study-card__target"><strong>Haus</strong></mark>.</span>`)
	})

	t.Run("a matched segment that crosses a break is emphasized on both lines", func(t *testing.T) {
		t.Parallel()
		view := studyPageView{
			Language: "de", LanguageLabel: "German", Available: true,
			Card: &studyCardView{cardFace: cardFace{
				Idiom: true,
				Segments: []sentenceSegment{
					{Text: "Er geht "},
					{Text: "mit\ndem", Marked: true},
					{Text: " Haus."},
				},
			}},
		}
		page := renderStudyPage(t, view)

		require.Equal(t, 2, strings.Count(page, `class="study-card__source-line"`))
		require.Contains(t, page, `<span class="study-card__source-line">Er geht <mark class="study-card__target"><strong>mit</strong></mark></span>`)
		require.Contains(t, page, `<span class="study-card__source-line"><mark class="study-card__target"><strong>dem</strong></mark> Haus.</span>`)
		require.NotContains(t, page, "<mark class=\"study-card__target\"><strong>mit\ndem</strong></mark>", "no break inside the emphasis markup")
	})

	t.Run("a no-break Idiom card keeps the shipped inline markup exactly", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, idiomStudyPage("Er geht mit dem Haus.", []string{"mit", "dem", "Haus"}))

		requireSentenceMarkup(t, page, `<p class="study-card__sentence" lang="de">Er geht <mark class="study-card__target"><strong>mit</strong></mark> <mark class="study-card__target"><strong>dem</strong></mark> <mark class="study-card__target"><strong>Haus</strong></mark>.</p>`)
		require.NotContains(t, page, `class="study-card__source-line"`)
	})
}
