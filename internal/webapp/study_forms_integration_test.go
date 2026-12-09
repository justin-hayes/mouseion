//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// germanAdjectivalNounsFormat is the index format that first carries the
// german_adjectival_nouns links (issue #3575, ADR 0172).
const germanAdjectivalNounsFormat = 14

// germanFormsIndex opens a dictionary index at indexFormat holding the German
// words the forms tests ask for, as the derived index stores them. From
// germanAdjectivalNounsFormat the index also carries the weak-to-masculine
// Adjectival-noun links.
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

// TestStudyCardShowsTheWordFormsFromTheDictionaryIndex holds that a word card
// shows its article and plural from the dictionary index after the part of
// speech, and that the page then credits Wiktionary, while the Idiom switch is
// off and no Idiom is held (#3201).
func TestStudyCardShowsTheWordFormsFromTheDictionaryIndex(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{
		capabilities: readyGerman(),
		idioms:       germanIdiomAvoidance(t, newFakeIdiomLookup(), false),
		dictionary:   germanFormsIndex(t, germanAdjectivalNounsFormat),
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

// TestStudyCardShowsAnAdjectivalNounsFormsLine holds that a German Adjectival
// noun's card builds the three shapes from its weak headword (ADR 0172
// decision 4), reading the article from whether the dictionary records a female
// equivalent and ignoring its article and plural.
func TestStudyCardShowsAnAdjectivalNounsFormsLine(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, lemma, want string }{
		{name: "a female equivalent gives der/die", lemma: "adlige", want: "der/die Adlige, ein Adliger, die Adligen"},
		{name: "no female equivalent gives der", lemma: "beamte", want: "der Beamte, ein Beamter, die Beamten"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newStudyHarnessWith(t, studyHarnessOptions{
				capabilities: readyGerman(),
				idioms:       germanIdiomAvoidance(t, newFakeIdiomLookup(), false),
				dictionary:   germanFormsIndex(t, germanAdjectivalNounsFormat),
			})
			s.preparedBook(testutil.CorpusWord{Lemma: tt.lemma, UPOS: "NOUN", Occurrences: 3})
			require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
			require.Equal(t, tt.lemma, s.currentCard().CanonicalLemma)

			page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
			require.Contains(t, page, `<dd class="study-card__pos">Noun<span aria-hidden="true"> · </span><span class="study-card__forms" data-study-forms lang="de">`+tt.want+`</span></dd>`)
		})
	}
}

// TestStudyCardShowsTheUnchangedFormsLineUnderAPreviousIndexFormat holds that an
// index built before the Adjectival-noun table keeps reading the weak -e
// entry, so the card shows the line it showed before the fix.
func TestStudyCardShowsTheUnchangedFormsLineUnderAPreviousIndexFormat(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{
		capabilities: readyGerman(),
		idioms:       germanIdiomAvoidance(t, newFakeIdiomLookup(), false),
		dictionary:   germanFormsIndex(t, germanAdjectivalNounsFormat-1),
	})
	s.preparedBook(testutil.CorpusWord{Lemma: "adlige", UPOS: "NOUN", Occurrences: 3})
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	require.Equal(t, "adlige", s.currentCard().CanonicalLemma)

	page := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, page, `<dd class="study-card__pos">Noun<span aria-hidden="true"> · </span><span class="study-card__forms" data-study-forms lang="de">die Adlige, die Adlige</span></dd>`)
}
