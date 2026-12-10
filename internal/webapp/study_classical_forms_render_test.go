package webapp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStudyCardTagsAnAncientGreekFormsLineWithItsLanguage holds that a card's
// forms line is tagged with the card's language, so assistive technology reads
// the Greek forms as Greek (ADR 0168).
func TestStudyCardTagsAnAncientGreekFormsLineWithItsLanguage(t *testing.T) {
	t.Parallel()
	view := studySessionCardView()
	view.Language = "grc"
	view.Card.Forms = "λόγος, λόγου, ὁ"
	require.Contains(t, renderStudyPage(t, view), `<span class="study-card__forms" data-study-forms lang="grc">λόγος, λόγου, ὁ</span>`)
}
