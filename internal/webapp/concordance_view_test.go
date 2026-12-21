package webapp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCorpusSubtitleNamesTheStudyLanguage(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		code string
		want string
	}{
		{"de", "See every place a word appears in your German books."},
		{"it", "See every place a word appears in your Italian books."},
		{"fr", "See every place a word appears in your French books."},
		{"el", "See every place a word appears in your Greek books."},
		{"la", "See every place a word appears in your Latin books."},
		{"grc", "See every place a word appears in your Ancient Greek books."},
		{"xx-not-a-tag", "See every place a word appears in your xx-not-a-tag books."},
		{"", ""},
	} {
		t.Run(test.code, func(t *testing.T) {
			require.Equal(t, test.want, corpusSubtitle(test.code))
		})
	}
}

func TestCorpusPageRendersTheStudyLanguageNameInEnglish(t *testing.T) {
	t.Parallel()
	t.Run("no results", func(t *testing.T) {
		var output bytes.Buffer
		lookup := domain.ConcordanceLookup{Language: "fr", Term: "maison", Page: 1}
		result := domain.ConcordanceResult{Match: domain.ConcordanceMatchForm, Term: "maison"}
		require.NoError(t, VocabularyConcordancePageView(domain.User{}, "", "fr", lookup, result, true, false, "", "", browseOrigin{}, nil, nil, time.Now()).Render(t.Context(), &output))
		require.Contains(t, output.String(), "in your French Books")
		require.NotContains(t, output.String(), "in your fr Books")
	})
	t.Run("error page", func(t *testing.T) {
		var output bytes.Buffer
		require.NoError(t, VocabularyConcordanceErrorPageView(domain.User{}, "", "fr", domain.ConcordanceLookup{}, false, browseOrigin{}).Render(t.Context(), &output))
		require.Contains(t, output.String(), "Active study language: French.")
		require.NotContains(t, output.String(), "Active study language: fr")
	})
	t.Run("changed page", func(t *testing.T) {
		var output bytes.Buffer
		require.NoError(t, VocabularyConcordanceChangedPageView(domain.User{}, "", "fr", domain.ConcordanceLookup{}, browseOrigin{}).Render(t.Context(), &output))
		require.Contains(t, output.String(), "Active study language: French.")
		require.NotContains(t, output.String(), "Active study language: fr")
	})
}

func TestConcordanceTocHiddenTextCountsTheHiddenMatches(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "1 match in the table of contents is hidden", concordanceTocHiddenText(1))
	assert.Equal(t, "2 matches in the table of contents are hidden", concordanceTocHiddenText(2))
}

func TestConcordanceSnippetsCutAtWordBoundaries(t *testing.T) {
	t.Parallel()
	short := "Das ist kurz."
	assert.Equal(t, short, concordanceSnippetBefore(short))
	assert.Equal(t, short, concordanceSnippetAfter(short))

	long := strings.Repeat("Wort ", 40)
	before := concordanceSnippetBefore(long)
	assert.True(t, strings.HasPrefix(before, "… Wort"), "a cut start is marked and begins on a whole word: %q", before)
	assert.LessOrEqual(t, len([]rune(before)), concordanceSnippetRunes+2)
	after := concordanceSnippetAfter(long)
	assert.True(t, strings.HasSuffix(after, "Wort …"), "a cut end is marked and finishes a whole word: %q", after)
	assert.LessOrEqual(t, len([]rune(after)), concordanceSnippetRunes+2)

	// A cut that lands inside a word drops the part word.
	midWord := "x" + strings.Repeat("Wort ", 40)
	assert.True(t, strings.HasPrefix(concordanceSnippetBefore(midWord+"Wort"), "… Wort"), concordanceSnippetBefore(midWord+"Wort"))
	assert.True(t, strings.HasSuffix(concordanceSnippetAfter(midWord), "Wort …"), concordanceSnippetAfter(midWord))

	// A cut that lands on a space keeps every word it reaches.
	exact := strings.Repeat("a", concordanceSnippetRunes) + " tail"
	assert.Equal(t, strings.Repeat("a", concordanceSnippetRunes)+" …", concordanceSnippetAfter(exact))
	exactBefore := "head " + strings.Repeat("a", concordanceSnippetRunes)
	assert.Equal(t, "… "+strings.Repeat("a", concordanceSnippetRunes), concordanceSnippetBefore(exactBefore))

	// Verse keeps every line, however long.
	verse := strings.Repeat("Zeile\n", 40)
	assert.Equal(t, verse, concordanceSnippetBefore(verse))
	assert.Equal(t, verse, concordanceSnippetAfter(verse))

	// One unbroken word longer than the snippet is cut where it stands.
	unbroken := strings.Repeat("ä", 3*concordanceSnippetRunes)
	assert.Equal(t, "… "+strings.Repeat("ä", concordanceSnippetRunes), concordanceSnippetBefore(unbroken))
	assert.Equal(t, strings.Repeat("ä", concordanceSnippetRunes)+" …", concordanceSnippetAfter(unbroken), "an unbroken word has no earlier boundary to cut at")
}

func TestConcordanceHeadingPartsSeparateTheLemmaFromItsPartOfSpeech(t *testing.T) {
	t.Parallel()
	lemma := domain.ConcordanceLookup{Language: "de", Term: "krieg", UPOS: "NOUN"}
	result := domain.ConcordanceResult{Match: domain.ConcordanceMatchLemma, Term: "krieg"}
	assert.Equal(t, concordanceHeading{Prefix: "Forms of ", Term: "krieg", Part: "noun"}, concordanceHeadingParts(lemma, result))

	assert.Equal(t, concordanceHeading{Prefix: "Forms of ", Term: "krieg"}, concordanceHeadingParts(domain.ConcordanceLookup{Language: "de", Term: "krieg"}, result))
	form := domain.ConcordanceResult{Match: domain.ConcordanceMatchForm, Term: "krieges"}
	assert.Equal(t, concordanceHeading{Prefix: "Word form ", Term: "krieges"}, concordanceHeadingParts(domain.ConcordanceLookup{Language: "de", Term: "Krieges"}, form))
}

func TestConcordanceFormURLNarrowsTheAppliedLemmaLookup(t *testing.T) {
	t.Parallel()
	lookup := domain.ConcordanceLookup{Language: "de", Term: "krieg", Priority: "book-1", Page: 3, ReadByYou: true}
	result := domain.ConcordanceResult{Match: domain.ConcordanceMatchLemma, Term: "krieg", Revision: "rev-1"}
	narrowed := concordanceFormURL(lookup, result, domain.ConcordanceForm{Surface: "Krieges"})
	assert.Equal(t, "/de/corpus/concordance?as=lemma&form=Krieges&page=1&priority=book-1&read=you&rev=rev-1&term=krieg", narrowed)
	all := concordanceFormURL(lookup, result, domain.ConcordanceForm{})
	assert.Equal(t, "/de/corpus/concordance?as=lemma&page=1&priority=book-1&read=you&rev=rev-1&term=krieg", all)

	// The filter belongs to a lemma lookup alone.
	formLookup := domain.ConcordanceLookup{Language: "de", Term: "krieges", Form: "Krieges"}
	assert.NotContains(t, vocabularyConcordancePageURL(1, concordanceAppliedLookup(formLookup, domain.ConcordanceResult{Match: domain.ConcordanceMatchForm})), "form=")
}

func TestConcordanceFormChipAttributesMarkOnlyTheAppliedForm(t *testing.T) {
	t.Parallel()
	applied := concordanceFormChipAttributes("/de/corpus/concordance?term=krieg", true)
	assert.Equal(t, "true", applied["aria-current"])
	assert.Equal(t, "#concordance-results", applied["hx-target"])
	assert.NotContains(t, concordanceFormChipAttributes("/de/corpus/concordance?term=krieg", false), "aria-current")
}

func TestConcordanceRequestsKeepTheFormFilterToLemmaLookups(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		lookup domain.ConcordanceLookup
		reject bool
	}{
		{"lemma", domain.ConcordanceLookup{Term: "krieg", Match: domain.ConcordanceMatchLemma, Form: "Krieges"}, false},
		{"recognized later", domain.ConcordanceLookup{Term: "krieg", Form: "Krieges"}, false},
		{"form lookup", domain.ConcordanceLookup{Term: "krieg", Match: domain.ConcordanceMatchForm, Form: "Krieges"}, true},
		{"construction", domain.ConcordanceLookup{Term: "genitive_absolute", Match: domain.ConcordanceMatchConstruction, Form: "x"}, true},
		{"two words", domain.ConcordanceLookup{Term: "krieg", Match: domain.ConcordanceMatchLemma, Form: "Krieges Kriege"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			request := concordanceRequest{lookup: tc.lookup, pageValid: true}
			status, message, rejected := concordanceRequestRejection(request, tc.lookup, "de")
			if tc.reject && tc.lookup.Match != domain.ConcordanceMatchConstruction {
				assert.Equal(t, http.StatusBadRequest, status)
				assert.Equal(t, concordanceNoticeState, message)
			}
			if tc.lookup.Match != domain.ConcordanceMatchConstruction {
				assert.Equal(t, tc.reject, rejected)
			}
		})
	}
	valid := "/de/corpus/concordance?term=krieg&as=lemma&form=Krieges&page=1&focus=occurrence-b-1-2#occurrence-b-1-2"
	assert.Equal(t, valid, safeConcordanceReturnURL(valid, "de"))
	for _, unsafe := range []string{
		"/de/corpus/concordance?term=krieg&as=form&form=Krieges&page=1&focus=x#x",
		"/de/corpus/concordance?term=krieg&form=Krieges&page=1&focus=x#x",
	} {
		assert.Equal(t, "/de/corpus/concordance", safeConcordanceReturnURL(unsafe, "de"), unsafe)
	}
	parsed := parseConcordanceRequest(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/corpus/concordance?term=krieg&form=%20Krieges%20", nil))
	assert.Equal(t, "Krieges", parsed.lookup.Form)
}

func renderCorpus(t *testing.T, lookup domain.ConcordanceLookup, result domain.ConcordanceResult) string {
	t.Helper()
	lookup.Language = "de"
	var out bytes.Buffer
	require.NoError(t, VocabularyConcordancePageView(domain.User{}, "", "de", lookup, result, true, false, "", "", browseOrigin{}, nil, nil, time.Now()).Render(t.Context(), &out))
	return out.String()
}

func TestCorpusLemmaCardShowsTheFormsAsAFilter(t *testing.T) {
	t.Parallel()
	occurrence := domain.ConcordanceResultOccurrence{
		BookID: "book-1", BookTitle: "Titel", SentenceText: "Das Haus.", Surface: "Haus",
		SentenceStartOffset: 4, SentenceEndOffset: 8, SentenceOrdinal: 1, TokenOrdinal: 1,
		AnalysisRunID: "run", CorpusID: "corpus", UnitID: "unit",
	}
	result := domain.ConcordanceResult{
		Occurrences: []domain.ConcordanceResultOccurrence{occurrence}, Page: 1, Match: domain.ConcordanceMatchLemma, Term: "haus", TocHidden: 2,
		Forms: []domain.ConcordanceForm{{Surface: "Haus", Count: 2}, {Surface: "Hauses", Count: 1, Applied: true}},
	}
	body := renderCorpus(t, domain.ConcordanceLookup{Term: "haus", UPOS: "NOUN", Form: "Hauses"}, result)
	assert.Contains(t, body, `<h2 id="concordance-summary" class="corpus-lemma__heading" tabindex="-1">`)
	assert.Contains(t, body, `<span class="sr-only">Forms of </span><span class="corpus-lemma__term" lang="de">haus</span> <span class="sr-only"> · </span><span class="corpus-lemma__pos">noun</span>`)
	assert.Contains(t, body, `role="group" aria-label="Filter by form"`)
	assert.Equal(t, 3, strings.Count(body, `<a class="corpus-form`)+strings.Count(body, `<a lang="de" class="corpus-form`), "All forms and each form")
	assert.Equal(t, 1, strings.Count(body, `aria-current="true"`), "only the applied form is marked")
	assert.Contains(t, body, `form=Hauses`)
	assert.Contains(t, body, `>2 matches in the table of contents are hidden<`)
	assert.Contains(t, body, `<mark class="concordance-surface">`)
	assert.Contains(t, body, `Click a line to see the whole sentence`)

	// All forms is the applied choice when no form is chosen.
	none := renderCorpus(t, domain.ConcordanceLookup{Term: "haus"}, domain.ConcordanceResult{
		Occurrences: result.Occurrences, Page: 1, Match: domain.ConcordanceMatchLemma, Term: "haus",
		Forms: []domain.ConcordanceForm{{Surface: "Haus", Count: 3}},
	})
	assert.Regexp(t, `aria-current="true"[^>]*>All forms<|>All forms<`, none)
	assert.NotContains(t, none, "table of contents")
	assert.NotContains(t, none, `corpus-lemma__pos`, "no part of speech is claimed for an independent lookup")

	// A form lookup shows its heading and no forms.
	form := renderCorpus(t, domain.ConcordanceLookup{Term: "Haus", Match: domain.ConcordanceMatchForm}, domain.ConcordanceResult{Occurrences: result.Occurrences, Page: 1, Match: domain.ConcordanceMatchForm, Term: "haus"})
	assert.Contains(t, form, `<span class="sr-only">Word form </span>`)
	assert.NotContains(t, form, "Forms found")
}

func TestCorpusPagesNameTheirHiddenTocMatchOnce(t *testing.T) {
	t.Parallel()
	body := renderCorpus(t, domain.ConcordanceLookup{Term: "haus"}, domain.ConcordanceResult{Page: 1, Match: domain.ConcordanceMatchLemma, Term: "haus", TocHidden: 1})
	assert.Equal(t, 1, strings.Count(body, "1 match in the table of contents is hidden"))
}

func TestCorpusFormFilterIsNamedAndKeepsItsWayBackWithoutHits(t *testing.T) {
	t.Parallel()
	lookup := domain.ConcordanceLookup{Term: "haus", Form: "Xyz"}
	result := domain.ConcordanceResult{Page: 1, Match: domain.ConcordanceMatchLemma, Term: "haus"}
	body := renderCorpus(t, lookup, result)
	assert.Contains(t, body, ">All forms<", "an empty narrowed page still offers every form")
	assert.Contains(t, body, "No results on page 1; form Xyz only.")
	assert.Contains(t, concordanceResultsSummary(lookup, domain.ConcordanceResult{Match: domain.ConcordanceMatchForm}), "No results")
	assert.NotContains(t, concordanceResultsSummary(lookup, domain.ConcordanceResult{Match: domain.ConcordanceMatchForm}), "form Xyz")
}
