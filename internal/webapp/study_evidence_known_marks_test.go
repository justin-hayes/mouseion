package webapp

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyEvidencePageListsMarksAndUnmarks holds ADR 0206 §11's evidence
// entries: each event reads "Marked known", "Unmarked" or, for a mark that
// replaced a Discard, "Marked known (was Discarded)", with its local time.
func TestStudyEvidencePageListsMarksAndUnmarks(t *testing.T) {
	t.Parallel()
	view := populatedStudyEvidenceView()
	view.KnownMarks = []studyEvidenceKnownMarkRow{
		{Headword: "Buch", PartOfSpeech: "noun", Label: "Marked known", At: time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)},
		{Headword: "Haus", PartOfSpeech: "noun", Label: "Unmarked", At: time.Date(2026, 11, 2, 10, 30, 0, 0, time.UTC)},
		{Headword: "Haus", PartOfSpeech: "noun", Label: "Marked known (was Discarded)", At: time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)},
	}
	page := renderStudyEvidence(t, view)

	require.Contains(t, page, `role="region" aria-label="Marked known and Unmarked words"`)
	require.Contains(t, page, `<caption class="sr-only">Words you marked known or unmarked, newest first</caption>`)
	for _, header := range []string{`<th scope="col">Word</th>`, `<th scope="col">Part of speech</th>`, `<th scope="col">Event</th>`, `<th scope="col">When</th>`} {
		require.Contains(t, page, header)
	}
	require.Contains(t, page, `<tr data-study-known-mark><th scope="row">Buch</th><td>noun</td><td>Marked known</td>`+
		`<td><time datetime="2026-11-03T09:00:00Z">November 3, 2026, 10:00</time></td></tr>`)
	require.Contains(t, page, `<tr data-study-known-mark><th scope="row">Haus</th><td>noun</td><td>Unmarked</td>`+
		`<td><time datetime="2026-11-02T10:30:00Z">November 2, 2026, 11:30</time></td></tr>`)
	require.Contains(t, page, `<tr data-study-known-mark><th scope="row">Haus</th><td>noun</td><td>Marked known (was Discarded)</td>`+
		`<td><time datetime="2026-11-02T09:00:00Z">November 2, 2026, 10:00</time></td></tr>`)
}

func TestStudyEvidencePageOmitsTheMarksTableWithoutEvents(t *testing.T) {
	t.Parallel()
	require.NotContains(t, renderStudyEvidence(t, populatedStudyEvidenceView()), "data-study-known-mark")
}

// TestStudyEvidencePageListsTheWordsMarksNewestFirst holds the handler's
// mapping: every word's mark and unmark events, newest first, each named by
// its headword and part of speech.
func TestStudyEvidencePageListsTheWordsMarksNewestFirst(t *testing.T) {
	t.Parallel()
	haus := domain.WordItem("de", "haus", "NOUN", "")
	laufen := domain.WordItem("de", "laufen", "VERB", "")
	first := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	code, body := evidencePage(t, domain.StudyEvidenceFacts{
		Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{
			haus: {KnownMarks: []domain.StudyEvidenceKnownMark{
				{At: first, Action: domain.StudyKnownMarkActionMark, ReplacedDiscard: true},
				{At: first.Add(time.Hour), Action: domain.StudyKnownMarkActionUnmark},
			}},
			laufen: {KnownMarks: []domain.StudyEvidenceKnownMark{
				{At: first.Add(2 * time.Hour), Action: domain.StudyKnownMarkActionMark},
			}},
		},
	}, nil)
	require.Equal(t, http.StatusOK, code)

	rows := knownMarkRows(body)
	require.Len(t, rows, 3)
	assert.Contains(t, rows[0], `<th scope="row">laufen</th><td>verb</td><td>Marked known</td>`)
	assert.Contains(t, rows[1], `<th scope="row">Haus</th><td>noun</td><td>Unmarked</td>`)
	assert.Contains(t, rows[2], `<th scope="row">Haus</th><td>noun</td><td>Marked known (was Discarded)</td>`)
	assert.Contains(t, body, "No Device reading yet", "marks alone keep the page's empty state")
}

// knownMarkRows cuts the rendered mark and unmark rows out of the page, in
// order.
func knownMarkRows(body string) []string {
	const marker = "<tr data-study-known-mark>"
	var rows []string
	for {
		start := strings.Index(body, marker)
		if start < 0 {
			return rows
		}
		body = body[start+len(marker):]
		end := strings.Index(body, "</tr>")
		if end < 0 {
			return append(rows, body)
		}
		rows = append(rows, body[:end])
		body = body[end:]
	}
}
