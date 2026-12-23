package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConcordanceEncounterLineShowsTheCitationHeadword(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 2, 12, 0, 0, 0, time.UTC)
	summary := domain.ConcordanceEncounterSummary{
		Identity: domain.LookupIdentity{
			Language: "grc", CanonicalLemma: "δεω", UPOS: "VERB", Headword: "δέω",
		},
		Count: 2, BookCount: 1, First: now.Add(-48 * time.Hour), Last: now.Add(-2 * time.Hour),
	}
	line := concordanceEncounterLine("grc", summary, now)
	require.Contains(t, line, "δέω · verb")
	require.NotContains(t, line, "δεω", "the stored canonical key is not the learner-facing term")
}

func TestConcordanceResultsRenderOneNativeList(t *testing.T) {
	t.Parallel()
	sentence := `Vor 🐈 Haus.`
	start := int64(strings.Index(sentence, "Haus"))
	occurrence := domain.ConcordanceResultOccurrence{
		BookID: "book-1", BookTitle: `Title </script><img src=x>`, SentenceText: sentence,
		Surface: "Haus", SentenceStartOffset: start, SentenceEndOffset: start + 4,
		SentenceOrdinal: 2, TokenOrdinal: 3, AnalysisRunID: "run", CorpusID: "corpus", UnitID: "unit",
	}
	continued := occurrence
	continued.SentenceOrdinal++
	otherBook := occurrence
	otherBook.BookID = "book-2"
	otherBook.BookTitle = "Zweiter Titel"
	component := VocabularyConcordancePageView(domain.User{}, "", "de",
		domain.ConcordanceLookup{Term: "Haus", Page: 1},
		domain.ConcordanceResult{Occurrences: []domain.ConcordanceResultOccurrence{occurrence, continued, otherBook}, Page: 1, Match: domain.ConcordanceMatchForm, Term: "haus"}, true, false, "", "", browseOrigin{}, time.Now())
	var rendered bytes.Buffer
	if err := component.Render(t.Context(), &rendered); err != nil {
		t.Fatal(err)
	}
	body := rendered.String()
	for _, want := range []string{
		`<ol id="concordance-native-results" class="concordance-results" role="list"`,
		`<details class="concordance-row" name="concordance-occurrences"`,
		`<a class="concordance-study-link"`,
		`Study this sentence</span></a>`,
		`class="concordance-source"`,
		`2 occurrences on this page`,
		`1 occurrence on this page`,
		`2 on page`,
		`Zweiter Titel`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
	if got := strings.Count(body, `class="concordance-results"`); got != 1 {
		t.Fatalf("rendered %d Concordance result lists, want exactly one", got)
	}
	if !strings.Contains(body, `Title &lt;/script&gt;&lt;img src=x&gt;`) || strings.Contains(body, `</script><img src=x>`) {
		t.Fatal("Book title was not escaped in the server-rendered list")
	}
	// A sentence disclosure is named by its own KWIC text; repeating the Book
	// title on every occurrence would bury the sentence for a screen reader.
	if strings.Contains(body, `aria-label="Occurrence of`) {
		t.Fatal("occurrence disclosures must be named by their sentence, not the Book title")
	}
	for _, retired := range []string{`concordance-book-label`, `concordance-result--book-start`, `aria-hidden="true"></div>`} {
		if strings.Contains(body, retired) {
			t.Errorf("rendered list still has retired grouping artifact %q", retired)
		}
	}
	if got := strings.Count(body, `class="concordance-source-title"`); got != 2 {
		t.Fatalf("rendered %d source labels, want one at each page-local Book group start", got)
	}
	if got := strings.Count(body, `<li class="concordance-result">`); got != 3 {
		t.Fatalf("rendered %d uniform result rows, want 3", got)
	}
	if got := strings.Count(body, `class="concordance-results-summary"`); got != 1 {
		t.Fatalf("rendered %d results summaries, want exactly one", got)
	}
	summaryStart := strings.Index(body, `<p class="concordance-results-summary">`)
	summaryEnd := strings.Index(body[summaryStart:], `</p>`)
	summary := body[summaryStart : summaryStart+summaryEnd]
	if !strings.Contains(summary, `Results 1–3 on page 1.`) || !strings.Contains(body, `<span class="sr-only">Word form </span><span class="corpus-lemma__term" lang="">haus</span>`) {
		t.Fatal("results omitted the applied interpretation or result range")
	}
	emptySummary := concordanceResultsSummary(domain.ConcordanceLookup{}, domain.ConcordanceResult{Page: 1})
	if emptySummary != `No results on page 1.` {
		t.Fatalf("empty results summary is not concise and grammatical: %q", emptySummary)
	}
	filteredSummary := concordanceResultsSummary(domain.ConcordanceLookup{ReadByYou: true}, domain.ConcordanceResult{Page: 1})
	if !strings.Contains(filteredSummary, "read by you only") {
		t.Fatalf("filtered results summary does not name the applied scope: %q", filteredSummary)
	}
	for _, forbidden := range []string{`data-concordance-data=`, `<mouseion-concordance`, `concordance-keyboard.js`, `concordance.js`} {
		if strings.Contains(body, forbidden) {
			t.Errorf("rendered page includes retired Concordance presentation code %q", forbidden)
		}
	}
	for _, want := range []string{
		`id="concordance-workflow"`, `hx-select="#concordance-workflow"`, `hx-push-url="true"`,
		`hx-sync="#concordance-workflow:replace"`, `hx-indicator="#concordance-pending"`,
		`hx-config="timeout:9s"`, `hx-status:409=`, `hx-status:4xx=`, `hx-status:5xx=`, `id="concordance-pending"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered page missing HTMX workflow behavior %q", want)
		}
	}
	for _, retired := range []string{"concordanceRequestID", "history.pushState", "addEventListener('popstate'"} {
		if strings.Contains(body, retired) {
			t.Errorf("rendered page still includes handwritten Concordance request/history code %q", retired)
		}
	}
}

func TestConcordanceSummaryAndContextKeepAuthorialSourceLines(t *testing.T) {
	t.Parallel()
	sentence := "Der Geist,\nist <script>leicht</script>."
	start := int64(len([]rune("Der ")))
	occurrence := domain.ConcordanceResultOccurrence{
		BookID: "book-1", BookTitle: "Faust", SentenceText: sentence,
		Surface: "Geist", SentenceStartOffset: start, SentenceEndOffset: start + 5,
		SentenceOrdinal: 0, TokenOrdinal: 1, AnalysisRunID: "run", CorpusID: "corpus", UnitID: "unit",
		Attribution: domain.SourceAttribution{Kind: domain.AttributionSpeaker, Speaker: `Mephistopheles <script>`},
	}
	component := VocabularyConcordancePageView(domain.User{}, "", "de",
		domain.ConcordanceLookup{Term: "Geist", Page: 1},
		domain.ConcordanceResult{Occurrences: []domain.ConcordanceResultOccurrence{occurrence}, Page: 1, Match: domain.ConcordanceMatchForm, Term: "geist"}, true, false, "", "", browseOrigin{}, time.Now())
	var rendered bytes.Buffer
	require.NoError(t, component.Render(t.Context(), &rendered))
	body := rendered.String()

	require.Equal(t, 1, strings.Count(body, `class="concordance-line-break"`),
		"the one-line summary marks each authorial break")
	require.Contains(t, body, `<span class="concordance-line-break"> / </span>`)
	require.Equal(t, 2, strings.Count(body, `class="concordance-context-line"`),
		"the expanded occurrence renders actual source lines")
	require.Contains(t, body, `<span class="concordance-context-line">Der <strong class="concordance-observed-target">Geist</strong>,</span>`,
		"target emphasis stays inside the correct source line")
	require.Contains(t, body, `ist &lt;script&gt;leicht&lt;/script&gt;.`, "source text is escaped as text")
	require.NotContains(t, body, `<script>leicht</script>`)
	require.Contains(t, body, `<p class="concordance-attribution">Mephistopheles &lt;script&gt;</p>`,
		"speaker metadata is escaped as text and stays outside the sentence")
}

func TestConcordanceContextShowsStageDirectionAttribution(t *testing.T) {
	t.Parallel()
	occurrence := domain.ConcordanceResultOccurrence{
		BookID: "book-1", BookTitle: "Faust", SentenceText: "Er schlägt das Buch auf.",
		Surface: "schlägt", SentenceStartOffset: 3, SentenceEndOffset: 10,
		SentenceOrdinal: 0, TokenOrdinal: 1, AnalysisRunID: "run", CorpusID: "corpus", UnitID: "unit",
		Attribution: domain.SourceAttribution{Kind: domain.AttributionStageDirection},
	}
	component := VocabularyConcordancePageView(domain.User{}, "", "de",
		domain.ConcordanceLookup{Term: "schlägt", Page: 1},
		domain.ConcordanceResult{Occurrences: []domain.ConcordanceResultOccurrence{occurrence}, Page: 1, Match: domain.ConcordanceMatchForm, Term: "schlägt"}, true, false, "", "", browseOrigin{}, time.Now())
	var rendered bytes.Buffer
	require.NoError(t, component.Render(t.Context(), &rendered))
	require.Contains(t, rendered.String(), `<p class="concordance-attribution">Stage direction</p>`)
}

func TestConcordanceNoBreakProseKeepsTheShippedLayout(t *testing.T) {
	t.Parallel()
	occurrence := domain.ConcordanceResultOccurrence{
		BookID: "book-1", BookTitle: "Buch", SentenceText: "Das Haus sieht gut aus.",
		Surface: "Haus", SentenceStartOffset: 4, SentenceEndOffset: 8,
		SentenceOrdinal: 0, TokenOrdinal: 1, AnalysisRunID: "run", CorpusID: "corpus", UnitID: "unit",
	}
	component := VocabularyConcordancePageView(domain.User{}, "", "de",
		domain.ConcordanceLookup{Term: "Haus", Page: 1},
		domain.ConcordanceResult{Occurrences: []domain.ConcordanceResultOccurrence{occurrence}, Page: 1, Match: domain.ConcordanceMatchForm, Term: "haus"}, true, false, "", "", browseOrigin{}, time.Now())
	var rendered bytes.Buffer
	require.NoError(t, component.Render(t.Context(), &rendered))
	body := rendered.String()

	require.NotContains(t, body, `class="concordance-line-break"`)
	require.NotContains(t, body, `class="concordance-context-line"`)
	require.Contains(t, body, `<p class="reading-text">Das <strong class="concordance-observed-target">Haus</strong> sieht gut aus.</p>`)
}

func TestConcordanceContinuedBookKeepsItsPageLocalCount(t *testing.T) {
	t.Parallel()
	occurrence := domain.ConcordanceResultOccurrence{
		BookID: "book-1", BookTitle: "Der lange Weg nach Hause", SentenceText: "Ein Haus.", Surface: "Haus",
	}
	result := domain.ConcordanceResult{
		Occurrences: []domain.ConcordanceResultOccurrence{occurrence}, Page: 2, Continued: true, Match: domain.ConcordanceMatchForm, Term: "haus",
	}
	component := VocabularyConcordancePageView(domain.User{}, "", "de",
		domain.ConcordanceLookup{Term: "Haus", Page: 2}, result, true, false, "", "", browseOrigin{}, time.Now())
	var rendered bytes.Buffer
	if err := component.Render(t.Context(), &rendered); err != nil {
		t.Fatal(err)
	}
	body := rendered.String()
	if !strings.Contains(body, `<span class="concordance-count-full">1 occurrence on this page</span>`) {
		t.Fatal("continued Book group lost its page-local count")
	}
	if !strings.Contains(body, `continues Der lange Weg nach Hause from the previous page`) {
		t.Fatal("continued Book group is not announced in the results summary")
	}
}

func TestConcordanceReturnFocusIsServerRendered(t *testing.T) {
	t.Parallel()
	occurrence := domain.ConcordanceResultOccurrence{
		BookID: "book-1", SentenceOrdinal: 2, TokenOrdinal: 3, Surface: "Haus", SentenceText: "Ein Haus.",
	}
	lookup := domain.ConcordanceLookup{Term: "Haus", Page: 1}
	result := domain.ConcordanceResult{Occurrences: []domain.ConcordanceResultOccurrence{occurrence}, Page: 1, Match: domain.ConcordanceMatchForm, Term: "haus"}
	render := func(target string, result domain.ConcordanceResult) string {
		component := VocabularyConcordancePageView(domain.User{}, "", "de", lookup, result, true, false, "", target, browseOrigin{}, time.Now())
		var rendered bytes.Buffer
		if err := component.Render(t.Context(), &rendered); err != nil {
			t.Fatal(err)
		}
		return rendered.String()
	}

	got := render("occurrence-book-1-2-3", result)
	if !strings.Contains(got, `id="occurrence-book-1-2-3" tabindex="-1" autofocus`) {
		t.Fatal("returned occurrence was not focused by server-rendered autofocus")
	}

	got = render("occurrence-no-longer-present", result)
	if !strings.Contains(got, `<h2 id="concordance-summary" class="corpus-lemma__heading" tabindex="-1" autofocus>`) {
		t.Fatal("missing returned occurrence did not focus Current results in server-rendered HTML")
	}
}

func TestSafeConcordanceReturnURLRejectsUnrelatedAndMalformedTargets(t *testing.T) {
	t.Parallel()
	valid := "/de/corpus/concordance?term=Haus&as=form&page=2&focus=occurrence-book-25-1#occurrence-book-25-1"
	if got := safeConcordanceReturnURL(valid, "de"); got != valid {
		t.Fatalf("safe return URL = %q, want %q", got, valid)
	}
	for _, invalid := range []string{
		"https://example.com/", "//example.com/de/corpus/concordance?focus=x#x",
		"/unrelated?focus=x#x", "/de/corpus/concordance?term=Haus&page=2&focus=x#y",
		"/de/corpus/concordance?term=Haus&page=not-a-page&focus=x#x",
		"/de/corpus/concordance?term=Haus&page=2&focus=x&next=https://example.com#x",
		"/de/corpus/concordance?term=Haus&mode=surface&book=x&page=2&focus=x#x",
		"/de/corpus/concordance?term=Haus&page=2&focus=x&from_q=ha#x",
		"/de/corpus/concordance?term=Haus&page=2&focus=x&from_book=%ZZ&next=%ZZ#x",
		"/de/corpus/concordance?term=Haus&page=2&focus=x&from_book=book-1&next=%ZZ#x",
	} {
		if got := safeConcordanceReturnURL(invalid, "de"); got != "/de/corpus/concordance" {
			t.Errorf("unsafe return URL %q accepted as %q", invalid, got)
		}
	}
}

func TestSafeConcordanceReturnURLKeepsAValidVocabularyOrigin(t *testing.T) {
	t.Parallel()
	origin := browseOrigin{Vocabulary: true, Language: "de", Books: []string{"book-1"}, Prefix: "ha", Page: 2, Row: "NOUN:haus", Revision: "rev-1"}
	valid := origin.Apply("/de/corpus/concordance?page=1&term=haus&focus=occurrence-book-1-0-0") + "#occurrence-book-1-0-0"
	if got := safeConcordanceReturnURL(valid, "de"); got != valid {
		t.Fatalf("return URL with origin = %q, want %q", got, valid)
	}
}

func TestSafeConcordanceReturnURLStripsARetiredBookOrigin(t *testing.T) {
	t.Parallel()
	for name, retired := range map[string]string{
		"valid origin":         "/de/corpus/concordance?term=haus&as=lemma&upos=NOUN&page=2&focus=occurrence-book-1-0-0&from_book=book-1&from_q=ha&from_state=mature&from_page=3&from_row=NOUN%3Ahaus&from_rev=rev-1&from_upcoming=1&from_all=1&from_vocabulary=1#occurrence-book-1-0-0",
		"malformed Book value": "/de/corpus/concordance?term=haus&as=lemma&upos=NOUN&page=2&focus=occurrence-book-1-0-0&from_book=%ZZ#occurrence-book-1-0-0",
		"valid Book beside malformed legacy values": "/de/corpus/concordance?term=haus&as=lemma&upos=NOUN&page=2&focus=occurrence-book-1-0-0&from_book=book-1&from_q=%ZZ&from_all=%ZZ#occurrence-book-1-0-0",
		"malformed Book beside Vocabulary origin":   "/de/corpus/concordance?term=haus&as=lemma&upos=NOUN&page=2&focus=occurrence-book-1-0-0&from_book=%ZZ&from_vocabulary=1&from_books=book-1#occurrence-book-1-0-0",
	} {
		t.Run(name, func(t *testing.T) {
			got := safeConcordanceReturnURL(retired, "de")
			parsed, err := url.Parse(got)
			require.NoError(t, err)
			assert.Equal(t, "/de/corpus/concordance", parsed.Path)
			assert.Equal(t, "occurrence-book-1-0-0", parsed.Fragment)
			assert.Equal(t, "haus", parsed.Query().Get("term"))
			assert.Equal(t, "lemma", parsed.Query().Get("as"))
			assert.Equal(t, "NOUN", parsed.Query().Get("upos"))
			assert.Equal(t, "2", parsed.Query().Get("page"))
			assert.Equal(t, "occurrence-book-1-0-0", parsed.Query().Get("focus"))
			for key := range parsed.Query() {
				assert.False(t, strings.HasPrefix(key, "from_"), "return URL keeps origin parameter %q", key)
			}
		})
	}
}

func TestBrowseOriginDropsRetiredAndMalformedOrigins(t *testing.T) {
	t.Parallel()
	for name, values := range map[string]url.Values{
		"retired Book origin":            {originKeyBook: {"b"}, originKeyPage: {"3"}, originKeyRow: {"NOUN:haus"}},
		"retired Book beside Vocabulary": {originKeyBook: {"b"}, originKeyVocabulary: {"1"}},
		"partial origin":                 {originKeyPage: {"3"}, originKeyRow: {"NOUN:haus"}},
		"unknown state":                  {originKeyVocabulary: {"1"}, originKeyState: {"known"}},
		"page zero":                      {originKeyVocabulary: {"1"}, originKeyPage: {"0"}},
		"oversized row":                  {originKeyVocabulary: {"1"}, originKeyRow: {strings.Repeat("x", maxOriginValueLength+1)}},
	} {
		if parseBrowseOrigin(values).Active() {
			t.Errorf("%s: malformed or retired origin was honored", name)
		}
	}
	if (browseOrigin{}).Apply("/x?a=1") != "/x?a=1" {
		t.Error("an inactive origin must not change a URL")
	}
}

func TestConcordanceSentencePartsUseCodePointOffsets(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, sentence, surface, before, after string
	}{
		{
			name:     "multi-byte letters before the occurrence",
			sentence: "Wie er tatsächlich verstand, dass sie ihn zu erwürgen gedenke, falls er ihre Pita nicht aufesse.",
			surface:  "gedenke",
			before:   "Wie er tatsächlich verstand, dass sie ihn zu erwürgen ",
			after:    ", falls er ihre Pita nicht aufesse.",
		},
		{
			name:     "dash and umlaut before the occurrence",
			sentence: "Auch Sretoje – erzählten von all dem, auch gedenken.",
			surface:  "gedenken",
			before:   "Auch Sretoje – erzählten von all dem, auch ",
			after:    ".",
		},
		{
			name:     "astral symbols around the occurrence",
			sentence: "a 🐈Haus🌿 b",
			surface:  "Haus",
			before:   "a 🐈",
			after:    "🌿 b",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			start := int64(utf8.RuneCountInString(test.before))
			occurrence := domain.ConcordanceResultOccurrence{
				SentenceText: test.sentence, Surface: test.surface,
				SentenceStartOffset: start, SentenceEndOffset: start + int64(utf8.RuneCountInString(test.surface)),
			}
			before, target, after := concordanceSentenceParts(occurrence)
			if before != test.before || target != test.surface || after != test.after {
				t.Fatalf("parts = %q | %q | %q, want %q | %q | %q", before, target, after, test.before, test.surface, test.after)
			}
		})
	}
}

func TestConcordanceSentencePartsRejectOffsetsOutsideTheSentence(t *testing.T) {
	t.Parallel()
	occurrence := domain.ConcordanceResultOccurrence{
		SentenceText: "Das Haus.", Surface: "Haus", SentenceStartOffset: 4, SentenceEndOffset: 40,
	}
	if before, target, after := concordanceSentenceParts(occurrence); before != "" || target != "" || after != "" {
		t.Fatalf("out-of-range offsets produced parts %q | %q | %q", before, target, after)
	}
}

func TestConcordanceSummaryChunksMarkSourceLineBreaks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  []concordanceSummaryChunk
	}{
		{
			name:  "source breaks become marks and boundary spaces stay unbroken",
			input: "Wie er  tatsächlich\n verstand ",
			want: []concordanceSummaryChunk{
				{Text: "Wie er tatsächlich"},
				{Break: true},
				{Text: "verstand\u00a0"},
			},
		},
		{
			name:  "leading boundary space stays unbroken",
			input: " , falls  er",
			want:  []concordanceSummaryChunk{{Text: "\u00a0, falls er"}},
		},
		{
			name:  "literal source slash is not a break",
			input: "und/oder",
			want:  []concordanceSummaryChunk{{Text: "und/oder"}},
		},
		{
			name:  "no breaks keep today's collapse",
			input: ", falls er",
			want:  []concordanceSummaryChunk{{Text: ", falls er"}},
		},
		{
			name:  "whitespace alone stays one boundary space",
			input: " ",
			want:  []concordanceSummaryChunk{{Text: "\u00a0"}},
		},
		{
			name:  "empty text stays empty",
			input: "",
			want:  nil,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, concordanceSummaryChunks(test.input))
		})
	}
}

// concordanceFailStore fails one Concordance read after the application shell
// has loaded, so the handler's own failure handling can be driven directly.
type concordanceFailStore struct {
	*fixtures.Store
	currentReadingErr error
	concordanceErr    error
}

func (s concordanceFailStore) GetCurrentReadingAcrossLanguages(ctx context.Context, owner string) (domain.CurrentReading, error) {
	if s.currentReadingErr != nil {
		return domain.CurrentReading{}, s.currentReadingErr
	}
	return s.Store.GetCurrentReadingAcrossLanguages(ctx, owner)
}

func (s concordanceFailStore) ListVocabularyConcordance(ctx context.Context, owner, language string, lookup domain.ConcordanceLookup) (domain.ConcordanceResult, error) {
	if s.concordanceErr != nil {
		return domain.ConcordanceResult{}, s.concordanceErr
	}
	return s.Store.ListVocabularyConcordance(ctx, owner, language, lookup)
}

// TestSentenceStudyTextAlternativeIsClosedByDefaultAndComplete holds the
// Sentence study framing: the retired attributed-token list is replaced by a
// named native disclosure that is server-rendered, closed by default, and lists
// every analyzed word with its stored evidence in source order.
func TestSentenceStudyTextAlternativeIsClosedByDefaultAndComplete(t *testing.T) {
	t.Parallel()
	study := domain.SentenceStudy{
		BookTitle: "Der lange Weg nach Hause", ChapterTitle: "Kapitel 1",
		SentenceText: "Das Haus Haus steht.", UnitText: "Das Haus Haus steht.",
		SentenceStartOffset: 0, SentenceEndOffset: 20,
		SentenceOrdinal: 0, TargetOrdinal: 1, TargetSurface: "Haus",
		Tokens: []domain.SentenceStudyToken{
			{Surface: "Das", RawLemma: "der", EffectiveLemma: "der", UPOS: "DET", Dependency: "det", HeadOrdinal: 1, HeadSurface: "Haus", Ordinal: 0, StartOffset: 0, EndOffset: 3, Morphology: map[string]string{"Case": "Nom", "Number": "Sing"}},
			{Surface: "Haus", RawLemma: "haus", EffectiveLemma: "haus", UPOS: "NOUN", Dependency: "nsubj", HeadOrdinal: 3, HeadSurface: "steht", Ordinal: 1, StartOffset: 4, EndOffset: 8},
			{Surface: "Haus", RawLemma: "haus", EffectiveLemma: "heim", UPOS: "NOUN", Dependency: "obj", HeadOrdinal: 3, HeadSurface: "steht", Ordinal: 2, StartOffset: 9, EndOffset: 13, Corrected: true, Excluded: true},
			{Surface: "steht", RawLemma: "stehen", EffectiveLemma: "stehen", UPOS: "VERB", Dependency: "root", HeadOrdinal: 3, HeadSurface: "steht", Ordinal: 3, StartOffset: 14, EndOffset: 19, Morphology: map[string]string{"Mood": "Ind", "VerbForm": "Fin"}},
		},
	}
	var rendered bytes.Buffer
	if err := VocabularySentenceStudyPageView(domain.User{}, "", study, "/corpus/concordance", "").Render(t.Context(), &rendered); err != nil {
		t.Fatal(err)
	}
	body := rendered.String()

	detailsStart := strings.Index(body, `<details id="sentence-study-text-alternative" class="sentence-study-alternative">`)
	if detailsStart < 0 {
		t.Fatal("the complete text alternative is not a named native disclosure")
	}
	details := body[detailsStart:]
	open := strings.Index(details, ">")
	if open < 0 || strings.Contains(details[:open], "open") {
		t.Fatal("the complete text alternative must be closed by default")
	}
	if !strings.Contains(body, `<summary>Complete text alternative</summary>`) {
		t.Fatal("the complete text alternative disclosure is not named")
	}
	for _, want := range []string{
		`<code>DET</code>`, `analyzer lemma <code>der</code>`, `effective lemma <code>der</code>`,
		`morphology <code>Case=Nom, Number=Sing</code>`,
		`morphology <code>none supplied</code>`,
		`dependency <code>nsubj</code>, head steht (token 4)`,
		`Corrected for this occurrence.`,
		`Excluded from effective vocabulary; retained as syntax evidence.`,
		// The full evidence line is locked so a modern-language token keeps its
		// exact wording and spacing.
		`<strong>Das</strong> <span>(token 1)</span> : <code>DET</code>, analyzer lemma <code>der</code>, effective lemma <code>der</code>; morphology <code>Case=Nom, Number=Sing</code>; dependency <code>det</code>, head Haus (token 2).`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sentence study text alternative missing %q", want)
		}
	}
	// Repeated forms and shared-span siblings stay distinguishable by source position.
	for _, want := range []string{
		`<strong>Haus — identified target</strong> <span>(token 2)</span>`,
		`<strong>Haus</strong> <span>(token 3)</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sentence study text alternative does not distinguish %q", want)
		}
	}
	if strings.Contains(body, "Analyzer-attributed tokens") {
		t.Fatal("the retired attributed-token list is still rendered")
	}

	noEvidence := domain.SentenceStudy{BookTitle: "Buch", SentenceText: "Nur Text.", TargetSurface: "Wort"}
	rendered.Reset()
	if err := VocabularySentenceStudyPageView(domain.User{}, "", noEvidence, "/corpus/concordance", "").Render(t.Context(), &rendered); err != nil {
		t.Fatal(err)
	}
	body = rendered.String()
	if !strings.Contains(body, `<a href="/corpus/concordance">Return to Concordance results</a>`) {
		t.Fatal("the no-evidence state dropped the return link")
	}
	if !strings.Contains(body, "Syntax evidence is unavailable for this sentence; the complete sentence remains available to study.") {
		t.Fatal("the no-evidence state changed its explanation")
	}
	if !strings.Contains(body, "Identified target: <strong>Wort (syntax evidence unavailable)</strong>") {
		t.Fatal("the missing-target state changed its fallback wording")
	}
	if strings.Contains(body, `id="sentence-study-text-alternative"`) {
		t.Fatal("the no-evidence state must not render an empty text alternative")
	}
}

// TestSentenceStudyTextAlternativeShowsUnresolvedDecisionsSeparately holds the
// correction/exclusion attribution gate in the text alternative: an unresolved
// decision is shown separately and applied to no sibling, while an attributed
// decision leaves the word's grammar evidence intact.
func TestSentenceStudyTextAlternativeShowsUnresolvedDecisionsSeparately(t *testing.T) {
	t.Parallel()
	study := domain.SentenceStudy{
		BookTitle: "Buch", SentenceText: "zum Haus steht", SentenceOrdinal: 0, TargetOrdinal: 2, TargetSurface: "Haus",
		Tokens: []domain.SentenceStudyToken{
			{Surface: "zu", RawLemma: "zu", EffectiveLemma: "zu", UPOS: "ADP", Dependency: "case", HeadOrdinal: 2, HeadSurface: "Haus", Ordinal: 0, StartOffset: 0, EndOffset: 3, Morphology: map[string]string{"Case": "Dat"}},
			{Surface: "dem", RawLemma: "der", EffectiveLemma: "der", UPOS: "DET", Dependency: "det", HeadOrdinal: 2, HeadSurface: "Haus", Ordinal: 1, StartOffset: 0, EndOffset: 3, Morphology: map[string]string{"Case": "Dat", "Gender": "Neut"}},
			{Surface: "Haus", RawLemma: "haus", EffectiveLemma: "heim", UPOS: "NOUN", Dependency: "root", HeadOrdinal: 2, HeadSurface: "steht", Ordinal: 2, StartOffset: 4, EndOffset: 8, Corrected: true, Morphology: map[string]string{"Case": "Dat", "Number": "Sing"}},
			{Surface: "steht", RawLemma: "stehen", EffectiveLemma: "stehen", UPOS: "VERB", Dependency: "root", HeadOrdinal: 3, HeadSurface: "steht", Ordinal: 3, StartOffset: 9, EndOffset: 14, Excluded: true, Morphology: map[string]string{"Mood": "Ind", "VerbForm": "Fin"}},
		},
		UnresolvedDecisions: []domain.SentenceStudyDecision{
			{StartOffset: 0, EndOffset: 3, CanonicalLemma: "zu", AddressedWords: 2},
			{StartOffset: 10, EndOffset: 11, Excluded: true, AddressedWords: 0},
		},
	}
	var rendered bytes.Buffer
	if err := VocabularySentenceStudyPageView(domain.User{}, "", study, "/corpus/concordance", "").Render(t.Context(), &rendered); err != nil {
		t.Fatal(err)
	}
	body := rendered.String()

	for _, want := range []string{
		`These occurrence decisions could not be attributed to a single analyzed word, so they are shown separately and applied to none:`,
		`Unresolved lemma correction to zu at source offsets 0–3: 2 analyzed words share this span, so it is not applied to any of them.`,
		`Unresolved exclusion at source offsets 10–11: no persisted analyzed word matches this span, so it is not applied to any word.`,
		`Corrected for this occurrence.`,
		`Excluded from effective vocabulary; retained as syntax evidence.`,
		`morphology <code>Case=Dat, Number=Sing</code>`,
		`dependency <code>root</code>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sentence study text alternative missing %q", want)
		}
	}
	if got := strings.Count(body, "Corrected for this occurrence."); got != 1 {
		t.Errorf("a decision was applied to %d words, want exactly the uniquely addressed word", got)
	}
	if got := strings.Count(body, "Excluded from effective vocabulary; retained as syntax evidence."); got != 1 {
		t.Errorf("an exclusion was applied to %d words, want exactly the uniquely addressed word", got)
	}
	// The shared-span siblings carry no decision of their own.
	for _, sibling := range []string{"<strong>zu</strong>", "<strong>dem</strong>"} {
		start := strings.Index(body, sibling)
		if start < 0 {
			t.Fatalf("sibling %q missing from the text alternative", sibling)
		}
		if end := strings.Index(body[start:], "</li>"); end < 0 {
			t.Fatalf("sibling %q has no list item end", sibling)
		} else if item := body[start : start+end]; strings.Contains(item, "Corrected for this occurrence") || strings.Contains(item, "Excluded from effective vocabulary") {
			t.Errorf("the unresolved decision was applied to sibling %q", sibling)
		}
	}
}

// TestConcordanceHandlerReportsReadFailures covers the current-reading priority
// and result reads: a plain failure is a server error, a deadline is a gateway
// timeout, and neither renders a partial result page.
func TestConcordanceHandlerReportsReadFailures(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		store    func(*fixtures.Store) allStoreCapabilities
		wantCode int
	}{
		{
			name: "current reading unavailable",
			store: func(s *fixtures.Store) allStoreCapabilities {
				return concordanceFailStore{Store: s, currentReadingErr: errors.New("current reading unavailable")}
			},
			wantCode: http.StatusInternalServerError,
		},
		{
			name: "current reading times out",
			store: func(s *fixtures.Store) allStoreCapabilities {
				return concordanceFailStore{Store: s, currentReadingErr: context.DeadlineExceeded}
			},
			wantCode: http.StatusGatewayTimeout,
		},
		{
			name: "lookup unavailable",
			store: func(s *fixtures.Store) allStoreCapabilities {
				return concordanceFailStore{Store: s, concordanceErr: errors.New("concordance unavailable")}
			},
			wantCode: http.StatusInternalServerError,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cookies, _, store := readingFixtureSession(t)
			requireHandler(t, h).services.Store = storeDependencies(tc.store(store))

			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/corpus/concordance?term=gehen", nil)
			for _, cookie := range cookies {
				request.AddCookie(cookie)
			}
			response := httptest.NewRecorder()
			h.ServeHTTP(response, request)

			assert.Equal(t, tc.wantCode, response.Code)
		})
	}
}

// TestConcordancePriorityUsesTheOneCurrentReadingInItsOwnLanguage holds ADR
// 0155 §2 and §5: a fresh lookup prefers the cross-language Current reading only
// when it is in the Corpus page's language; another language captures the
// explicit absence.
func TestConcordancePriorityUsesTheOneCurrentReadingInItsOwnLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSession(t)
	current, err := store.GetCurrentReadingAcrossLanguages(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	require.True(t, current.IsActive(), "the fixture learner has a cross-language Current reading")
	require.Equal(t, "de", current.Language)

	get := func(t *testing.T, path string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		for _, cookie := range cookies {
			request.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		h.ServeHTTP(response, request)
		return response
	}

	t.Run("in the Current reading's language it is preferred", func(t *testing.T) {
		response := get(t, "/de/corpus/concordance?"+url.Values{"term": {"haus"}}.Encode())
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Results begin with Der lange Weg nach Hause, the Book you were reading when you looked this up.")
		assert.Contains(t, body, "priority="+current.BookID)
	})

	t.Run("in another language the lookup prefers none", func(t *testing.T) {
		response := get(t, "/it/corpus/concordance?"+url.Values{"term": {"haus"}}.Encode())
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "No Book was being read when you looked this up, so Books are ordered by title.")
		assert.Contains(t, body, "priority="+domain.ConcordancePriorityNone)
	})
}

// TestConcordanceWithholdsStudyForSpeakerLabelSentences holds ADR 0103's Study
// affordance amendment: a sentence overlapping a speaker label offers no Study,
// a label occurrence is named as evidence, and a standalone direction sentence
// keeps its Study link.
func TestConcordanceWithholdsStudyForSpeakerLabelSentences(t *testing.T) {
	t.Parallel()
	base := domain.ConcordanceResultOccurrence{
		BookID: "book-1", BookTitle: "Faust", SentenceText: "Valentin fällt, das Buch liegt hier.",
		Surface: "fällt", SentenceStartOffset: 9, SentenceEndOffset: 14,
		SentenceOrdinal: 0, TokenOrdinal: 1, AnalysisRunID: "run", CorpusID: "corpus", UnitID: "unit",
	}
	labeled := base
	labeled.SpeakerLabel = true
	labeled.StudyUnavailable = true
	otherWord := base
	otherWord.Surface = "Buch"
	otherWord.SentenceStartOffset, otherWord.SentenceEndOffset = 20, 24
	otherWord.TokenOrdinal = 3
	otherWord.SpeakerLabel = false
	otherWord.StudyUnavailable = true
	direction := base
	direction.SentenceText = "Das Buch liegt hier."
	direction.Surface = "Buch"
	direction.SentenceStartOffset, direction.SentenceEndOffset = 4, 8
	direction.SentenceOrdinal = 1
	direction.TokenOrdinal = 1
	direction.StudyUnavailable = false

	component := VocabularyConcordancePageView(domain.User{}, "", "de",
		domain.ConcordanceLookup{Term: "fällt", Page: 1},
		domain.ConcordanceResult{Occurrences: []domain.ConcordanceResultOccurrence{labeled, otherWord, direction}, Page: 1, Match: domain.ConcordanceMatchForm, Term: "fällt"}, true, false, "", "", browseOrigin{}, time.Now())
	var rendered bytes.Buffer
	require.NoError(t, component.Render(t.Context(), &rendered))
	body := rendered.String()

	if got := strings.Count(body, `class="concordance-study-link"`); got != 1 {
		t.Fatalf("rendered %d Study links, want only the standalone direction's one", got)
	}
	if got := strings.Count(body, `class="concordance-speaker-label"`); got != 1 {
		t.Fatalf("rendered %d speaker-label markers, want exactly one", got)
	}
	require.Contains(t, body, `aria-label="Speaker label evidence"`)
	require.Contains(t, body, ">Speaker label</span>")
	require.Contains(t, body, "das Buch liegt hier.", "the label sentence is kept unchanged")
}

func TestSafeSentenceStudyReturnURLAcceptsOnlyTheRequestedBooksHighlights(t *testing.T) {
	t.Parallel()
	const book = "book-1"
	landing := "/de/corpus/concordance"
	for _, valid := range []string{bookHighlightsPageURL(book, 1), bookHighlightsPageURL(book, 3)} {
		t.Run("keeps "+valid, func(t *testing.T) {
			require.Equal(t, valid, safeSentenceStudyReturnURL(valid, "de", book))
		})
	}
	for name, invalid := range map[string]string{
		"another Book's detail page": bookHighlightsPageURL("book-2", 1),
		"an absolute URL":            "https://example.com" + bookHighlightsPageURL(book, 1),
		"a scheme-relative URL":      "//example.com" + bookHighlightsPageURL(book, 1),
		"another fragment":           bookDetailURL(book) + "#elsewhere",
		"an extra parameter":         bookDetailURL(book) + "?highlights=2&next=https://example.com#book-detail-highlights",
		"page zero":                  bookDetailURL(book) + "?highlights=0#book-detail-highlights",
	} {
		t.Run("sends "+name+" to the Concordance landing", func(t *testing.T) {
			require.Equal(t, landing, safeSentenceStudyReturnURL(invalid, "de", book))
		})
	}
	t.Run("sends a request naming no Book to the Concordance landing", func(t *testing.T) {
		require.Equal(t, landing, safeSentenceStudyReturnURL(bookHighlightsPageURL(book, 1), "de", ""))
	})
}

func TestSentenceStudyThroughFallsBackToTheTarget(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]int64{"5": 5, "7": 7, "": 5, "x": 5, "4": 5, "-1": 5} {
		t.Run("through "+value, func(t *testing.T) {
			require.Equal(t, want, sentenceStudyThrough(value, 5))
		})
	}
}

// TestSentenceStudyNativeTagSitsQuietlyBesideUPOS holds the Native tag
// presentation: the raw analyzer tag and the run's tagset name in capitals
// follow the UPOS code in the complete text alternative, and a run without a
// scheme shows neither.
func TestSentenceStudyNativeTagSitsQuietlyBesideUPOS(t *testing.T) {
	t.Parallel()
	tagged := domain.SentenceStudy{
		BookTitle: "Buch", SentenceText: "Der Hund schläft.", UnitText: "Der Hund schläft.",
		SentenceStartOffset: 0, SentenceEndOffset: 17,
		SentenceOrdinal: 0, TargetOrdinal: 1, TargetSurface: "Hund", NativeTagScheme: "stts",
		Tokens: []domain.SentenceStudyToken{
			{Surface: "Der", RawLemma: "der", EffectiveLemma: "der", UPOS: "DET", NativeTag: "ART", Dependency: "det", HeadOrdinal: 1, HeadSurface: "Hund", Ordinal: 0, StartOffset: 0, EndOffset: 3},
			{Surface: "Hund", RawLemma: "hund", EffectiveLemma: "hund", UPOS: "NOUN", NativeTag: "NN", Dependency: "nsubj", HeadOrdinal: 2, HeadSurface: "schläft", Ordinal: 1, StartOffset: 4, EndOffset: 8},
		},
	}

	t.Run("shows the tag and the tagset name in capitals", func(t *testing.T) {
		body := renderSentenceStudy(t, tagged)
		require.Contains(t, body, `<code>DET</code><span class="metadata"> · ART (STTS)</span>, analyzer lemma <code>der</code>`)
		require.Contains(t, body, `<code>NOUN</code><span class="metadata"> · NN (STTS)</span>`)
	})

	t.Run("shows neither without a scheme", func(t *testing.T) {
		untagged := tagged
		untagged.NativeTagScheme = ""
		body := renderSentenceStudy(t, untagged)
		require.NotContains(t, body, "(STTS)", "a run without a scheme shows no Native tag")
		require.NotContains(t, body, `<span class="metadata"> · `, "a run without a scheme adds no metadata span")
		require.Contains(t, body, `<code>DET</code>, analyzer lemma <code>der</code>`, "the evidence line keeps its wording without a scheme")
	})

	t.Run("formats only a tag with its scheme", func(t *testing.T) {
		require.Equal(t, "NN (STTS)", sentenceStudyNativeTag("stts", "NN"))
		require.Empty(t, sentenceStudyNativeTag("", "NN"))
		require.Empty(t, sentenceStudyNativeTag("stts", ""))
	})
}

func TestConcordanceReadByYouFilterIsParsedAndCarriedByItsLinks(t *testing.T) {
	t.Parallel()
	parse := func(rawQuery string) concordanceRequest {
		return parseConcordanceRequest(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/corpus/concordance?"+rawQuery, nil))
	}

	filtered := parse("term=Haus&read=you")
	require.True(t, filtered.lookup.ReadByYou)
	if status, _, rejected := concordanceRequestRejection(filtered, filtered.lookup, "de"); rejected {
		t.Fatalf("a filter request was rejected with %d", status)
	}
	blank := parse("term=Haus")
	require.False(t, blank.lookup.ReadByYou)

	unknown := parse("term=Haus&read=maybe")
	status, message, rejected := concordanceRequestRejection(unknown, unknown.lookup, "de")
	if !rejected || status != http.StatusBadRequest {
		t.Fatalf("an unknown filter value was accepted (status %d, rejected %t)", status, rejected)
	}
	require.Equal(t, concordanceNoticeState, message)

	for _, malformed := range []string{"term=Haus&read=", "term=Haus&read=%20you", "term=Haus&read=you%20"} {
		request := parse(malformed)
		status, _, rejected := concordanceRequestRejection(request, request.lookup, "de")
		require.True(t, rejected, malformed)
		require.Equal(t, http.StatusBadRequest, status, malformed)
		require.False(t, request.lookup.ReadByYou, malformed)
	}

	lookup := domain.ConcordanceLookup{Language: "de", Term: "Haus", Match: domain.ConcordanceMatchLemma, Page: 2, ReadByYou: true}
	page := vocabularyConcordancePageURL(2, lookup)
	for _, want := range []string{"read=you", "page=2", "term=Haus"} {
		require.Contains(t, page, want)
	}
	restart := vocabularyConcordanceRestartURL(lookup)
	require.Contains(t, restart, "read=you", "Retry and Refresh keep the filter")
	require.NotContains(t, restart, "page=2", "a restart starts at page 1")

	returned := page + "&focus=occurrence-book-1-2-3#occurrence-book-1-2-3"
	require.Equal(t, returned, safeConcordanceReturnURL(returned, "de"), "a Study return keeps the filter")
	for _, bad := range []string{
		"/de/corpus/concordance?term=Haus&page=1&read=maybe&focus=x#x",
		"/de/corpus/concordance?term=Haus&page=1&as=construction&read=you&priority=b&from_run=00000000-0000-0000-0000-000000000001&from_sentence=0&from_anchor=0&focus=x#x",
	} {
		require.Equal(t, "/de/corpus/concordance", safeConcordanceReturnURL(bad, "de"), bad)
	}
}

func TestConcordanceReadByYouEmptyStateSaysNoSentencesYouReadMatch(t *testing.T) {
	t.Parallel()
	lookup := domain.ConcordanceLookup{Language: "de", Term: "Haus", Match: domain.ConcordanceMatchLemma, Page: 1, ReadByYou: true}
	result := domain.ConcordanceResult{Page: 1, Match: domain.ConcordanceMatchLemma, Term: "haus"}
	render := func(lookup domain.ConcordanceLookup) string {
		component := VocabularyConcordancePageView(domain.User{}, "", "de", lookup, result, true, false, "", "", browseOrigin{}, time.Now())
		var rendered bytes.Buffer
		if err := component.Render(t.Context(), &rendered); err != nil {
			t.Fatal(err)
		}
		return rendered.String()
	}

	filtered := render(lookup)
	require.Contains(t, filtered, "No sentences you've read match this lemma in your German Books.")
	require.Contains(t, filtered, "not a lookup failure")
	require.NotContains(t, filtered, "No analyzed occurrences of this")
	require.Contains(t, filtered, `name="read" value="you" checked`, "the applied filter is checked")
	require.NotContains(t, filtered, `role="alert"`)

	unfiltered := render(domain.ConcordanceLookup{Language: "de", Term: "Haus", Match: domain.ConcordanceMatchLemma, Page: 1})
	require.Contains(t, unfiltered, "No analyzed occurrences of this lemma")
	require.NotContains(t, unfiltered, "No sentences you've read match")
	require.NotContains(t, unfiltered, `value="you" checked`)
}

func TestConcordanceRetryFormKeepsTheReadByYouFilter(t *testing.T) {
	t.Parallel()
	lookup := domain.ConcordanceLookup{Language: "de", Term: "Haus", Match: domain.ConcordanceMatchLemma, Page: 1, ReadByYou: true}
	component := VocabularyConcordanceErrorPageView(domain.User{}, "", "de", lookup, false, browseOrigin{})
	var rendered bytes.Buffer
	require.NoError(t, component.Render(t.Context(), &rendered))
	require.Contains(t, rendered.String(), `<input type="hidden" name="read" value="you">`)
}
