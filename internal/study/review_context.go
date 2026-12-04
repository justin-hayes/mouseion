package study

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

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
	scans, err := s.store.ListStudyReviewContextScans(ctx, owner, language)
	if err != nil {
		return err
	}
	corpusChangedAt, err := s.store.StudyCorpusChangedAt(ctx, owner, language)
	if err != nil {
		return err
	}
	for _, word := range domain.ReviewContextsNeeded(progress, contexts, scans, corpusChangedAt, s.now()) {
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
	// RecordStudyReviewContextExhausted records that a scan begun at scannedAt
	// found no unassessed candidate for the word (#3289).
	RecordStudyReviewContextExhausted(ctx context.Context, owner, progressID string, scannedAt time.Time) error
	// StudyBookInCorpus reports whether the Book is still an active member of
	// My Books, so a removed Book never supplies a Review context.
	StudyBookInCorpus(ctx context.Context, owner, book string) (bool, error)
	// ListRetiredStudyOccurrences names the occurrences the learner reported as
	// an unsuitable context for the word; none is ever chosen.
	ListRetiredStudyOccurrences(ctx context.Context, owner, progressID string) ([]domain.StudyOccurrenceRef, error)
}

// ReviewContextEnricher asks the provider whether an occurrence uses the
// learned meaning. It is the same agreement check Fluency uses; a
// source-evidence language gets its own pass and agreement variant first.
type ReviewContextEnricher interface {
	EnrichFluencyAgreement(ctx context.Context, candidate enrichment.Candidate, learnedMeaning string) (enrichment.FluencyAgreement, error)
	// EnrichEvidenceAssistedPass is the per-occurrence pass a source-evidence
	// context gets first, exactly as Fluency's does (ADR 0138 §4).
	EnrichEvidenceAssistedPass(ctx context.Context, candidate enrichment.Candidate, passageContext string) (enrichment.EvidenceAssistedMeaning, error)
	// EnrichSourceEvidenceFluencyAgreement is the source-evidence agreement
	// check: its payload adds both sides' cited senses.
	EnrichSourceEvidenceFluencyAgreement(ctx context.Context, candidate enrichment.Candidate, learnedMeaning string, learned, occurrence []string) (enrichment.FluencyAgreement, error)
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
	// Evidence is what a source-evidence language's contexts need besides the
	// provider: its dictionary, its passage translations and the pass payload
	// gate. Without it, or without MaySendAgreement, such a word sends nothing.
	Evidence *SourceEvidence
	// MaySendAgreement reports whether the source-evidence variant of the
	// agreement payload may be sent for a language (ADR 0133, ADR 0138 §4). The
	// pass's own gate is Evidence.MaySend; both must pass before any send.
	MaySendAgreement func(language string) error
	// Idioms makes the ranking prefer an occurrence where the word is not part
	// of an Idiom candidate; nil leaves the ranking unchanged (ADR 0137 §3).
	Idioms *IdiomAvoidance
}

// AddReviewContextWorker registers the worker with its dependencies. evidence
// and maySendAgreement are nil when no source-evidence language can be prepared.
func AddReviewContextWorker(workers *river.Workers, store ReviewContextStore, enricher ReviewContextEnricher, maySend func(language string) error, evidence *SourceEvidence, maySendAgreement func(language string) error, idioms *IdiomAvoidance) {
	river.AddWorker(workers, &ReviewContextWorker{Store: store, Enricher: enricher, MaySend: maySend, Evidence: evidence, MaySendAgreement: maySendAgreement, Idioms: idioms})
}

// Work prepares the word's next Review context: it first copies a still-valid
// agreeing Fluency context without a provider call. Failing that, it ranks the
// word's other occurrences to prefer a different form, asks the provider about
// each in turn whether it uses the learned meaning, and stores the answers until
// one agrees. A disagreeing occurrence is kept too, so it is not asked about
// again and as evidence of the word's other uses. A missing provider sends
// nothing and waits; a provider failure is returned and River retries it.
func (w *ReviewContextWorker) Work(ctx context.Context, job *river.Job[PrepareReviewContextArgs]) error {
	if job == nil || w.Store == nil || w.Enricher == nil || w.MaySend == nil {
		return errors.New("study: review context worker is not configured")
	}
	// The scan is dated by its start: a Corpus change made while it ran is
	// later than the record, so the word is scanned again.
	scannedAt := time.Now()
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
	contexts, err := w.Store.ListStudyReviewContexts(ctx, owner, word.Language, "")
	if err != nil {
		return err
	}
	assessed, ready := reviewContextState(contexts, word.ID)
	if ready {
		// One context ahead is enough.
		return nil
	}
	seeded, err := w.takeSeed(ctx, owner, word, assessed)
	if err != nil {
		return err
	}
	if seeded {
		// A seed is an agreeing context and one ahead is enough. It is taken
		// before any provider gate or Corpus scan.
		return nil
	}
	ranked, complete, err := w.rankedCandidates(ctx, owner, word, assessed)
	if err != nil {
		return err
	}
	// A read the page cap stopped may have left occurrences unread, so it is
	// not exhausted. That nothing is left to ask does not depend on a provider
	// assessment, so it is recorded either way.
	if len(ranked) == 0 && complete {
		return w.Store.RecordStudyReviewContextExhausted(ctx, owner, word.ID, scannedAt)
	}
	evidence, proceed, err := w.wordGate(ctx, word)
	if err != nil {
		return err
	}
	if !proceed {
		return nil
	}
	return w.askAbout(ctx, owner, word, ranked, evidence)
}

// wordGate decides whether a word's contexts can be asked about now: a modern
// language needs its agreement assessment recorded, a source-evidence language
// its dictionary and both payload gates. It returns the evidence a
// source-evidence language's pass needs; proceed is false when nothing is sent,
// and the error is a snooze when the job waits.
func (w *ReviewContextWorker) wordGate(ctx context.Context, word domain.StudyProgress) (evidence *fluencyEvidence, proceed bool, err error) {
	policy := cardpolicy.For(word.Language)
	if policy.SourceEvidence {
		var ready, wait bool
		if evidence, ready, wait = sourceEvidence(ctx, w.Evidence, w.MaySendAgreement, word, policy); !ready {
			if wait {
				// A missing dictionary, or one without the source, waits like a
				// missing provider; it is never an answer.
				return nil, false, river.JobSnooze(notConfiguredDelay)
			}
			// Nothing is sent: a gate is not recorded, or the Learned meaning
			// cites nothing to compare.
			return nil, false, nil
		}
		return evidence, true, nil
	}
	if err := w.MaySend(word.Language); err != nil {
		// Nothing is sent. The job ends instead of waiting: opening Today
		// enqueues it again once the assessment is recorded.
		return nil, false, nil //nolint:nilerr // an unrecorded assessment is not a failure: nothing is sent
	}
	return nil, true, nil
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
		if item.Agreement == domain.FluencyAgrees && !item.Used && !item.Stale {
			ready = true
		}
	}
	return assessed, ready
}

// takeSeed copies the word's next eligible Fluency context, if it has one, and
// reports whether it stored one.
func (w *ReviewContextWorker) takeSeed(ctx context.Context, owner string, word domain.StudyProgress, assessed map[occurrenceKey]bool) (bool, error) {
	seeds, err := w.seedCandidates(ctx, owner, word, assessed)
	if err != nil {
		return false, err
	}
	return w.seed(ctx, owner, word, seeds)
}

// seedCandidates returns the word's still-valid agreeing Fluency contexts whose
// occurrence has not been assessed. The store's visible read already leaves out
// a retired occurrence, a sentence an Analysis update changed and an agreement
// judged against a meaning a refresh replaced. It does not know about a
// corrected re-introduction, so the meaning is checked here too (ADR 0157 §8
// and §10). The store's unique indexes keep a source from seeding twice.
func (w *ReviewContextWorker) seedCandidates(ctx context.Context, owner string, word domain.StudyProgress, assessed map[occurrenceKey]bool) ([]domain.FluencyContext, error) {
	existing, err := w.Store.ListStudyFluencyContexts(ctx, owner, word.Language)
	if err != nil {
		return nil, err
	}
	var seeds []domain.FluencyContext
	for _, item := range existing {
		if item.ProgressID != word.ID || item.Agreement != domain.FluencyAgrees {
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

// seed copies the first eligible Fluency context that stores, and reports
// whether one did. Seeding sends nothing to a provider and applies in every
// study language; a source-evidence context keeps its cited senses.
func (w *ReviewContextWorker) seed(ctx context.Context, owner string, word domain.StudyProgress, seeds []domain.FluencyContext) (bool, error) {
	if len(seeds) == 0 {
		return false, nil
	}
	introduced := w.introducedForm(ctx, owner, word)
	for _, item := range seeds {
		stored, err := w.recordSeed(ctx, owner, word, item, domain.ReviewContextRankingStep(introduced, item.Form))
		if err != nil {
			return false, err
		}
		if stored {
			return true, nil
		}
	}
	return false, nil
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
func (w *ReviewContextWorker) recordSeed(ctx context.Context, owner string, word domain.StudyProgress, seed domain.FluencyContext, step int) (bool, error) {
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
		RankingStep:                step,
		SeededFromFluencyContextID: seed.ID,
		Cited:                      seed.Cited,
	}
	err = w.Store.RecordStudyReviewContext(ctx, owner, record)
	if errors.Is(err, domain.ErrReviewContextNotStored) {
		return false, nil
	}
	return err == nil, err
}

// askAbout asks the provider about each ranked occurrence in turn until one
// agrees or maxReviewContextAsks questions are spent, storing each answer.
func (w *ReviewContextWorker) askAbout(ctx context.Context, owner string, word domain.StudyProgress, ranked []sentenceChoice, evidence *fluencyEvidence) error {
	for asked, choice := range ranked {
		if asked >= maxReviewContextAsks {
			break
		}
		answer, err := w.assess(ctx, word, choice, evidence)
		if errors.Is(err, enrichment.ErrExternalNotConfigured) {
			return river.JobSnooze(notConfiguredDelay)
		}
		if err != nil {
			return err
		}
		stored, err := w.record(ctx, owner, word, choice, answer)
		if err != nil {
			return err
		}
		if stored && answer.Agrees() {
			return nil
		}
	}
	return nil
}

// assess asks the provider about one occurrence: a modern language's agreement
// check, or a source-evidence language's pass and then, when the pass cites a
// sense, its agreement variant. Both calls are one ask.
func (w *ReviewContextWorker) assess(ctx context.Context, word domain.StudyProgress, choice sentenceChoice, evidence *fluencyEvidence) (fluencyAnswer, error) {
	candidate := enrichment.Candidate{
		Language: word.Language, CanonicalLemma: word.CanonicalLemma, UPOS: word.UPOS,
		TargetWord: choice.target, ExampleSentence: choice.sentence,
	}
	if evidence == nil {
		agreement, err := w.Enricher.EnrichFluencyAgreement(ctx, candidate, word.LearnedMeaning)
		return fluencyAnswer{FluencyAgreement: agreement}, err
	}
	return assessSourceEvidence(ctx, w.Enricher, word, choice, candidate, evidence)
}

// record stores one assessed occurrence and reports whether it was stored: an
// occurrence already assessed stores nothing.
func (w *ReviewContextWorker) record(ctx context.Context, owner string, word domain.StudyProgress, choice sentenceChoice, answer fluencyAnswer) (bool, error) {
	reason, ok := domain.ParseFluencyReason(answer.Reason)
	if !ok {
		return false, fmt.Errorf("record review context: unknown reason %q", answer.Reason)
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
		RankingStep: domain.ReviewContextRankingStep(w.introducedForm(ctx, owner, word), choice.form),
		Gloss:       answer.Gloss, SentenceTranslation: answer.SentenceTranslation,
		SentenceTranslationTargets: answer.SentenceTranslationTargets,
		Cited:                      answer.Cited,
	}
	err = w.Store.RecordStudyReviewContext(ctx, owner, record)
	if errors.Is(err, domain.ErrReviewContextNotStored) {
		return false, nil
	}
	return err == nil, err
}

// rankedCandidates reads the word's other occurrences across the library, keeps
// those the sentence-quality gate accepts and that were not assessed, and orders
// them by the same steps as Fluency's form ranking: a different form first, then
// another sentence of a form already chosen.
func (w *ReviewContextWorker) rankedCandidates(ctx context.Context, owner string, word domain.StudyProgress, assessed map[occurrenceKey]bool) ([]sentenceChoice, bool, error) {
	material, err := w.Store.GetStudyMaterial(ctx, owner, word.MaterialID)
	if err != nil {
		return nil, false, err
	}
	introduced := w.introducedForm(ctx, owner, word)
	retired, err := w.Store.ListRetiredStudyOccurrences(ctx, owner, word.ID)
	if err != nil {
		return nil, false, err
	}
	choices, complete, err := w.otherOccurrences(ctx, owner, word, material, assessed, retired, w.Idioms.reader(word.Language))
	if err != nil {
		return nil, false, err
	}
	return rankSentenceChoices(introduced, choices), complete, nil
}

// otherOccurrences reads the word's concordance page by page and keeps the
// occurrences the sentence-quality gate accepts, leaving out the occurrences
// already assessed and the word's own introducing sentence, wherever else the
// library repeats that text.
func (w *ReviewContextWorker) otherOccurrences(ctx context.Context, owner string, word domain.StudyProgress, material domain.StudyMaterial, assessed map[occurrenceKey]bool, retired []domain.StudyOccurrenceRef, reader *idiomReader) (kept []sentenceChoice, complete bool, err error) {
	introducing := strings.TrimSpace(material.Sentence)
	for page := 1; page <= maxReviewContextPages; page++ {
		result, err := w.Store.ListVocabularyConcordance(ctx, owner, word.Language, domain.ConcordanceLookup{
			Language: word.Language, Term: word.CanonicalLemma, Match: domain.ConcordanceMatchLemma,
			UPOS: word.UPOS, Priority: domain.ConcordancePriorityNone, Page: page,
		})
		if err != nil {
			return nil, false, err
		}
		choices, _, err := scoreOccurrences(ctx, w.Store, owner, word.StudyItem, result.Occurrences, retired, reader, unreadParts{})
		if err != nil {
			return nil, false, err
		}
		for _, choice := range choices {
			occurrence := choice.occurrence
			if !assessed[occurrenceKey{occurrence.AnalysisRunID, occurrence.SentenceOrdinal, occurrence.TokenOrdinal}] && choice.sentence != introducing {
				kept = append(kept, choice)
			}
		}
		if !result.HasNext {
			return kept, true, nil
		}
	}
	// The page cap stopped the read: occurrences may remain beyond it.
	return kept, false, nil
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
