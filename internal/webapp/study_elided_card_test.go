package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// markedSplit is a card face's sentence split around its marked target.
type markedSplit struct {
	Before, Target, After string
	Marked                bool
}

// TestCardMarksATargetWhoseApostropheEndsItsWord pins that a target with an
// apostrophe on its edge is marked though a word touches that edge (#3449).
func TestCardMarksATargetWhoseApostropheEndsItsWord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, sentence, target string
		want                   markedSplit
	}{
		{
			"an elided target is marked before the next word", "Di com’era fatto il tuo paese.", "com’",
			markedSplit{"Di ", "com’", "era fatto il tuo paese.", true},
		},
		{
			"a straight apostrophe ends an elided target too", "Di com'era fatto il tuo paese.", "com'",
			markedSplit{"Di ", "com'", "era fatto il tuo paese.", true},
		},
		{
			"a one-letter elided article is marked", "Vidi l’uomo.", "l’",
			markedSplit{"Vidi ", "l’", "uomo.", true},
		},
		{
			"the elided target is found past an earlier elision", "L'inizio dell'anno.", "dell'",
			markedSplit{"L'inizio ", "dell'", "anno.", true},
		},
		{
			"a leading-apostrophe target is marked after a word", "Dammi’sto libro.", "’sto",
			markedSplit{"Dammi", "’sto", " libro.", true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			face := newCardFace("it", domain.StudyProgress{}, tc.sentence, tc.target, "", nil, false)
			require.Equal(t, tc.want, markedSplit{face.Before, face.Target, face.After, face.Marked})
		})
	}
}

// TestCardKeepsTheWholeWordGuardOnATargetsLetterEdge pins that a target is
// never marked inside a longer word on an edge that is a letter.
func TestCardKeepsTheWholeWordGuardOnATargetsLetterEdge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, sentence, target string
	}{
		{"an ordinary word inside a longer word is not marked", "Era sera.", "era"},
		{"an elided target ending a longer word is not marked", "Nell’anno.", "l’"},
		{"a leading-apostrophe target starting a longer word is not marked", "Di ’stolto.", "’sto"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			face := newCardFace("it", domain.StudyProgress{}, tc.sentence, tc.target, "", nil, false)
			require.False(t, face.Marked)
		})
	}
}
