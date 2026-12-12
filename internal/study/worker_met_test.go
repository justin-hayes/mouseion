package study

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// LemmaEncounters serves the Encounters the fake's occurrences of the lemma
// declare with a LastMet, as the store derives them from Read spans, plus
// metExtra keys that no current-analysis occurrence matches.
func (s *fakeStore) LemmaEncounters(_ context.Context, _, language, term string, upos domain.UPOS) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	s.lemmaEncounterReads++
	stats := map[domain.LookupIdentity]domain.EncounterStats{}
	for _, occurrence := range s.occurrences {
		if occurrence.LastMet.IsZero() || occurrence.EffectiveLemma != term || (upos != "" && occurrence.UPOS != upos) {
			continue
		}
		identity := fakeEncounterIdentity(language, occurrence)
		stat := stats[identity]
		if stat.OccurrenceLast == nil {
			stat.OccurrenceLast = map[domain.EncounterOccurrenceKey]time.Time{}
		}
		stat.OccurrenceLast[fakeEncounterKey(occurrence)] = occurrence.LastMet
		stat.Count++
		stats[identity] = stat
	}
	if len(s.metExtra) > 0 {
		identity := domain.LookupIdentity{Language: language, CanonicalLemma: term, UPOS: upos}
		stat := stats[identity]
		if stat.OccurrenceLast == nil {
			stat.OccurrenceLast = map[domain.EncounterOccurrenceKey]time.Time{}
		}
		for _, key := range s.metExtra {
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

// IdentityEncounters serves the metExtra keys as each asked-for word's own
// Encounters.
func (s *fakeStore) IdentityEncounters(_ context.Context, _ string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	s.identityEncounterReads++
	if s.identityEncountersErr != nil {
		return nil, s.identityEncountersErr
	}
	stats := make(map[domain.LookupIdentity]domain.EncounterStats, len(identities))
	for _, identity := range identities {
		last := map[domain.EncounterOccurrenceKey]time.Time{}
		for _, key := range s.metExtra {
			last[key] = time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)
		}
		stats[identity] = domain.EncounterStats{OccurrenceLast: last}
	}
	return stats, nil
}

// fakeEncounterIdentity and fakeEncounterKey are where the fake keeps an
// occurrence's Encounters, as the store keys them.
func fakeEncounterIdentity(language string, occurrence domain.ConcordanceResultOccurrence) domain.LookupIdentity {
	return domain.LookupIdentity{Language: language, CanonicalLemma: occurrence.EffectiveLemma, UPOS: occurrence.UPOS}
}

func fakeEncounterKey(occurrence domain.ConcordanceResultOccurrence) domain.EncounterOccurrenceKey {
	return domain.EncounterOccurrenceKey{
		BookID: occurrence.BookID, UnitID: occurrence.UnitID,
		Start: occurrence.UnitStartOffset, End: occurrence.UnitEndOffset,
	}
}

// A search that reads several concordance pages reads the word's Encounters
// once and marks every page from them (#3441).
func TestASearchReadsTheEncountersOnceAcrossPages(t *testing.T) {
	met := occurrence(otherBook, goodText, 3)
	met.LastMet = time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)
	store := &fakeStore{occurrences: []domain.ConcordanceResultOccurrence{
		occurrence(readingBook, goodText, 1),
		occurrence(readingBook, goodText, 2),
		met,
	}}
	require.NoError(t, work(newWorker(store, &fakeEnricher{meaning: resolved()})))

	require.NotNil(t, store.ready)
	t.Run("the met sentence on the last page wins", func(t *testing.T) {
		require.Equal(t, otherBook, store.ready.BookID)
	})
	t.Run("the Encounters are read once, not once per page", func(t *testing.T) {
		require.Equal(t, 3, store.pagesRead)
		require.Equal(t, 1, store.lemmaEncounterReads)
		require.Zero(t, store.identityEncounterReads, "an ordinary word needs no read of its own")
	})
	t.Run("every page is marked from the Encounters read once", func(t *testing.T) {
		require.Equal(t, 3, store.pagesWithEncounters)
	})
}

// A word stored under a spelling its lemma lookup canonicalizes differently
// keeps its own Encounters under that spelling, so the met scan reads them for
// it: an unmatched met key still makes the search read every page (#3441).
func TestALegacySpellingReadsItsOwnEncounters(t *testing.T) {
	store := &fakeStore{
		occurrences: []domain.ConcordanceResultOccurrence{
			occurrence(readingBook, goodText, 1),
			occurrence(otherBook, goodText, 2),
		},
		metExtra: []domain.EncounterOccurrenceKey{{BookID: "gone", UnitID: "unit", Start: 1, End: 2}},
	}
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})
	store.material.CanonicalLemma = "eßzimmer" // the German lookup key is "esszimmer"
	require.NoError(t, work(worker))

	t.Run("the word's own Encounters are read once", func(t *testing.T) {
		require.Equal(t, 1, store.identityEncounterReads)
		require.Equal(t, 1, store.lemmaEncounterReads)
	})
	t.Run("the search reads on for the met key it never sees", func(t *testing.T) {
		require.Equal(t, 2, store.pagesRead)
	})
}

// A legacy spelling's own Encounters that cannot be read fail the job, so
// River retries it instead of choosing without them.
func TestALegacySpellingsUnreadableEncountersFailTheJob(t *testing.T) {
	store := &fakeStore{
		occurrences:           []domain.ConcordanceResultOccurrence{occurrence(readingBook, goodText, 1)},
		identityEncountersErr: errors.New("database unavailable"),
	}
	worker := newWorker(store, &fakeEnricher{meaning: resolved()})
	store.material.CanonicalLemma = "eßzimmer"

	require.ErrorIs(t, work(worker), store.identityEncountersErr)
	require.Nil(t, store.ready)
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
