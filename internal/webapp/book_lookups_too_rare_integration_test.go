//go:build integration

package webapp

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tooRareLookupText holds a common German word and one below the Study
// frequency floor, so a Lookup of each proves the badge follows the rule.
const tooRareLookupText = "Er liest über Theologie und Ablaßhändler."

// newTextLookupSetup analyses a Book of the language from text and stores its
// Lookups through the plugin surface.
func newTextLookupSetup(t *testing.T, language, suffix, text string) *resolutionSetup {
	t.Helper()
	s := newLookupsSetup(t)
	book, source, runID := seedTextBookIn(t, t.Context(), s.store, language, s.alice.ID, suffix, text)
	return &resolutionSetup{lookupsSetup: s, book: book, source: source, runID: runID}
}

func (s *resolutionSetup) postAndResolve(t *testing.T, lookups ...lookupJSON) {
	t.Helper()
	status, body := s.postAsAlice(t, lookupBatchJSON(t, lookups...))
	require.Equal(t, http.StatusOK, status, body)
	s.link(t)
	s.resolve(t)
}

func TestBookDetailMarksAWordTooRareToStudy(t *testing.T) {
	t.Parallel()
	s := newTextLookupSetup(t, "de", "too-rare", tooRareLookupText)
	s.postAndResolve(t,
		lookupJSON{Digest: lookupsDigest, Word: "Theologie", Selection: "Theologie", ContextBefore: "Er liest über", ContextAfter: "und Ablaßhändler.", LookedUpAt: 1790000001},
		lookupJSON{Digest: lookupsDigest, Word: "Ablaßhändler", Selection: "Ablaßhändler", ContextBefore: "Theologie und", ContextAfter: ".", LookedUpAt: 1790000002},
		lookupJSON{Digest: lookupsDigest, Word: "Hund", Selection: "Hund", ContextBefore: "Der", ContextAfter: "bellt", LookedUpAt: 1790000003},
	)
	detail := s.detail(t)

	rare := lookupItem(detail, "Ablaßhändler")
	require.NotEmpty(t, rare)
	assert.Contains(t, rare, "data-lookup-too-rare")
	assert.Contains(t, rare, "Too rare to study")
	assert.Contains(t, rare, `title="Used less than about once per million words of German"`)
	assert.Contains(t, rare, `class="status-badge__shape status-badge__shape--ring" aria-hidden="true"`, "the established neutral mark")

	assert.NotContains(t, lookupItem(detail, "Theologie"), "data-lookup-too-rare", "a common word passes the floor")
	assert.NotContains(t, lookupItem(detail, "Hund"), "data-lookup-too-rare", "an unresolved Lookup shows nothing")
	assert.Equal(t, 1, strings.Count(detail, "data-lookup-too-rare"), "only the rare word is marked")
}

func TestBookDetailDoesNotMarkAWordTooRareToStudyThatIsInStudy(t *testing.T) {
	t.Parallel()
	s := newTextLookupSetup(t, "de", "too-rare-in-study", tooRareLookupText)
	s.postAndResolve(t,
		lookupJSON{Digest: lookupsDigest, Word: "Ablaßhändler", Selection: "Ablaßhändler", ContextBefore: "Theologie und", ContextAfter: ".", LookedUpAt: 1790000001},
	)
	now := time.Now()
	_, err := s.store.Pool().Exec(t.Context(), `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  VALUES ($1, 'de', 'ablaßhändler', 'NOUN', 'unpreparable', 'sentence-quality')
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', 'ablaßhändler', 'NOUN', id, $2, 'seeded', 'review', $3, 5, 5, 1, 1, $2 FROM m`,
		s.alice.ID, now.Add(-48*time.Hour), now)
	require.NoError(t, err)

	detail := s.detail(t)

	rare := lookupItem(detail, "Ablaßhändler")
	require.NotEmpty(t, rare)
	assert.Contains(t, rare, "data-lookup-resolved-word")
	assert.NotContains(t, rare, "data-lookup-too-rare", "a word in study keeps its progress instead")
}

func TestBookDetailMarksEachWordOfAMultiwordLookupOnItsOwn(t *testing.T) {
	t.Parallel()
	const text = "Er geht Zirbelfarnhaus."
	s := newLookupsSetup(t)
	fixture := analyzeBook(t, s, "too-rare-multiword", "de", "Rare multiword", text, func(unitID string, req analyzer.AnalyzeRequest) analyzer.Result {
		at := func(start, end uint64) analyzer.SourceLocation {
			return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
		}
		word := func(surface, lemma, upos, dependency string, head uint32, start, end uint64) analyzer.Token {
			return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head, Location: at(start, end)}
		}
		sentence := analyzer.Sentence{Text: text, Location: at(0, uint64(len([]rune(text))))}
		sentence.Tokens = []analyzer.Token{
			word("Er", "er", "PRON", "nsubj", 1, 0, 2),
			word("geht", "gehen", "VERB", "root", 1, 3, 7),
			word("Zirbelfarn", "zirbelfarn", "NOUN", "case", 1, 8, 18),
			word("haus", "haus", "NOUN", "obl", 1, 18, 22),
		}
		sentence.MultiwordTokens = []analyzer.MultiwordToken{{FirstWord: 2, LastWord: 3, WrittenForm: "Zirbelfarnhaus", Location: at(8, 22)}}
		return analyzer.Result{SchemaVersion: "1.2.0", Language: req.Language, Sentences: []analyzer.Sentence{sentence},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "8"}}
	})
	setup := &resolutionSetup{lookupsSetup: s, book: fixture.book, source: fixture.source, runID: fixture.runID}
	setup.postAndResolve(t, lookupJSON{Digest: lookupsDigest, Word: "Zirbelfarnhaus", Selection: "Zirbelfarnhaus", ContextBefore: "Er geht", ContextAfter: ".", LookedUpAt: 1790000001})

	item := lookupItem(setup.detail(t), "Zirbelfarnhaus")
	require.NotEmpty(t, item)
	require.Equal(t, 1, strings.Count(item, "data-lookup-too-rare"), "only the word below the floor is marked")
	rareAt, badgeAt, commonAt := strings.Index(item, ">Zirbelfarn<"), strings.Index(item, "data-lookup-too-rare"), strings.Index(item, ">haus<")
	require.GreaterOrEqual(t, rareAt, 0)
	require.Greater(t, badgeAt, rareAt, "the badge sits beside the rare word")
	require.Greater(t, commonAt, badgeAt, "the badge is not beside the common word")
}

func TestBookDetailDoesNotMarkWordsInALanguageWithoutAFrequencyFloor(t *testing.T) {
	t.Parallel()
	s := newTextLookupSetup(t, "la", "latin-lookups", "Puella rosam amat.")
	s.postAndResolve(t, lookupJSON{Digest: lookupsDigest, Word: "Puella", Selection: "Puella", ContextBefore: "", ContextAfter: "rosam", LookedUpAt: 1790000001})

	item := lookupItem(s.detail(t), "Puella")
	require.NotEmpty(t, item)
	assert.Contains(t, item, "data-lookup-resolved-word")
	assert.NotContains(t, item, "data-lookup-too-rare", "Latin has no frequency table")
}
