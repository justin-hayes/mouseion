package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestIsDistinctForm covers hand-checked forms for every language with a mark
// table, the ADR 0165 examples, short words, several shown surfaces, and a
// language with no table entry.
func TestIsDistinctForm(t *testing.T) {
	t.Parallel()
	tests := []struct {
		language, surface string
		shown             []string
		want              bool
	}{
		// German: only case is folded, so an umlaut is a stem change.
		{"de", "sah", []string{"sehen"}, true},
		{"de", "sehen", []string{"sah"}, true},
		{"de", "gesehen", []string{"sehen"}, true},
		{"de", "fährt", []string{"fahren"}, true},
		{"de", "schönen", []string{"schön"}, false},
		{"de", "sah", []string{"sah"}, false},
		{"de", "sieht", []string{"sehen"}, true},
		{"de", "siehst", []string{"sieht"}, false},
		{"de", "haus", []string{"haus"}, false},
		{"de", "haeuser", []string{"haus"}, true},
		{"de", "hauses", []string{"haus"}, false},
		{"de", "häuser", []string{"haus"}, true},
		{"de", "häuser", []string{"hause"}, true},
		{"de", "gingen", []string{"gehen"}, true},
		{"de", "ging", []string{"gehen"}, true},
		{"de", "gegangen", []string{"gehen"}, true},
		{"de", "läuft", []string{"laufen"}, true},
		{"de", "laufen", []string{"laufen"}, false},
		{"de", "lief", []string{"laufen"}, true},
		{"de", "gelaufen", []string{"laufen"}, true},
		{"de", "ab", []string{"an"}, true},
		{"de", "am", []string{"an"}, true},
		{"de", "zu", []string{"zu"}, false},
		{"de", "im", []string{"in"}, true},
		{"de", "Haus", []string{"haus"}, false},
		{"de", "BÜCHER", []string{"buch"}, true},
		{"de", "buches", []string{"buch"}, false},
		{"de", "büchern", []string{"buch"}, true},
		{"de", "stand", []string{"stehen"}, true},
		{"de", "gestanden", []string{"stehen"}, true},
		{"de", "geht", []string{"gehen"}, false},
		{"de", "schöne", []string{"schön"}, false},
		{"de", "schöner", []string{"schön"}, false},
		{"de", "fahren", []string{"fährt"}, true},

		// Italian: grave and acute accents are regular, so they are folded.
		{"it", "vide", []string{"vedere"}, true},
		{"it", "vidi", []string{"vedere"}, true},
		{"it", "visto", []string{"vedere"}, true},
		{"it", "vedo", []string{"vedere"}, false},
		{"it", "vedi", []string{"vedere"}, false},
		{"it", "vede", []string{"vedere"}, false},
		{"it", "parlò", []string{"parlo"}, false},
		{"it", "parlò", []string{"parlare"}, false},
		{"it", "parlo", []string{"parlare"}, false},
		{"it", "parli", []string{"parlare"}, false},
		{"it", "parlano", []string{"parlare"}, false},
		{"it", "parlai", []string{"parlare"}, false},
		{"it", "parlammo", []string{"parlare"}, false},
		{"it", "è", []string{"essere"}, false},
		{"it", "sono", []string{"essere"}, true},
		{"it", "era", []string{"essere"}, true},
		{"it", "fummo", []string{"essere"}, true},
		{"it", "andò", []string{"andare"}, false},
		{"it", "andai", []string{"andare"}, false},
		{"it", "andiamo", []string{"andare"}, true},
		{"it", "vada", []string{"andare"}, true},
		{"it", "caffè", []string{"caffe"}, false},
		{"it", "perché", []string{"perche"}, false},
		{"it", "città", []string{"citta"}, false},
		{"it", "più", []string{"piu"}, false},
		{"it", "di", []string{"da"}, true},
		{"it", "è", []string{"e"}, false},
		{"it", "ho", []string{"hai"}, true},
		{"it", "sei", []string{"essere"}, true},
		{"it", "fu", []string{"essere"}, true},

		// French: accents and the cedilla are regular; the stem decides.
		{"fr", "achète", []string{"acheter"}, false},
		{"fr", "acheté", []string{"acheter"}, false},
		{"fr", "vais", []string{"aller"}, true},
		{"fr", "allé", []string{"aller"}, false},
		{"fr", "allée", []string{"aller"}, false},
		{"fr", "irai", []string{"aller"}, true},
		{"fr", "ira", []string{"aller"}, true},
		{"fr", "suis", []string{"être"}, true},
		{"fr", "étais", []string{"être"}, true},
		{"fr", "été", []string{"être"}, false},
		{"fr", "serai", []string{"être"}, true},
		{"fr", "garçon", []string{"garcon"}, false},
		{"fr", "français", []string{"francais"}, false},
		{"fr", "ça", []string{"ca"}, false},
		{"fr", "où", []string{"ou"}, false},
		{"fr", "a", []string{"as"}, false},
		{"fr", "il", []string{"elle"}, true},
		{"fr", "elle", []string{"elles"}, false},
		{"fr", "nous", []string{"vous"}, true},
		{"fr", "mange", []string{"mangé"}, false},
		{"fr", "mangeons", []string{"manger"}, false},
		{"fr", "mangera", []string{"manger"}, false},
		{"fr", "mangeais", []string{"manger"}, false},
		{"fr", "mangea", []string{"manger"}, false},
		{"fr", "fini", []string{"finir"}, false},
		{"fr", "finit", []string{"finir"}, false},
		{"fr", "finissons", []string{"finir"}, false},
		{"fr", "fais", []string{"faire"}, false},
		{"fr", "fait", []string{"faire"}, false},
		{"fr", "ferai", []string{"faire"}, true},
		{"fr", "château", []string{"chateau"}, false},
		{"fr", "âme", []string{"ame"}, false},
		{"fr", "Noël", []string{"noel"}, false},

		// Greek: tonos and dialytika are regular, so an accent shift is not a
		// stem change.
		{"el", "είδα", []string{"βλέπω"}, true},
		{"el", "έγραψα", []string{"γράφω"}, true},
		{"el", "γράφει", []string{"γράφω"}, false},
		{"el", "γράφω", []string{"γράφω"}, false},
		{"el", "βλέπω", []string{"βλέπω"}, false},
		{"el", "είδα", []string{"είδα"}, false},
		{"el", "λέω", []string{"λέγω"}, false},
		{"el", "λες", []string{"λέω"}, false},
		{"el", "λένε", []string{"λέω"}, false},
		{"el", "είπα", []string{"λέω"}, true},
		{"el", "πήγα", []string{"πηγαίνω"}, false},
		{"el", "πάω", []string{"πηγαίνω"}, true},
		{"el", "πάμε", []string{"πηγαίνω"}, true},
		{"el", "πήγε", []string{"πηγαίνω"}, false},
		{"el", "ήρθα", []string{"έρχομαι"}, true},
		{"el", "έρχομαι", []string{"έρχομαι"}, false},
		{"el", "ήπια", []string{"πίνω"}, true},
		{"el", "πίνω", []string{"πίνω"}, false},
		{"el", "πιω", []string{"πίνω"}, false},
		{"el", "πιεις", []string{"πίνω"}, true},
		{"el", "δίνω", []string{"δίνω"}, false},
		{"el", "έδωσα", []string{"δίνω"}, true},
		{"el", "δώσει", []string{"δίνω"}, true},
		{"el", "δώσω", []string{"δίνω"}, true},
		{"el", "παιδί", []string{"παιδι"}, false},
		{"el", "παιδιού", []string{"παιδί"}, false},
		{"el", "παιδιά", []string{"παιδί"}, false},
		{"el", "νερό", []string{"νερο"}, false},
		{"el", "νερά", []string{"νερό"}, false},
		{"el", "καλός", []string{"καλος"}, false},
		{"el", "καλή", []string{"καλός"}, false},
		{"el", "καλύτερος", []string{"καλός"}, false},
		{"el", "κακός", []string{"καλός"}, true},
		{"el", "μιλάω", []string{"μιλώ"}, false},
		{"el", "μίλησα", []string{"μιλώ"}, false},

		// A language with no table entry folds case only.
		{"la", "running", []string{"run"}, false},
		{"la", "ran", []string{"run"}, true},
		{"la", "Haus", []string{"HAUS"}, false},
		{"la", "naïve", []string{"naive"}, true},
		{"la", "café", []string{"cafe"}, false},

		// Several shown surfaces: one is enough to make a form not distinct.
		{"de", "siehst", []string{"sah", "sieht"}, false},
		{"de", "siehst", []string{"sah"}, true},
		{"de", "sah", []string{"sehen", "sieht"}, true},

		// Empty and blank input has no Distinct form.
		{"de", "", []string{"sehen"}, false},
		{"de", "sah", nil, false},
		{"de", "sah", []string{"", "  "}, false},
	}
	for _, test := range tests {
		t.Run(test.language+" "+test.surface+" against "+strings.Join(test.shown, ","), func(t *testing.T) {
			t.Parallel()
			require.Equal(t, test.want, IsDistinctForm(test.language, test.surface, test.shown))
		})
	}
}
