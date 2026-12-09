package dictionary

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/enrichment"
)

const greekAdjectiveFormsTable = `CREATE TABLE greek_adjective_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, feminines_json TEXT NOT NULL, neuters_json TEXT NOT NULL)`

// newGreekAdjectiveFormsIndex opens an index of the format that carries the
// greek_adjective_forms table (and so the noun table before it).
func newGreekAdjectiveFormsIndex(t *testing.T, seedStatements ...string) *Index {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	schema := strings.Replace(dictionaryGreekFixtureSchema, "('index_format', '2')", "('index_format', '13')", 1)
	for _, statement := range append([]string{schema, greekNounFormsTable, greekVerbFormsTable, greekAdjectiveFormsTable}, seedStatements...) {
		_, err = db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
	require.NoError(t, db.Close())
	index, err := OpenIndex(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, index.Close()) })
	return index
}

func lookupGreekAdjective(t *testing.T, index *Index, lemma string) enrichment.LexicalEntry {
	t.Helper()
	entry, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "grc", CanonicalLemma: lemma, UPOS: "ADJ"})
	require.NoError(t, err)
	require.True(t, found, lemma)
	return entry
}

func TestGreekAdjectiveLookupCarriesTheHeadTemplateForms(t *testing.T) {
	t.Parallel()
	index := newGreekAdjectiveFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('ἀγαθός', 'ADJ', '', '[{"Gloss":"good"}]')`,
		`INSERT INTO greek_entries VALUES ('ἄδικος', 'ADJ', '', '[{"Gloss":"unjust"}]')`,
		`INSERT INTO greek_adjective_forms VALUES ('ἀγαθός', '', '["ἀγαθή"]', '["ἀγαθόν"]')`,
		`INSERT INTO greek_adjective_forms VALUES ('ἄδικος', '', '[]', '["ἄδικον"]')`,
	)

	t.Run("a three-ending adjective keeps its feminine and neuter", func(t *testing.T) {
		t.Parallel()
		entry := lookupGreekAdjective(t, index, "ἀγαθός")
		require.Equal(t, []string{"ἀγαθή"}, entry.Feminines)
		require.Equal(t, []string{"ἀγαθόν"}, entry.Neuters)
	})
	t.Run("the Kaikki senses are unchanged", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "good", lookupGreekAdjective(t, index, "ἀγαθός").Senses[0].Gloss)
	})
	t.Run("a two-ending adjective has no feminine", func(t *testing.T) {
		t.Parallel()
		entry := lookupGreekAdjective(t, index, "ἄδικος")
		require.Empty(t, entry.Feminines)
		require.Equal(t, []string{"ἄδικον"}, entry.Neuters)
	})
}

func TestGreekAdjectiveLookupStripsLengthMarksKeepsAlternativesAndMatchesMarkedHeadwords(t *testing.T) {
	t.Parallel()
	index := newGreekAdjectiveFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('μικρός', 'ADJ', '', '[{"Gloss":"small"}]')`,
		`INSERT INTO greek_entries VALUES ('ἅλιος', 'ADJ', '', '[{"Gloss":"of the sea"}]')`,
		`INSERT INTO greek_adjective_forms VALUES ('μῑκρός', '', '["μῑκρᾱ́"]', '["μῑκρόν"]')`,
		`INSERT INTO greek_adjective_forms VALUES ('ἅλιος', '', '["ἁλία","ἁλίη"]', '["ἅλιον"]')`,
	)

	t.Run("a macron goes, the accent stays and a marked headword matches", func(t *testing.T) {
		t.Parallel()
		entry := lookupGreekAdjective(t, index, "μικρός")
		require.Equal(t, []string{"μικρά"}, entry.Feminines)
		require.Equal(t, []string{"μικρόν"}, entry.Neuters)
	})
	t.Run("alternatives keep the template's order", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"ἁλία", "ἁλίη"}, lookupGreekAdjective(t, index, "ἅλιος").Feminines)
	})
}

func TestGreekAdjectiveLookupSharesFormsOnlyWhenTemplatesAgree(t *testing.T) {
	t.Parallel()
	index := newGreekAdjectiveFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('καλός', 'ADJ', '1', '[{"Gloss":"beautiful"}]')`,
		`INSERT INTO greek_adjective_forms VALUES ('κᾰλός', '', '["κᾰλή"]', '["κᾰλόν"]')`,
		`INSERT INTO greek_adjective_forms VALUES ('κᾱλός', '', '["κᾱλή"]', '["κᾱλόν"]')`,
		`INSERT INTO greek_entries VALUES ('θνητός', 'ADJ', '', '[{"Gloss":"mortal"}]')`,
		`INSERT INTO greek_adjective_forms VALUES ('θνητός', '', '["θνητή"]', '["θνητόν"]')`,
		`INSERT INTO greek_adjective_forms VALUES ('θνητός', '', '[]', '["θνητόν"]')`,
		`INSERT INTO greek_entries VALUES ('σῦφαρ', 'ADJ', '', '[{"Gloss":"x"}]')`,
		`INSERT INTO greek_adjective_forms VALUES ('σῦφαρ', '', '[]', '[]')`,
		`INSERT INTO greek_entries VALUES ('ἀμφότερος', 'ADJ', '', '[{"Gloss":"both"}]')`,
		`INSERT INTO greek_adjective_forms VALUES ('ἀμφότερος', '', '["ἀμφοτέρα"]', '["ἀμφότερον"]')`,
		`INSERT INTO greek_adjective_forms VALUES ('ἀμφότερος', '', '[]', '[]')`,
	)

	t.Run("agreeing templates collapse into one record", func(t *testing.T) {
		t.Parallel()
		entry := lookupGreekAdjective(t, index, "καλός")
		require.Equal(t, []string{"καλή"}, entry.Feminines)
		require.Equal(t, []string{"καλόν"}, entry.Neuters)
	})
	for name, lemma := range map[string]string{
		"a two-ending and a three-ending template give no forms": "θνητός",
		"a template with no readable neuter gives no forms":      "σῦφαρ",
		"an unreadable template spoils a readable one":           "ἀμφότερος",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			entry := lookupGreekAdjective(t, index, lemma)
			require.Empty(t, entry.Feminines)
			require.Empty(t, entry.Neuters)
		})
	}
}

func TestGreekAdjectiveLookupIgnoresAdjectivesWithoutRowsAndOtherPartsOfSpeech(t *testing.T) {
	t.Parallel()
	index := newGreekAdjectiveFormsIndex(t,
		`INSERT INTO greek_entries VALUES ('καλός', 'ADJ', '', '[{"Gloss":"beautiful"}]')`,
		`INSERT INTO greek_entries VALUES ('λόγος', 'NOUN', '', '[{"Gloss":"word"}]')`,
		`INSERT INTO greek_adjective_forms VALUES ('λόγος', '', '["x"]', '["y"]')`,
		`INSERT INTO greek_noun_forms VALUES ('λόγος', '', '["λόγου"]', '["m"]', 0)`,
	)

	t.Run("an adjective with no row shows no forms", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, lookupGreekAdjective(t, index, "καλός").Neuters)
	})
	t.Run("only an adjective lookup reads the adjective forms", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, lookupGreekNoun(t, index, "λόγος").Neuters)
	})
	t.Run("a noun's forms are unchanged", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"λόγου"}, lookupGreekNoun(t, index, "λόγος").Genitives)
	})
}

func TestGreekAdjectiveLookupWithAnOlderIndexHasNoForms(t *testing.T) {
	t.Parallel()
	for name, index := range map[string]*Index{
		"before the Ancient Greek forms": newGreekTestIndex(t, `INSERT INTO greek_entries VALUES ('ἀγαθός', 'ADJ', '', '[{"Gloss":"good"}]')`),
		"at the noun forms format":       newGreekNounFormsIndex(t, `INSERT INTO greek_entries VALUES ('ἀγαθός', 'ADJ', '', '[{"Gloss":"good"}]')`),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			entry := lookupGreekAdjective(t, index, "ἀγαθός")
			require.Empty(t, entry.Feminines)
			require.Empty(t, entry.Neuters)
		})
	}
}
