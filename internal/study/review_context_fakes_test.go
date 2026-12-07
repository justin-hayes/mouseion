package study

import (
	"context"
	"errors"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river/rivertype"
)

// studyFakeStore is the Study store surface the Review-context tests need.
type studyFakeStore struct {
	fakeStore
	progress domain.StudyProgress
	// removed names the Books that have left My Books.
	removed map[string]bool
	// onePage serves every occurrence on the first concordance page.
	onePage bool
}

func (s *studyFakeStore) ListVocabularyConcordance(ctx context.Context, owner, language string, lookup domain.ConcordanceLookup) (domain.ConcordanceResult, error) {
	if !s.onePage {
		return s.fakeStore.ListVocabularyConcordance(ctx, owner, language, lookup)
	}
	if lookup.Page > 1 {
		return domain.ConcordanceResult{}, nil
	}
	return domain.ConcordanceResult{Occurrences: s.occurrences}, nil
}

func (s *studyFakeStore) StudyBookInCorpus(_ context.Context, _, book string) (bool, error) {
	return !s.removed[book], nil
}

func (s *studyFakeStore) GetStudyProgress(context.Context, string, string) (domain.StudyProgress, error) {
	return s.progress, nil
}

// addOccurrence adds another occurrence of the word at sentence ordinal n: a
// sentence that passes the sentence-quality gate, whose target token is the
// surface with the given morphology. Each surface makes a distinct sentence. It
// returns the sentence text.
func (s *studyFakeStore) addOccurrence(ordinal int64, surface string, morphology map[string]string) string {
	sentence := testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: surface, UPOS: "NOUN"})
	target := len(sentence.Tokens) - 1
	sentence.Tokens[target].Morphology = morphology
	item := occurrence(otherBook, sentence.Text, ordinal)
	item.Surface, item.TokenOrdinal = surface, int64(target)
	s.occurrences = append(s.occurrences, item)
	s.tokens[ordinal] = sentence.Tokens
	return sentence.Text
}

// studyFakeEnricher answers the agreement and evidence-assisted passes a
// Review-context preparation sends.
type studyFakeEnricher struct {
	disagree map[string]bool
	err      error
	requests []enrichment.Candidate
	meanings []string
	// passFor answers the evidence-assisted pass by target word; a word with no
	// answer cites the first sense. passes are the pass requests, and variant
	// the agreement variant requests, sent.
	passFor map[string]enrichment.EvidenceAssistedMeaning
	passes  []enrichment.Candidate
	variant []variantRequest
}

// variantRequest is what the source-evidence agreement variant was sent.
type variantRequest struct {
	candidate         enrichment.Candidate
	learned, occurred []string
}

func (e *studyFakeEnricher) EnrichEvidenceAssistedPass(_ context.Context, candidate enrichment.Candidate, _ string) (enrichment.EvidenceAssistedMeaning, error) {
	e.passes = append(e.passes, candidate)
	if e.err != nil {
		return enrichment.EvidenceAssistedMeaning{}, e.err
	}
	if answer, ok := e.passFor[candidate.TargetWord]; ok {
		return answer, nil
	}
	return enrichment.EvidenceAssistedMeaning{Gloss: "a word", SentenceTranslation: "A translation.", SentenceTranslationTargets: []string{"word"}, CitedSenseIDs: []string{enrichment.EntryEvidenceID("n100", "n100.1")}}, nil
}

func (e *studyFakeEnricher) EnrichSourceEvidenceLearnedMeaningAgreement(ctx context.Context, candidate enrichment.Candidate, learnedMeaning string, learned, occurred []string) (enrichment.LearnedMeaningAgreement, error) {
	e.variant = append(e.variant, variantRequest{candidate, learned, occurred})
	return e.EnrichLearnedMeaningAgreement(ctx, candidate, learnedMeaning)
}

func (e *studyFakeEnricher) EnrichLearnedMeaningAgreement(_ context.Context, candidate enrichment.Candidate, learnedMeaning string) (enrichment.LearnedMeaningAgreement, error) {
	e.requests = append(e.requests, candidate)
	e.meanings = append(e.meanings, learnedMeaning)
	if e.err != nil {
		return enrichment.LearnedMeaningAgreement{}, e.err
	}
	if e.disagree[candidate.TargetWord] {
		return enrichment.LearnedMeaningAgreement{Reason: enrichment.LearnedMeaningReasonIdiomatic, Gloss: "to be fine", SentenceTranslation: "It is fine.", SentenceTranslationTargets: []string{"fine"}}, nil
	}
	return enrichment.LearnedMeaningAgreement{Reason: enrichment.LearnedMeaningReasonSameMeaning, Gloss: "a building", SentenceTranslation: "A translation.", SentenceTranslationTargets: []string{"house"}}, nil
}

func nounNominativeMorphology() map[string]string {
	return map[string]string{"Number": "Sing", "Case": "Nom"}
}

func isSnooze(err error) bool {
	var snooze *rivertype.JobSnoozeError
	return errors.As(err, &snooze)
}
