package study

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

const (
	// maxReviewContextPages bounds how much of a word's concordance one job
	// reads, as Fluency's page cap does.
	maxReviewContextPages = 10
	// maxReviewContextAsks bounds the provider calls one job makes for a word:
	// the ranked candidates it asks about before it stops with what agreed.
	maxReviewContextAsks = 12
)

// reviewContextUniqueStates are the River states in which a word's Review
// context preparation job blocks another from being enqueued: every live state,
// plus completed, so a word whose job just finished is not scanned again when
// Today is reopened. It mirrors Fluency's states.
var reviewContextUniqueStates = []rivertype.JobState{
	rivertype.JobStateAvailable,
	rivertype.JobStatePending,
	rivertype.JobStateRunning,
	rivertype.JobStateRetryable,
	rivertype.JobStateScheduled,
	rivertype.JobStateCompleted,
}

// PrepareReviewContextArgs identifies one Mature word whose Review context is to
// be prepared. It carries no source text, sentence or Gloss.
type PrepareReviewContextArgs struct {
	OwnerID    string `json:"owner_id"`
	ProgressID string `json:"progress_id" river:"unique"`
}

// Kind names the job for River.
func (PrepareReviewContextArgs) Kind() string { return "study_prepare_review_context" }

// EnqueueReviewContextPreparation asks for one Review context ahead for every
// Mature, non-held word whose next review is due by the end of the next Study
// day and that has no ready unused context (ADR 0157 §7). It is safe to call
// whenever Today is opened: a word with a live job is not enqueued again.
func (s *Service) EnqueueReviewContextPreparation(ctx context.Context, owner, language string) error {
	if !s.reviewContexts {
		return nil
	}
	progress, err := s.store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	contexts, err := s.store.ListStudyReviewContexts(ctx, owner, language, "")
	if err != nil {
		return err
	}
	for _, word := range domain.ReviewContextsNeeded(progress, contexts, s.now()) {
		if err := s.enqueueReviewContextWord(ctx, owner, word.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) enqueueReviewContextWord(ctx context.Context, owner, progressID string) (err error) {
	tx, err := s.store.Pool().Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if _, err := s.client.InsertTx(ctx, tx, PrepareReviewContextArgs{OwnerID: owner, ProgressID: progressID}, &river.InsertOpts{
		Queue: Queue, MaxAttempts: maxPreparationAttempts,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: reviewContextUniqueStates},
	}); err != nil {
		return fmt.Errorf("enqueue study review context preparation: %w", err)
	}
	return tx.Commit(ctx)
}

// ReviewContextStore is what the Review-context worker needs from the store.
type ReviewContextStore interface {
	GetStudyProgress(ctx context.Context, owner, id string) (domain.StudyProgress, error)
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListVocabularyConcordance(ctx context.Context, owner, language string, lookup domain.ConcordanceLookup) (domain.ConcordanceResult, error)
	sentenceReader
	ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error)
	// ListStudyFluencyContexts returns the still-valid Fluency contexts of the
	// language. An agreeing one may seed a Review context without a provider
	// call (ADR 0157 §8).
	ListStudyFluencyContexts(ctx context.Context, owner, language string) ([]domain.FluencyContext, error)
	RecordStudyReviewContext(ctx context.Context, owner string, record domain.ReviewContextRecord) error
	// StudyBookInCorpus reports whether the Book is still an active member of
	// My Books, so a removed Book never supplies a Review context.
	StudyBookInCorpus(ctx context.Context, owner, book string) (bool, error)
	// ListRetiredStudyOccurrences names the occurrences the learner reported as
	// an unsuitable context for the word; none is ever chosen.
	ListRetiredStudyOccurrences(ctx context.Context, owner, progressID string) ([]domain.StudyOccurrenceRef, error)
}

// ReviewContextEnricher asks the provider whether an occurrence uses the
// learned meaning. It is the same agreement check Fluency uses; source-evidence
// languages use their own pass in a later ticket.
type ReviewContextEnricher interface {
	EnrichFluencyAgreement(ctx context.Context, candidate enrichment.Candidate, learnedMeaning string) (enrichment.FluencyAgreement, error)
}

// ReviewContextWorker prepares one Mature word's next Review context per River
// invocation. Its dependencies are optional so worker registration tests can
// validate the job type without a database or provider.
type ReviewContextWorker struct {
	river.WorkerDefaults[PrepareReviewContextArgs]
	Store    ReviewContextStore
	Enricher ReviewContextEnricher
	// MaySend reports whether the agreement payload may be sent for a language:
	// its provider payload assessment is recorded and matches (ADR 0133). While
	// it fails, nothing is transmitted.
	MaySend func(language string) error
	// Idioms makes the ranking prefer an occurrence where the word is not part
	// of an Idiom candidate; nil leaves the ranking unchanged (ADR 0137 §3).
	Idioms *IdiomAvoidance
}

// AddReviewContextWorker registers the worker with its dependencies.
func AddReviewContextWorker(workers *river.Workers, store ReviewContextStore, enricher ReviewContextEnricher, maySend func(language string) error, idioms *IdiomAvoidance) {
	river.AddWorker(workers, &ReviewContextWorker{Store: store, Enricher: enricher, MaySend: maySend, Idioms: idioms})
}

// Work prepares the word's next Review context: it ranks the word's other
// occurrences to prefer a different form and copies a still-valid agreeing
// Fluency context ranked ahead of them without a provider call. It asks the
// provider about each remaining occurrence in turn whether it uses the learned
// meaning, and stores the answers until one agrees. A disagreeing occurrence is
// kept too, so it is not asked about again and as evidence of the word's other
// uses. A missing provider sends nothing and waits; a provider failure is
// returned and River retries it.
func (w *ReviewContextWorker) Work(ctx context.Context, job *river.Job[PrepareReviewContextArgs]) error {
	if job == nil || w.Store == nil || w.Enricher == nil || w.MaySend == nil {
		return errors.New("study: review context worker is not configured")
	}
	owner := job.Args.OwnerID
	word, err := w.Store.GetStudyProgress(ctx, owner, job.Args.ProgressID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if word.Held || !domain.StudyReviewRotates(word) {
		// A held word gets no Review context; a learning, relearning or Idiom
		// review keeps its introducing sentence.
		return nil
	}
	if cardpolicy.For(word.Language).SourceEvidence {
		// A source-evidence language's contexts are prepared in a later ticket,
		// whose Evidence-assisted pass records the cited senses.
		return nil
	}
	contexts, err := w.Store.ListStudyReviewContexts(ctx, owner, word.Language, "")
	if err != nil {
		return err
	}
	assessed, ready := reviewContextState(contexts, word.ID)
	if ready {
		// One context ahead is enough.
		return nil
	}
	seeds, err := w.seedCandidates(ctx, owner, word, contexts, assessed)
	if err != nil {
		return err
	}
	gateErr := w.MaySend(word.Language)
	if len(seeds) == 0 && gateErr != nil {
		// Nothing is sent and no Fluency context can be copied. The job ends
		// instead of waiting: opening Today enqueues it again once the
		// assessment is recorded.
		return nil //nolint:nilerr // an unrecorded assessment is not a failure: nothing is sent
	}
	ranked, err := w.rankedCandidates(ctx, owner, word, assessed, seeds)
	if err != nil {
		return err
	}
	return w.prepare(ctx, owner, word, ranked, gateErr)
}

// reviewContextCandidate is one occurrence the prepared context may come from:
// a Corpus occurrence still to ask about, or a still-valid agreeing Fluency
// context copied without a provider call (ADR 0157 §8).
type reviewContextCandidate struct {
	choice sentenceChoice
	// seed is set when the candidate is an agreeing Fluency context. Its
	// occurrence and assessment come from that context, not from choice.
	seed *domain.FluencyContext
	// step is the preparation step that chose the candidate (1-4).
	step int
}

// reviewContextState returns the occurrences already assessed for a word and
// whether it has a ready unused agreeing context.
func reviewContextState(contexts []domain.ReviewContext, progressID string) (map[occurrenceKey]bool, bool) {
	assessed := map[occurrenceKey]bool{}
	ready := false
	for _, item := range contexts {
		if item.ProgressID != progressID {
			continue
		}
		assessed[occurrenceKey{item.AnalysisRunID, item.SentenceOrdinal, item.TokenOrdinal}] = true
		if item.Agreement == domain.FluencyAgrees && !item.Used {
			ready = true
		}
	}
	return assessed, ready
}

// prepare takes the ranked candidates in turn: an agreeing Fluency context
// ranked first is copied without a provider call, and a Corpus occurrence is
// asked about until one agrees or maxReviewContextAsks questions are spent.
// When the provider may not be sent anything, only seeds ranked ahead of every
// unassessed occurrence are copied.
func (w *ReviewContextWorker) prepare(ctx context.Context, owner string, word domain.StudyProgress, ranked []reviewContextCandidate, gateErr error) error {
	asked := 0
	for _, candidate := range ranked {
		if candidate.seed == nil {
			if gateErr != nil {
				return nil //nolint:nilerr // nothing may be sent, and no further seed outranks this occurrence
			}
			if asked >= maxReviewContextAsks {
				break
			}
			asked++
		}
		done, err := w.prepareOne(ctx, owner, word, candidate)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	return nil
}

// prepareOne copies a seed or asks the provider about one occurrence, and
// reports whether an agreeing context was stored: one ahead is then enough.
func (w *ReviewContextWorker) prepareOne(ctx context.Context, owner string, word domain.StudyProgress, candidate reviewContextCandidate) (bool, error) {
	if candidate.seed != nil {
		return w.recordSeed(ctx, owner, word, candidate)
	}
	return w.askAbout(ctx, owner, word, candidate)
}

// askAbout asks the provider about one corpus occurrence and reports whether
// its answer agreed and was stored.
func (w *ReviewContextWorker) askAbout(ctx context.Context, owner string, word domain.StudyProgress, candidate reviewContextCandidate) (bool, error) {
	agreement, err := w.Enricher.EnrichFluencyAgreement(ctx, enrichment.Candidate{
		Language: word.Language, CanonicalLemma: word.CanonicalLemma, UPOS: word.UPOS,
		TargetWord: candidate.choice.target, ExampleSentence: candidate.choice.sentence,
	}, word.LearnedMeaning)
	if errors.Is(err, enrichment.ErrExternalNotConfigured) {
		return false, river.JobSnooze(notConfiguredDelay)
	}
	if err != nil {
		return false, err
	}
	stored, err := w.record(ctx, owner, word, candidate.choice, candidate.step, agreement)
	return stored && agreement.Agrees(), err
}

// seedCandidates returns the word's still-valid agreeing Fluency contexts that
// have not seeded a Review context yet and whose occurrence has not been
// assessed. The store's visible read already leaves out a retired occurrence, a
// sentence an Analysis update changed and an agreement judged against a meaning
// a refresh replaced. It does not know about a corrected re-introduction, so the
// meaning is checked here too (ADR 0157 §8 and §10).
func (w *ReviewContextWorker) seedCandidates(ctx context.Context, owner string, word domain.StudyProgress, contexts []domain.ReviewContext, assessed map[occurrenceKey]bool) ([]domain.FluencyContext, error) {
	existing, err := w.Store.ListStudyFluencyContexts(ctx, owner, word.Language)
	if err != nil {
		return nil, err
	}
	seeded := map[string]bool{}
	for _, item := range contexts {
		if item.ProgressID == word.ID && item.SeededFromFluencyContextID != "" {
			seeded[item.SeededFromFluencyContextID] = true
		}
	}
	var seeds []domain.FluencyContext
	for _, item := range existing {
		if item.ProgressID != word.ID || item.Agreement != domain.FluencyAgrees || seeded[item.ID] {
			continue
		}
		if !seedMeaningCurrent(word, item) {
			continue
		}
		if assessed[occurrenceKey{item.AnalysisRunID, item.SentenceOrdinal, item.TokenOrdinal}] {
			continue
		}
		seeds = append(seeds, item)
	}
	return seeds, nil
}

// seedMeaningCurrent reports whether a Fluency context was judged against the
// word's Learned meaning now in force. A meaning refresh and a corrected
// re-introduction each replace it; a context created after both survives.
func seedMeaningCurrent(word domain.StudyProgress, seed domain.FluencyContext) bool {
	changedAt := word.MeaningRefreshedAt
	if word.CorrectedAt.After(changedAt) {
		changedAt = word.CorrectedAt
	}
	return changedAt.IsZero() || !seed.CreatedAt.Before(changedAt)
}

// recordSeed copies one still-valid agreeing Fluency context as the word's
// Review context, recording where it came from. It stores nothing when the
// source Book has left My Books or the occurrence was already assessed.
func (w *ReviewContextWorker) recordSeed(ctx context.Context, owner string, word domain.StudyProgress, candidate reviewContextCandidate) (bool, error) {
	seed := candidate.seed
	inCorpus, err := w.Store.StudyBookInCorpus(ctx, owner, seed.BookID)
	if err != nil || !inCorpus {
		return false, err
	}
	record := domain.ReviewContextRecord{
		ProgressID: word.ID,
		Agreement:  seed.Agreement, Reason: seed.Reason,
		BookID: seed.BookID, AnalysisRunID: seed.AnalysisRunID, CorpusID: seed.CorpusID,
		SentenceOrdinal: seed.SentenceOrdinal, TokenOrdinal: seed.TokenOrdinal,
		Sentence: seed.Sentence, TargetWord: seed.TargetWord,
		Gloss: seed.Gloss, SentenceTranslation: seed.SentenceTranslation,
		SentenceTranslationTargets: seed.SentenceTranslationTargets,
		Form:                       seed.Form,
		RankingStep:                candidate.step,
		SeededFromFluencyContextID: seed.ID,
		Cited:                      seed.Cited,
	}
	err = w.Store.RecordStudyReviewContext(ctx, owner, record)
	if errors.Is(err, domain.ErrReviewContextNotStored) {
		return false, nil
	}
	return err == nil, err
}

// record stores one assessed occurrence and reports whether it was stored: an
// occurrence already assessed stores nothing.
func (w *ReviewContextWorker) record(ctx context.Context, owner string, word domain.StudyProgress, choice sentenceChoice, step int, agreement enrichment.FluencyAgreement) (bool, error) {
	reason, ok := domain.ParseFluencyReason(agreement.Reason)
	if !ok {
		return false, fmt.Errorf("record review context: unknown reason %q", agreement.Reason)
	}
	occurrence := choice.occurrence
	inCorpus, err := w.Store.StudyBookInCorpus(ctx, owner, occurrence.BookID)
	if err != nil || !inCorpus {
		return false, err
	}
	record := domain.ReviewContextRecord{
		ProgressID: word.ID, Agreement: reason.Agreement(), Reason: reason,
		BookID: occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
		Sentence: choice.sentence, TargetWord: choice.target, Form: choice.form,
		RankingStep: step,
		Gloss:       agreement.Gloss, SentenceTranslation: agreement.SentenceTranslation,
		SentenceTranslationTargets: agreement.SentenceTranslationTargets,
	}
	err = w.Store.RecordStudyReviewContext(ctx, owner, record)
	if errors.Is(err, domain.ErrReviewContextNotStored) {
		return false, nil
	}
	return err == nil, err
}

// rankedCandidates reads the word's other occurrences across the library, keeps
// those the sentence-quality gate accepts and that were not assessed, adds the
// still-valid agreeing Fluency contexts eligible to seed, and orders them by the
// same steps as Fluency's form ranking: a different form first, then another
// sentence of a form already chosen.
func (w *ReviewContextWorker) rankedCandidates(ctx context.Context, owner string, word domain.StudyProgress, assessed map[occurrenceKey]bool, seeds []domain.FluencyContext) ([]reviewContextCandidate, error) {
	material, err := w.Store.GetStudyMaterial(ctx, owner, word.MaterialID)
	if err != nil {
		return nil, err
	}
	introduced := w.introducedForm(ctx, owner, word)
	retired, err := w.Store.ListRetiredStudyOccurrences(ctx, owner, word.ID)
	if err != nil {
		return nil, err
	}
	choices, err := w.otherOccurrences(ctx, owner, word, material, assessed, retired, w.Idioms.reader(word.Language))
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]reviewContextCandidate, len(choices)+len(seeds))
	for _, choice := range choices {
		occurrence := choice.occurrence
		key := fmt.Sprintf("%s/%d/%d", occurrence.AnalysisRunID, occurrence.SentenceOrdinal, occurrence.TokenOrdinal)
		byKey[key] = reviewContextCandidate{
			choice: choice, step: domain.ReviewContextRankingStep(introduced, choice.form),
		}
	}
	for i := range seeds {
		seed := seeds[i]
		key := fmt.Sprintf("%s/%d/%d", seed.AnalysisRunID, seed.SentenceOrdinal, seed.TokenOrdinal)
		candidate := reviewContextCandidate{
			choice: sentenceChoice{sentence: seed.Sentence, target: seed.TargetWord, form: seed.Form},
			seed:   &seed, step: domain.ReviewContextRankingStep(introduced, seed.Form),
		}
		if existing, ok := byKey[key]; ok {
			// The same occurrence is already a Corpus candidate. Copying it is
			// free, so the seed replaces it and keeps its tie-break data.
			candidate.choice.inIdiom = existing.choice.inIdiom
			candidate.choice.quality = existing.choice.quality
		}
		byKey[key] = candidate
	}
	candidates := make([]domain.FluencyCandidate, 0, len(byKey))
	for key, candidate := range byKey {
		candidates = append(candidates, domain.FluencyCandidate{
			Key: key, Form: candidate.choice.form, InIdiom: candidate.choice.inIdiom,
			Quality: candidate.choice.quality.GDEXScore + float64(candidate.choice.quality.Score),
		})
	}
	ranked := domain.RankFluencyCandidates(introduced, candidates)
	ordered := make([]reviewContextCandidate, 0, len(ranked))
	for _, candidate := range ranked {
		ordered = append(ordered, byKey[candidate.Key])
	}
	return ordered, nil
}

// otherOccurrences reads the word's concordance page by page and keeps the
// occurrences the sentence-quality gate accepts, leaving out the occurrences
// already assessed and the word's own introducing sentence, wherever else the
// library repeats that text.
func (w *ReviewContextWorker) otherOccurrences(ctx context.Context, owner string, word domain.StudyProgress, material domain.StudyMaterial, assessed map[occurrenceKey]bool, retired []domain.StudyOccurrenceRef, reader *idiomReader) ([]sentenceChoice, error) {
	introducing := strings.TrimSpace(material.Sentence)
	var kept []sentenceChoice
	for page := 1; page <= maxReviewContextPages; page++ {
		result, err := w.Store.ListVocabularyConcordance(ctx, owner, word.Language, domain.ConcordanceLookup{
			Language: word.Language, Term: word.CanonicalLemma, Match: domain.ConcordanceMatchLemma,
			UPOS: word.UPOS, Priority: domain.ConcordancePriorityNone, Page: page,
		})
		if err != nil {
			return nil, err
		}
		choices, _, err := scoreOccurrences(ctx, w.Store, owner, word.StudyItem, result.Occurrences, retired, reader, unreadParts{})
		if err != nil {
			return nil, err
		}
		for _, choice := range choices {
			occurrence := choice.occurrence
			if !assessed[occurrenceKey{occurrence.AnalysisRunID, occurrence.SentenceOrdinal, occurrence.TokenOrdinal}] && choice.sentence != introducing {
				kept = append(kept, choice)
			}
		}
		if !result.HasNext {
			return kept, nil
		}
	}
	return kept, nil
}

// introducedForm is the form the word took in its introducing sentence. It is
// empty when the sentence can no longer be read, which only weakens the form
// preference.
func (w *ReviewContextWorker) introducedForm(ctx context.Context, owner string, word domain.StudyProgress) domain.FluencyForm {
	form := domain.FluencyForm{}
	material, err := w.Store.GetStudyMaterial(ctx, owner, word.MaterialID)
	if err != nil {
		return form
	}
	form.Surface = material.TargetWord
	sentences, err := w.Store.ListCorpusSentences(ctx, owner, material.CorpusID, []int64{material.SentenceOrdinal})
	if err != nil {
		return form
	}
	if sentence, ok := sentences[material.SentenceOrdinal]; ok {
		form = fluencyFormOf(sentence.Tokens, material.TokenOrdinal)
		if form.Surface == "" {
			form.Surface = material.TargetWord
		}
	}
	return form
}
