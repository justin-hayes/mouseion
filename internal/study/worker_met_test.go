package study

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// IdentityEncounters serves the Encounters the fake's occurrences declare with
// a LastMet, as the store derives them from Read spans, plus metExtra keys that
// no current-analysis occurrence matches.
func (s *fakeStore) IdentityEncounters(_ context.Context, _ string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	wanted := make(map[domain.LookupIdentity]bool, len(identities))
	for _, identity := range identities {
		wanted[identity] = true
	}
	stats := make(map[domain.LookupIdentity]domain.EncounterStats, len(identities))
	for _, occurrence := range s.occurrences {
		if occurrence.LastMet.IsZero() {
			continue
		}
		identity := domain.LookupIdentity{
			Language: "de", CanonicalLemma: occurrence.EffectiveLemma, UPOS: occurrence.UPOS,
		}
		if !wanted[identity] {
			continue
		}
		stat := stats[identity]
		if stat.OccurrenceLast == nil {
			stat.OccurrenceLast = map[domain.EncounterOccurrenceKey]time.Time{}
		}
		stat.OccurrenceLast[domain.EncounterOccurrenceKey{
			BookID: occurrence.BookID, UnitID: occurrence.UnitID,
			Start: occurrence.UnitStartOffset, End: occurrence.UnitEndOffset,
		}] = occurrence.LastMet
		stat.Count++
		stats[identity] = stat
	}
	for _, identity := range identities {
		stat := stats[identity]
		for _, key := range s.metExtra {
			if stat.OccurrenceLast == nil {
				stat.OccurrenceLast = map[domain.EncounterOccurrenceKey]time.Time{}
			}
			stat.OccurrenceLast[key] = time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)
		}
		stats[identity] = stat
	}
	return stats, nil
}

// A met sentence after the page the search would otherwise settle on is still
// chosen: the search reads on until every met occurrence has been seen (#3270).
func TestMetSentencePastTheEarlyStopIsChosen(t *testing.T) {
	met := occurrence(otherBook, goodText, 2)
	met.LastMet = time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{
		occurrence(readingBook, goodText, 1),
		met,
	}}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))

	require.NotNil(t, store.ready)
	assert.Equal(t, otherBook, store.ready.BookID, "the met sentence wins though the first page settled")
	assert.Equal(t, 2, store.pagesRead, "the search reads past its usual early stop")
}

// Among met sentences, the latest Encounter wins, and quality only breaks ties.
func TestLatestMetChoicePrefersTheLatestEncounter(t *testing.T) {
	earlier := sentenceChoice{
		occurrence: occurrence(readingBook, goodText, 1),
		sentence:   goodText,
		metAt:      time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC),
		quality:    sentencequality.SentenceQuality{GDEXScore: 120, Score: 120},
	}
	later := sentenceChoice{
		occurrence: occurrence(otherBook, otherText, 2),
		sentence:   otherText,
		metAt:      time.Date(2026, 11, 25, 4, 0, 0, 0, time.UTC),
		quality:    sentencequality.SentenceQuality{GDEXScore: 80, Score: 80},
	}
	best, ok := latestMetChoice([]sentenceChoice{earlier, later})
	require.True(t, ok)
	assert.Equal(t, otherText, best.sentence, "the later Encounter wins over the better-ranked sentence")

	tied := later
	tied.metAt = earlier.metAt
	best, ok = latestMetChoice([]sentenceChoice{earlier, tied})
	require.True(t, ok)
	assert.Equal(t, earlier.sentence, best.sentence, "the quality ranking breaks a met-time tie")
}

// A met key with no match in the current concordance, such as after an analysis
// change, does not fail preparation: the search reads to the end and falls back
// to the normal preference (#3270).
func TestUnmatchedMetKeyFallsBackToTheNormalPreference(t *testing.T) {
	store := &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{
			occurrence(readingBook, goodText, 1),
			occurrence(otherBook, goodText, 2),
		},
		metExtra: []domain.EncounterOccurrenceKey{{BookID: "gone", UnitID: "unit", Start: 1, End: 2}},
	}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))

	require.NotNil(t, store.ready)
	assert.Equal(t, readingBook, store.ready.BookID, "the early-stop choice stands")
	assert.Equal(t, 2, store.pagesRead, "the search reads the evidence out without failing")
}
