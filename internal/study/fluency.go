package study

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

const (
	// maxFluencyPages bounds how much of a word's concordance one job reads.
	maxFluencyPages = 10
	// maxFluencyAsks bounds the provider calls one job makes for a word: the
	// ranked candidates it asks about before it stops with what agreed.
	maxFluencyAsks = 12
)

// fluencyUniqueStates are the River states in which a word's preparation job
// blocks another from being enqueued: every live state, so a word never has two
// jobs at once, plus completed, so a word whose job just finished is not
// scanned again when Today is reopened. River deletes completed jobs after its
// retention period (24 hours by default), which is how long a finished word is
// left alone.
//
// River's ByPeriod cannot replace this. It buckets by the clock-aligned period
// and only compares jobs inside the current bucket, so a job still waiting from
// 10:57 does not stop another at 11:00, and the queue doubles every hour Today
// is opened. A word that finished with too few agreeing contexts therefore waits
// out the retention period instead of up to an hour.
var fluencyUniqueStates = []rivertype.JobState{
	rivertype.JobStateAvailable,
	rivertype.JobStatePending,
	rivertype.JobStateRunning,
	rivertype.JobStateRetryable,
	rivertype.JobStateScheduled,
	rivertype.JobStateCompleted,
}

// PrepareFluencyArgs identifies one mature word whose Fluency contexts are to
// be prepared. It carries no source text, sentence or Gloss.
type PrepareFluencyArgs struct {
	OwnerID    string `json:"owner_id"`
	ProgressID string `json:"progress_id" river:"unique"`
}

// Kind names the job for River.
func (PrepareFluencyArgs) Kind() string { return "study_prepare_fluency" }

// EnqueueFluencyPreparation asks for Fluency contexts for every mature word
// that has fewer than domain.FluencyContextsPerWord agreeing ones. It is safe to
// call whenever Today is opened: a word with a job that is still waiting, running
// or retrying, or one that finished within River's completed-job retention, is
// not enqueued again, and an occurrence the job has assessed is never asked about again.
// A word whose last scan found its Corpus exhausted is skipped until the language's
// Corpus changes or the word lapses (#2817).
func (s *Service) EnqueueFluencyPreparation(ctx context.Context, owner, language string) error {
	progress, err := s.store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	contexts, err := s.store.ListStudyFluencyContexts(ctx, owner, language)
	if err != nil {
		return err
	}
	scans, err := s.store.ListStudyFluencyScans(ctx, owner, language)
	if err != nil {
		return err
	}
	corpusChangedAt, err := s.store.StudyCorpusChangedAt(ctx, owner, language)
	if err != nil {
		return err
	}
	for _, word := range domain.FluencyContextsNeeded(progress, contexts, scans, corpusChangedAt) {
		if err := s.enqueueFluencyWord(ctx, owner, word.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) enqueueFluencyWord(ctx context.Context, owner, progressID string) (err error) {
	tx, err := s.store.Pool().Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if _, err := s.client.InsertTx(ctx, tx, PrepareFluencyArgs{OwnerID: owner, ProgressID: progressID}, &river.InsertOpts{
		Queue: Queue, MaxAttempts: maxPreparationAttempts,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: fluencyUniqueStates},
	}); err != nil {
		return fmt.Errorf("enqueue study fluency preparation: %w", err)
	}
	return tx.Commit(ctx)
}

// FluencyStore is what the Fluency worker needs from the store.
type FluencyStore interface { //nolint:interfacebloat // the worker reads one store surface, like the Study harness
	idiomSentenceStore
	GetStudyProgress(ctx context.Context, owner, id string) (domain.StudyProgress, error)
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListVocabularyConcordance(ctx context.Context, owner, language string, lookup domain.ConcordanceLookup) (domain.ConcordanceResult, error)
	ListCorpusSentences(ctx context.Context, owner, corpusID string, ordinals []int64) (map[int64]analyzer.Sentence, error)
	ListStudyEffectiveTokens(ctx context.Context, owner, book, run, corpus string, ordinals []int64) (map[int64][]analyzer.Token, error)
	ListStudyFluencyContexts(ctx context.Context, owner, language string) ([]domain.FluencyContext, error)
	RecordStudyFluencyContext(ctx context.Context, owner string, record domain.FluencyContextRecord) error
	// RecordStudyFluencyExhausted records that a scan begun at scannedAt found
	// no unassessed candidate for the word (#2817).
	RecordStudyFluencyExhausted(ctx context.Context, owner, progressID string, scannedAt time.Time) error
	// StudyBookInCorpus reports whether the Book is still an active member of
	// My Books. A Book removed while a context was being assessed is not a
	// source of new Fluency contexts (ADR 0136 §2).
	StudyBookInCorpus(ctx context.Context, owner, book string) (bool, error)
	// ListRetiredStudyOccurrences names the occurrences the learner reported as
	// an unsuitable context for the word; none is ever asked about (ADR 0135 §3).
	ListRetiredStudyOccurrences(ctx context.Context, owner, progressID string) ([]domain.StudyOccurrenceRef, error)
}

// FluencyEnricher asks the provider whether an occurrence uses the learned
// meaning.
type FluencyEnricher interface {
	EnrichFluencyAgreement(ctx context.Context, candidate enrichment.Candidate, learnedMeaning string) (enrichment.FluencyAgreement, error)
	// EnrichEvidenceAssistedPass is the per-item pass a source-evidence
	// occurrence gets first, exactly as Study material does (ADR 0138 §4).
	EnrichEvidenceAssistedPass(ctx context.Context, candidate enrichment.Candidate, passageContext string) (enrichment.EvidenceAssistedMeaning, error)
	// EnrichSourceEvidenceFluencyAgreement is the agreement check of a
	// source-evidence language: its payload adds both sides' cited senses.
	EnrichSourceEvidenceFluencyAgreement(ctx context.Context, candidate enrichment.Candidate, learnedMeaning string, learned, occurrence []string) (enrichment.FluencyAgreement, error)
	// EnrichIdiomCard is an Idiom context's agreement check: the same
	// idiom-card request as the Idiom's Study material, whose cited sense is
	// compared with the Learned meaning's (ADR 0137 §6).
	EnrichIdiomCard(ctx context.Context, card enrichment.IdiomCard) (enrichment.ContextualMeaning, error)
}

// FluencyWorker prepares one mature word's Fluency contexts per River
// invocation. Its dependencies are optional so worker registration tests can
// validate the job type without a database or provider.
type FluencyWorker struct {
	river.WorkerDefaults[PrepareFluencyArgs]
	Store    FluencyStore
	Enricher FluencyEnricher
	// MaySend reports whether the Fluency agreement payload may be sent for a
	// language: its provider payload assessment is recorded and matches
	// (ADR 0133). While it fails, nothing is transmitted.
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
	// Seeding queues the Review-context seed pass for a word once this worker
	// stored an agreeing context for it, so the context is copied before D2
	// drops the Fluency tables (#3438). It is attached once the River client
	// exists; nil queues nothing.
	Seeding ReviewContextSeeding
}

// AddFluencyWorker registers the worker with its dependencies and returns it,
// so the seed pass's queue can be attached once the River client exists.
// evidence and maySendAgreement are nil when no source-evidence language can be
// prepared, and idioms is nil when no language's idiom switch is on.
func AddFluencyWorker(workers *river.Workers, store FluencyStore, enricher FluencyEnricher, maySend func(language string) error, evidence *SourceEvidence, maySendAgreement func(language string) error, idioms *IdiomAvoidance) *FluencyWorker {
	worker := &FluencyWorker{Store: store, Enricher: enricher, MaySend: maySend, Evidence: evidence, MaySendAgreement: maySendAgreement, Idioms: idioms}
	river.AddWorker(workers, worker)
	return worker
}

// Work prepares the word's Fluency contexts: it ranks other occurrences of the
// word across the library to prefer a different form, asks the provider about
// each in turn whether it uses the learned meaning, and stores the answers
// until the word has its agreeing contexts. A disagreeing occurrence is stored
// too, so it is not asked about again. A missing provider or assessment sends
// nothing and waits; a provider failure is returned and River retries it.
func (w *FluencyWorker) Work(ctx context.Context, job *river.Job[PrepareFluencyArgs]) error {
	if job == nil || w.Store == nil || w.Enricher == nil || w.MaySend == nil {
		return errors.New("study: fluency worker is not configured")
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
	if word.Held {
		// A Discarded or Wrong-word held item gets no Fluency: the job was
		// queued before the hold, and Restore or dismissal enqueues it again.
		return nil
	}
	if !domain.IsStudyMature(word) {
		// The word lapsed since the job was enqueued; it is prepared when it is
		// mature again.
		return nil
	}
	existing, err := w.Store.ListStudyFluencyContexts(ctx, owner, word.Language)
	if err != nil {
		return err
	}
	assessed, agreeing := assessedOccurrences(existing, word.ID)
	if word.IsIdiom() {
		if agreeing >= domain.FluencyContextsPerWord {
			return nil
		}
		return w.workIdiom(ctx, owner, word, assessed, agreeing, scannedAt)
	}
	added, err := w.prepareWord(ctx, owner, word, assessed, agreeing, scannedAt)
	if seedErr := w.queueSeeding(ctx, owner, word.ID, agreeing+added); seedErr != nil {
		return errors.Join(err, seedErr)
	}
	// A snooze is returned as it is.
	return err
}

// prepareWord asks about a word's ranked candidates until it has its agreeing
// contexts, and returns how many agreeing contexts it stored.
func (w *FluencyWorker) prepareWord(ctx context.Context, owner string, word domain.StudyProgress, assessed map[occurrenceKey]bool, agreeing int, scannedAt time.Time) (int, error) {
	if agreeing >= domain.FluencyContextsPerWord {
		return 0, nil
	}
	// A job the gate will snooze reads nothing: it would retry, and rescan up to
	// maxFluencyPages of the concordance, every notConfiguredDelay. Otherwise
	// ranking comes before the gate's other outcome: that no candidate is left
	// does not depend on a provider assessment, so it is recorded either way.
	evidence, proceed, err := w.wordGate(ctx, word)
	if err != nil {
		return 0, err
	}
	ranked, complete, err := w.rankedCandidates(ctx, owner, word, assessed)
	if err != nil {
		return 0, err
	}
	// A read the page cap stopped may have left occurrences unread, so it is
	// not exhausted.
	if len(ranked) == 0 && complete {
		return 0, w.Store.RecordStudyFluencyExhausted(ctx, owner, word.ID, scannedAt)
	}
	if !proceed {
		return 0, nil
	}
	return w.askAbout(ctx, owner, word, ranked, agreeing, evidence)
}

// queueSeeding queues the Review-context seed pass for a word that has an
// agreeing Fluency context, so it is copied before D2 drops the Fluency tables
// (#3438). The pass is queued on every run of such a word, not only one that
// stored a context: the store commits each context before the queue insert,
// so a run whose insert failed is retried and queues it then. The pass is
// idempotent, and a live pass absorbs a second insert.
func (w *FluencyWorker) queueSeeding(ctx context.Context, owner, progressID string, agreeing int) error {
	if agreeing == 0 || w.Seeding == nil {
		return nil
	}
	return w.Seeding.EnqueueReviewContextSeeding(ctx, owner, progressID)
}

// wordGate decides whether a word's contexts can be asked about now: a modern
// language needs its agreement assessment recorded, a source-evidence language
// its evidence. It returns that evidence, and proceed is false when nothing is
// sent; the error is a snooze when the job waits.
func (w *FluencyWorker) wordGate(ctx context.Context, word domain.StudyProgress) (evidence *fluencyEvidence, proceed bool, err error) {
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
		// Nothing is sent. The job ends instead of waiting: opening the Study
		// page enqueues it again once an hour, and a waiting job per hour would
		// all run, and ask about the same occurrences, the moment the assessment
		// is recorded.
		return nil, false, nil //nolint:nilerr // an unrecorded assessment is not a failure: nothing is sent
	}
	return nil, true, nil
}

// askAbout asks the provider about each ranked occurrence in turn until the word
// has its agreeing contexts or maxFluencyAsks questions are spent, storing each
// answer. It returns how many agreeing contexts it stored. A missing provider
// waits; a provider failure is returned for River to retry.
func (w *FluencyWorker) askAbout(ctx context.Context, owner string, word domain.StudyProgress, ranked []sentenceChoice, agreeing int, evidence *fluencyEvidence) (int, error) {
	added := 0
	for asked, choice := range ranked {
		if agreeing >= domain.FluencyContextsPerWord || asked >= maxFluencyAsks {
			break
		}
		answer, err := w.assess(ctx, word, choice, evidence)
		if errors.Is(err, enrichment.ErrExternalNotConfigured) {
			return added, river.JobSnooze(notConfiguredDelay)
		}
		if err != nil {
			return added, err
		}
		stored, err := w.record(ctx, owner, word.ID, choice, answer)
		if err != nil {
			return added, err
		}
		if stored && answer.Agrees() {
			agreeing++
			added++
		}
	}
	return added, nil
}

// assess asks the provider about one occurrence: a modern language's agreement
// check, or a source-evidence language's pass and then, when the pass cites a
// sense, its agreement variant. Both calls are one ask.
func (w *FluencyWorker) assess(ctx context.Context, word domain.StudyProgress, choice sentenceChoice, evidence *fluencyEvidence) (fluencyAnswer, error) {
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

func (w *FluencyWorker) record(ctx context.Context, owner, progressID string, choice sentenceChoice, agreement fluencyAnswer) (bool, error) {
	occurrence := domain.StudyOccurrenceRef{
		BookID: choice.occurrence.BookID, AnalysisRunID: choice.occurrence.AnalysisRunID, CorpusID: choice.occurrence.CorpusID,
		SentenceOrdinal: choice.occurrence.SentenceOrdinal, TokenOrdinal: choice.occurrence.TokenOrdinal,
	}
	return w.recordContext(ctx, owner, progressID, occurrence, choice.sentence, choice.target, choice.form, agreement)
}

// recordContext stores one assessed occurrence and reports whether it was
// stored: a word already at its limit, or an occurrence already assessed,
// stores nothing.
func (w *FluencyWorker) recordContext(ctx context.Context, owner, progressID string, occurrence domain.StudyOccurrenceRef, sentence, target string, form domain.FluencyForm, agreement fluencyAnswer) (bool, error) {
	record := domain.FluencyContextRecord{
		ProgressID: progressID,
		BookID:     occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
		Sentence: sentence, TargetWord: target, Form: form,
	}
	reason, ok := domain.ParseFluencyReason(agreement.Reason)
	if !ok {
		return false, fmt.Errorf("record fluency context: unknown reason %q", agreement.Reason)
	}
	record.Reason, record.Agreement = reason, reason.Agreement()
	record.Gloss, record.SentenceTranslation = agreement.Gloss, agreement.SentenceTranslation
	record.SentenceTranslationTargets = agreement.SentenceTranslationTargets
	record.Cited = agreement.Cited
	inCorpus, err := w.Store.StudyBookInCorpus(ctx, owner, occurrence.BookID)
	if err != nil || !inCorpus {
		return false, err
	}
	err = w.Store.RecordStudyFluencyContext(ctx, owner, record)
	if errors.Is(err, domain.ErrFluencyContextNotStored) {
		return false, nil
	}
	return err == nil, err
}

type occurrenceKey struct {
	analysisRunID           string
	sentenceOrd, tokenOrdin int64
}

// assessedOccurrences returns the occurrences already asked about for a word
// and how many agreed.
func assessedOccurrences(contexts []domain.FluencyContext, progressID string) (map[occurrenceKey]bool, int) {
	assessed := map[occurrenceKey]bool{}
	agreeing := 0
	for _, item := range contexts {
		if item.ProgressID != progressID {
			continue
		}
		assessed[occurrenceKey{item.AnalysisRunID, item.SentenceOrdinal, item.TokenOrdinal}] = true
		if item.Agreement == domain.FluencyAgrees {
			agreeing++
		}
	}
	return assessed, agreeing
}

// rankedCandidates reads the word's other occurrences across the library, keeps those the sentence-quality gate accepts and
// that were not assessed, and orders them to prefer a different form than the
// one the word was introduced in.
func (w *FluencyWorker) rankedCandidates(ctx context.Context, owner string, word domain.StudyProgress, assessed map[occurrenceKey]bool) (ordered []sentenceChoice, complete bool, err error) {
	material, err := w.Store.GetStudyMaterial(ctx, owner, word.MaterialID)
	if err != nil {
		return nil, false, err
	}
	introduced := w.introducedForm(ctx, owner, material)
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

// rankSentenceChoices orders a word's candidate occurrences by the same steps
// Fluency's form ranking uses: a different form first, then another sentence of
// a form already chosen.
func rankSentenceChoices(introduced domain.FluencyForm, choices []sentenceChoice) []sentenceChoice {
	byKey := make(map[string]sentenceChoice, len(choices))
	candidates := make([]domain.FluencyCandidate, 0, len(choices))
	for _, choice := range choices {
		occurrence := choice.occurrence
		key := fmt.Sprintf("%s/%d/%d", occurrence.AnalysisRunID, occurrence.SentenceOrdinal, occurrence.TokenOrdinal)
		byKey[key] = choice
		candidates = append(candidates, domain.FluencyCandidate{
			Key: key, Form: choice.form, InIdiom: choice.inIdiom, Quality: choice.quality.GDEXScore + float64(choice.quality.Score),
		})
	}
	ranked := domain.RankFluencyCandidates(introduced, candidates)
	ordered := make([]sentenceChoice, 0, len(ranked))
	for _, candidate := range ranked {
		ordered = append(ordered, byKey[candidate.Key])
	}
	return ordered
}

// otherOccurrences reads the word's other occurrences for Fluency: no unread
// part restricts it, since Fluency was not a Today card.
func (w *FluencyWorker) otherOccurrences(ctx context.Context, owner string, word domain.StudyProgress, material domain.StudyMaterial, assessed map[occurrenceKey]bool, retired []domain.StudyOccurrenceRef, reader *idiomReader) ([]sentenceChoice, bool, error) {
	kept, complete, _, err := otherScoredOccurrences(ctx, w.Store, owner, word, material, assessed, retired, reader, nil, maxFluencyPages)
	return kept, complete, err
}

// introducedForm is the form the word took in its introducing sentence. It is
// empty when the sentence can no longer be read, which only weakens the form
// preference.
func (w *FluencyWorker) introducedForm(ctx context.Context, owner string, material domain.StudyMaterial) domain.FluencyForm {
	form := domain.FluencyForm{Surface: material.TargetWord}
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

// fluencyFormOf describes the form the token at ordinal takes: its surface, its
// morphological features in a fixed order, and whether a separable particle of
// the verb is split off as its own token.
func fluencyFormOf(tokens []analyzer.Token, ordinal int64) domain.FluencyForm {
	if ordinal < 0 || ordinal >= int64(len(tokens)) {
		return domain.FluencyForm{}
	}
	token := tokens[ordinal]
	split := false
	for _, other := range tokens {
		if other.Dependency == domain.SeparablePrefixDependency && int64(other.Head) == ordinal {
			split = true
			break
		}
	}
	return domain.NewFluencyForm(token.Surface, token.Morphology, split)
}
