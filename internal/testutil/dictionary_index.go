package testutil

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// dictionaryIndexSchema is the table set the dictionary index's OpenIndex
// reads, written at the requested format. A format carries the tables and
// columns it introduced; fixture indexes keep every loaded table present.
const dictionaryIndexSchema = `CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, h_status TEXT NOT NULL, PRIMARY KEY(language, lemma, upos));
CREATE TABLE greek_entries (headword TEXT NOT NULL, upos TEXT NOT NULL, etymology_number TEXT NOT NULL, senses_json TEXT NOT NULL);
CREATE TABLE greek_noun_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, genitives_json TEXT NOT NULL, genders_json TEXT NOT NULL, plural_only INTEGER NOT NULL);
CREATE TABLE greek_adjective_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, feminines_json TEXT NOT NULL, neuters_json TEXT NOT NULL);
CREATE TABLE greek_verb_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, future TEXT NOT NULL, aorist TEXT NOT NULL, perfect_active TEXT NOT NULL, perfect_middle_passive TEXT NOT NULL, aorist_passive TEXT NOT NULL);
INSERT INTO metadata VALUES ('provider_version', 'fixture-v1');
INSERT INTO metadata VALUES ('index_format', '%d');`

const dictionaryAdjectivalNounsTable = `CREATE TABLE german_adjectival_nouns (weak TEXT NOT NULL, masculine TEXT NOT NULL, female_equivalent INTEGER NOT NULL)`

// WriteDictionaryIndex writes a dictionary index at indexFormat to a file in
// the test's temporary directory and returns its path. withAdjectivalNouns adds
// the german_adjectival_nouns table, which the format that introduced it
// requires and which OpenIndex rejects as missing. Each seed statement runs
// after the schema, so a caller can add rows or replace a table.
func WriteDictionaryIndex(t *testing.T, indexFormat int, withAdjectivalNouns bool, seeds ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	statements := []string{fmt.Sprintf(dictionaryIndexSchema, indexFormat)}
	if withAdjectivalNouns {
		statements = append(statements, dictionaryAdjectivalNounsTable)
	}
	statements = append(statements, seeds...)
	for _, statement := range statements {
		_, err = db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
	require.NoError(t, db.Close())
	return path
}
