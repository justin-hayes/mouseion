package main

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// idiomReviewIndexSchema is the read-only schema of an index that carries the
// idiom lookup alongside the tables OpenIndex loads at startup. Format 5 is the
// first format with the idiom tables.
const idiomReviewIndexSchema = `
CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, PRIMARY KEY(language, lemma, upos));
CREATE TABLE greek_entries (headword TEXT NOT NULL, upos TEXT NOT NULL, etymology_number TEXT NOT NULL, senses_json TEXT NOT NULL, forms_json TEXT NOT NULL);
CREATE TABLE idiom_entries (language TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, words_json TEXT NOT NULL, senses_json TEXT NOT NULL, source TEXT NOT NULL, version TEXT NOT NULL, placeholder_positions_json TEXT NOT NULL, PRIMARY KEY(language, headword, upos, source));
CREATE TABLE idiom_words (language TEXT NOT NULL, word TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, source TEXT NOT NULL, PRIMARY KEY(language, word, headword, upos, source));
CREATE INDEX idiom_words_lookup ON idiom_words(language, word);`

// writeIdiomReviewIndex writes a minimal read-only dictionary index with the
// given idiom entries and its provider version.
func writeIdiomReviewIndex(t *testing.T, entries ...idiom.Entry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), idiomReviewIndexSchema)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `INSERT INTO metadata VALUES ('provider_version', 'fixture-v1'), ('index_format', '6')`)
	require.NoError(t, err)
	for _, entry := range entries {
		wordsJSON, err := json.Marshal(entry.Words)
		require.NoError(t, err)
		sensesJSON, err := json.Marshal(entry.Senses)
		require.NoError(t, err)
		placeholdersJSON, err := json.Marshal(entry.Placeholders)
		require.NoError(t, err)
		_, err = db.ExecContext(t.Context(),
			`INSERT INTO idiom_entries VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			entry.Language, entry.Headword, entry.UPOS, string(wordsJSON), string(sensesJSON), entry.Source, entry.Version, string(placeholdersJSON))
		require.NoError(t, err)
		for _, word := range entry.Words {
			_, err = db.ExecContext(t.Context(),
				`INSERT INTO idiom_words VALUES (?, ?, ?, ?, ?)`,
				entry.Language, strings.ToLower(word), entry.Headword, entry.UPOS, entry.Source)
			require.NoError(t, err)
		}
	}
	require.NoError(t, db.Close())
	return path
}

// writeIndexWithoutIdioms writes a valid index that predates the idiom lookup,
// so a review cannot check its lemma-card controls against it.
func writeIndexWithoutIdioms(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), idiomReviewIndexSchema+`
DROP TABLE idiom_entries;
DROP TABLE idiom_words;`)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `INSERT INTO metadata VALUES ('provider_version', 'fixture-v1'), ('index_format', '6')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	return path
}

// inGamba makes the Italian control's idiom sentence a candidate: the entry
// matches "in" and "gamba" in order.
func inGamba() idiom.Entry {
	return idiom.Entry{
		Language: "it", Headword: "in gamba", UPOS: "ADJ", Words: []string{"in", "gamba"},
		Senses: []enrichment.LexicalSense{{Gloss: "capable, on the ball"}}, Source: "test", Version: "1",
	}
}

// armPlaceholder is the German entry as the index stores it: all five words,
// including the placeholder "jemanden", whose position the index records so
// matching leaves it out. Its VERB part of speech anchors the German rule on
// "nehmen", so the frozen v4 case's verb-second idiom sentence yields a
// candidate.
func armPlaceholder() idiom.Entry {
	return idiom.Entry{
		Language: "de", Headword: "jemanden auf den Arm nehmen", UPOS: "VERB",
		Words: []string{"jemanden", "auf", "den", "arm", "nehmen"}, Placeholders: []int{0}, Source: "test", Version: "1",
	}
}

// spoonAbgeben is the cross-clause negative's entry. Its words appear in two
// clauses of the case's sentence; the matcher must never join them.
func spoonAbgeben() idiom.Entry {
	return idiom.Entry{
		Language: "de", Headword: "den Löffel abgeben", UPOS: "VERB",
		Words: []string{"den", "löffel", "abgeben"}, Source: "test", Version: "1",
	}
}

// diFronte is the Italian sample fixture's adverb Idiom, matched by "di" and
// "fronte" in order.
func diFronte() idiom.Entry {
	return idiom.Entry{
		Language: "it", Headword: "di fronte", UPOS: "ADV", Words: []string{"di", "fronte"},
		Senses: []enrichment.LexicalSense{{Gloss: "opposite"}}, Source: "test", Version: "1",
	}
}

// inGiro is the Italian sample fixture's adverb Idiom, matched by "in" and
// "giro" in order.
func inGiro() idiom.Entry {
	return idiom.Entry{
		Language: "it", Headword: "in giro", UPOS: "ADV", Words: []string{"in", "giro"},
		Senses: []enrichment.LexicalSense{{Gloss: "around"}}, Source: "test", Version: "1",
	}
}
