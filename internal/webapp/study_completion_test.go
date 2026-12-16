package webapp

import (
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
