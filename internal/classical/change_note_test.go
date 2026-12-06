package classical

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChangeNoteIsAbsentForAVersionWithoutOne(t *testing.T) {
	note, ok := ChangeNote("no-such-version")
	assert.False(t, ok)
	assert.Empty(t, note)
}

func TestChangeNoteReturnsTheNoteOfAVersionThatHasOne(t *testing.T) {
	changeNotes["synthetic-version"] = "Adds a synthetic feature."
	t.Cleanup(func() { delete(changeNotes, "synthetic-version") })
	note, ok := ChangeNote("synthetic-version")
	assert.True(t, ok)
	assert.Equal(t, "Adds a synthetic feature.", note)
}

func TestChangeNoteOfTheNativeSyntaxVersionNamesSentenceConstructions(t *testing.T) {
	note, ok := ChangeNote("oga-agdt-syntax/1")
	assert.True(t, ok)
	assert.Equal(t, "Adds sentence constructions in Sentence study.", note)
}

func TestChangeNoteOfTheSpacingVersionsNamesTheSpacingCorrection(t *testing.T) {
	for _, version := range []string{"oga-agdt-syntax/3", "ola-agdt-syntax/3"} {
		t.Run(version, func(t *testing.T) {
			note, ok := ChangeNote(version)
			require.True(t, ok)
			require.Equal(t, "Corrects the spacing of the text.", note)
		})
	}
}

func TestChangeNoteOfTheNativeTagVersionsNamesTheTagsetInSentenceStudy(t *testing.T) {
	cases := map[string]string{
		"oga-agdt-syntax/2": "Adds the Greek Native tag and its AGDT tagset name in Sentence study.",
		"ola-agdt-syntax/2": "Adds the Latin Native tag and its AGDT tagset name in Sentence study.",
	}
	for version, want := range cases {
		t.Run(version, func(t *testing.T) {
			note, ok := ChangeNote(version)
			require.True(t, ok)
			require.Equal(t, want, note)
		})
	}
}
