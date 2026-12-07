//go:build integration

package webapp

import (
	"database/sql"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/stretchr/testify/require"
)

// germanFormsIndex opens a dictionary index holding the harness's two words
// with their article and plural, as the derived index stores them.
func germanFormsIndex(t *testing.T) *dictionary.Index {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, PRIMARY KEY(language, lemma, upos)); INSERT INTO metadata VALUES ('provider_version', 'fixture-v1'); INSERT INTO entries VALUES ('de', 'haus', 'NOUN', '[{"Gloss":"house","Gender":"Neut","Article":"das","Plural":"Häuser"}]', 'Neut', 'das', 'Häuser', '', ''); INSERT INTO entries VALUES ('de', 'buch', 'NOUN', '[{"Gloss":"book","Gender":"Neut","Article":"das","Plural":"Bücher"}]', 'Neut', 'das', 'Bücher', '', '')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	index, err := dictionary.OpenIndex(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, index.Close()) })
	return index
}

// TestStudyCardShowsTheWordFormsFromTheDictionaryIndex holds that a word card
// shows its article and plural from the dictionary index after the part of
// speech, and that the page then credits Wiktionary, while the Idiom switch is
// off and no Idiom is held (#3201).
func TestStudyCardShowsTheWordFormsFromTheDictionaryIndex(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{
		capabilities: readyGerman(),
		idioms:       germanIdiomAvoidance(t, newFakeIdiomLookup(), false),
		dictionary:   germanFormsIndex(t),
	})
	s.prepared()
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	card := s.currentCard()
	want := map[string]string{"haus": "das Haus, die Häuser", "buch": "das Buch, die Bücher"}[card.CanonicalLemma]
	require.NotEmpty(t, want, "the card is one of the harness's words")

	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	t.Run("the forms follow the part of speech", func(t *testing.T) {
		require.Contains(t, page, `<dd class="study-card__pos">Noun<span aria-hidden="true"> · </span><span class="study-card__forms" data-study-forms lang="de">`+want+`</span></dd>`)
	})
	t.Run("the page credits Wiktionary once", func(t *testing.T) {
		require.Equal(t, 1, strings.Count(page, dictionary.AttributionNotice))
	})
}
