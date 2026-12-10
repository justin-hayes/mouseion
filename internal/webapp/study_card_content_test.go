package webapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// encounterStore answers the card's Encounters read and keeps every other
// Book-encounters method from the embedded interface unused, so a card that
// reads more than the word's own Encounters fails loudly.
type encounterStore struct {
	BookEncountersStore
	stats map[domain.LookupIdentity]domain.EncounterStats
	err   error
	asked []domain.LookupIdentity
}

func (s *encounterStore) IdentityEncounters(_ context.Context, _ string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	s.asked = append(s.asked, identities...)
	if s.err != nil {
		return nil, s.err
	}
	return s.stats, nil
}

// encounterHandler loads the met line of one card as of now.
func encounterHandler(store *encounterStore, now time.Time) *Handler {
	return &Handler{services: Services{
		Store: StoreDependencies{Encounters: store},
		Clock: func() time.Time { return now },
	}}
}

var metLineNow = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

var metLineWord = domain.StudyProgress{StudyItem: domain.WordItem("de", "haus", "NOUN", "")}

// TestEncounterMetLineWordsTheMetLine pins the answer-side line's wording,
// singular and plural, and its reuse of the Reading position's age wording.
func TestEncounterMetLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		count int64
		last  time.Time
		want  string
	}{
		{"one Encounter", 1, metLineNow.Add(-2 * time.Hour), "Met 1× in your reading · last 2 hours ago"},
		{"several Encounters", 5, metLineNow.Add(-2 * time.Hour), "Met 5× in your reading · last 2 hours ago"},
		{"just now", 3, metLineNow.Add(-30 * time.Second), "Met 3× in your reading · last just now"},
		{"an old Encounter", 2, metLineNow.Add(-3 * 24 * time.Hour), "Met 2× in your reading · last 3 days ago"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, encounterMetLine(tc.count, tc.last, metLineNow))
		})
	}
}

// TestLoadCardEncountersSetsTheMetLineFromOneEncountersRead holds what the card
// decides from the store's answer: a met word gets its line, a word met 0 times
// and an Idiom get none, and an Idiom is never asked.
func TestLoadCardEncountersSetsTheMetLineFromOneEncountersRead(t *testing.T) {
	t.Parallel()

	t.Run("a met word gets its line from one read of its own Encounters", func(t *testing.T) {
		t.Parallel()
		store := &encounterStore{stats: map[domain.LookupIdentity]domain.EncounterStats{
			{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}: {Count: 5, Last: metLineNow.Add(-2 * time.Hour)},
		}}
		face := newCardFace("de", metLineWord, "Das Haus steht.", "Haus", "", nil, true)
		encounterHandler(store, metLineNow).loadCardEncounters(t.Context(), "owner", "de", metLineWord, &face)

		require.Equal(t, "Met 5× in your reading · last 2 hours ago", face.EncounterLine)
		require.Equal(t, []domain.LookupIdentity{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}}, store.asked,
			"the card reads its own word's Encounters and nothing else")
	})

	t.Run("a word met 0 times shows nothing", func(t *testing.T) {
		t.Parallel()
		store := &encounterStore{stats: map[domain.LookupIdentity]domain.EncounterStats{
			{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}: {},
		}}
		face := newCardFace("de", metLineWord, "Das Haus steht.", "Haus", "", nil, true)
		encounterHandler(store, metLineNow).loadCardEncounters(t.Context(), "owner", "de", metLineWord, &face)
		require.Empty(t, face.EncounterLine)
	})

	t.Run("a word the read does not name shows nothing", func(t *testing.T) {
		t.Parallel()
		face := newCardFace("de", metLineWord, "Das Haus steht.", "Haus", "", nil, true)
		encounterHandler(&encounterStore{}, metLineNow).loadCardEncounters(t.Context(), "owner", "de", metLineWord, &face)
		require.Empty(t, face.EncounterLine)
	})

	t.Run("an Idiom is never read", func(t *testing.T) {
		t.Parallel()
		store := &encounterStore{}
		idiom := domain.StudyProgress{StudyItem: domain.IdiomItem("de", "ins gras beissen")}
		face := newCardFace("de", idiom, "Er hat ins Gras gebissen.", "ins Gras gebissen", "", nil, true)
		encounterHandler(store, metLineNow).loadCardEncounters(t.Context(), "owner", "de", idiom, &face)
		require.Empty(t, face.EncounterLine)
		require.Empty(t, store.asked, "an Idiom is not a vocabulary identity")
	})

	t.Run("a failed read leaves the line off", func(t *testing.T) {
		t.Parallel()
		face := newCardFace("de", metLineWord, "Das Haus steht.", "Haus", "", nil, true)
		encounterHandler(&encounterStore{err: errors.New("database down")}, metLineNow).
			loadCardEncounters(t.Context(), "owner", "de", metLineWord, &face)
		require.Empty(t, face.EncounterLine)
	})

	t.Run("no Encounters store leaves the line off", func(t *testing.T) {
		t.Parallel()
		face := newCardFace("de", metLineWord, "Das Haus steht.", "Haus", "", nil, true)
		(&Handler{}).loadCardEncounters(t.Context(), "owner", "de", metLineWord, &face)
		require.Empty(t, face.EncounterLine)
	})

	t.Run("a nil card is ignored", func(t *testing.T) {
		t.Parallel()
		store := &encounterStore{}
		encounterHandler(store, metLineNow).loadCardEncounters(t.Context(), "owner", "de", metLineWord, nil)
		require.Empty(t, store.asked)
	})
}

// TestLoadCardEncountersChangesNothingElseAboutTheCard holds that the met line
// is display only: loading it sets the line and leaves every other field of the
// card and the item as they were.
func TestLoadCardEncountersChangesNothingElseAboutTheCard(t *testing.T) {
	t.Parallel()
	store := &encounterStore{stats: map[domain.LookupIdentity]domain.EncounterStats{
		{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}: {Count: 3, BookCount: 2, Last: metLineNow.Add(-time.Hour)},
	}}
	word := metLineWord
	word.LearnedMeaning = "house"
	face := newCardFace("de", word, "Das Haus steht.", "Haus", "The house stands.", nil, true)
	before, beforeWord := face, word

	encounterHandler(store, metLineNow).loadCardEncounters(t.Context(), "owner", "de", word, &face)

	face.EncounterLine = ""
	require.Equal(t, before, face, "only the display line changed")
	require.Equal(t, beforeWord, word, "Study's record of the item is untouched")
}
