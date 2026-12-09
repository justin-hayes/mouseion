package webapp

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// separableCardPage renders a word card the way Study builds one: the face
// marks the target word, and markSeparable adds the stored particle positions.
func separableCardPage(t *testing.T, sentence, target string, tokens []analyzer.Token, marks []int) string {
	t.Helper()
	face := newCardFace("de", domain.StudyProgress{}, sentence, target, "", nil, false)
	face.markSeparable(tokens, marks)
	return renderStudyPage(t, studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		Card: &studyCardView{cardFace: face},
	})
}

func germanTokens(surfaces ...string) []analyzer.Token {
	tokens := make([]analyzer.Token, len(surfaces))
	for index, surface := range surfaces {
		tokens[index] = analyzer.Token{Surface: surface}
	}
	return tokens
}

func TestStudyCardMarksASeparableVerbAndItsParticle(t *testing.T) {
	t.Parallel()
	const mark = `<mark class="study-card__target">`

	t.Run("a split verb marks the verb and its particle", func(t *testing.T) {
		t.Parallel()
		page := separableCardPage(t, "Ich stehe früh auf.", "stehe", germanTokens("Ich", "stehe", "früh", "auf", "."), []int{1, 3})

		assert.Equal(t, 2, strings.Count(page, mark), "two marked spans")
		requireSentenceMarkup(t, page, `<p class="study-card__sentence" lang="de">Ich `+mark+`stehe</mark> früh `+mark+`auf</mark>.</p>`)
		assert.NotContains(t, page, "<strong>stehe</strong>", "a word card is marked, not given the Idiom emphasis")
	})

	t.Run("a particle before its verb is marked in place", func(t *testing.T) {
		t.Parallel()
		page := separableCardPage(t, "Ich kam nicht umhin zu lachen.", "kam", germanTokens("Ich", "kam", "nicht", "umhin", "zu", "lachen", "."), []int{1, 3})

		assert.Equal(t, 2, strings.Count(page, mark))
		assert.Contains(t, page, mark+"kam</mark> nicht "+mark+"umhin</mark>")
	})

	t.Run("a particle that looks like an earlier preposition is the one marked", func(t *testing.T) {
		t.Parallel()
		page := separableCardPage(t, "Er passt auf den Hund auf.", "passt", germanTokens("Er", "passt", "auf", "den", "Hund", "auf", "."), []int{1, 5})

		assert.Equal(t, 2, strings.Count(page, mark))
		assert.Contains(t, page, mark+"passt</mark> auf den Hund "+mark+"auf</mark>.")
	})

	t.Run("a joined form marks its one word", func(t *testing.T) {
		t.Parallel()
		page := separableCardPage(t, "Er ist früh aufgestanden.", "aufgestanden", germanTokens("Er", "ist", "früh", "aufgestanden", "."), nil)

		assert.Equal(t, 1, strings.Count(page, mark))
		assert.Contains(t, page, mark+"aufgestanden</mark>")
	})

	t.Run("a non-separable verb marks its one word", func(t *testing.T) {
		t.Parallel()
		page := separableCardPage(t, "Ich verstehe dich gut.", "verstehe", germanTokens("Ich", "verstehe", "dich", "gut", "."), nil)

		assert.Equal(t, 1, strings.Count(page, mark))
	})

	t.Run("material prepared before particles were stored keeps the verb-only mark", func(t *testing.T) {
		t.Parallel()
		page := separableCardPage(t, "Ich stehe früh auf.", "stehe", germanTokens("Ich", "stehe", "früh", "auf", "."), []int{})

		assert.Equal(t, 1, strings.Count(page, mark))
	})

	t.Run("a sentence whose tokens cannot be read keeps the verb-only mark", func(t *testing.T) {
		t.Parallel()
		page := separableCardPage(t, "Ich stehe früh auf.", "stehe", nil, []int{1, 3})

		require.Equal(t, 1, strings.Count(page, mark))
	})
}
