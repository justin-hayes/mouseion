//go:build integration

package webapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Study idiom harness. Tickets that test Idioms in Study drive it from any
// test file in this package:
//
//	lookup := newFakeIdiomLookup(germanIdiom("mit dem haus"))
//	h := newStudyHarnessWith(t, studyHarnessOptions{
//		capabilities: readyGerman(),
//		idioms:       germanIdiomAvoidance(t, lookup, true),
//	})
//	h.provider.answerIdioms("mit dem haus", idiomConfirmed)
//
// The switch is the production one (study.IdiomSwitch) over a test-only
// assessment set that records German's idiom-card payload, so the ADR 0115 gate
// is exercised and the production set is not changed.

// fakeIdiomLookup is the dictionary's idiom lookup: it serves its entries by
// each of their component words, as the dictionary index does.
type fakeIdiomLookup struct {
	entries []idiom.Entry
}

func newFakeIdiomLookup(entries ...idiom.Entry) *fakeIdiomLookup {
	return &fakeIdiomLookup{entries: entries}
}

// IdiomEntries implements idiom.Index.
func (f *fakeIdiomLookup) IdiomEntries(_ context.Context, language, word string) ([]idiom.Entry, error) {
	var found []idiom.Entry
	for _, entry := range f.entries {
		if entry.Language != language {
			continue
		}
		for _, component := range entry.Words {
			if component == strings.ToLower(word) {
				found = append(found, entry)
				break
			}
		}
	}
	return found, nil
}

// insideSentence is the seeded sentence of "haus"; the entry "mit dem haus"
// makes it an Idiom candidate.
const insideSentence = "Anna ist nicht mit dem haus."

// germanIdiom is a dictionary entry whose headword is the space-separated
// words, with one sense a card can cite.
//
//nolint:unparam // the shared harness takes a headword so another Idiom test can use another
func germanIdiom(headword string) idiom.Entry {
	return idiom.Entry{
		Language: "de", Headword: headword, UPOS: "PHRASE", Words: strings.Fields(headword),
		Senses: []enrichment.LexicalSense{{EvidenceID: "test-idiom/" + headword + "/1", Gloss: "the idiom " + headword}},
		Source: "test-dictionary", Version: "1",
	}
}

// germanIdiomAvoidance is the Study idiom switch for German over the lookup.
// With on false the operator has not enabled German, so Study selects exactly
// as it did before Idioms.
func germanIdiomAvoidance(t *testing.T, lookup idiom.Index, on bool) *study.IdiomAvoidance {
	t.Helper()
	codec, err := enrichment.NewTranslationCodec(enrichment.LLMConfig{Model: "gpt-test", BaseURL: "https://api.openai.com/v1"})
	require.NoError(t, err)
	assessments := enrichment.ProviderAssessmentSet{{
		Kind: enrichment.IdiomCardPayload, Language: "de", Provider: codec.ProviderName(),
		PromptVersion: codec.IdiomCardPromptContract(), Fields: enrichment.IdiomCardPayloadFields(),
		Disposition: "recorded for this test", Ticket: "#2751", Recorded: true,
	}}
	languages := map[string]bool{}
	if on {
		languages["de"] = true
	}
	return &study.IdiomAvoidance{Index: lookup, Enabled: study.IdiomSwitch(languages, assessments, codec), IndexVersion: idiomTestIndexVersion}
}

// idiomTestIndexVersion stamps the Idiom counts the harness builds, which Study
// reads at the same version.
const idiomTestIndexVersion = "idiom-test-index"

// buildIdiomCounts derives the Book's Idiom candidate counts over the lookup, as
// the durable job does after an analysis publishes.
func (s *studyHarness) buildIdiomCounts(book domain.Book, lookup idiom.Index) {
	s.t.Helper()
	s.buildIdiomCountsAt(book, lookup, idiomTestIndexVersion)
}

// buildIdiomCountsAt is buildIdiomCounts stamped with an index version, as a
// dictionary refresh stamps it.
func (s *studyHarness) buildIdiomCountsAt(book domain.Book, lookup idiom.Index, indexVersion string) {
	s.t.Helper()
	tx, err := s.store.Pool().Begin(s.ctx)
	require.NoError(s.t, err)
	testutil.Cleanup(s.t, "transaction", func() error { return txcleanup.Rollback(s.ctx, tx) })
	built, err := persistence.BuildIdiomCandidateCountsTx(s.ctx, tx, s.owner.ID, book.ID, lookup, indexVersion)
	require.NoError(s.t, err)
	require.True(s.t, built)
	require.NoError(s.t, tx.Commit(s.ctx))
}

// idiomAnswer is how the fake provider answers an idiom-card request.
type idiomAnswer string

const (
	// idiomConfirmed resolves the idiom: a Gloss citing the entry's first sense.
	idiomConfirmed idiomAnswer = "confirmed"
	// idiomLiteralUse says the sentence uses the words literally.
	idiomLiteralUse idiomAnswer = "literal_use"
	// idiomAmbiguous says no sense can be defended.
	idiomAmbiguous idiomAnswer = "ambiguous"
	// idiomOtherSense resolves the idiom with a Gloss citing the entry's second
	// sense.
	idiomOtherSense idiomAnswer = "other-sense"
	// idiomFailure is a provider failure, which River retries.
	idiomFailure idiomAnswer = "failure"
)

// answerIdioms makes the provider answer the headword's idiom-card requests
// the given way. An unanswered headword is confirmed.
//
//nolint:unparam // the harness is shared by every Idiom test, whichever headword it answers
func (p *studyProvider) answerIdioms(headword string, answer idiomAnswer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idiomAnswers == nil {
		p.idiomAnswers = map[string]idiomAnswer{}
	}
	p.idiomAnswers[headword] = answer
}

// idiomRequests are the idiom-card requests received so far.
func (p *studyProvider) idiomRequests() []enrichment.TranslationRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]enrichment.TranslationRequest(nil), p.idiom...)
}

func (p *studyProvider) answerIdiom(request enrichment.TranslationRequest) (enrichment.TranslationResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.idiom = append(p.idiom, request)
	answer, ok := p.idiomAnswers[request.IdiomHeadword]
	if !ok {
		answer = idiomConfirmed
	}
	switch answer {
	case idiomFailure:
		return enrichment.TranslationResponse{}, errors.New("provider unavailable")
	case idiomLiteralUse, idiomAmbiguous:
		kind := enrichment.ContextualGlossUnresolvedLiteralUse
		if answer == idiomAmbiguous {
			kind = enrichment.ContextualGlossUnresolvedAmbiguous
		}
		return enrichment.TranslationResponse{ContextOnly: true, UnresolvedKind: kind, UnresolvedReason: string(answer),
			SentenceTranslation: "Idiom: " + request.ExampleSentence, SentenceTranslationTargets: request.IdiomMatchedForms}, nil
	case idiomConfirmed, idiomOtherSense:
	}
	response := enrichment.TranslationResponse{
		Translation: request.IdiomHeadword, Gloss: "the idiom " + request.IdiomHeadword,
		SentenceTranslation: "Idiom: " + request.ExampleSentence, SentenceTranslationTargets: request.IdiomMatchedForms,
	}
	if len(request.CandidateSenses) > 0 {
		response.EvidenceIDs = []string{request.CandidateSenses[0].EvidenceID}
	}
	if answer == idiomOtherSense && len(request.CandidateSenses) > 1 {
		response.EvidenceIDs = []string{request.CandidateSenses[1].EvidenceID}
	}
	return response, nil
}

// weakenSentence makes the sentence score lower on quality without changing its
// length: "nicht" becomes the deictic "jetzt".
func weakenSentence(sentence *testutil.SeededSentence) {
	sentence.Text = strings.Replace(sentence.Text, "nicht", "jetzt", 1)
	sentence.Tokens[2].Surface, sentence.Tokens[2].RawLemma, sentence.Tokens[2].CanonicalLemma = "jetzt", "jetzt", "jetzt"
}

// The acceptance tests rely on the weakened sentence scoring below the seeded
// one; this pins that, so a change to the sentence-quality rules cannot make
// them pass vacuously.
func TestWeakenedSentenceScoresBelowTheSeededSentence(t *testing.T) {
	t.Parallel()
	score := func(sentence testutil.SeededSentence) float64 {
		quality := sentencequality.ScoreSentenceQuality("de", "haus", 0, analyzer.Sentence{Text: sentence.Text, Tokens: sentence.Tokens})
		require.True(t, quality.Accepted)
		return quality.GDEXScore + float64(quality.Score)
	}
	seeded := testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"})
	weaker := testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"})
	weakenSentence(&weaker)
	assert.Greater(t, score(seeded), score(weaker))
}
