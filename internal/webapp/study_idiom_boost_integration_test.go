//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An Idiom answered Already known enters study Mature, and a later lapse ends
// its maturity, as for a word (ADR 0136 §1, ADR 0137).
func TestStudyAlreadyKnownOnAnIdiomEntersItMatureUntilALapse(t *testing.T) {
	t.Parallel()
	s, _ := idiomTodayHarness(t)
	s.preparedIdiom()
	s.take()
	idiom, ok := s.progressOfIdiom()
	require.True(t, ok)

	assert.Equal(t, http.StatusSeeOther, s.post("/study/already-known", url.Values{
		"language": {"de"}, "progress": {idiom.ID}, "reps": {strconv.FormatInt(idiom.Memory.Reps, 10)},
	}).Code)

	known := s.progressByID(idiom.ID)
	assert.True(t, domain.IsStudyMature(known), "Mature at once")
	assert.Empty(t, s.reviewLog(idiom.ID), "never a grade")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, idiom.StudyItem, events[0].StudyItem)

	// Its first review is a lapse: Again ends the maturity.
	s.clock.Advance(time.Duration(known.Memory.ScheduledDays+1) * 24 * time.Hour)
	card := s.currentCard()
	require.Equal(t, idiom.ID, card.ID)
	s.grade(card, "again")
	assert.False(t, domain.IsStudyMature(s.progressByID(idiom.ID)))
}

// The Current reading's Idiom takes no priority with its words: frequent
// library words fill the first batch ahead of them (ADR 0141).
func TestStudyDoesNotBoostTheCurrentReadingsIdiom(t *testing.T) {
	t.Parallel()
	s, _ := idiomTodayHarness(t)
	libraryLemmas := []string{
		"abend", "arbeit", "auge", "baum", "berg", "blume", "brot", "dorf", "fisch", "frau",
		"freund", "garten", "gesicht", "hand", "herz", "hund", "jahr", "kind", "land", "leben",
	}
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{
		"de": aboveFloor(append(libraryLemmas, "haus", "buch")...),
	}))
	library := make([]testutil.CorpusWord, 0, len(libraryLemmas))
	for _, lemma := range libraryLemmas {
		library = append(library, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 50})
	}
	s.seedBook("library", library...)
	var reading string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT id::text FROM books WHERE owner_id=$1 AND title='Study reading'`, s.owner.ID).Scan(&reading))

	s.preparedIdiom()
	s.take()

	_, ok := s.progressOfIdiom()
	assert.False(t, ok, "the Current reading's Idiom is not in the first batch")
	lemmas := s.introducedLemmas()
	assert.NotContains(t, lemmas, "haus")
	assert.NotContains(t, lemmas, "buch")
	assert.Len(t, lemmas, 10, "the library's words fill the batch")
}
