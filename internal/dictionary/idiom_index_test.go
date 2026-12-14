package dictionary

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// dictionaryIdiomFixtureSchema is the read-only schema of an index format that
// carries the idiom lookup alongside the tables OpenIndex loads at startup.
const dictionaryIdiomFixtureSchema = `
CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, PRIMARY KEY(language, lemma, upos));
CREATE TABLE greek_entries (headword TEXT NOT NULL, upos TEXT NOT NULL, etymology_number TEXT NOT NULL, senses_json TEXT NOT NULL);
CREATE TABLE idiom_entries (language TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, words_json TEXT NOT NULL, senses_json TEXT NOT NULL, source TEXT NOT NULL, version TEXT NOT NULL, PRIMARY KEY(language, headword, upos, source));
CREATE TABLE idiom_words (language TEXT NOT NULL, word TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, source TEXT NOT NULL, PRIMARY KEY(language, word, headword, upos, source));
CREATE INDEX idiom_words_lookup ON idiom_words(language, word);
INSERT INTO metadata VALUES ('provider_version', 'fixture-v1');
INSERT INTO metadata VALUES ('index_format', '5')`

func newIdiomTestIndex(t *testing.T, seedStatements ...string) *Index {
	t.Helper()
	return openIdiomTestIndex(t, dictionaryIdiomFixtureSchema, seedStatements...)
}

// dictionaryIdiomPlaceholderFixtureSchema is the format that records each
// German entry's Idiom placeholder positions (spec #3361, ticket #3370).
const dictionaryIdiomPlaceholderFixtureSchema = `
CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, PRIMARY KEY(language, lemma, upos));
CREATE TABLE greek_entries (headword TEXT NOT NULL, upos TEXT NOT NULL, etymology_number TEXT NOT NULL, senses_json TEXT NOT NULL);
CREATE TABLE idiom_entries (language TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, words_json TEXT NOT NULL, placeholder_positions_json TEXT NOT NULL, senses_json TEXT NOT NULL, source TEXT NOT NULL, version TEXT NOT NULL, PRIMARY KEY(language, headword, upos, source));
CREATE TABLE idiom_words (language TEXT NOT NULL, word TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, source TEXT NOT NULL, PRIMARY KEY(language, word, headword, upos, source));
CREATE INDEX idiom_words_lookup ON idiom_words(language, word);
INSERT INTO metadata VALUES ('provider_version', 'fixture-v1');
INSERT INTO metadata VALUES ('index_format', '6')`

func newIdiomPlaceholderTestIndex(t *testing.T, seedStatements ...string) *Index {
	t.Helper()
	return openIdiomTestIndex(t, dictionaryIdiomPlaceholderFixtureSchema, seedStatements...)
}

// dictionaryIdiomReflexiveFixtureSchema is format 16, which records each French
// entry's reflexive word-class positions (spec #3899, ticket #3917, ADR 0187 §2)
// and each reviewed Greek entry's weak-pronoun positions (ADR 0188 §5)
// alongside the German placeholders.
const dictionaryIdiomReflexiveFixtureSchema = `
CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, PRIMARY KEY(language, lemma, upos));
CREATE TABLE greek_entries (headword TEXT NOT NULL, upos TEXT NOT NULL, etymology_number TEXT NOT NULL, senses_json TEXT NOT NULL);
CREATE TABLE greek_noun_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, genitives_json TEXT NOT NULL, genders_json TEXT NOT NULL, plural_only INTEGER NOT NULL);
CREATE TABLE greek_adjective_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, feminines_json TEXT NOT NULL, neuters_json TEXT NOT NULL);
CREATE TABLE greek_verb_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, future TEXT NOT NULL, aorist TEXT NOT NULL, perfect_active TEXT NOT NULL, perfect_middle_passive TEXT NOT NULL, aorist_passive TEXT NOT NULL);
CREATE TABLE german_adjectival_nouns (weak TEXT NOT NULL, masculine TEXT NOT NULL, female_equivalent INTEGER NOT NULL);
CREATE TABLE idiom_entries (language TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, words_json TEXT NOT NULL, placeholder_positions_json TEXT NOT NULL, reflexive_positions_json TEXT NOT NULL, senses_json TEXT NOT NULL, source TEXT NOT NULL, version TEXT NOT NULL, PRIMARY KEY(language, headword, upos, source));
CREATE TABLE idiom_words (language TEXT NOT NULL, word TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, source TEXT NOT NULL, PRIMARY KEY(language, word, headword, upos, source));
CREATE INDEX idiom_words_lookup ON idiom_words(language, word);
INSERT INTO metadata VALUES ('provider_version', 'fixture-v1');
INSERT INTO metadata VALUES ('index_format', '16')`

func newIdiomReflexiveTestIndex(t *testing.T, seedStatements ...string) *Index {
	t.Helper()
	return openIdiomTestIndex(t, dictionaryIdiomReflexiveFixtureSchema, seedStatements...)
}

func openIdiomTestIndex(t *testing.T, schema string, seedStatements ...string) *Index {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), schema)
	require.NoError(t, err)
	for _, statement := range seedStatements {
		_, err = db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
	require.NoError(t, db.Close())
	index, err := OpenIndex(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() {
		if err := index.Close(); err != nil {
			t.Errorf("idiom index cleanup failed: %v", err)
		}
	})
	return index
}

func TestIndexIdiomEntriesFindsInGambaFromEitherWord(t *testing.T) {
	index := newIdiomTestIndex(t,
		`INSERT INTO idiom_entries VALUES ('it', 'in gamba', 'ADJ', '["in","gamba"]', '[{"Gloss":"capable, on the ball"}]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_words VALUES ('it', 'in', 'in gamba', 'ADJ', 'wiktionary')`,
		`INSERT INTO idiom_words VALUES ('it', 'gamba', 'in gamba', 'ADJ', 'wiktionary')`,
	)

	for _, word := range []string{"in", "gamba", "GAMBA"} {
		t.Run(word, func(t *testing.T) {
			entries, err := index.IdiomEntries(t.Context(), "it", word)

			require.NoError(t, err)
			require.Len(t, entries, 1)
			assert.Equal(t, "in gamba", entries[0].Headword)
			assert.Equal(t, "ADJ", string(entries[0].UPOS))
			assert.Equal(t, []string{"in", "gamba"}, entries[0].Words)
			require.Len(t, entries[0].Senses, 1)
			assert.Equal(t, "capable, on the ball", entries[0].Senses[0].Gloss)
			assert.Equal(t, "wiktionary", entries[0].Source)
			assert.Equal(t, "fixture-v1", entries[0].Version)
		})
	}
}

func TestIndexIdiomEntriesKeepsTheReviewedListSource(t *testing.T) {
	index := newIdiomTestIndex(t,
		`INSERT INTO idiom_entries VALUES ('el', 'κάνω τα στραβά μάτια', '', '["κάνω","τα","στραβά","μάτια"]', '[]', 'reviewed-idioms', 'reviewed-idioms/1')`,
		`INSERT INTO idiom_words VALUES ('el', 'κάνω', 'κάνω τα στραβά μάτια', '', 'reviewed-idioms')`,
	)

	entries, err := index.IdiomEntries(t.Context(), "el", "κάνω")

	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "κάνω τα στραβά μάτια", entries[0].Headword)
	assert.Empty(t, entries[0].UPOS)
	assert.Empty(t, entries[0].Senses)
	assert.Equal(t, "reviewed-idioms", entries[0].Source)
	assert.Equal(t, "reviewed-idioms/1", entries[0].Version)
}

func TestIndexIdiomEntriesReadsGermanPlaceholderPositions(t *testing.T) {
	index := newIdiomPlaceholderTestIndex(t,
		`INSERT INTO idiom_entries VALUES ('de', 'jemanden auf den Arm nehmen', 'VERB', '["jemanden","auf","den","arm","nehmen"]', '[0]', '[]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_words VALUES ('de', 'nehmen', 'jemanden auf den Arm nehmen', 'VERB', 'wiktionary')`,
	)

	entries, err := index.IdiomEntries(t.Context(), "de", "nehmen")

	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, []int{0}, entries[0].Placeholders)
	require.Equal(t, []string{"auf", "den", "arm", "nehmen"}, entries[0].MatchingWords())
}

func TestIndexIdiomEntriesReadsFrenchReflexivePositions(t *testing.T) {
	index := newIdiomReflexiveTestIndex(t,
		`INSERT INTO idiom_entries VALUES ('fr', 's''en prendre à', 'VERB', '["s''","en","prendre","à"]', '[]', '[0]', '[]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_words VALUES ('fr', 'prendre', 's''en prendre à', 'VERB', 'wiktionary')`,
	)

	entries, err := index.IdiomEntries(t.Context(), "fr", "prendre")

	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, []int{0}, entries[0].Reflexives)
	require.Empty(t, entries[0].Placeholders)
	require.Equal(t, []string{"en", "prendre", "à"}, entries[0].MatchingWords(),
		"the lookup does not require the headword's s' as a first-person clitic")
}

func TestIndexIdiomEntriesRejectsNegativeReflexivePositions(t *testing.T) {
	index := newIdiomReflexiveTestIndex(t,
		`INSERT INTO idiom_entries VALUES ('fr', 'se rendre compte', 'VERB', '["se","rendre","compte"]', '[]', '[-1]', '[]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_words VALUES ('fr', 'rendre', 'se rendre compte', 'VERB', 'wiktionary')`,
	)

	_, err := index.IdiomEntries(t.Context(), "fr", "rendre")

	require.Error(t, err)
}

func TestIndexIdiomEntriesKeepsAnOlderIndexWithoutPlaceholderPositions(t *testing.T) {
	index := newIdiomTestIndex(t,
		`INSERT INTO idiom_entries VALUES ('de', 'vor allem', 'ADV', '["vor","allem"]', '[]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_words VALUES ('de', 'vor', 'vor allem', 'ADV', 'wiktionary')`,
	)

	entries, err := index.IdiomEntries(t.Context(), "de", "vor")

	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Empty(t, entries[0].Placeholders)
	require.Equal(t, []string{"vor", "allem"}, entries[0].MatchingWords())
}

// An LSJ index numbers its formats on a separate, higher scale: format 8 is the
// LSJ index from before the placeholder column (#3380). Its number must not
// pass for the non-LSJ format that added the column, or startup fails reading
// a column the index lacks.
func TestIndexIdiomReadsAnOlderLSJIndexWithoutPlaceholderPositions(t *testing.T) {
	schema := strings.Replace(dictionaryIdiomFixtureSchema,
		`INSERT INTO metadata VALUES ('index_format', '5')`,
		`INSERT INTO metadata VALUES ('index_format', '8')`, 1)
	require.NotEqual(t, dictionaryIdiomFixtureSchema, schema)
	index := openIdiomTestIndex(t, schema,
		`INSERT INTO idiom_entries VALUES ('de', 'vor allem', 'ADV', '["vor","allem"]', '[]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_words VALUES ('de', 'vor', 'vor allem', 'ADV', 'wiktionary')`,
	)

	t.Run("entries", func(t *testing.T) {
		entries, err := index.IdiomEntries(t.Context(), "de", "vor")

		require.NoError(t, err)
		require.Len(t, entries, 1)
		require.Empty(t, entries[0].Placeholders)
	})
	t.Run("digest", func(t *testing.T) {
		digest, err := index.IdiomDigest(t.Context())

		require.NoError(t, err)
		require.NotEmpty(t, digest)
	})
}

func TestIndexIdiomEntriesRejectsMalformedJSON(t *testing.T) {
	for name, seed := range map[string][]string{
		"words": {
			`INSERT INTO idiom_entries VALUES ('it', 'in gamba', 'ADJ', 'not-json', '[]', 'wiktionary', 'fixture-v1')`,
			`INSERT INTO idiom_words VALUES ('it', 'gamba', 'in gamba', 'ADJ', 'wiktionary')`,
		},
		"senses": {
			`INSERT INTO idiom_entries VALUES ('it', 'in gamba', 'ADJ', '["in","gamba"]', 'not-json', 'wiktionary', 'fixture-v1')`,
			`INSERT INTO idiom_words VALUES ('it', 'gamba', 'in gamba', 'ADJ', 'wiktionary')`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			index := newIdiomTestIndex(t, seed...)

			entries, err := index.IdiomEntries(t.Context(), "it", "gamba")

			require.Error(t, err)
			assert.Nil(t, entries)
			assert.Contains(t, err.Error(), name)
		})
	}
}

func TestIndexIdiomEntriesRejectsInvalidIdentity(t *testing.T) {
	t.Run("nil index", func(t *testing.T) {
		var nilIndex *Index
		entries, err := nilIndex.IdiomEntries(t.Context(), "it", "gamba")
		require.NoError(t, err)
		assert.Empty(t, entries)
	})

	index := newIdiomTestIndex(t,
		`INSERT INTO idiom_entries VALUES ('it', 'in gamba', 'ADJ', '["in","gamba"]', '[]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_words VALUES ('it', 'gamba', 'in gamba', 'ADJ', 'wiktionary')`,
	)
	for _, test := range []struct {
		name     string
		language string
		word     string
	}{
		{name: "empty word", language: "it", word: ""},
		{name: "empty language", language: "", word: "gamba"},
	} {
		t.Run(test.name, func(t *testing.T) {
			entries, err := index.IdiomEntries(t.Context(), test.language, test.word)
			require.NoError(t, err)
			assert.Empty(t, entries)
		})
	}
}

// The derived index stores idiom senses without evidence IDs, and the idiom
// prompt can only confirm a sense it can cite (#2385).
func TestIndexIdiomEntriesGiveEverySenseAStableEvidenceID(t *testing.T) {
	index := newIdiomTestIndex(t,
		`INSERT INTO idiom_entries VALUES ('it', 'fare bene', 'VERB', '["fare","bene"]', '[{"Gloss":"to do well"},{"Gloss":"to do the right thing"},{"Gloss":"to do well"},{"evidence_id":"reviewed:fare bene:1","gloss":"to be good for"}]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_entries VALUES ('it', 'fare bene', 'NOUN', '["fare","bene"]', '[{"Gloss":"to do well"}]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_words VALUES ('it', 'bene', 'fare bene', 'VERB', 'wiktionary')`,
		`INSERT INTO idiom_words VALUES ('it', 'bene', 'fare bene', 'NOUN', 'wiktionary')`,
	)

	first, err := index.IdiomEntries(t.Context(), "it", "bene")
	require.NoError(t, err)
	require.Len(t, first, 2)
	noun, verb := first[0], first[1]
	require.Equal(t, "VERB", string(verb.UPOS))

	t.Run("a sense that repeats an evidence identity is dropped", func(t *testing.T) {
		glosses := make([]string, 0, len(verb.Senses))
		for _, sense := range verb.Senses {
			glosses = append(glosses, sense.Gloss)
		}
		require.Equal(t, []string{"to do well", "to do the right thing", "to be good for"}, glosses)
	})
	t.Run("an explicit evidence ID is kept", func(t *testing.T) {
		require.Len(t, verb.Senses, 3)
		require.Equal(t, "reviewed:fare bene:1", verb.Senses[2].EvidenceID)
	})
	t.Run("every sense has a distinct evidence ID and the entry provenance", func(t *testing.T) {
		ids := map[string]struct{}{}
		var missing, provenance []string
		senses := append(append([]enrichment.LexicalSense(nil), verb.Senses...), noun.Senses...)
		for _, sense := range senses {
			if sense.EvidenceID == "" {
				missing = append(missing, sense.Gloss)
			}
			ids[sense.EvidenceID] = struct{}{}
			provenance = append(provenance, sense.Source+"/"+sense.Version)
		}
		require.Empty(t, missing, "senses without an evidence ID")
		require.Len(t, ids, len(senses), "evidence IDs are distinct across parts of speech")
		require.Equal(t, []string{"wiktionary/fixture-v1", "wiktionary/fixture-v1", "wiktionary/fixture-v1", "wiktionary/fixture-v1"}, provenance)
	})
	t.Run("the same entry yields the same evidence IDs", func(t *testing.T) {
		second, err := index.IdiomEntries(t.Context(), "it", "bene")
		require.NoError(t, err)
		require.Equal(t, first, second)
	})
}

func TestIndexIdiomEntriesUnknownWordAndOlderIndexAreEmpty(t *testing.T) {
	t.Run("unknown word", func(t *testing.T) {
		index := newIdiomTestIndex(t,
			`INSERT INTO idiom_entries VALUES ('it', 'in gamba', 'ADJ', '["in","gamba"]', '[]', 'wiktionary', 'fixture-v1')`,
			`INSERT INTO idiom_words VALUES ('it', 'gamba', 'in gamba', 'ADJ', 'wiktionary')`,
		)

		entries, err := index.IdiomEntries(t.Context(), "it", "casa")
		require.NoError(t, err)
		assert.Empty(t, entries)
	})

	t.Run("older index", func(t *testing.T) {
		older := newTestIndex(t)

		entries, err := older.IdiomEntries(t.Context(), "it", "gamba")
		require.NoError(t, err)
		assert.Empty(t, entries, "an index without the idiom lookup reports no candidates")
	})
}

func TestIndexHasIdiomEntriesReportsTheIdiomTables(t *testing.T) {
	t.Run("index with idiom tables", func(t *testing.T) {
		assert.True(t, newIdiomTestIndex(t).HasIdiomEntries())
	})
	t.Run("older index", func(t *testing.T) {
		assert.False(t, newTestIndex(t).HasIdiomEntries())
	})
	t.Run("nil index", func(t *testing.T) {
		var nilIndex *Index
		assert.False(t, nilIndex.HasIdiomEntries())
	})
}

// Wiktionary lists di fronte as both an adjective and an adverb. The lookup
// returns both rows, and the matcher pools them into one candidate, so the
// adverb senses reach the provider (#2378).
func TestIndexIdiomEntriesFeedTheMatcherEveryPartOfSpeech(t *testing.T) {
	index := newIdiomTestIndex(t,
		`INSERT INTO idiom_entries VALUES ('it', 'di fronte', 'ADJ', '["di","fronte"]', '[{"Gloss":"front, fore"}]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_entries VALUES ('it', 'di fronte', 'ADV', '["di","fronte"]', '[{"Gloss":"opposite"},{"Gloss":"in front of"}]', 'wiktionary', 'fixture-v1')`,
		`INSERT INTO idiom_words VALUES ('it', 'fronte', 'di fronte', 'ADJ', 'wiktionary')`,
		`INSERT INTO idiom_words VALUES ('it', 'fronte', 'di fronte', 'ADV', 'wiktionary')`,
	)
	entries, err := index.IdiomEntries(t.Context(), "it", "fronte")
	require.NoError(t, err)
	t.Run("lookup returns both parts of speech", func(t *testing.T) {
		require.Len(t, entries, 2)
	})

	tokens := []idiom.Token{
		{Ordinal: 0, Surface: "di", CanonicalLemma: "di"},
		{Ordinal: 1, Surface: "fronte", CanonicalLemma: "fronte"},
	}
	candidates := idiom.MatchUnanchored(idiom.DefaultParameters(), tokens, entries)
	t.Run("matcher pools the senses into one candidate", func(t *testing.T) {
		require.Len(t, candidates, 1)
		glosses := make([]string, 0, len(candidates[0].Entry.Senses))
		for _, sense := range candidates[0].Entry.Senses {
			glosses = append(glosses, sense.Gloss)
		}
		require.Equal(t, []string{"front, fore", "opposite", "in front of"}, glosses)
	})
}

func TestIndexIdiomDigestChangesWithTheReviewedListAndNotTheProviderVersion(t *testing.T) {
	reviewed := func(words string) string {
		return `INSERT INTO idiom_entries VALUES ('el', 'κάνω τα στραβά μάτια', '', '` + words + `', '[]', 'reviewed-idioms', 'reviewed-idioms/1')`
	}
	first, err := newIdiomTestIndex(t, reviewed(`["κάνω","τα","στραβά","μάτια"]`)).IdiomDigest(t.Context())
	require.NoError(t, err)
	same, err := newIdiomTestIndex(t, reviewed(`["κάνω","τα","στραβά","μάτια"]`)).IdiomDigest(t.Context())
	require.NoError(t, err)
	changed, err := newIdiomTestIndex(t, reviewed(`["κάνω","στραβά","μάτια"]`)).IdiomDigest(t.Context())
	require.NoError(t, err)
	empty, err := newIdiomTestIndex(t).IdiomDigest(t.Context())
	require.NoError(t, err)

	t.Run("an index with entries has a digest", func(t *testing.T) {
		require.NotEmpty(t, first)
	})
	t.Run("the same entries under the same provider version have one digest", func(t *testing.T) {
		require.Equal(t, first, same)
	})
	t.Run("a reviewed-list change moves the digest though the provider version is unchanged", func(t *testing.T) {
		require.NotEqual(t, first, changed)
	})
	t.Run("an index with no entries has another digest", func(t *testing.T) {
		require.NotEqual(t, first, empty)
	})
	t.Run("an index that is not there has the empty digest", func(t *testing.T) {
		digest, err := (*Index)(nil).IdiomDigest(t.Context())
		require.NoError(t, err)
		require.Empty(t, digest)
	})
}

func TestIndexIdiomDigestChangesWithTheGermanFunctionWordListVersion(t *testing.T) {
	const (
		entry = `INSERT INTO idiom_entries VALUES ('de', 'vor allem', '', '["vor","allem"]', '[]', 'wiktionary', 'fixture-v1')`
		words = `INSERT INTO idiom_words VALUES ('de', 'vor', 'vor allem', '', 'wiktionary')`
	)
	digest := func(t *testing.T, version string) string {
		t.Helper()
		statements := []string{entry, words}
		if version != "" {
			statements = append(statements,
				`INSERT INTO metadata VALUES ('german_function_words_version', '`+version+`')`)
		}
		value, err := newIdiomTestIndex(t, statements...).IdiomDigest(t.Context())
		require.NoError(t, err)
		return value
	}
	first := digest(t, "german-function-words/1")
	same := digest(t, "german-function-words/1")
	changed := digest(t, "german-function-words/2")
	absent := digest(t, "")

	t.Run("the same list version and entries have one digest", func(t *testing.T) {
		require.Equal(t, first, same)
	})
	t.Run("a new function-word list version moves the digest", func(t *testing.T) {
		require.NotEqual(t, first, changed)
	})
	t.Run("the list version is part of the evidence identity", func(t *testing.T) {
		require.NotEqual(t, first, absent)
	})
}

func TestIndexIdiomDigestChangesWithTheReviewedFilterContents(t *testing.T) {
	const entry = `INSERT INTO idiom_entries VALUES ('de', 'vor allem', '', '["vor","allem"]', '[]', 'wiktionary', 'fixture-v1')`
	digest := func(t *testing.T, metadata ...string) string {
		t.Helper()
		value, err := newIdiomTestIndex(t, append([]string{entry}, metadata...)...).IdiomDigest(t.Context())
		require.NoError(t, err)
		return value
	}
	first := digest(t,
		`INSERT INTO metadata VALUES ('german_function_words_version', 'german-function-words/1')`,
		`INSERT INTO metadata VALUES ('german_function_words_sha256', 'words-a')`,
		`INSERT INTO metadata VALUES ('reviewed_idioms_exclude_sha256', 'exclude-a')`)
	same := digest(t,
		`INSERT INTO metadata VALUES ('german_function_words_version', 'german-function-words/1')`,
		`INSERT INTO metadata VALUES ('german_function_words_sha256', 'words-a')`,
		`INSERT INTO metadata VALUES ('reviewed_idioms_exclude_sha256', 'exclude-a')`)
	changedWords := digest(t,
		`INSERT INTO metadata VALUES ('german_function_words_version', 'german-function-words/1')`,
		`INSERT INTO metadata VALUES ('german_function_words_sha256', 'words-b')`,
		`INSERT INTO metadata VALUES ('reviewed_idioms_exclude_sha256', 'exclude-a')`)
	changedExcludes := digest(t,
		`INSERT INTO metadata VALUES ('german_function_words_version', 'german-function-words/1')`,
		`INSERT INTO metadata VALUES ('german_function_words_sha256', 'words-a')`,
		`INSERT INTO metadata VALUES ('reviewed_idioms_exclude_sha256', 'exclude-b')`)

	t.Run("the same filter contents have one digest", func(t *testing.T) {
		require.Equal(t, first, same)
	})
	t.Run("a function-word list content change moves the digest", func(t *testing.T) {
		require.NotEqual(t, first, changedWords)
	})
	t.Run("a denylist content change moves the digest", func(t *testing.T) {
		require.NotEqual(t, first, changedExcludes)
	})
}

func TestIndexIdiomDigestChangesWithPlaceholderPositions(t *testing.T) {
	entry := func(placeholders string) string {
		return `INSERT INTO idiom_entries VALUES ('de', 'jemanden auf den Arm nehmen', 'VERB', '["jemanden","auf","den","arm","nehmen"]', '` + placeholders + `', '[]', 'wiktionary', 'fixture-v1')`
	}
	first, err := newIdiomPlaceholderTestIndex(t, entry("[0]")).IdiomDigest(t.Context())
	require.NoError(t, err)
	changed, err := newIdiomPlaceholderTestIndex(t, entry("[]")).IdiomDigest(t.Context())
	require.NoError(t, err)

	require.NotEqual(t, first, changed, "placeholder positions are part of the idiom evidence")
}

func TestIndexIdiomDigestChangesWithReflexivePositions(t *testing.T) {
	entry := func(reflexives string) string {
		return `INSERT INTO idiom_entries VALUES ('fr', 'se rendre compte', 'VERB', '["se","rendre","compte"]', '[]', '` + reflexives + `', '[]', 'wiktionary', 'fixture-v1')`
	}
	first, err := newIdiomReflexiveTestIndex(t, entry("[0]")).IdiomDigest(t.Context())
	require.NoError(t, err)
	changed, err := newIdiomReflexiveTestIndex(t, entry("[]")).IdiomDigest(t.Context())
	require.NoError(t, err)

	require.NotEqual(t, first, changed, "reflexive positions are part of the idiom evidence")
}

func TestIndexIdiomDigestReportsAnUnreadableTable(t *testing.T) {
	for _, table := range []string{"idiom_entries", "idiom_words"} {
		t.Run(table, func(t *testing.T) {
			index := newIdiomTestIndex(t, "DROP TABLE "+table)
			index.idiomAvailable = true // as if the table went missing after the index opened

			_, err := index.IdiomDigest(t.Context())

			require.Error(t, err)
		})
	}
}
