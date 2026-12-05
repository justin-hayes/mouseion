//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyCardNamesTheBookItsSentenceComesFrom covers the three card flow
// entry points: a new word's introduction, a review that falls back to the
// introducing sentence, and a Fluency context. Every one names the Book its
// sentence comes from in the Book's own language.
func TestStudyCardNamesTheBookItsSentenceComesFrom(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, page, `From <em lang="de">Study reading</em>`, "the new word names its source Book")
}

func TestStudyReviewCardNamesTheBookItsSentenceComesFrom(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := s.matureHaus()
	s.makeReviewDue(word.ID)
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, page, `From <em lang="de">Study reading</em>`, "the review names its source Book")
}

func TestStudyFluencyCardNamesTheBookItsSentenceComesFrom(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.matureHaus()
	s.openFluency()
	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	t.Run("the page shows a Fluency card", func(t *testing.T) {
		require.Contains(t, page, "study-card--fluency")
	})
	t.Run("the card names its source Book", func(t *testing.T) {
		require.Contains(t, page, `From <em lang="de">Study reading</em>`)
	})
}
