package webapp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Today no longer shows the correction notices: they live on its Study
// details page (ADR 0194 §2).
func TestStudyDetailsPageRendersTheCorrectionNotices(t *testing.T) {
	t.Parallel()
	view := studyDetailsView{
		Language: "de", LanguageLabel: "German",
		WaitingForSentence: []string{"Haus"},
		Withdrawn:          []string{"Baum"},
		NoSuitableContext:  []string{"Weg"},
	}
	page := renderStudyDetailsPage(t, view)

	t.Run("a word waiting for a usable sentence", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `id="study-waiting-sentence"`)
		require.Contains(t, page, "Waiting for a usable sentence")
		require.Contains(t, page, "<li>Haus</li>")
	})
	t.Run("a word withdrawn by a correction", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `id="study-withdrawn"`)
		require.Contains(t, page, "Withdrawn by a correction")
		require.Contains(t, page, "<li>Baum</li>")
	})
	t.Run("a word with no suitable context", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `id="study-no-suitable-context"`)
		require.Contains(t, page, "No suitable context left")
		require.Contains(t, page, "<li>Weg</li>")
	})
	t.Run("Today leaves the notices to details", func(t *testing.T) {
		t.Parallel()
		today := renderStudyPage(t, studyPageView{Language: "de", Available: true, WaitingForSentence: []string{"Haus"}, Withdrawn: []string{"Baum"}, NoSuitableContext: []string{"Weg"}})
		require.NotContains(t, today, `id="study-waiting-sentence"`)
		require.NotContains(t, today, `id="study-withdrawn"`)
		require.NotContains(t, today, `id="study-no-suitable-context"`)
	})
}

func TestStudyDetailsPageRendersNoCorrectionNoticeWithoutOne(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{Language: "de", LanguageLabel: "German"})
	require.NotContains(t, page, `id="study-waiting-sentence"`)
	require.NotContains(t, page, `id="study-withdrawn"`)
	require.NotContains(t, page, `id="study-no-suitable-context"`)
}

func TestStudyCardRendersTheChangedMeaningNote(t *testing.T) {
	t.Parallel()
	view := studySessionCardView()
	view.Card.MeaningChanged = true
	page := renderStudyPage(t, view)
	require.Contains(t, page, `id="study-meaning-changed"`)
	require.Contains(t, page, "Updated: this word")
	require.Contains(t, page, "and so did its meaning")
	require.NotContains(t, page, `id="study-corrected"`, "the note is not the Corrected mark")

	view.Card.MeaningChanged = false
	page = renderStudyPage(t, view)
	require.NotContains(t, page, `id="study-meaning-changed"`)
}
