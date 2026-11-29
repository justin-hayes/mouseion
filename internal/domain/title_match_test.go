package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormaliseTitle(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"case", "Der LANGE Weg", "der lange weg"},
		{"german edition", "Die Verwandlung (German Edition)", "die verwandlung"},
		{"italian edition", "I promessi sposi (Italian Edition)", "i promessi sposi"},
		{"edition case", "Faust (german EDITION)", "faust"},
		{"other parenthetical kept", "Faust (Teil 1)", "faust (teil 1)"},
		{"inner parenthetical kept", "Faust (German Edition) Teil 1", "faust (german edition) teil 1"},
		{"subtitle after colon", "Route match: familiar German", "route match"},
		{"subtitle after middle dot", "Der Roman · Ein Versuch", "der roman"},
		{"first separator only", "A: B · C", "a"},
		{"edition then subtitle", "Faust: Der Tragödie erster Teil (German Edition)", "faust"},
		{"edition before subtitle", "Faust (German Edition): Teil 1", "faust"},
		{"whitespace", "  Der \t lange\n Weg  ", "der lange weg"},
		{"nfc and nfd agree", "Über die Berge", "uber die berge"},
		{"nfd input", "Über die Berge", "uber die berge"},
		{"greek with subtitle", "Ἱστορίαι · Βιβλίον Α", "ιστοριαι"},
		{"greek ano teleia", "Ἱστορίαι· Βιβλίον Α", "ιστοριαι"},
		{"final sigma", "ΛΌΓΟΣ", "λογοσ"},
		{"only edition", "(German Edition)", ""},
		{"empty", "   ", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, NormaliseTitle(tc.in))
		})
	}
}

func TestNormaliseTitleTreatsFinalSigmaAndSigmaAlike(t *testing.T) {
	assert.Equal(t, NormaliseTitle("Λόγος"), NormaliseTitle("ΛΌΓΟΣ"))
	assert.Equal(t, NormaliseTitle("Λόγος"), NormaliseTitle("λόγοσ"))
}

func TestNormaliseTitleComposition(t *testing.T) {
	assert.Equal(t, NormaliseTitle("Über"), NormaliseTitle("Über"))
}

func TestSuggestBook(t *testing.T) {
	books := []Book{
		{ID: "b1", Title: "Die Verwandlung"},
		{ID: "b2", Title: "Faust: Der Tragödie erster Teil"},
		{ID: "b3", Title: "Ἱστορίαι"},
		{ID: "b4", Title: "Dubletten"},
		{ID: "b5", Title: "dubletten (German Edition)"},
	}
	for _, tc := range []struct {
		name, title, want string
	}{
		{"edition title", "Die Verwandlung (German Edition)", "b1"},
		{"subtitle on the book", "Faust", "b2"},
		{"subtitle on the document", "Faust · Erster Teil", "b2"},
		{"greek", "ἱστορίαι: Βιβλίον Α", "b3"},
		{"several equal matches", "Dubletten", ""},
		{"no match", "Unbekannt", ""},
		{"no title", "", ""},
		{"blank title", "  ", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, ok := SuggestBook(tc.title, books)
			assert.Equal(t, tc.want != "", ok)
			assert.Equal(t, tc.want, id)
		})
	}
}

func TestSuggestBookIgnoresBooksWithoutTitle(t *testing.T) {
	id, ok := SuggestBook("(German Edition)", []Book{{ID: "b1", Title: ""}})
	assert.False(t, ok)
	assert.Empty(t, id)
}

func TestTitlesAmbiguous(t *testing.T) {
	for _, tc := range []struct {
		name   string
		titles []string
		want   bool
	}{
		{"none", nil, false},
		{"one", []string{"Faust"}, false},
		{"different books", []string{"Faust", "Romeo und Julia"}, true},
		{"case", []string{"Faust", "FAUST"}, false},
		{"edition", []string{"Faust", "Faust (German Edition)"}, false},
		{"subtitle", []string{"Faust", "Faust: Der Tragödie erster Teil"}, false},
		{"accents", []string{"Über die Berge", "Uber die Berge"}, false},
		{"empty titles name nothing", []string{"", "Faust", ""}, false},
		{"all empty", []string{"", " "}, false},
		{"empty beside two books", []string{"", "Faust", "Hamlet"}, true},
		{"greek", []string{"Ἱστορίαι", "Λόγος"}, true},
		{"greek final sigma", []string{"Λόγος", "ΛΌΓΟΣ"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, TitlesAmbiguous(tc.titles))
		})
	}
}

func TestDistinctTitlesSortsAndDropsEmptyAndRepeated(t *testing.T) {
	t.Run("sorted and without repeats", func(t *testing.T) {
		require.Equal(t, []string{"Faust", "Hamlet"}, DistinctTitles([]string{"Hamlet", "", "Faust", "Hamlet"}))
	})
	t.Run("only empty titles", func(t *testing.T) {
		require.Empty(t, DistinctTitles([]string{""}))
	})
}
