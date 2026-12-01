//go:build integration

package webapp

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runHighlightResolutionJobs makes the store queue a Book's Highlight
// resolution in the transaction of the write that needs it, and starts a River
// client that runs the queued jobs as the server does.
func (s *resolutionSetup) runHighlightResolutionJobs(t *testing.T) {
	t.Helper()
	s.store.SetHighlightResolutionEnqueuer(analysis.EnqueueHighlightResolutionTx)
	workers := river.NewWorkers()
	river.AddWorker(workers, &analysis.HighlightResolutionWorker{Pool: s.store.Pool()})
	client, err := river.NewClient(riverpgxv5.New(s.store.Pool()), &river.Config{
		Queues:  map[string]river.QueueConfig{analysis.HighlightResolutionQueue: {MaxWorkers: 2}},
		Workers: workers,
	})
	require.NoError(t, err)
	require.NoError(t, client.Start(t.Context()))
	testutil.StopOnCleanup(t, "Highlight resolution client", client.Stop)
}

// waitForHighlightResolutionJobs waits until the queued resolution jobs have run.
func (s *resolutionSetup) waitForHighlightResolutionJobs(t *testing.T, completed int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var done, live int
		require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE state='completed'), count(*) FILTER (WHERE state<>'completed') FROM river_job WHERE kind=$1`, (analysis.HighlightResolutionArgs{}).Kind()).Scan(&done, &live))
		return done >= completed && live == 0
	}, 20*time.Second, 50*time.Millisecond, "the Highlight resolution job runs")
}

// coveredSentences is the sentence ordinals the Highlight of the key covers.
func (s *resolutionSetup) coveredSentences(t *testing.T, owner, key string) []int64 {
	t.Helper()
	rows, err := s.store.Pool().Query(t.Context(), `SELECT s.sentence_ordinal FROM highlight_sentences s JOIN highlights h ON h.id = s.highlight_id
		WHERE h.owner_id = $1 AND h.key = $2 ORDER BY s.sentence_ordinal`, owner, key)
	require.NoError(t, err)
	defer rows.Close()
	var ordinals []int64
	for rows.Next() {
		var ordinal int64
		require.NoError(t, rows.Scan(&ordinal))
		ordinals = append(ordinals, ordinal)
	}
	require.NoError(t, rows.Err())
	return ordinals
}

// highlightItem is the Book detail list item of the Highlight showing the text.
func highlightItem(detail, text string) string {
	for _, item := range strings.Split(detail, "<li data-highlight>")[1:] {
		item, _, _ = strings.Cut(item, "</li>")
		if strings.Contains(item, ">"+text+"<") {
			return item
		}
	}
	return ""
}

// The Book's one unit has four sentences: "Über die Brücke ging er nicht darauf
// ein." "Das Haus am See ist alt." "Berlin liegt weit entfernt." "Das Haus am See
// gefällt mir.", the passage "Das Haus am See" twice.
func TestPluginHighlightsResolveToTheirCoveredSentencesAfterTheJob(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.runHighlightResolutionJobs(t)
	s.link(t)
	crossing := strings.Replace(highlightJSON("crossing", "Haus", "", 1), "DocFragment[1]/body/p[1]/text().9", "DocFragment[2]/body/p[1]/text().9", 1)
	edited := strings.Replace(highlightJSON("edited", "Berlin liegt", "", 1), `"text_edited":false`, `"text_edited":true`, 1)

	status, body := s.highlightsAsAlice(t, highlightsBody(
		highlightJSON("short", "Berlin liegt", "", 1),                                       // inside one sentence
		highlightJSON("long", "nicht darauf ein.\nDas Haus  am See ist alt. Berlin", "", 1), // three sentences, whitespace differs
		highlightJSON("twice", "Das Haus am See", "", 1),
		highlightJSON("absent", "Der Hund bellt", "", 1),
		highlightJSON("front", "Berlin", "", 5),
		crossing, edited,
	))
	require.Equal(t, http.StatusOK, status, body)
	s.waitForHighlightResolutionJobs(t, 1)

	assert.Equal(t, []int64{2}, s.coveredSentences(t, s.alice.ID, "short"))
	assert.Equal(t, []int64{0, 1, 2}, s.coveredSentences(t, s.alice.ID, "long"))
	for _, key := range []string{"twice", "absent", "front", "crossing", "edited"} {
		assert.Empty(t, s.coveredSentences(t, s.alice.ID, key), key)
	}
	detail := s.detail(t)
	assert.Less(t, strings.Index(detail, ">nicht darauf"), strings.Index(detail, ">Berlin liegt<"), "resolved Highlights in the Book's order")
	assert.Less(t, strings.Index(detail, ">Berlin liegt<"), strings.Index(detail, ">Das Haus am See<"), "resolved before unresolved")
	for text, reason := range map[string]string{
		"Das Haus am See": "Matches more than once in the Book&#39;s text",
		"Der Hund bellt":  "Not found in the Book&#39;s text",
		"Haus":            "Runs across chapters",
	} {
		assert.Contains(t, highlightItem(detail, text), reason, text)
	}
	assert.Contains(t, highlightItem(detail, "Berlin"), "Outside the analysed text")
	assert.NotContains(t, highlightItem(detail, "nicht darauf ein.\nDas Haus  am See ist alt. Berlin"), "data-highlight-unresolved")
	assert.Contains(t, detail, "Text edited on the device")

	var others int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM highlight_sentences WHERE owner_id <> $1`, s.alice.ID).Scan(&others))
	assert.Zero(t, others, "another learner's Highlights are untouched")
	assert.NotContains(t, getAs(t, s.h, bookDetailURL(s.bobBook.ID), s.bobCookies).Body.String(), "Berlin liegt")
}

func TestAnEditedPluginHighlightIsResolvedAgainToItsNewSentences(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.runHighlightResolutionJobs(t)
	s.link(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Berlin liegt", "", 1)))
	require.Equal(t, http.StatusOK, status, body)
	s.waitForHighlightResolutionJobs(t, 1)
	require.Equal(t, []int64{2}, s.coveredSentences(t, s.alice.ID, "k"))

	status, body = s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "weit entfernt. Das Haus am See gefällt", "", 1)))
	require.Equal(t, http.StatusOK, status, body)
	assert.Empty(t, s.coveredSentences(t, s.alice.ID, "k"), "the edit cleared the old resolution in its own transaction")
	s.waitForHighlightResolutionJobs(t, 2)

	assert.Equal(t, []int64{2, 3}, s.coveredSentences(t, s.alice.ID, "k"))
}

func TestHighlightsSentBeforeTheDocumentIsLinkedResolveWhenItLinks(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.runHighlightResolutionJobs(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Berlin liegt", "", 1)))
	require.Equal(t, http.StatusOK, status, body)
	assert.NotContains(t, s.detail(t), "Berlin liegt", "unlinked Highlights belong to no Book")

	s.link(t)
	s.waitForHighlightResolutionJobs(t, 1)

	assert.Equal(t, []int64{2}, s.coveredSentences(t, s.alice.ID, "k"))
}

func TestAHighlightInAUnitLeftOutOfStudyIsOutsideTheAnalysedText(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.runHighlightResolutionJobs(t)
	// The units are immutable once stored: leave this one out of Study as a test may.
	tx, err := s.store.Pool().Begin(t.Context())
	require.NoError(t, err)
	_, err = tx.Exec(t.Context(), `ALTER TABLE source_material_units DISABLE TRIGGER source_material_units_immutable`)
	require.NoError(t, err)
	_, err = tx.Exec(t.Context(), `UPDATE source_material_units SET selected = false WHERE owner_id = $1 AND source_material_id = $2`, s.alice.ID, s.source.ID)
	require.NoError(t, err)
	_, err = tx.Exec(t.Context(), `ALTER TABLE source_material_units ENABLE TRIGGER source_material_units_immutable`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(t.Context()))
	s.link(t)

	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Berlin liegt", "", 1)))
	require.Equal(t, http.StatusOK, status, body)
	s.waitForHighlightResolutionJobs(t, 1)

	assert.Empty(t, s.coveredSentences(t, s.alice.ID, "k"))
	assert.Contains(t, highlightItem(s.detail(t), "Berlin liegt"), "Outside the analysed text")
}

func TestUnlinkingAConfirmedLinkClearsTheHighlightResolutionsAndRelinkingResolvesThem(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.runHighlightResolutionJobs(t)
	other, _, _ := seedTextBook(t, t.Context(), s.store, s.alice.ID, "second", lookupResolutionText, "Berlin")
	s.pushUnlinked(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Berlin liegt", "", 1)))
	require.Equal(t, http.StatusOK, status, body)
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.book.ID))
	s.waitForHighlightResolutionJobs(t, 1)
	require.Equal(t, []int64{2}, s.coveredSentences(t, s.alice.ID, "k"))
	require.NotContains(t, highlightItem(s.detail(t), "Berlin liegt"), "data-highlight-unresolved")

	require.NoError(t, s.store.UnlinkDocument(t.Context(), s.alice.ID, s.book.ID, lookupsDigest))

	assert.Empty(t, s.coveredSentences(t, s.alice.ID, "k"), "the sentences went with the link")
	var reason string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT r.reason FROM highlight_resolutions r JOIN highlights h ON h.id = r.highlight_id WHERE h.key = 'k'`).Scan(&reason))
	assert.Equal(t, "no_link", reason, "unresolved for want of a link")
	assert.NotContains(t, s.detail(t), "Berlin liegt", "the Book shows no Highlight to study")

	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, other.ID))
	s.waitForHighlightResolutionJobs(t, 2)
	assert.Equal(t, []int64{2}, s.coveredSentences(t, s.alice.ID, "k"), "resolved against the other Book")
	detail := getAs(t, s.h, bookDetailURL(other.ID), s.aliceCookies).Body.String()
	assert.NotContains(t, highlightItem(detail, "Berlin liegt"), "data-highlight-unresolved")
	assert.NotEmpty(t, highlightItem(detail, "Berlin liegt"))
	assert.NotContains(t, s.detail(t), "Berlin liegt", "and not against the first")
}
