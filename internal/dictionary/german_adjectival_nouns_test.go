package dictionary

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/enrichment"
)

const germanAdjectivalNounsTable = `CREATE TABLE german_adjectival_nouns (weak TEXT NOT NULL, masculine TEXT NOT NULL, female_equivalent INTEGER NOT NULL)`

// createGermanIndexDatabase writes an index at the requested format, including
// every table OpenIndex loads at that format, and returns its path.
func createGermanIndexDatabase(t *testing.T, indexFormat int, withAdjectivalTable bool, seedStatements ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	schema := fmt.Sprintf(`CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, h_status TEXT NOT NULL, PRIMARY KEY(language, lemma, upos));
CREATE TABLE greek_entries (headword TEXT NOT NULL, upos TEXT NOT NULL, etymology_number TEXT NOT NULL, senses_json TEXT NOT NULL);
INSERT INTO metadata VALUES ('provider_version', 'fixture-v1');
INSERT INTO metadata VALUES ('index_format', '%d');`, indexFormat)
	statements := []string{schema, greekNounFormsTable, greekVerbFormsTable, greekAdjectiveFormsTable}
	if withAdjectivalTable {
		statements = append(statements, germanAdjectivalNounsTable)
	}
	statements = append(statements, seedStatements...)
	for _, statement := range statements {
		_, err = db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
	require.NoError(t, db.Close())
	return path
}

// newGermanAdjectivalNounsIndex opens a German index at the requested format
// with the german_adjectival_nouns table when that format carries it.
func newGermanAdjectivalNounsIndex(t *testing.T, indexFormat int, seedStatements ...string) *Index {
	t.Helper()
	path := createGermanIndexDatabase(t, indexFormat, indexFormat >= 14, seedStatements...)
	index, err := OpenIndex(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, index.Close()) })
	return index
}

func germanEntry(lemma, gloss, gender, article, plural string) string {
	return fmt.Sprintf(
		`INSERT INTO entries VALUES ('de', '%s', 'NOUN', '[{"Gloss":%q,"Gender":%q,"Article":%q,"Plural":%q}]', '%s', '%s', '%s', '', '', '')`,
		lemma, gloss, gender, article, plural, gender, article, plural,
	)
}

func germanAdjectivalNounsSeeds() []string {
	return []string{
		germanEntry("adlige", "noblewoman", "Fem", "die", "Adlige"),
		germanEntry("adliger", "nobleman, noble, patrician, aristocrat (male or of unspecified gender)", "Masc", "der", "Adlige"),
		`INSERT INTO entries VALUES ('de', 'adlige', 'ADJ', '[{"Gloss":"noble (adjective)"}]', '', '', '', '', '', '')`,
		`INSERT INTO entries VALUES ('it', 'adlige', 'NOUN', '[{"Gloss":"an Italian word"}]', '', '', '', '', '', '')`,
		germanEntry("beamte", "female civil servant", "Fem", "die", "Beamte"),
		germanEntry("beamter", "civil servant (male or of unspecified gender)", "Masc", "der", "Beamte"),
		germanEntry("rechte", "right hand or side", "Fem", "die", "Rechte"),
		germanEntry("krieg", "war", "Masc", "der", "Kriege"),
		`INSERT INTO german_adjectival_nouns VALUES ('adlige', 'adliger', 1)`,
		`INSERT INTO german_adjectival_nouns VALUES ('beamte', 'beamter', 0)`,
	}
}

func lookupGermanNoun(t *testing.T, index *Index, lemma string) enrichment.LexicalEntry {
	t.Helper()
	entry, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "de", CanonicalLemma: lemma, UPOS: "NOUN"})
	require.NoError(t, err)
	require.True(t, found, lemma)
	return entry
}

func TestGermanAdjectivalNounLookupReadsTheMasculineEntry(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 14, germanAdjectivalNounsSeeds()...)

	entry := lookupGermanNoun(t, index, "adlige")

	assert.Equal(t, "nobleman, noble, patrician, aristocrat (male or of unspecified gender)", entry.Senses[0].Gloss)
	assert.Equal(t, "Masc", entry.Gender)
	assert.True(t, entry.AdjectivalNoun)
	assert.True(t, entry.HasFemaleEquivalent)

	direct := lookupGermanNoun(t, index, "adliger")
	assert.Equal(t, entry.Senses[0].Gloss, direct.Senses[0].Gloss)
	assert.NotEqual(t, direct.Senses[0].EvidenceID, entry.Senses[0].EvidenceID,
		"the weak-form lookup keeps the requested lemma in its evidence identity")
}

func TestGermanAdjectivalNounLookupWithoutAFemaleEquivalentUsesTheSyntheticWeakForm(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 14, germanAdjectivalNounsSeeds()...)

	entry := lookupGermanNoun(t, index, "beamte")

	assert.Equal(t, "civil servant (male or of unspecified gender)", entry.Senses[0].Gloss)
	assert.Equal(t, "Masc", entry.Gender)
	assert.True(t, entry.AdjectivalNoun)
	assert.False(t, entry.HasFemaleEquivalent)
}

func TestGermanNounLookupWithoutALinkIsUnchanged(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 14, germanAdjectivalNounsSeeds()...)

	rechte := lookupGermanNoun(t, index, "rechte")
	assert.Equal(t, "right hand or side", rechte.Senses[0].Gloss)
	assert.Equal(t, "Fem", rechte.Gender)
	assert.False(t, rechte.AdjectivalNoun)
	assert.False(t, rechte.HasFemaleEquivalent)

	krieg := lookupGermanNoun(t, index, "krieg")
	assert.Equal(t, "war", krieg.Senses[0].Gloss)
	assert.Equal(t, "Masc", krieg.Gender)
	assert.False(t, krieg.AdjectivalNoun)
	assert.False(t, krieg.HasFemaleEquivalent)
}

func TestGermanAdjectivalNounLinkAppliesOnlyToGermanNouns(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 14, germanAdjectivalNounsSeeds()...)

	adjective, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "de", CanonicalLemma: "adlige", UPOS: "ADJ"})
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "noble (adjective)", adjective.Senses[0].Gloss)
	assert.False(t, adjective.AdjectivalNoun, "the substitution is for German NOUN lookups only")

	italian, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "it", CanonicalLemma: "adlige", UPOS: "NOUN"})
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "an Italian word", italian.Senses[0].Gloss)
	assert.False(t, italian.AdjectivalNoun, "the link is German only")
}

func TestGermanAdjectivalNounLookupFallsBackWhenTheMasculineEntryIsMissing(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 14,
		germanEntry("adlige", "noblewoman", "Fem", "die", "Adlige"),
		`INSERT INTO german_adjectival_nouns VALUES ('adlige', 'adliger', 1)`,
	)

	entry := lookupGermanNoun(t, index, "adlige")

	assert.Equal(t, "noblewoman", entry.Senses[0].Gloss)
	assert.Equal(t, "Fem", entry.Gender)
	assert.False(t, entry.AdjectivalNoun, "a dangling link is read as today")
	assert.False(t, entry.HasFemaleEquivalent)
}

func TestGermanAdjectivalNounLookupOnAPreviousIndexFormatIsUnchanged(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 13,
		germanEntry("adlige", "noblewoman", "Fem", "die", "Adlige"),
		germanEntry("adliger", "nobleman, noble, patrician, aristocrat (male or of unspecified gender)", "Masc", "der", "Adlige"),
	)

	entry := lookupGermanNoun(t, index, "adlige")

	assert.Equal(t, "noblewoman", entry.Senses[0].Gloss)
	assert.Equal(t, "Fem", entry.Gender)
	assert.False(t, entry.AdjectivalNoun)
	assert.False(t, entry.HasFemaleEquivalent)
}

func TestOpenIndexRejectsANewFormatWithoutTheAdjectivalNounTable(t *testing.T) {
	t.Parallel()
	path := createGermanIndexDatabase(t, 14, false)

	index, err := OpenIndex(t.Context(), path)

	require.Error(t, err)
	assert.Nil(t, index)
	require.ErrorIs(t, err, ErrInvalidIndex)
}

func TestOpenIndexRejectsMalformedAdjectivalNounRows(t *testing.T) {
	t.Parallel()
	const nullableTable = `CREATE TABLE german_adjectival_nouns (weak TEXT, masculine TEXT, female_equivalent INTEGER NOT NULL)`
	path := createGermanIndexDatabase(t, 14, false, nullableTable, `INSERT INTO german_adjectival_nouns VALUES (NULL, 'adliger', 1)`)

	index, err := OpenIndex(t.Context(), path)

	require.Error(t, err)
	assert.Nil(t, index)
	require.ErrorIs(t, err, ErrInvalidIndex)
}
