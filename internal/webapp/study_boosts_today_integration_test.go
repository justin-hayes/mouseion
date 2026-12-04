//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) removeBoost(id string) (location string, status int) {
	s.t.Helper()
	response := s.post("/study/boosts/"+id+"/remove", url.Values{"language": {"de"}})
	return response.Header().Get("Location"), response.Code
}

// Today lists each active Boost of the language, most recent first, with its
// Book linked and its progress; with no Boost the section is absent.
func TestStudyTodayListsTheLanguagesActiveBoosts(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	first := s.seedBook("first", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	second := s.seedBook("second", testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 1})
	italian := s.seedBookIn("it", "italian", testutil.CorpusWord{Lemma: "casa", UPOS: "NOUN", Occurrences: 1})
	assert.NotContains(t, s.page(), "study-boosts", "no Boost, no section")

	_, status := s.boostBook(first)
	require.Equal(t, http.StatusSeeOther, status)
	s.clock.Advance(time.Minute)
	_, status = s.boostBook(second)
	require.Equal(t, http.StatusSeeOther, status)
	_, status = s.boostBook(italian)
	require.Equal(t, http.StatusSeeOther, status)

	page := s.page()
	assert.Contains(t, page, `id="study-boosts"`)
	assert.Contains(t, page, `href="/books/`+first.ID+`">Study first</a>`)
	assert.Contains(t, page, `href="/books/`+second.ID+`">Study second</a>`)
	assert.NotContains(t, page, "Study italian", "another language's Boost is not listed")
	assert.Contains(t, page, "0 of 2")
	assert.Less(t, indexOf(t, page, "Study second"), indexOf(t, page, "Study first"), "most recent first")
}

// A Boost in a language that is not Acquiring is marked as waiting beside its
// progress and Remove; under Acquiring there is no mark. The mark names the
// language in English even when the stored name is its code. Remove still
// works.
func TestStudyTodayMarksBoostsWaitingWhenTheLanguageIsNotAcquiring(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("first", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	assert.NotContains(t, s.page(), "Waiting:")

	for _, chosen := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		s.setStatus(chosen)
		page := s.page()
		assert.Contains(t, page, "Waiting: German is "+chosen.Label())
		assert.Contains(t, page, "0 of 1")
		assert.Contains(t, page, "data-study-boost-remove")
	}

	boosts := s.boosts(book)
	require.Len(t, boosts, 1)
	location, status := s.removeBoost(boosts[0].ID)
	assert.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/de/study?boost=removed", location)
	assert.Empty(t, s.boosts(book))
}

func indexOf(t *testing.T, page, needle string) int {
	t.Helper()
	index := len(page)
	for i := 0; i+len(needle) <= len(page); i++ {
		if page[i:i+len(needle)] == needle {
			index = i
			break
		}
	}
	require.Less(t, index, len(page), needle)
	return index
}

// Remove ends the Boost and returns to Today with a notice; Study progress is
// untouched, and a second tap leaves Today current.
func TestStudyTodayRemoveEndsTheBoostAndKeepsProgress(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	boosts := s.boosts(book)
	require.Len(t, boosts, 1)
	s.take()
	progressBefore := s.progress()
	require.NotEmpty(t, progressBefore, "words are in study before the Remove")

	location, status := s.removeBoost(boosts[0].ID)
	assert.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/de/study?boost=removed", location)
	assert.Empty(t, s.boosts(book))
	assert.Equal(t, progressBefore, s.progress(), "Study progress is unchanged")
	page := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, page, "Boost removed.")
	assert.NotContains(t, page, `id="study-boosts"`, "the section is gone with its last Boost")

	again, status := s.removeBoost(boosts[0].ID)
	assert.Equal(t, http.StatusSeeOther, status)
	assert.Equal(t, "/de/study", again, "a Boost already ended leaves Today as it is")
}

func TestStudyTodayRemoveNeedsACSRFTokenAndTheBoostsLanguage(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	boosts := s.boosts(book)
	require.Len(t, boosts, 1)

	forged := perform(t, s.h, http.MethodPost, "/study/boosts/"+boosts[0].ID+"/remove", url.Values{"language": {"de"}}, s.cookies)
	assert.Equal(t, http.StatusForbidden, forged.Code)
	s.post("/study/boosts/"+boosts[0].ID+"/remove", url.Values{"language": {"it"}})
	assert.Equal(t, []string{boosts[0].ID}, boostIDs(s.boosts(book)), "another language's Remove ends nothing")
}

func boostIDs(boosts []domain.BoostProgress) []string {
	ids := make([]string, len(boosts))
	for i, boost := range boosts {
		ids[i] = boost.ID
	}
	return ids
}
