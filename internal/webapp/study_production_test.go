package webapp

import (
	"bytes"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// renderProductionCard renders one Production card's front and answer directly,
// so a target flush against its neighbours is checked without a handler.
func renderProductionCard(t *testing.T, before, target, after string, showAnswer bool) string {
	t.Helper()
	face := newCardFace("fr", domain.StudyProgress{}, before+target+after, target, "", nil, showAnswer)
	view := studyPageView{
		Language:   "fr",
		Production: &studyProductionCardView{cardFace: face},
	}
	var body bytes.Buffer
	require.NoError(t, StudyProductionCard("csrf", view).Render(t.Context(), &body))
	return body.String()
}

func TestStudyProductionTargetFillsTheBlankWithoutAddingSpace(t *testing.T) {
	t.Parallel()
	const (
		blank       = `<span class="study-card__blank" data-study-replaced><span class="sr-only">Blank</span></span>`
		blankHidden = `<span class="study-card__blank" data-study-replaced hidden><span class="sr-only">Blank</span></span>`
	)

	t.Run("the blank keeps the word's neighbours flush before the answer", func(t *testing.T) {
		t.Parallel()
		page := renderProductionCard(t, "l'", "homme", ".", false)
		require.Contains(t, page, `l&#39;`+blank+`<mark class="study-card__target" data-study-answer hidden>homme</mark>.`, "no space is added beside the blank or the hidden word")
	})
	t.Run("the word keeps the blank's neighbours flush after the answer", func(t *testing.T) {
		t.Parallel()
		page := renderProductionCard(t, "l'", "homme", ".", true)
		require.Contains(t, page, `l&#39;`+blankHidden+`<mark class="study-card__target" data-study-answer>homme</mark>.`, "no space is added beside the filled blank or the word")
	})
}
