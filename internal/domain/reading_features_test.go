package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFeatureReading(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 4, 12, 0, 0, 0, time.UTC)
	ago := func(age time.Duration) time.Time { return now.Add(-age) }
	startedBook := func(id, language string, lastRead *time.Time) MyBook {
		return MyBook{
			Book:          Book{ID: id, OwnerID: "owner", Title: id, LanguageState: LanguageChosen, LanguageTag: language},
			ReadingBucket: ReadingBucketStarted,
			LastRead:      lastRead,
		}
	}
	recent := func(id, language string, age time.Duration) MyBook {
		lastRead := ago(age)
		return startedBook(id, language, &lastRead)
	}
	ids := func(books []MyBook) []string {
		if len(books) == 0 {
			return nil
		}
		out := make([]string, len(books))
		for i := range books {
			out[i] = books[i].Book.ID
		}
		return out
	}
	heroID := func(book *MyBook) string {
		if book == nil {
			return ""
		}
		return book.Book.ID
	}

	tests := []struct {
		name            string
		started         []MyBook
		currentBookID   string
		wantHero        string
		wantAlsoReading []string
		wantRemaining   []string
		wantLabels      bool
	}{
		{
			name: "no Started Book features nothing",
		},
		{
			name:          "one Started Book is the hero alone",
			started:       []MyBook{recent("a", "de", time.Hour)},
			currentBookID: "a",
			wantHero:      "a",
		},
		{
			name: "two to four within the window are the hero and cards",
			started: []MyBook{
				recent("a", "de", time.Minute),
				recent("b", "de", 2*time.Hour),
				recent("c", "it", 3*time.Hour),
				recent("d", "it", 4*time.Hour),
			},
			currentBookID:   "a",
			wantHero:        "a",
			wantAlsoReading: []string{"b", "c", "d"},
			wantLabels:      true,
		},
		{
			name: "five Started Books show three cards and the rest remain",
			started: []MyBook{
				recent("a", "de", time.Minute),
				recent("b", "de", time.Hour),
				recent("c", "de", 2*time.Hour),
				recent("d", "de", 3*time.Hour),
				recent("e", "de", 4*time.Hour),
			},
			currentBookID:   "a",
			wantHero:        "a",
			wantAlsoReading: []string{"b", "c", "d"},
			wantRemaining:   []string{"e"},
		},
		{
			name: "a Book older than the window is never a card",
			started: []MyBook{
				recent("a", "de", time.Minute),
				recent("b", "de", 2*time.Hour),
				recent("c", "de", 15*24*time.Hour),
			},
			currentBookID:   "a",
			wantHero:        "a",
			wantAlsoReading: []string{"b"},
			wantRemaining:   []string{"c"},
		},
		{
			name: "a Last read exactly one window old is still a card",
			started: []MyBook{
				recent("a", "de", time.Minute),
				recent("b", "de", NotReadRecentlyWindow),
			},
			currentBookID:   "a",
			wantHero:        "a",
			wantAlsoReading: []string{"b"},
		},
		{
			name: "a Book without a Last read is never a card",
			started: []MyBook{
				recent("a", "de", time.Minute),
				startedBook("b", "de", nil),
				recent("c", "de", 2*time.Hour),
			},
			currentBookID:   "a",
			wantHero:        "a",
			wantAlsoReading: []string{"c"},
			wantRemaining:   []string{"b"},
		},
		{
			name: "one language shows no labels",
			started: []MyBook{
				recent("a", "de", time.Minute),
				recent("b", "de", time.Hour),
			},
			currentBookID:   "a",
			wantHero:        "a",
			wantAlsoReading: []string{"b"},
			wantLabels:      false,
		},
		{
			name: "two languages show labels",
			started: []MyBook{
				recent("a", "de", time.Minute),
				recent("b", "it", time.Hour),
			},
			currentBookID:   "a",
			wantHero:        "a",
			wantAlsoReading: []string{"b"},
			wantLabels:      true,
		},
		{
			name: "a Book without a chosen language does not count as a language",
			started: []MyBook{
				recent("a", "de", time.Minute),
				startedBook("b", "", nil),
			},
			currentBookID: "a",
			wantHero:      "a",
			wantRemaining: []string{"b"},
			wantLabels:    false,
		},
		{
			name: "the Current reading leads even when another was read more recently",
			started: []MyBook{
				recent("a", "de", 5*time.Hour),
				recent("b", "de", time.Minute),
			},
			currentBookID:   "a",
			wantHero:        "a",
			wantAlsoReading: []string{"b"},
		},
		{
			name: "equal Last reads keep the caller's order",
			started: []MyBook{
				recent("b", "de", time.Hour),
				recent("a", "de", time.Hour),
				recent("d", "de", time.Hour),
				recent("c", "de", time.Hour),
			},
			currentBookID:   "b",
			wantHero:        "b",
			wantAlsoReading: []string{"a", "d", "c"},
		},
		{
			name: "an unknown Current reading leaves every Started Book a candidate",
			started: []MyBook{
				recent("a", "de", time.Minute),
				recent("b", "de", time.Hour),
			},
			wantAlsoReading: []string{"a", "b"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			feature := FeatureReading(tt.started, tt.currentBookID, now)
			t.Run("hero", func(t *testing.T) {
				require.Equal(t, tt.wantHero, heroID(feature.Hero))
			})
			t.Run("also reading", func(t *testing.T) {
				require.Equal(t, tt.wantAlsoReading, ids(feature.AlsoReading))
			})
			t.Run("remaining", func(t *testing.T) {
				require.Equal(t, tt.wantRemaining, ids(feature.Remaining))
			})
			t.Run("language labels", func(t *testing.T) {
				require.Equal(t, tt.wantLabels, feature.ShowLanguageLabels)
			})
		})
	}
}
