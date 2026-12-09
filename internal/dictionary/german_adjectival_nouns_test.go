package dictionary

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/testutil"
)

// newGermanAdjectivalNounsIndex opens a German index at the requested format
// with the german_adjectival_nouns table when that format carries it.
func newGermanAdjectivalNounsIndex(t *testing.T, indexFormat int, seedStatements ...string) *Index {
	t.Helper()
	path := testutil.WriteDictionaryIndex(t, indexFormat, indexFormat >= 14, seedStatements...)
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

	t.Run("the masculine entry supplies the meaning and gender", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "nobleman, noble, patrician, aristocrat (male or of unspecified gender)", entry.Senses[0].Gloss)
		require.Equal(t, "Masc", entry.Gender)
	})
	t.Run("the word is marked an Adjectival noun with a female equivalent", func(t *testing.T) {
		t.Parallel()
		require.True(t, entry.AdjectivalNoun)
		require.True(t, entry.HasFemaleEquivalent)
	})
	t.Run("the weak-form lookup keeps the requested lemma in its evidence identity", func(t *testing.T) {
		t.Parallel()
		direct := lookupGermanNoun(t, index, "adliger")
		require.Equal(t, entry.Senses[0].Gloss, direct.Senses[0].Gloss)
		require.NotEqual(t, direct.Senses[0].EvidenceID, entry.Senses[0].EvidenceID)
	})
}

func TestGermanAdjectivalNounLookupWithoutAFemaleEquivalentUsesTheSyntheticWeakForm(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 14, germanAdjectivalNounsSeeds()...)
	entry := lookupGermanNoun(t, index, "beamte")

	t.Run("the masculine entry supplies the meaning and gender", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "civil servant (male or of unspecified gender)", entry.Senses[0].Gloss)
		require.Equal(t, "Masc", entry.Gender)
	})
	t.Run("the word is marked an Adjectival noun without a female equivalent", func(t *testing.T) {
		t.Parallel()
		require.True(t, entry.AdjectivalNoun)
		require.False(t, entry.HasFemaleEquivalent)
	})
}

func TestGermanNounLookupWithoutALinkIsUnchanged(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 14, germanAdjectivalNounsSeeds()...)

	t.Run("a weak adjectival entry that does not link keeps its own meaning", func(t *testing.T) {
		t.Parallel()
		rechte := lookupGermanNoun(t, index, "rechte")
		require.Equal(t, "right hand or side", rechte.Senses[0].Gloss)
		require.Equal(t, "Fem", rechte.Gender)
		require.False(t, rechte.AdjectivalNoun)
		require.False(t, rechte.HasFemaleEquivalent)
	})
	t.Run("an ordinary noun is unchanged", func(t *testing.T) {
		t.Parallel()
		krieg := lookupGermanNoun(t, index, "krieg")
		require.Equal(t, "war", krieg.Senses[0].Gloss)
		require.Equal(t, "Masc", krieg.Gender)
		require.False(t, krieg.AdjectivalNoun)
		require.False(t, krieg.HasFemaleEquivalent)
	})
}

func TestGermanAdjectivalNounLinkAppliesOnlyToGermanNouns(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 14, germanAdjectivalNounsSeeds()...)

	t.Run("an adjective keeps its own entry", func(t *testing.T) {
		t.Parallel()
		adjective, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "de", CanonicalLemma: "adlige", UPOS: "ADJ"})
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, "noble (adjective)", adjective.Senses[0].Gloss)
		require.False(t, adjective.AdjectivalNoun, "the substitution is for German NOUN lookups only")
	})
	t.Run("another language keeps its own entry", func(t *testing.T) {
		t.Parallel()
		italian, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "it", CanonicalLemma: "adlige", UPOS: "NOUN"})
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, "an Italian word", italian.Senses[0].Gloss)
		require.False(t, italian.AdjectivalNoun, "the link is German only")
	})
}

func TestGermanAdjectivalNounLookupFallsBackWhenTheMasculineEntryIsMissing(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 14,
		germanEntry("adlige", "noblewoman", "Fem", "die", "Adlige"),
		`INSERT INTO german_adjectival_nouns VALUES ('adlige', 'adliger', 1)`,
	)
	entry := lookupGermanNoun(t, index, "adlige")

	t.Run("the weak entry is read as today", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "noblewoman", entry.Senses[0].Gloss)
		require.Equal(t, "Fem", entry.Gender)
	})
	t.Run("no Adjectival-noun fact is reported", func(t *testing.T) {
		t.Parallel()
		require.False(t, entry.AdjectivalNoun, "a dangling link is read as today")
		require.False(t, entry.HasFemaleEquivalent)
	})
}

func TestGermanAdjectivalNounLookupOnAPreviousIndexFormatIsUnchanged(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 13,
		germanEntry("adlige", "noblewoman", "Fem", "die", "Adlige"),
		germanEntry("adliger", "nobleman, noble, patrician, aristocrat (male or of unspecified gender)", "Masc", "der", "Adlige"),
	)
	entry := lookupGermanNoun(t, index, "adlige")

	t.Run("the weak entry is read as today", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "noblewoman", entry.Senses[0].Gloss)
		require.Equal(t, "Fem", entry.Gender)
	})
	t.Run("no Adjectival-noun fact is reported", func(t *testing.T) {
		t.Parallel()
		require.False(t, entry.AdjectivalNoun)
		require.False(t, entry.HasFemaleEquivalent)
	})
}

func TestOpenIndexRejectsANewFormatWithoutTheAdjectivalNounTable(t *testing.T) {
	t.Parallel()
	path := testutil.WriteDictionaryIndex(t, 14, false)

	index, err := OpenIndex(t.Context(), path)

	require.Error(t, err)
	require.Nil(t, index)
	require.ErrorIs(t, err, ErrInvalidIndex)
}

func TestGermanAdjectivalNounLookupReportsAnUnreadableWeakEntry(t *testing.T) {
	t.Parallel()
	index := newGermanAdjectivalNounsIndex(t, 14,
		// The masculine entry is absent, so the lookup falls back to this weak
		// row; its unreadable senses must surface as an error, not be ignored.
		`INSERT INTO entries VALUES ('de', 'adlige', 'NOUN', 'not-json', '', '', '', '', '', '')`,
		`INSERT INTO german_adjectival_nouns VALUES ('adlige', 'adliger', 1)`,
	)

	_, _, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "de", CanonicalLemma: "adlige", UPOS: "NOUN"})

	require.Error(t, err)
	require.Contains(t, err.Error(), "dictionary senses")
}

func TestOpenIndexRejectsAnAdjectivalNounTableThatFailsMidRead(t *testing.T) {
	t.Parallel()
	// A view whose third row's computed column raises on read stands in for a
	// corrupt table: the query succeeds but iteration reports the failure.
	const erroringView = `CREATE VIEW german_adjectival_nouns AS SELECT rowid AS rowid, weak, masculine, ` +
		`CASE WHEN weak = 'adliger' THEN abs(-9223372036854775808) ELSE female_equivalent END AS female_equivalent ` +
		`FROM german_adjectival_noun_rows`
	path := testutil.WriteDictionaryIndex(t, 14, false,
		`CREATE TABLE german_adjectival_noun_rows (weak TEXT NOT NULL, masculine TEXT NOT NULL, female_equivalent INTEGER NOT NULL)`,
		`INSERT INTO german_adjectival_noun_rows VALUES ('adlige', 'adliger', 1)`,
		`INSERT INTO german_adjectival_noun_rows VALUES ('beamte', 'beamter', 0)`,
		`INSERT INTO german_adjectival_noun_rows VALUES ('adliger', 'adliger', 1)`,
		erroringView,
	)

	index, err := OpenIndex(t.Context(), path)

	require.Error(t, err)
	require.Nil(t, index)
	require.ErrorIs(t, err, ErrInvalidIndex)
}

func TestLoadGermanAdjectivalNounsReportsAnUnreadableFormat(t *testing.T) {
	t.Parallel()
	// OpenIndex reads the format for earlier loaders first, so this loader's
	// failure path is exercised directly against a database with no metadata.
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	index := &Index{db: db}

	err = index.loadGermanAdjectivalNouns(t.Context())

	require.ErrorIs(t, err, ErrInvalidIndex)
}

func TestOpenIndexRejectsMalformedAdjectivalNounRows(t *testing.T) {
	t.Parallel()
	const nullableTable = `CREATE TABLE german_adjectival_nouns (weak TEXT, masculine TEXT, female_equivalent INTEGER NOT NULL)`
	path := testutil.WriteDictionaryIndex(t, 14, false, nullableTable, `INSERT INTO german_adjectival_nouns VALUES (NULL, 'adliger', 1)`)

	index, err := OpenIndex(t.Context(), path)

	require.Error(t, err)
	require.Nil(t, index)
	require.ErrorIs(t, err, ErrInvalidIndex)
}
