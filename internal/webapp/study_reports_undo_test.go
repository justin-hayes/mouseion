package webapp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// reportedStudyView is the focused Study page showing a card just reported as
// an unsuitable context.
func reportedStudyView(reviewContext bool) studyPageView {
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		// A batch is waiting, but the Undo screen takes the page: no offer is
		// shown behind it.
		Finished: true, Offer: 3, OfferNumber: 1,
		Reported: &studyReportedView{ReportID: "report-1", ReviewContext: reviewContext},
	}
	view.Reported.cardFace = cardFace{
		Before: "Die Männer fielen im ", Target: "Krieg", After: ".", Marked: true,
		Headword: "Krieg", Gloss: "war", Translation: "The men fell in the war.", ShowAnswer: true,
	}
	return view
}

// The reported card says why the sentence comes back, offers Undo and Next for
// its own report, and shows no New-word batch behind it.
func TestStudyReportedCardOffersUndoAndNextForItsReport(t *testing.T) {
	t.Parallel()
	t.Run("an introducing report re-introduces the word on the next Study day", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, reportedStudyView(false))
		require.Contains(t, page, "Reported as an unsuitable context.")
		require.Contains(t, page, "it comes back on the next Study day from another one.")
		require.Contains(t, page, `action="/study/reports/report-1/undo"`)
		require.Contains(t, page, `id="study-reported-undo"`)
		require.Contains(t, page, `action="/study/reports/report-1/next"`)
		require.Contains(t, page, `id="study-reported-next"`)
		require.Contains(t, page, `<input type="hidden" name="language" value="de">`)
		require.NotContains(t, page, `id="study-offer"`, "no New-word batch is offered behind the Undo screen")
	})

	t.Run("a Review-context report rotates the next Mature review", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, reportedStudyView(true))
		require.Contains(t, page, "its next Mature review uses another one.")
		require.NotContains(t, page, "it comes back on the next Study day from another one.")
		require.Contains(t, page, `id="study-reported-undo"`)
	})
}
