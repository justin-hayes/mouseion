package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDeriveEncounters(t *testing.T) {
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	piece := func(unit string, start, end int64) EncounterPiece {
		return EncounterPiece{Unit: unit, Start: start, End: end}
	}
	span := func(digest, device string, start time.Time, duration int, pieces ...EncounterPiece) EncounterSpan {
		return EncounterSpan{Digest: digest, DeviceID: device, Start: start, Duration: duration, Pieces: pieces}
	}
	word := func(lemma string) *LookupIdentity {
		return &LookupIdentity{Language: "de", CanonicalLemma: lemma, UPOS: "NOUN"}
	}
	occurrence := func(unit string, start int64, identity *LookupIdentity) EncounterOccurrence {
		return EncounterOccurrence{Unit: unit, Start: start, Identity: identity}
	}
	met := func(s EncounterSpan, o EncounterOccurrence) Encounter {
		return Encounter{Occurrence: o, Identity: *o.Identity, Span: s}
	}

	pageOne := span("digest", "kobo", at, 10, piece("unit", 0, 10))
	pageTwo := span("digest", "kobo", at.Add(10*time.Second), 10, piece("unit", 20, 30))
	one := occurrence("unit", 5, word("eins"))
	two := occurrence("unit", 25, word("zwei"))

	tests := []struct {
		name        string
		spans       []EncounterSpan
		occurrences []EncounterOccurrence
		want        []Encounter
	}{
		{
			name:        "a span shorter than five seconds gives nothing",
			spans:       []EncounterSpan{span("digest", "kobo", at, 4, piece("unit", 0, 100))},
			occurrences: []EncounterOccurrence{occurrence("unit", 5, word("wort"))},
		},
		{
			name:        "a span of exactly five seconds counts",
			spans:       []EncounterSpan{span("digest", "kobo", at, 5, piece("unit", 0, 100))},
			occurrences: []EncounterOccurrence{occurrence("unit", 5, word("wort"))},
			want: []Encounter{met(
				span("digest", "kobo", at, 5, piece("unit", 0, 100)),
				occurrence("unit", 5, word("wort")),
			)},
		},
		{
			name:        "a span longer than five seconds counts",
			spans:       []EncounterSpan{span("digest", "kobo", at, 6, piece("unit", 0, 100))},
			occurrences: []EncounterOccurrence{occurrence("unit", 5, word("wort"))},
			want: []Encounter{met(
				span("digest", "kobo", at, 6, piece("unit", 0, 100)),
				occurrence("unit", 5, word("wort")),
			)},
		},
		{
			name:  "an occurrence counts where it starts, in a half-open piece",
			spans: []EncounterSpan{span("digest", "kobo", at, 10, piece("unit", 10, 20))},
			occurrences: []EncounterOccurrence{
				occurrence("unit", 9, word("vor")),
				occurrence("unit", 10, word("anfang")),
				occurrence("unit", 19, word("innen")),
				occurrence("unit", 20, word("ende")),
				occurrence("other", 10, word("andere")),
			},
			want: []Encounter{
				met(span("digest", "kobo", at, 10, piece("unit", 10, 20)), occurrence("unit", 10, word("anfang"))),
				met(span("digest", "kobo", at, 10, piece("unit", 10, 20)), occurrence("unit", 19, word("innen"))),
			},
		},
		{
			name: "overlapping scroll spans count the shared text once",
			spans: []EncounterSpan{
				span("digest", "kobo", at, 10, piece("unit", 0, 20)),
				span("digest", "kobo", at.Add(10*time.Second), 10, piece("unit", 15, 35)),
			},
			occurrences: []EncounterOccurrence{
				occurrence("unit", 5, word("eins")),
				occurrence("unit", 17, word("zwei")),
				occurrence("unit", 25, word("drei")),
			},
			want: []Encounter{
				met(span("digest", "kobo", at, 10, piece("unit", 0, 20)), occurrence("unit", 5, word("eins"))),
				met(span("digest", "kobo", at, 10, piece("unit", 0, 20)), occurrence("unit", 17, word("zwei"))),
				met(span("digest", "kobo", at.Add(10*time.Second), 10, piece("unit", 15, 35)), occurrence("unit", 25, word("drei"))),
			},
		},
		{
			name: "a redraw of the same text counts nothing new",
			spans: []EncounterSpan{
				span("digest", "kobo", at, 10, piece("unit", 0, 20)),
				span("digest", "kobo", at.Add(10*time.Second), 10, piece("unit", 0, 20)),
			},
			occurrences: []EncounterOccurrence{
				occurrence("unit", 5, word("eins")),
				occurrence("unit", 10, word("zwei")),
			},
			want: []Encounter{
				met(span("digest", "kobo", at, 10, piece("unit", 0, 20)), occurrence("unit", 5, word("eins"))),
				met(span("digest", "kobo", at, 10, piece("unit", 0, 20)), occurrence("unit", 10, word("zwei"))),
			},
		},
		{
			name: "paging back counts again",
			spans: []EncounterSpan{
				pageOne,
				pageTwo,
				span("digest", "kobo", at.Add(20*time.Second), 10, piece("unit", 0, 10)),
			},
			occurrences: []EncounterOccurrence{one, two},
			want: []Encounter{
				met(pageOne, one),
				met(pageTwo, two),
				met(span("digest", "kobo", at.Add(20*time.Second), 10, piece("unit", 0, 10)), one),
			},
		},
		{
			name: "rereading after more than ten minutes counts again",
			spans: []EncounterSpan{
				span("digest", "kobo", at, 10, piece("unit", 0, 20)),
				span("digest", "kobo", at.Add(10*time.Second+10*time.Minute+time.Second), 10, piece("unit", 0, 20)),
			},
			occurrences: []EncounterOccurrence{occurrence("unit", 5, word("eins"))},
			want: []Encounter{
				met(span("digest", "kobo", at, 10, piece("unit", 0, 20)), occurrence("unit", 5, word("eins"))),
				met(span("digest", "kobo", at.Add(10*time.Second+10*time.Minute+time.Second), 10, piece("unit", 0, 20)), occurrence("unit", 5, word("eins"))),
			},
		},
		{
			name: "rereading exactly ten minutes after the last span counts nothing new",
			spans: []EncounterSpan{
				span("digest", "kobo", at, 10, piece("unit", 0, 20)),
				span("digest", "kobo", at.Add(10*time.Second+10*time.Minute), 10, piece("unit", 0, 20)),
			},
			occurrences: []EncounterOccurrence{occurrence("unit", 5, word("eins"))},
			want: []Encounter{
				met(span("digest", "kobo", at, 10, piece("unit", 0, 20)), occurrence("unit", 5, word("eins"))),
			},
		},
		{
			name: "a counting span with no placed pieces resets newly shows",
			spans: []EncounterSpan{
				pageOne,
				span("digest", "kobo", at.Add(10*time.Second), 10),
				span("digest", "kobo", at.Add(20*time.Second), 10, piece("unit", 0, 10)),
			},
			occurrences: []EncounterOccurrence{one},
			want: []Encounter{
				met(pageOne, one),
				met(span("digest", "kobo", at.Add(20*time.Second), 10, piece("unit", 0, 10)), one),
			},
		},
		{
			name: "a brief flip back does not reset newly shows",
			spans: []EncounterSpan{
				pageOne,
				pageTwo,
				span("digest", "kobo", at.Add(20*time.Second), 3, piece("unit", 0, 10)),
				span("digest", "kobo", at.Add(23*time.Second), 10, piece("unit", 20, 30)),
			},
			occurrences: []EncounterOccurrence{one, two},
			want: []Encounter{
				met(pageOne, one),
				met(pageTwo, two),
			},
		},
		{
			name: "unplaced, too coarse and outside-the-text spans give nothing",
			spans: []EncounterSpan{
				span("digest", "kobo", at, 10),
				span("digest", "kobo", at.Add(10*time.Second), 10),
				span("digest", "kobo", at.Add(20*time.Second), 10),
			},
			occurrences: []EncounterOccurrence{occurrence("unit", 5, word("wort"))},
		},
		{
			name:  "an occurrence with no identity gives nothing",
			spans: []EncounterSpan{span("digest", "kobo", at, 10, piece("unit", 0, 20))},
			occurrences: []EncounterOccurrence{
				occurrence("unit", 5, nil),
				occurrence("unit", 10, word("wort")),
			},
			want: []Encounter{
				met(span("digest", "kobo", at, 10, piece("unit", 0, 20)), occurrence("unit", 10, word("wort"))),
			},
		},
		{
			name: "two Devices on one digest count once",
			spans: []EncounterSpan{
				span("digest", "kobo", at, 10, piece("unit", 0, 10)),
				span("digest", "phone", at.Add(10*time.Second), 10, piece("unit", 0, 10)),
			},
			occurrences: []EncounterOccurrence{one},
			want: []Encounter{
				met(span("digest", "kobo", at, 10, piece("unit", 0, 10)), one),
			},
		},
		{
			name: "a span of another Document digest does not suppress",
			spans: []EncounterSpan{
				span("digest", "kobo", at, 10, piece("unit", 0, 10)),
				span("another", "kobo", at.Add(10*time.Second), 10, piece("unit", 0, 10)),
			},
			occurrences: []EncounterOccurrence{one},
			want: []Encounter{
				met(span("digest", "kobo", at, 10, piece("unit", 0, 10)), one),
				met(span("another", "kobo", at.Add(10*time.Second), 10, piece("unit", 0, 10)), one),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, DeriveEncounters(tt.spans, tt.occurrences))
		})
	}
}
