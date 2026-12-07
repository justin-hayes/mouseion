package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
)

// TestCardMarksAnElidedTargetBeforeTheNextWord pins that a target ending in an
// apostrophe is marked though the next word follows it directly (#3449).
func TestCardMarksAnElidedTargetBeforeTheNextWord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		sentence, target, before, after string
	}{
		{"Di com’era fatto il tuo paese.", "com’", "Di ", "era fatto il tuo paese."},
		{"Di com'era fatto il tuo paese.", "com'", "Di ", "era fatto il tuo paese."},
		{"Vidi l’uomo.", "l’", "Vidi ", "uomo."},
		{"L'inizio dell'anno.", "dell'", "L'inizio ", "anno."},
	} {
		t.Run(tc.sentence, func(t *testing.T) {
			t.Parallel()
			face := newCardFace("it", domain.StudyProgress{}, tc.sentence, tc.target, "", false)
			assert.True(t, face.Marked)
			assert.Equal(t, tc.before, face.Before)
			assert.Equal(t, tc.target, face.Target)
			assert.Equal(t, tc.after, face.After)
		})
	}
}

// TestCardMarksALeadingApostropheTargetAfterAWord pins that a target starting
// with an apostrophe is marked though a word precedes it directly.
func TestCardMarksALeadingApostropheTargetAfterAWord(t *testing.T) {
	t.Parallel()
	face := newCardFace("it", domain.StudyProgress{}, "Dammi’sto libro.", "’sto", "", false)
	assert.True(t, face.Marked)
	assert.Equal(t, "Dammi", face.Before)
	assert.Equal(t, "’sto", face.Target)
	assert.Equal(t, " libro.", face.After)
}

// TestCardKeepsTheWholeWordGuardBesideAnApostrophe pins that the guard still
// holds on a target's letter side and for ordinary words.
func TestCardKeepsTheWholeWordGuardBesideAnApostrophe(t *testing.T) {
	t.Parallel()

	t.Run("a word inside a longer word is not marked", func(t *testing.T) {
		t.Parallel()
		face := newCardFace("it", domain.StudyProgress{}, "Era sera.", "era", "", false)
		assert.False(t, face.Marked)
	})

	t.Run("an elided target ending a longer word is not marked", func(t *testing.T) {
		t.Parallel()
		face := newCardFace("it", domain.StudyProgress{}, "Nell’anno.", "l’", "", false)
		assert.False(t, face.Marked)
	})

	t.Run("a leading-apostrophe target starting a longer word is not marked", func(t *testing.T) {
		t.Parallel()
		face := newCardFace("it", domain.StudyProgress{}, "Di ’stolto.", "’sto", "", false)
		assert.False(t, face.Marked)
	})
}
