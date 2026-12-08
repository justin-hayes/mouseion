package dictionary

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/enrichment"
)

const greekNounFormsTable = `CREATE TABLE greek_noun_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, genitives_json TEXT NOT NULL, genders_json TEXT NOT NULL, plural_only INTEGER NOT NULL)`

// newGreekNounFormsIndex opens an index of the format that carries the
// greek_noun_forms table.
func newGreekNounFormsIndex(t *testing.T, seedStatements ...string) *Index {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	schema := strings.Replace(dictionaryGreekFixtureSchema, "('index_format', '2')", "('index_format', '11')", 1)
	for _, statement := range append([]string{schema, greekNounFormsTable}, seedStatements...) {
		_, err = db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
	require.NoError(t, db.Close())
	index, err := OpenIndex(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, index.Close()) })
	return index
}

func lookupGreekNoun(t *testing.T, index *Index, lemma string) enrichment.LexicalEntry {
	t.Helper()
	entry, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "grc", CanonicalLemma: lemma, UPOS: "NOUN"})
	require.NoError(t, err)
	require.True(t, found, lemma)
	return entry
}

func TestGreekNounLookupCarriesTheHeadTemplateForms(t *testing.T) {
	t.Parallel()
	index := newGreekNounFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('λόγος', 'NOUN', '', '[{"Gloss":"word"}]')`,
		`INSERT INTO greek_noun_forms VALUES ('λόγος', '', '["λόγου"]', '["m"]', 0)`,
	)

	entry := lookupGreekNoun(t, index, "λόγος")

	assert.Equal(t, []string{"λόγου"}, entry.Genitives)
	assert.Equal(t, []string{"Masc"}, entry.Genders)
	assert.False(t, entry.PluralOnly)
	assert.Equal(t, "word", entry.Senses[0].Gloss, "the Kaikki senses are unchanged")
}

func TestGreekNounLookupStripsLengthMarksAndKeepsEverythingElse(t *testing.T) {
	t.Parallel()
	index := newGreekNounFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('χώρα', 'NOUN', '', '[{"Gloss":"country"}]')`,
		`INSERT INTO greek_entries VALUES ('ἄνθρωπος', 'NOUN', '', '[{"Gloss":"human"}]')`,
		`INSERT INTO greek_entries VALUES ('ᾠδή', 'NOUN', '', '[{"Gloss":"song"}]')`,
		`INSERT INTO greek_noun_forms VALUES ('χώρα', '', '["χώρᾱς"]', '["f"]', 0)`,
		`INSERT INTO greek_noun_forms VALUES ('ἄνθρωπος', '', '["ᾰ̓νθρώπου"]', '["m","f"]', 0)`,
		`INSERT INTO greek_noun_forms VALUES ('ᾠδή', '', '["ᾠδῆς"]', '["f"]', 0)`,
	)

	assert.Equal(t, []string{"χώρας"}, lookupGreekNoun(t, index, "χώρα").Genitives)
	assert.Equal(t, []string{"ἀνθρώπου"}, lookupGreekNoun(t, index, "ἄνθρωπος").Genitives, "a breve and a breathing: only the breve goes")
	assert.Equal(t, []string{"ᾠδῆς"}, lookupGreekNoun(t, index, "ᾠδή").Genitives, "the iota subscript stays")
	assert.Equal(t, []string{"Masc", "Fem"}, lookupGreekNoun(t, index, "ἄνθρωπος").Genders, "a common-gender noun keeps both")
}

func TestGreekNounLookupKeepsSeveralGenitivesInOrderAndPluralOnly(t *testing.T) {
	t.Parallel()
	index := newGreekNounFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('σκῦλος', 'NOUN', '', '[{"Gloss":"x"}]')`,
		`INSERT INTO greek_entries VALUES ('Ἀθῆναι', 'NOUN', '', '[{"Gloss":"Athens"}]')`,
		`INSERT INTO greek_noun_forms VALUES ('σκῦλος', '', '["σκύλεος","σκύλους"]', '["n"]', 0)`,
		`INSERT INTO greek_noun_forms VALUES ('Ἀθῆναι', '', '["Ἀθηνῶν"]', '["f"]', 1)`,
	)

	assert.Equal(t, []string{"σκύλεος", "σκύλους"}, lookupGreekNoun(t, index, "σκῦλος").Genitives)
	athens := lookupGreekNoun(t, index, "Ἀθῆναι")
	assert.True(t, athens.PluralOnly)
	assert.Equal(t, []string{"Fem"}, athens.Genders)
}

func TestGreekNounLookupSharesFormsOnlyWhenHomographsAgree(t *testing.T) {
	t.Parallel()
	index := newGreekNounFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('δέος', 'NOUN', '1', '[{"Gloss":"fear"}]')`,
		`INSERT INTO greek_entries VALUES ('δέος', 'NOUN', '2', '[{"Gloss":"fear again"}]')`,
		`INSERT INTO greek_noun_forms VALUES ('δέος', '1', '["δέους"]', '["n"]', 0)`,
		`INSERT INTO greek_noun_forms VALUES ('δέος', '2', '["δέους"]', '["n"]', 0)`,
		`INSERT INTO greek_entries VALUES ('μέλος', 'NOUN', '1', '[{"Gloss":"limb"}]')`,
		`INSERT INTO greek_entries VALUES ('μέλος', 'NOUN', '2', '[{"Gloss":"song"}]')`,
		`INSERT INTO greek_noun_forms VALUES ('μέλος', '1', '["μέλους"]', '["n"]', 0)`,
		`INSERT INTO greek_noun_forms VALUES ('μέλος', '2', '["μέλεος"]', '["n"]', 0)`,
		`INSERT INTO greek_entries VALUES ('ἅλς', 'NOUN', '1', '[{"Gloss":"salt"}]')`,
		`INSERT INTO greek_entries VALUES ('ἅλς', 'NOUN', '2', '[{"Gloss":"sea"}]')`,
		`INSERT INTO greek_noun_forms VALUES ('ἅλς', '1', '["ἁλός"]', '["m"]', 0)`,
		`INSERT INTO greek_noun_forms VALUES ('ἅλς', '2', '["ἁλός"]', '["f"]', 0)`,
	)

	agreed := lookupGreekNoun(t, index, "δέος")
	assert.Equal(t, []string{"δέους"}, agreed.Genitives, "agreeing rows collapse into one record")
	assert.Equal(t, []string{"Neut"}, agreed.Genders)
	for _, lemma := range []string{"μέλος", "ἅλς"} {
		entry := lookupGreekNoun(t, index, lemma)
		assert.Empty(t, entry.Genitives, lemma+": rows that disagree give no forms")
		assert.Empty(t, entry.Genders, lemma)
	}
}

func TestGreekNounLookupIgnoresNounsWithoutRowsAndOtherPartsOfSpeech(t *testing.T) {
	t.Parallel()
	index := newGreekNounFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('λύω', 'VERB', '', '[{"Gloss":"loosen"}]')`,
		`INSERT INTO greek_entries VALUES ('ἄνθρωπος', 'NOUN', '', '[{"Gloss":"human"}]')`,
		`INSERT INTO greek_noun_forms VALUES ('λύω', '', '["x"]', '["m"]', 0)`,
	)

	verb, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "grc", CanonicalLemma: "λύω", UPOS: "VERB"})
	require.NoError(t, err)
	require.True(t, found)
	assert.Empty(t, verb.Genitives, "only a noun lookup reads the forms")
	assert.Empty(t, lookupGreekNoun(t, index, "ἄνθρωπος").Genitives)
}

func TestGreekNounLookupWithAnOlderIndexHasNoForms(t *testing.T) {
	t.Parallel()
	index := newGreekTestIndex(t, `INSERT INTO greek_entries VALUES ('λόγος', 'NOUN', '', '[{"Gloss":"word"}]')`)

	entry := lookupGreekNoun(t, index, "λόγος")

	assert.Empty(t, entry.Genitives)
	assert.Empty(t, entry.Genders)
}

func TestStripGreekLengthMarks(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "χώρας", stripGreekLengthMarks("χώρᾱς"))
	assert.Equal(t, "ἀνθρώπου", stripGreekLengthMarks("ᾰ̓νθρώπου"))
	assert.Equal(t, "ᾠδῆς", stripGreekLengthMarks("ᾠδῆς"))
}
