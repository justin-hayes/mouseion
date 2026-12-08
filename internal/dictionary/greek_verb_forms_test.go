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

const greekVerbFormsTable = `CREATE TABLE greek_verb_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, future TEXT NOT NULL, aorist TEXT NOT NULL, perfect_active TEXT NOT NULL, perfect_middle_passive TEXT NOT NULL, aorist_passive TEXT NOT NULL)`

// newGreekVerbFormsIndexAt opens an index of the given format with the
// greek_verb_forms table.
func newGreekVerbFormsIndexAt(t *testing.T, format string, seedStatements ...string) *Index {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	schema := strings.Replace(dictionaryGreekFixtureSchema, "('index_format', '2')", "('index_format', '"+format+"')", 1)
	for _, statement := range append([]string{schema, greekNounFormsTable, greekVerbFormsTable}, seedStatements...) {
		_, err = db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
	require.NoError(t, db.Close())
	index, err := OpenIndex(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, index.Close()) })
	return index
}

func newGreekVerbFormsIndex(t *testing.T, seedStatements ...string) *Index {
	t.Helper()
	return newGreekVerbFormsIndexAt(t, "12", seedStatements...)
}

func lookupGreekVerb(t *testing.T, index *Index, lemma string) enrichment.LexicalEntry {
	t.Helper()
	entry, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "grc", CanonicalLemma: lemma, UPOS: "VERB"})
	require.NoError(t, err)
	require.True(t, found, lemma)
	return entry
}

func TestGreekVerbLookupCarriesThePrincipalParts(t *testing.T) {
	t.Parallel()
	index := newGreekVerbFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('λύω', 'VERB', '', '[{"Gloss":"loose"}]')`,
		`INSERT INTO greek_verb_forms VALUES ('λύω', '', 'λύσω', 'ἔλυσα', 'λέλυκα', 'λέλυμαι', 'ἐλύθην')`,
	)

	entry := lookupGreekVerb(t, index, "λύω")

	assert.Equal(t, []string{"λύσω", "ἔλυσα", "λέλυκα", "λέλυμαι", "ἐλύθην"}, entry.GreekVerbParts)
	assert.Equal(t, "loose", entry.Senses[0].Gloss, "the Kaikki senses are unchanged")
	assert.Empty(t, entry.PrincipalParts, "German and Italian principal parts are a separate field")
}

func TestGreekVerbLookupKeepsAMissingPartInItsSlotAndStripsLengthMarks(t *testing.T) {
	t.Parallel()
	index := newGreekVerbFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('λύω', 'VERB', '', '[{"Gloss":"loose"}]')`,
		`INSERT INTO greek_verb_forms VALUES ('λύω', '', 'λῡ́σω', '', 'λέλῠκᾰ', '', 'ἐλῠ́θην')`,
	)

	entry := lookupGreekVerb(t, index, "λύω")

	assert.Equal(t, []string{"λύσω", "", "λέλυκα", "", "ἐλύθην"}, entry.GreekVerbParts)
}

func TestGreekVerbLookupMatchesAHeadwordCarryingLengthMarks(t *testing.T) {
	t.Parallel()
	index := newGreekVerbFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('λύω', 'VERB', '', '[{"Gloss":"loose"}]')`,
		`INSERT INTO greek_verb_forms VALUES ('λῡ́ω', '', 'λύσω', '', '', '', '')`,
	)

	assert.Equal(t, "λύσω", lookupGreekVerb(t, index, "λύω").GreekVerbParts[0])
}

func TestGreekVerbLookupSharesPartsOnlyWhenHomographsAgree(t *testing.T) {
	t.Parallel()
	index := newGreekVerbFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('ἄγω', 'VERB', '1', '[{"Gloss":"lead"}]')`,
		`INSERT INTO greek_entries VALUES ('ἄγω', 'VERB', '2', '[{"Gloss":"break"}]')`,
		`INSERT INTO greek_verb_forms VALUES ('ἄγω', '1', 'ἄξω', 'ἤγαγον', 'ἦχα', 'ἦγμαι', 'ἤχθην')`,
		`INSERT INTO greek_verb_forms VALUES ('ἄγω', '2', 'ἄξω', 'ἤγαγον', 'ἦχα', 'ἦγμαι', 'ἤχθην')`,
		`INSERT INTO greek_entries VALUES ('δέω', 'VERB', '1', '[{"Gloss":"bind"}]')`,
		`INSERT INTO greek_entries VALUES ('δέω', 'VERB', '2', '[{"Gloss":"lack"}]')`,
		`INSERT INTO greek_verb_forms VALUES ('δέω', '1', 'δήσω', '', '', '', '')`,
		`INSERT INTO greek_verb_forms VALUES ('δέω', '2', 'δεήσω', '', '', '', '')`,
		`INSERT INTO greek_entries VALUES ('λείπω', 'VERB', '1', '[{"Gloss":"leave"}]')`,
		`INSERT INTO greek_entries VALUES ('λείπω', 'VERB', '2', '[{"Gloss":"fail"}]')`,
		`INSERT INTO greek_verb_forms VALUES ('λείπω', '1', 'λείψω', '', '', '', '')`,
		`INSERT INTO greek_verb_forms VALUES ('λείπω', '2', '', '', '', '', '')`,
	)

	assert.Equal(t, []string{"ἄξω", "ἤγαγον", "ἦχα", "ἦγμαι", "ἤχθην"}, lookupGreekVerb(t, index, "ἄγω").GreekVerbParts)
	assert.Empty(t, lookupGreekVerb(t, index, "δέω").GreekVerbParts, "entries that disagree give no parts")
	assert.Empty(t, lookupGreekVerb(t, index, "λείπω").GreekVerbParts, "an entry without parts disagrees with one that has them")
}

func TestGreekVerbLookupIgnoresOtherPartsOfSpeechAndMissingRows(t *testing.T) {
	t.Parallel()
	index := newGreekVerbFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('λύω', 'VERB', '', '[{"Gloss":"loose"}]')`,
		`INSERT INTO greek_entries VALUES ('λύω', 'NOUN', '', '[{"Gloss":"x"}]')`,
		`INSERT INTO greek_entries VALUES ('ἀγαπάω', 'VERB', '', '[{"Gloss":"love"}]')`,
		`INSERT INTO greek_verb_forms VALUES ('λύω', '', 'λύσω', '', '', '', '')`,
	)

	nounEntry, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "grc", CanonicalLemma: "λύω", UPOS: "NOUN"})
	require.NoError(t, err)
	require.True(t, found)
	assert.Empty(t, nounEntry.GreekVerbParts, "only a verb carries principal parts")
	assert.Empty(t, lookupGreekVerb(t, index, "ἀγαπάω").GreekVerbParts, "a verb without a row has none")
}

func TestGreekVerbLookupWithAnOlderIndexHasNoParts(t *testing.T) {
	t.Parallel()
	index := newGreekVerbFormsIndexAt(t, "11",
		`INSERT INTO greek_entries VALUES ('λύω', 'VERB', '', '[{"Gloss":"loose"}]')`,
		`INSERT INTO greek_verb_forms VALUES ('λύω', '', 'λύσω', '', '', '', '')`,
	)

	assert.Empty(t, lookupGreekVerb(t, index, "λύω").GreekVerbParts)
}
