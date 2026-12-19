package study

import (
	"context"
	"errors"
	"fmt"
	"log"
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
	// reads.
	maxReviewContextPages = 10
	// maxReviewContextAsks bounds the provider calls one job makes for a word:
	// the ranked candidates it asks about before it stops with what agreed.
	maxReviewContextAsks = 12
)

// reviewContextUniqueStates are the River states in which a word's Review
// context preparation job blocks another from being enqueued: every live state,
// plus completed, so a word whose job just finished is not scanned again when
// Today is reopened.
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

// plannerReviewContextStore is what Review-context preparation reads: the
// learner's progress, the contexts already prepared, the scans that found a
// word's Corpus exhausted, and when the Corpus last changed (ADR 0157 §7). Its
// jobs are queued through plannerMaterialStore's transaction.
type plannerReviewContextStore interface {
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
	ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error)
	ListStudyReviewContextScans(ctx context.Context, owner, language string) ([]domain.ReviewContextScan, error)
	StudyCorpusChangedAt(ctx context.Context, owner, language string) (time.Time, error)
}

// EnqueueReviewContextPreparation asks for one Review context ahead for every
// Mature, non-held word whose next review is due by the end of the next Study
// day and that has no ready unused context (ADR 0157 §7). It is safe to call
// whenever Today is opened: a word with a live job is not enqueued again.
func (s *Service) EnqueueReviewContextPreparation(ctx context.Context, owner, language string) error {
	if !s.reviewContexts {
		return nil
	}
	progress, err := s.reviewContextRead.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	contexts, err := s.reviewContextRead.ListStudyReviewContexts(ctx, owner, language, "")
	if err != nil {
		return err
	}
	scans, err := s.reviewContextRead.ListStudyReviewContextScans(ctx, owner, language)
	if err != nil {
		return err
	}
	corpusChangedAt, err := s.reviewContextRead.StudyCorpusChangedAt(ctx, owner, language)
	if err != nil {
		return err
	}
	needed := domain.ReviewContextsNeeded(progress, contexts, scans, corpusChangedAt, s.now())
	return s.enqueueReviewContextWords(ctx, owner, studyProgressIDs(needed))
}

// studyProgressIDs returns the progress IDs of the given words, in order.
func studyProgressIDs(words []domain.StudyProgress) []string {
	ids := make([]string, 0, len(words))
	for _, word := range words {
		ids = append(ids, word.ID)
	}
	return ids
}

// PlanReviewContexts asks for one Review context for at most limit of the given
// Mature words that still need one, in the order given (leading first). It reads
// no progress: the caller supplies the words it scored, and the existing
// needs-a-context predicate without its due window is applied to them. Like
// EnqueueReviewContextPreparation it is best effort and nothing waits for it; a
// word with a live or completed job is not enqueued again.
func (s *Service) PlanReviewContexts(ctx context.Context, owner, language string, words []domain.StudyProgress, limit int) error {
	if !s.reviewContexts || limit <= 0 || len(words) == 0 {
		return nil
	}
	contexts, err := s.reviewContextRead.ListStudyReviewContexts(ctx, owner, language, "")
	if err != nil {
		return err
	}
	scans, err := s.reviewContextRead.ListStudyReviewContextScans(ctx, owner, language)
	if err != nil {
		return err
	}
	corpusChangedAt, err := s.reviewContextRead.StudyCorpusChangedAt(ctx, owner, language)
	if err != nil {
		return err
	}
	needed := domain.ReviewContextsLackingReady(words, contexts, scans, corpusChangedAt)
	if len(needed) > limit {
		needed = needed[:limit]
	}
	return s.enqueueReviewContextWords(ctx, owner, studyProgressIDs(needed))
}

// enqueueReviewContextWords queues one Review-context preparation job per word
// in a single transaction and InsertManyTx call. With no words to queue it
// opens no transaction.
func (s *Service) enqueueReviewContextWords(ctx context.Context, owner string, progressIDs []string) (err error) {
	if len(progressIDs) == 0 {
		return nil
	}
	tx, err := s.material.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	params := make([]river.InsertManyParams, 0, len(progressIDs))
	for _, progressID := range progressIDs {
		params = append(params, river.InsertManyParams{
			Args: PrepareReviewContextArgs{OwnerID: owner, ProgressID: progressID},
			InsertOpts: &river.InsertOpts{
				Queue: Queue, MaxAttempts: maxPreparationAttempts,
				UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: reviewContextUniqueStates},
			},
		})
	}
	if _, err := s.client.InsertManyTx(ctx, tx, params); err != nil {
		return fmt.Errorf("enqueue study review context preparation: %w", err)
	}
	return tx.Commit(ctx)
}

// reviewContextFormStore is the form read the Review-context ranking needs: the
// forms met in reading and the forms Study has shown.
type reviewContextFormStore interface {
	// IdentityEncounterForms names the forms the learner met in reading and when
	// each was last met, so the ranking prefers one Study has not shown.
	IdentityEncounterForms(ctx context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.ReviewContextFormTimes, error)
	// StudyEvidenceForms is every form Study has shown the learner in the
	// language, so Review-context preparation and the evidence page agree.
	StudyEvidenceForms(ctx context.Context, owner, language string) (domain.StudyEvidenceForms, error)
	// StudyReadingSignals gives the forms in the Started Books' upcoming text
	// (step 2). The Read text no Review context may quote outside is read
	// separately (readReadText).
	StudyReadingSignals(ctx context.Context, owner, language string) (domain.StudyReadingSignals, error)
}

// reviewContextScanStore dates and records a scan that found a word's Corpus
// exhausted.
type reviewContextScanStore interface {
	// DatabaseNow is the database clock, which dates a scan so it shares one
	// clock with the Corpus change times it is compared with (#2820).
	DatabaseNow(ctx context.Context) (time.Time, error)
	// RecordStudyReviewContextExhausted records that a scan begun at scannedAt
	// found no unassessed candidate for the word (#3289).
	RecordStudyReviewContextExhausted(ctx context.Context, owner, progressID string, scannedAt time.Time) error
}

// ReviewContextStore is what the Review-context worker needs from the store.
type ReviewContextStore interface {
	GetStudyProgress(ctx context.Context, owner, id string) (domain.StudyProgress, error)
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListVocabularyConcordance(ctx context.Context, owner, language string, lookup domain.ConcordanceLookup) (domain.ConcordanceResult, error)
	sentenceReader
	reviewContextFormStore
	ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error)
	RecordStudyReviewContext(ctx context.Context, owner string, record domain.ReviewContextRecord) error
	reviewContextScanStore
	// readTextStore reads every Book's Read text, so a Review context never
	// comes from text outside it (spec #3261, #3349).
	readTextStore
	// ListRetiredStudyOccurrences names the occurrences the learner reported as
	// an unsuitable context for the word; none is ever chosen.
	ListRetiredStudyOccurrences(ctx context.Context, owner, progressID string) ([]domain.StudyOccurrenceRef, error)
}

// ReviewContextEnricher asks the provider whether an occurrence uses the
// learned meaning. It is the agreement check Study material uses; a
// source-evidence language gets its own pass and agreement variant first.
type ReviewContextEnricher interface {
	EnrichLearnedMeaningAgreement(ctx context.Context, candidate enrichment.Candidate, learnedMeaning string) (enrichment.LearnedMeaningAgreement, error)
	// EnrichEvidenceAssistedPass is the per-occurrence pass a source-evidence
	// context gets first, exactly as the material pass does (ADR 0138 §4).
	EnrichEvidenceAssistedPass(ctx context.Context, candidate enrichment.Candidate, passageContext string) (enrichment.EvidenceAssistedMeaning, error)
	// EnrichSourceEvidenceLearnedMeaningAgreement is the source-evidence agreement
	// check: its payload adds both sides' cited senses.
	EnrichSourceEvidenceLearnedMeaningAgreement(ctx context.Context, candidate enrichment.Candidate, learnedMeaning string, learned, occurrence []string) (enrichment.LearnedMeaningAgreement, error)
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

// Work prepares the word's next Review context: it ranks the word's other
// occurrences to prefer a different form, asks the provider about each in turn
// whether it uses the learned meaning, and stores the answers until one agrees.
// A disagreeing occurrence is kept too, so it is not asked about again and as
// evidence of the word's other uses. A missing provider sends nothing and
// waits; a provider failure is returned and River retries it.
func (w *ReviewContextWorker) Work(ctx context.Context, job *river.Job[PrepareReviewContextArgs]) error {
	if job == nil || w.Store == nil || w.Enricher == nil || w.MaySend == nil {
		return errors.New("study: review context worker is not configured")
	}
	// The scan is dated by its start, on the database clock: a Corpus change
	// made while it ran is later than the record less the safety margin
	// (domain.ReviewContextCorpusChangeMargin), so the word is scanned again.
	scannedAt, err := w.Store.DatabaseNow(ctx)
	if err != nil {
		return err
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
	contexts, err := w.Store.ListStudyReviewContexts(ctx, owner, word.Language, "")
	if err != nil {
		return err
	}
	assessed, ready := reviewContextState(contexts, word.ID)
	if ready {
		// One context ahead is enough.
		return nil
	}
	upcoming, err := w.upcomingForms(ctx, owner, word)
	if err != nil {
		return err
	}
	ranked, complete, skippedOutsideRead, err := w.rankedCandidates(ctx, owner, word, assessed, upcoming)
	if err != nil {
		return err
	}
	return w.prepareRanked(ctx, owner, word, ranked, complete, skippedOutsideRead, scannedAt)
}

// prepareRanked records exhaustion or asks the provider about the ranked
// candidates. A read the page cap stopped may have left occurrences unread, so
// it is not exhausted. Neither is a word whose passing sentences all lie outside
// Read text: reading on frees them (spec #3261, #3349). That nothing
// is left to ask does not depend on a provider assessment, so it is recorded
// either way.
func (w *ReviewContextWorker) prepareRanked(ctx context.Context, owner string, word domain.StudyProgress, ranked []reviewContextChoice, complete bool, skippedOutsideRead int, scannedAt time.Time) error {
	if len(ranked) == 0 && complete && skippedOutsideRead == 0 {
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
func (w *ReviewContextWorker) wordGate(ctx context.Context, word domain.StudyProgress) (evidence *learnedMeaningEvidence, proceed bool, err error) {
	if cardpolicy.For(word.Language).SourceEvidence {
		return w.sourceEvidenceGate(ctx, word)
	}
	if err := w.MaySend(word.Language); err != nil {
		log.Printf("mouseion: review context for %s not prepared: %s assessment not recorded: %v", word.Language, enrichment.LearnedMeaningAgreementPayload, err)
		// Nothing is sent. The job ends instead of waiting: a later plan
		// enqueues it again once the assessment is recorded and this finished
		// job has fallen out of River's retention.
		return nil, false, nil
	}
	return nil, true, nil
}

// sourceEvidenceGate decides whether a source-evidence word's contexts can be
// asked about now: it checks both payload gates and then prepares the word's
// evidence.
func (w *ReviewContextWorker) sourceEvidenceGate(ctx context.Context, word domain.StudyProgress) (evidence *learnedMeaningEvidence, proceed bool, err error) {
	if w.Evidence == nil || w.Evidence.MaySend == nil || w.MaySendAgreement == nil || word.LearnedCitations.Empty() {
		// Unwired dependencies, or a Learned meaning that cites nothing to
		// compare, send nothing silently.
		return nil, false, nil
	}
	if err := w.Evidence.MaySend(word.Language); err != nil {
		log.Printf("mouseion: review context for %s not prepared: %s assessment not recorded: %v", word.Language, enrichment.StudyEvidenceAssistedPassKind(word.Language), err)
		return nil, false, nil
	}
	if err := w.MaySendAgreement(word.Language); err != nil {
		log.Printf("mouseion: review context for %s not prepared: %s assessment not recorded: %v", word.Language, enrichment.LearnedMeaningAgreementSourceEvidencePayload, err)
		return nil, false, nil
	}
	evidence, ready, wait := sourceEvidence(ctx, w.Evidence, word, cardpolicy.For(word.Language))
	if ready {
		return evidence, true, nil
	}
	if wait {
		// A missing dictionary, or one without the source, waits like a
		// missing provider; it is never an answer.
		return nil, false, river.JobSnooze(notConfiguredDelay)
	}
	// Nothing is sent: the Learned meaning cites nothing to compare.
	return nil, false, nil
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
		if item.Ready() {
			ready = true
		}
	}
	return assessed, ready
}

// askAbout asks the provider about each ranked occurrence in turn until one
// agrees or maxReviewContextAsks questions are spent, storing each answer.
func (w *ReviewContextWorker) askAbout(ctx context.Context, owner string, word domain.StudyProgress, ranked []reviewContextChoice, evidence *learnedMeaningEvidence) error {
	for asked, choice := range ranked {
		if asked >= maxReviewContextAsks {
			break
		}
		answer, err := w.assess(ctx, word, choice.sentenceChoice, evidence)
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

// reviewContextChoice is a candidate occurrence with the preparation step that
// chose it.
type reviewContextChoice struct {
	sentenceChoice
	step int
}

// assess asks the provider about one occurrence: a modern language's agreement
// check, or a source-evidence language's pass and then, when the pass cites a
// sense, its agreement variant. Both calls are one ask.
func (w *ReviewContextWorker) assess(ctx context.Context, word domain.StudyProgress, choice sentenceChoice, evidence *learnedMeaningEvidence) (learnedMeaningAnswer, error) {
	candidate := enrichment.Candidate{
		Language: word.Language, CanonicalLemma: word.CanonicalLemma, UPOS: word.UPOS,
		TargetWord: choice.target, ExampleSentence: choice.sentence,
	}
	if evidence == nil {
		agreement, err := w.Enricher.EnrichLearnedMeaningAgreement(ctx, candidate, word.LearnedMeaning)
		return learnedMeaningAnswer{LearnedMeaningAgreement: agreement}, err
	}
	return assessSourceEvidence(ctx, w.Enricher, word, choice, candidate, evidence)
}

// record stores one assessed occurrence and reports whether it was stored: an
// occurrence already assessed stores nothing.
func (w *ReviewContextWorker) record(ctx context.Context, owner string, word domain.StudyProgress, choice reviewContextChoice, answer learnedMeaningAnswer) (bool, error) {
	reason, ok := domain.ParseLearnedMeaningReason(answer.Reason)
	if !ok {
		return false, fmt.Errorf("record review context: unknown reason %q", answer.Reason)
	}
	occurrence := choice.occurrence
	record := domain.ReviewContextRecord{
		ProgressID: word.ID, Agreement: reason.Agreement(), Reason: reason,
		BookID: occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
		Sentence: choice.sentence, TargetWord: choice.target, Form: choice.form,
		MatchedTokenOrdinals: choice.marks,
		RankingStep:          choice.step,
		Gloss:                answer.Gloss, SentenceTranslation: answer.SentenceTranslation,
		SentenceTranslationTargets: answer.SentenceTranslationTargets,
		Cited:                      answer.Cited,
	}
	err := w.Store.RecordStudyReviewContext(ctx, owner, record)
	if errors.Is(err, domain.ErrReviewContextNotStored) {
		return false, nil
	}
	return err == nil, err
}

// rankedCandidates reads the word's other occurrences across the library, keeps
// those the sentence-quality gate accepts and that were not assessed, and orders
// them by the Review-context steps: a form met in reading that Study has not
// shown, the sentence of its latest Encounter first, then a form in a Started
// Book's upcoming text that Study has not shown, then any other form, then
// another sentence of the introducing form. complete reports whether the read
// reached the end of the concordance; skippedOutsideRead counts the passing
// occurrences left outside Read text.
func (w *ReviewContextWorker) rankedCandidates(ctx context.Context, owner string, word domain.StudyProgress, assessed map[occurrenceKey]bool, upcoming domain.ReviewContextUpcomingForms) ([]reviewContextChoice, bool, int, error) {
	material, err := w.Store.GetStudyMaterial(ctx, owner, word.MaterialID)
	if err != nil {
		return nil, false, 0, err
	}
	introduced, met, shown, err := w.reviewContextForms(ctx, owner, word)
	if err != nil {
		return nil, false, 0, err
	}
	retired, err := w.Store.ListRetiredStudyOccurrences(ctx, owner, word.ID)
	if err != nil {
		return nil, false, 0, err
	}
	choices, complete, skippedOutsideRead, err := w.otherOccurrences(ctx, owner, word, material, assessed, retired, w.Idioms.reader(word.Language))
	if err != nil {
		return nil, false, 0, err
	}
	byKey := make(map[string]sentenceChoice, len(choices))
	candidates := make([]domain.ReviewContextCandidate, 0, len(choices))
	for _, choice := range choices {
		occurrence := choice.occurrence
		key := fmt.Sprintf("%s/%d/%d", occurrence.AnalysisRunID, occurrence.SentenceOrdinal, occurrence.TokenOrdinal)
		byKey[key] = choice
		candidates = append(candidates, domain.ReviewContextCandidate{
			Key: key, Form: choice.form, InIdiom: choice.inIdiom, Quality: choice.quality.GDEXScore + float64(choice.quality.Score),
			MetAt: choice.metAt,
		})
	}
	ranked := domain.RankReviewContextCandidates(word.Language, introduced, candidates, met, shown, upcoming)
	ordered := make([]reviewContextChoice, 0, len(ranked))
	for _, candidate := range ranked {
		ordered = append(ordered, reviewContextChoice{
			sentenceChoice: byKey[candidate.Key],
			step:           domain.ReviewContextRankingStep(introduced, candidate.Form, met, shown, upcoming),
		})
	}
	return ordered, complete, skippedOutsideRead, nil
}

// upcomingForms reads the forms the word takes in the Started Books' upcoming
// text. They are the second ranking step.
func (w *ReviewContextWorker) upcomingForms(ctx context.Context, owner string, word domain.StudyProgress) (domain.ReviewContextUpcomingForms, error) {
	signals, err := w.Store.StudyReadingSignals(ctx, owner, word.Language)
	if err != nil {
		return nil, err
	}
	return signals.UpcomingForms[word.StudyItem].ReviewContextForms(), nil
}

// reviewContextForms reads the word's introducing form and the forms met in
// reading and shown by Study, which the Review-context steps rank against.
func (w *ReviewContextWorker) reviewContextForms(ctx context.Context, owner string, word domain.StudyProgress) (domain.StudyContextForm, domain.ReviewContextFormTimes, domain.ReviewContextFormTimes, error) {
	introduced := w.introducedForm(ctx, owner, word)
	lookup := encounterIdentityOf(word.StudyItem)
	metForms, err := w.Store.IdentityEncounterForms(ctx, owner, []domain.LookupIdentity{lookup})
	if err != nil {
		return domain.StudyContextForm{}, nil, nil, err
	}
	shownForms, err := w.Store.StudyEvidenceForms(ctx, owner, word.Language)
	if err != nil {
		return domain.StudyContextForm{}, nil, nil, err
	}
	return introduced, metForms[lookup], domain.ReviewContextFormTimes(shownForms[word.StudyItem]), nil
}

// otherOccurrences reads the word's other occurrences for a Review context. No
// sentence comes from outside Read text, so a form taken from upcoming text is
// shown in a sentence from within it (ADR 0157 §4-5). It also counts the passing
// occurrences it skipped because they lie outside Read text.
func (w *ReviewContextWorker) otherOccurrences(ctx context.Context, owner string, word domain.StudyProgress, material domain.StudyMaterial, assessed map[occurrenceKey]bool, retired []domain.StudyOccurrenceRef, reader *idiomReader) ([]sentenceChoice, bool, int, error) {
	read, err := readReadText(ctx, w.Store, owner, word.Language)
	if err != nil {
		return nil, false, 0, err
	}
	return otherScoredOccurrences(ctx, w.Store, owner, word, material, assessed, retired, reader, read, maxReviewContextPages)
}

// introducedForm is the form the word took in its introducing sentence. It is
// empty when the sentence can no longer be read, which only weakens the form
// preference.
func (w *ReviewContextWorker) introducedForm(ctx context.Context, owner string, word domain.StudyProgress) domain.StudyContextForm {
	form := domain.StudyContextForm{}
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
		form = studyContextFormOf(sentence.Tokens, material.TokenOrdinal)
		if form.Surface == "" {
			form.Surface = material.TargetWord
		}
	}
	return form
}
