//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// germanAdjectivalNounsFormat is the index format that first carries the
// german_adjectival_nouns links (issue #3575, ADR 0172).
const germanAdjectivalNounsFormat = 14

// germanFormsIndex opens a dictionary index at germanAdjectivalNounsFormat
// holding the German words the integration card tests ask for, as the derived
// index stores them. The format carries the german_adjectival_nouns table
// OpenIndex requires, left empty: no card test reads an Adjectival-noun form.
// The forms line itself is tested at the pure and render seams
// (study_forms_test.go); this builds the real index a card test reads.
func germanFormsIndex(t *testing.T) *dictionary.Index {
	t.Helper()
	seeds := []string{
		`INSERT INTO entries VALUES ('de', 'haus', 'NOUN', '[{"Gloss":"house","Gender":"Neut","Article":"das","Plural":"Häuser"}]', 'Neut', 'das', 'Häuser', '', '', '')`,
	}
	path := testutil.WriteDictionaryIndex(t, germanAdjectivalNounsFormat, true, seeds...)
	index, err := dictionary.OpenIndex(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, index.Close()) })
	return index
}
