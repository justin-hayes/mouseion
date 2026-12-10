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

// germanFormsIndex opens a dictionary index at indexFormat holding the German
// words the integration card tests ask for, as the derived index stores them.
// From germanAdjectivalNounsFormat the index also carries the
// weak-to-masculine Adjectival-noun links. The forms line itself is tested at
// the pure and render seams (study_forms_test.go); this builds the real index
// a card test reads.
func germanFormsIndex(t *testing.T, indexFormat int) *dictionary.Index {
	t.Helper()
	seeds := []string{
		`INSERT INTO entries VALUES ('de', 'haus', 'NOUN', '[{"Gloss":"house","Gender":"Neut","Article":"das","Plural":"Häuser"}]', 'Neut', 'das', 'Häuser', '', '', '')`,
		`INSERT INTO entries VALUES ('de', 'buch', 'NOUN', '[{"Gloss":"book","Gender":"Neut","Article":"das","Plural":"Bücher"}]', 'Neut', 'das', 'Bücher', '', '', '')`,
		`INSERT INTO entries VALUES ('de', 'krieg', 'NOUN', '[{"Gloss":"war","Gender":"Masc","Article":"der","Plural":"Kriege"}]', 'Masc', 'der', 'Kriege', '', '', '')`,
		`INSERT INTO entries VALUES ('de', 'adlige', 'NOUN', '[{"Gloss":"noblewoman","Gender":"Fem","Article":"die","Plural":"Adlige"}]', 'Fem', 'die', 'Adlige', '', '', '')`,
		`INSERT INTO entries VALUES ('de', 'adliger', 'NOUN', '[{"Gloss":"nobleman, noble, patrician, aristocrat (male or of unspecified gender)","Gender":"Masc","Article":"der","Plural":"Adlige"}]', 'Masc', 'der', 'Adlige', '', '', '')`,
		`INSERT INTO entries VALUES ('de', 'beamte', 'NOUN', '[{"Gloss":"female civil servant","Gender":"Fem","Article":"die","Plural":"Beamte"}]', 'Fem', 'die', 'Beamte', '', '', '')`,
		`INSERT INTO entries VALUES ('de', 'beamter', 'NOUN', '[{"Gloss":"civil servant (male or of unspecified gender)","Gender":"Masc","Article":"der","Plural":"Beamte"}]', 'Masc', 'der', 'Beamte', '', '', '')`,
	}
	withAdjectivalNouns := indexFormat >= germanAdjectivalNounsFormat
	if withAdjectivalNouns {
		seeds = append(seeds,
			`INSERT INTO german_adjectival_nouns VALUES ('adlige', 'adliger', 1)`,
			`INSERT INTO german_adjectival_nouns VALUES ('beamte', 'beamter', 0)`,
		)
	}
	path := testutil.WriteDictionaryIndex(t, indexFormat, withAdjectivalNouns, seeds...)
	index, err := dictionary.OpenIndex(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, index.Close()) })
	return index
}
