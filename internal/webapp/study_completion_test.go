package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The overview's completion message is derived from the query's allowlisted
// activity and a served overview row's language, never from raw query text.
func TestStudyCompletionMessage(t *testing.T) {
	t.Parallel()
	rows := []studyOverviewRow{
		{Language: "de", Label: "German", Available: true},
		{Language: "xx", Label: "Xx", Available: false},
	}
	cases := map[string]struct {
		query url.Values
		want  string
	}{
		"today names the served language": {
			query: url.Values{"finished": {"today"}, "language": {"de"}},
			want:  "German: today's study is complete.",
		},
		"checklist names the served language": {
			query: url.Values{"finished": {"checklist"}, "language": {"de"}},
			want:  "German: checklist complete.",
		},
		"reports names the served language": {
			query: url.Values{"finished": {"reports"}, "language": {"de"}},
			want:  "German: no reported words left.",
		},
		"unknown activity has no message": {
			query: url.Values{"finished": {"other"}, "language": {"de"}},
		},
		"missing activity has no message": {
			query: url.Values{"language": {"de"}},
		},
		"missing language has no message": {
			query: url.Values{"finished": {"today"}},
		},
		"unknown language has no message": {
			query: url.Values{"finished": {"today"}, "language": {"it"}},
		},
		"an unserved language has no message": {
			query: url.Values{"finished": {"today"}, "language": {"xx"}},
		},
		"raw query text is never reflected": {
			query: url.Values{"finished": {"today"}, "language": {"<script>alert(1)</script>"}},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, studyCompletionMessage(tc.query, rows))
		})
	}
}

func TestStudyCompletionURL(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/study?finished=today&language=de", studyCompletionURL(studyCompletionToday, "de"))
	assert.Equal(t, "/study?finished=checklist&language=de", studyCompletionURL(studyCompletionChecklist, "de"))
	assert.Equal(t, "/study?finished=reports&language=de", studyCompletionURL(studyCompletionReports, "de"))
}

// A finished receipt-only Today page offers the link to the overview's
// completion message only when the plan has nothing left and an Undo receipt
// is shown on the ordinary page (ADR 0194 §1).
func TestStudyFinishedReceiptOnly(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		target string
		view   studyPageView
		want   bool
	}{
		"a finished discard receipt": {
			target: "/de/study", view: studyPageView{Discarded: &studyDiscardedView{}},
			want: true,
		},
		"a finished Production-choice Undo": {
			target: "/de/study", view: studyPageView{ProductionChoiceUndo: &studyProductionChoiceUndoView{}},
			want: true,
		},
		"a finished No new words today Undo": {
			target: "/de/study?no-new-words-today=1", view: studyPageView{NoNewWordsToday: true},
			want: true,
		},
		"No new words today without its fresh Undo": {
			target: "/de/study", view: studyPageView{NoNewWordsToday: true},
		},
		"a receipt with work left": {
			target: "/de/study", view: studyPageView{Remaining: 1, Discarded: &studyDiscardedView{}},
		},
		"a focused reported card": {
			target: "/de/study", view: studyPageView{Reported: &studyReportedView{}},
		},
		"a plain finished plan": {
			target: "/de/study", view: studyPageView{},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.target, http.NoBody)
			assert.Equal(t, tc.want, studyFinishedReceiptOnly(r, tc.view))
		})
	}
}
