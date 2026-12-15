// Package study runs the durable Study jobs: it keeps Study material prepared
// a short way ahead of the new words Today will offer, one word at a time
// (ADR 0134 §8). It is a job package in the sense of ADR 0091 §3: a job is
// enqueued in the same transaction as the pending record it prepares
// (ADR 0010), so the package holds pgx.
package study

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

// Queue is the River queue Study material preparation runs on. The River
// client's queue map in internal/analysis must name it.
const Queue = "study"

// maxPreparationAttempts bounds River's retries of one preparation job. A word
// left pending when the job is discarded is enqueued again the next time the
// Study page is opened.
const maxPreparationAttempts = 8

// PrepareMaterialArgs identifies one pending Study material record. It carries
// no source text, sentence or Gloss.
type PrepareMaterialArgs struct {
	OwnerID    string `json:"owner_id"`
	MaterialID string `json:"material_id" river:"unique"`
}

// Kind names the job for River.
func (PrepareMaterialArgs) Kind() string { return "study_prepare_material" }

type riverClient interface {
	Insert(context.Context, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error)
	InsertTx(context.Context, pgx.Tx, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// plannerStreamStore is the stream, status, progress and frequency reads
// planning walks the stream with (ADR 0134 §8, ADR 0160).
type plannerStreamStore interface {
	GetStudyStream(ctx context.Context, owner, language string) (domain.StudyStream, error)
	ListStudyIdiomCandidates(ctx context.Context, owner, language, indexVersion string) ([]domain.StudyCandidate, int64, error)
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
	StudyLanguageStatuses(ctx context.Context, owner string) (map[string]domain.StudyStatus, error)
	StudyFrequencyTable(language string) domain.StudyFrequencyTable
	ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error)
	ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error)
}

// plannerMaterialReadStore is what planning reads of the learner's current
// material: the reads that decide a refresh or a re-preparation, the reading
// evidence a waiting item is judged against, and the two writes they need:
// reopening a word omitted for having no dictionary entry and replacing the
// material of an unmet word the learner met elsewhere (ADR 0154, ADR 0178 §6).
type plannerMaterialReadStore interface {
	readingEvidenceReader
	unreadMaterialStore

	ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error)
	ListStudyMaterialSentences(ctx context.Context, owner, language string) (map[string]persistence.StudyMaterialSentence, error)
	ListStudyRefreshes(ctx context.Context, owner, language string) ([]domain.StudyRefresh, error)
	ReopenStudyMaterialNoDictionaryEntry(ctx context.Context, owner, id, pin string) error
}

// plannerRefreshStore reserves, moves and discards a word's material refresh
// (ADR 0154). The reservation and its River job commit on the planner's
// transaction; RelocateStudyMaterial and SupersedeStudyMaterial are how a
// changed sentence moves or replaces the material.
type plannerRefreshStore interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	CompleteStudyRefreshes(ctx context.Context, owner, language string, now time.Time) error
	DeleteStudyRefresh(ctx context.Context, owner, id string) error
	DeleteStudyRefreshTx(ctx context.Context, tx pgx.Tx, owner, id string) error
	ReserveStudyRefreshTx(ctx context.Context, tx pgx.Tx, owner string, identity domain.StudyItem, refreshOf string, ref domain.StudyOccurrenceRef) (string, bool, error)
	ListRetiredStudyOccurrencesOfWord(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
	RelocateStudyMaterial(ctx context.Context, owner, materialID string, ref domain.StudyOccurrenceRef) error
	SupersedeStudyMaterial(ctx context.Context, owner, materialID string) error
}

// plannerMaterialStore reserves Study material and queues its preparation in
// the same transaction. It embeds plannerTriggerStore so the day rollover and
// the withdrawn review queue their coalesced jobs through the same seam
// (ADR 0010, ADR 0185 §1).
type plannerMaterialStore interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	ReserveStudyMaterialTx(ctx context.Context, tx pgx.Tx, owner string, identity domain.StudyItem) (string, bool, error)
	ClearStudyMaterialReadingEvidenceTx(ctx context.Context, tx pgx.Tx, owner, materialID string) error
	plannerTriggerStore
}

// Service enqueues Study material preparation. The web app reaches it only
// through the seam it defines, so no page request calls a provider.
type Service struct {
	planning          plannerStreamStore
	materialRead      plannerMaterialReadStore
	primerRead        plannerPrimerStore
	reviewContextRead plannerReviewContextStore
	refresh           plannerRefreshStore
	material          plannerMaterialStore
	targets           plannerTargetStore
	reports           ReportStore
	idiomReview       idiomReviewStore
	dayPlan           studyDayPlanStore
	client            riverClient
	// dictionaryPin reports the loaded dictionary's pin for a language, or empty
	// when none is loaded; see WithDictionaryPin.
	dictionaryPin func(language string) string
	// idioms is Study's idiom switch; nil leaves Idioms out of the stream.
	idioms *IdiomAvoidance
	// now is the clock planning reconciles reports by; NewService sets it.
	now func() time.Time
	// reviewContexts enables Review-context preparation. It is on by default;
	// a harness that does not exercise rotation turns it off so its jobs and
	// provider calls stay out of the way.
	reviewContexts bool
	// primer enables Primer preparation. It is on by default; a harness that
	// does not exercise priming turns it off so its own twenty-word window of
	// extra jobs and provider calls stay out of the way.
	primer bool
}

// WithDictionaryPin sets how planning learns the loaded dictionary's pin for a
// language, so a word omitted for having no dictionary entry is prepared again
// when the pin changes (#2775). Without it such a word is never retried.
func (s *Service) WithDictionaryPin(pin func(language string) string) *Service {
	s.dictionaryPin = pin
	return s
}

// WithIdioms sets Study's idiom switch. With a language's switch on, its Idioms
// join the new-word stream (ADR 0137 §4); without it no Idiom is a candidate.
// The day-plan store learns the switch too, since a daily plan's new words are
// chosen inside its making transaction (ADR 0193 §3).
func (s *Service) WithIdioms(idioms *IdiomAvoidance) *Service {
	s.idioms = idioms
	if configurer, ok := s.dayPlan.(interface {
		WithStudyIdioms(active func(language string) bool, indexVersion string)
	}); ok {
		configurer.WithStudyIdioms(func(language string) bool { return idioms.active(language) }, idiomsIndexVersion(idioms))
	}
	return s
}

// idiomsIndexVersion is the idiom index version, empty for a nil switch.
func idiomsIndexVersion(idioms *IdiomAvoidance) string {
	if idioms == nil {
		return ""
	}
	return strings.TrimSpace(idioms.IndexVersion)
}

// WithReviewContexts turns Review-context preparation on or off. It is on by
// default; a harness that does not exercise rotation turns it off.
func (s *Service) WithReviewContexts(enabled bool) *Service {
	s.reviewContexts = enabled
	return s
}

// WithPrimer turns Primer preparation on or off. It is on by default. It is the
// harness's switch only: a test that does not exercise priming turns it off, so
// the lane's twenty-word window does not change the material states the test
// asserts on.
func (s *Service) WithPrimer(enabled bool) *Service {
	s.primer = enabled
	return s
}

// pinOf is the pin a no-dictionary-entry omission of the item is compared with:
// an Idiom's is the idiom index version, a word's the language's dictionary pin.
func (s *Service) pinOf(item domain.StudyItem, languagePin string) string {
	if item.IsIdiom() && s.idioms != nil {
		return strings.TrimSpace(s.idioms.IndexVersion)
	}
	return languagePin
}

// currentDictionaryPin is the loaded dictionary's pin for the language, or
// empty when there is none to compare with.
func (s *Service) currentDictionaryPin(language string) string {
	if s.dictionaryPin == nil {
		return ""
	}
	return strings.TrimSpace(s.dictionaryPin(language))
}

// NewService returns the preparation enqueuer over the store and River client.
// The one store value is split into the narrow seam each responsibility reads.
// now is the clock planning reconciles Wrong-word reports by and stamps planner
// trigger identifiers with. It must be the web app's clock: a report the
// planning job ends releases its word for the start of the Study day after this
// time, as the page request would (#2786). It is required, so only NewService
// sets it.
func NewService(store serviceStore, client riverClient, now func() time.Time) *Service {
	return &Service{
		planning:          store,
		materialRead:      store,
		primerRead:        store,
		reviewContextRead: store,
		refresh:           store,
		material:          store,
		targets:           store,
		reports:           store,
		idiomReview:       store,
		dayPlan:           store,
		client:            client, now: now, reviewContexts: true, primer: true,
	}
}

// PlanPreparationArgs identifies the learner and Study language whose
// preparation is to be planned. It carries no source text.
type PlanPreparationArgs struct {
	OwnerID  string `json:"owner_id" river:"unique"`
	Language string `json:"language" river:"unique"`
	// Trigger is empty for a coalesced trigger, so a plan that has not started
	// yet absorbs it. A publication sets a value no other plan has: a started
	// plan may already have read the stream before that analysis was published,
	// so it must never absorb the publication's plan.
	Trigger string `json:"trigger,omitempty" river:"unique"`
}

// Kind names the job for River.
func (PlanPreparationArgs) Kind() string { return "study_plan_preparation" }

// liveUniqueStates are River's default unique states without completed: a job
// that has finished must not stop a later trigger from queueing the same work
// again. A waiting or running job still coalesces a trigger that names itself.
var liveUniqueStates = []rivertype.JobState{
	rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning,
	rivertype.JobStateRetryable, rivertype.JobStateScheduled,
}

// waitingPlanStates are the River states of a plan that has not started. Only
// such a plan has not read the stream yet, so only it may absorb a coalesced
// trigger.
var waitingPlanStates = []string{
	string(rivertype.JobStateAvailable), string(rivertype.JobStatePending),
	string(rivertype.JobStateRetryable), string(rivertype.JobStateScheduled),
}

// EnqueueStudyPreparation asks for the learner's Study material to be brought
// up to date with the stream. It inserts one planning job, which River does not
// queue twice while one is waiting or running, and reads nothing else: the
// planning runs in PlanWorker. A page open carries no new signal, so a running
// plan may absorb it. It is safe to call whenever Today is opened or a batch is
// taken, or after a Mature review uses a Review context; the Study-day rollover
// queues its own coalesced plan instead.
func (s *Service) EnqueueStudyPreparation(ctx context.Context, owner, language string) error {
	if _, err := s.client.Insert(ctx, PlanPreparationArgs{OwnerID: owner, Language: language}, planInsertOpts()); err != nil {
		return fmt.Errorf("enqueue study preparation planning: %w", err)
	}
	return nil
}

// planInsertOpts makes a plan unique by its arguments. A coalesced plan is
// inserted with a Trigger no other plan has, so a running plan never absorbs
// it; coalescing is decided by insertCoalescedPlan, which can exclude a running
// plan because River's uniqueness cannot.
func planInsertOpts() *river.InsertOpts {
	return &river.InsertOpts{
		Queue: Queue, MaxAttempts: maxPreparationAttempts,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveUniqueStates},
	}
}

// planInserter is the insert-only River client that queues planning from inside
// another package's transaction. It has no workers and no queues and never
// connects: InsertTx writes through the caller's transaction.
var planInserter = sync.OnceValues(func() (*river.Client[pgx.Tx], error) {
	return river.NewClient(riverpgxv5.New(nil), &river.Config{})
})

// EnqueuePlanningTx queues Study preparation planning for the learner and
// language in the caller's transaction, so planning is durable exactly when the
// analysis it follows is published (ADR 0010). It stamps a Trigger no other plan
// has, so neither a running plan nor one that starts before this transaction
// commits can absorb it: only a plan reading after the commit sees the new
// stream. A burst of publications therefore queues more than one plan; they
// stay safe because each plan's per-word work is unique. It queues nothing for
// a language Study does not serve. now is the caller's clock.
func EnqueuePlanningTx(ctx context.Context, tx pgx.Tx, owner, language string, now func() time.Time) error {
	return enqueuePlanningTx(ctx, tx, owner, language, uniqueTrigger(now))
}

// EnqueueCoalescedPlanningTx queues Study preparation planning for the learner
// and language in the caller's transaction as a Device signal does. One plan
// that has not started yet absorbs it, so a burst of Device reports queues one
// plan per language; a running plan never absorbs it, since it may already have
// read the signal. It queues nothing for a language Study does not serve. now
// is the caller's clock.
func EnqueueCoalescedPlanningTx(ctx context.Context, store plannerTriggerStore, tx pgx.Tx, owner, language string, now func() time.Time) error {
	if language == "" || !Available(language) {
		return nil
	}
	return insertCoalescedPlan(ctx, store, tx, owner, language, now)
}

// triggerSequence separates triggers generated in the same instant. The clock
// alone cannot: two calls can land on the same nanosecond, and River would then
// absorb a publication into a running plan that may already have read the
// stream.
var triggerSequence atomic.Int64

// uniqueTrigger is a Trigger value no other plan has. It is stamped with the
// clock's time and a process-wide sequence, so two calls at the same instant
// still differ.
func uniqueTrigger(now func() time.Time) string {
	return strconv.FormatInt(now().UnixNano(), 10) + "-" + strconv.FormatInt(triggerSequence.Add(1), 10)
}

// insertCoalescedPlan inserts one plan unless a plan that has not started exists
// for the learner and language. River's uniqueness cannot leave a running plan
// out of its key, so the check is explicit and serialized per learner and
// language by a transaction-scoped advisory lock: a waiting plan absorbs the
// trigger atomically with the signal it must read.
func insertCoalescedPlan(ctx context.Context, store plannerTriggerStore, tx pgx.Tx, owner, language string, now func() time.Time) error {
	waiting, err := lockWaitingJob(ctx, store, tx, (PlanPreparationArgs{}).Kind(), owner+":"+language, owner, language)
	if err != nil || waiting {
		return err
	}
	return enqueuePlanningTx(ctx, tx, owner, language, uniqueTrigger(now))
}

// lockWaitingJob serializes the triggers of one job kind for a learner and
// language with a transaction-scoped advisory lock, then reports whether a job
// of that kind that has not started is already waiting for them. A waiting job
// absorbs the trigger; a running one never does, since it may already have
// read what the trigger changed. The lock and the check are hand-written SQL in
// persistence, since river_job's schema belongs to River.
func lockWaitingJob(ctx context.Context, store plannerTriggerStore, tx pgx.Tx, kind, lockKey, owner, language string) (bool, error) {
	if err := store.LockStudyPlannerTriggerTx(ctx, tx, kind, lockKey); err != nil {
		return false, err
	}
	return store.WaitingStudyJobTx(ctx, tx, kind, waitingPlanStates, owner, language)
}

func enqueuePlanningTx(ctx context.Context, tx pgx.Tx, owner, language, trigger string) error {
	if language == "" || !Available(language) {
		return nil
	}
	client, err := planInserter()
	if err != nil {
		return fmt.Errorf("create study planning inserter: %w", err)
	}
	if _, err := client.InsertTx(ctx, tx, PlanPreparationArgs{OwnerID: owner, Language: language, Trigger: trigger}, planInsertOpts()); err != nil {
		return fmt.Errorf("enqueue study preparation planning: %w", err)
	}
	return nil
}

// IdiomsActive reports whether the language's idiom switch is on.
func (s *Service) IdiomsActive(language string) bool { return s.idioms.active(language) }

// IdiomCandidates returns the language's Idioms as Study candidates, with their
// Corpus candidate counts, for the stream a New-word batch is chosen from. It is
// empty while the language's idiom switch is off, so no new Idiom is offered
// then; an Idiom already in study is reviewed regardless.
func (s *Service) IdiomCandidates(ctx context.Context, owner, language string) ([]domain.StudyCandidate, error) {
	if !s.idioms.active(language) {
		return nil, nil
	}
	candidates, _, err := s.planning.ListStudyIdiomCandidates(ctx, owner, language, s.idioms.IndexVersion)
	return candidates, err
}

// PlanPreparation brings the learner's Study material up to date with the
// stream: the first domain.StudyPreparationWindow items in stream order that
// are not in study, not unpreparable and not waiting on unchanged reading
// evidence each get a pending record and a durable job. An item whose material
// is ready is left alone, and one whose job is still live is not enqueued
// twice. Only an Acquiring language plans new words; every status still
// prepares re-introductions.
func (s *Service) PlanPreparation(ctx context.Context, owner, language string) error {
	if err := s.reconcileBeforePlanning(ctx, owner, language); err != nil {
		return err
	}
	stream, err := s.planning.GetStudyStream(ctx, owner, language)
	if err != nil {
		return err
	}
	var idiomCandidates []domain.StudyCandidate
	if s.idioms.active(language) {
		// An Idiom's count comes from the per-Book counts, which a job keeps;
		// a Book whose counts are not ready adds its Idioms when they are, at
		// the next plan.
		idiomCandidates, _, err = s.planning.ListStudyIdiomCandidates(ctx, owner, language, s.idioms.IndexVersion)
		if err != nil {
			return err
		}
	}
	progress, err := s.planning.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	material, outsideReadText, err := s.currentStudyMaterial(ctx, owner, language, progress)
	if err != nil {
		return err
	}
	// A waiting item is tried again only when the reading evidence it was tried
	// against has changed (spec #3261, issue #3314). Planning reads it as the
	// preparation attempts record it.
	reading, err := readReadingEvidence(ctx, s.materialRead, owner, language)
	if err != nil {
		return err
	}
	readingEvidence := reading.fingerprint()
	// A held or discarded word is not prepared ahead: it would crowd the window.
	held, discarded, err := s.studyHolds(ctx, owner, language)
	if err != nil {
		return err
	}
	unoffered := append(slices.Clip(held), discarded...)
	pin := s.currentDictionaryPin(language)
	current := make(map[domain.StudyItem]domain.StudyMaterial, len(material))
	states := make(map[domain.StudyItem]domain.StudyMaterialState, len(material))
	for _, item := range material {
		current[item.StudyItem] = item
		states[item.StudyItem] = item.State
		if item.RetriesAgainstDictionary(s.pinOf(item.StudyItem, pin)) {
			// Its omission was made against another dictionary: the word counts
			// as waiting, not skipped, so it takes its place in the window.
			states[item.StudyItem] = domain.StudyMaterialPending
		}
	}
	// A word waiting on unchanged reading evidence takes no place in the
	// preparation window, so the window reaches the next new words (issue
	// #3315). Once the evidence changes it counts again. A word whose ready
	// material lies outside Read text takes no place either: it cannot be
	// offered until the learner reads it, and its material may be Primer
	// material the other lane prepared (ADR 0178 §6).
	places := domain.StudyPreparationPlaces{
		Waiting:         domain.StudyWaitingOnReading(material, readingEvidence),
		OutsideReadText: outsideReadText,
	}
	// A Pre-screened word the learner has met in Read text enters study before
	// either lane reads progress, so neither prepares it as a new or Primer
	// word, and its first material is prepared from Read text in this plan
	// (ADR 0190 §5–§6). Primer preparation then runs in its own lane with its
	// own target count, so neither lane holds the other's preparation window
	// (ADR 0178 §6). It reserves its material first, so a word both lanes want
	// is prepared with the Primer lane's lifted Read-text rule.
	progress, err = s.planPrimerLane(ctx, owner, language, stream, progress, held, discarded, states, current)
	if err != nil {
		return err
	}
	if err := s.planNewWords(ctx, owner, language, stream, idiomCandidates, progress, unoffered, states, places, current, pin, readingEvidence); err != nil {
		return err
	}
	if err := s.enqueueReintroductions(ctx, owner, progress, current, s.now(), readingEvidence); err != nil {
		return err
	}
	// Review contexts are planned with every plan, so opening Today, taking a
	// batch, a Device signal, an analysis publication and the day rollover all
	// keep one ahead in every Study status (ADR 0157 §7).
	return s.EnqueueReviewContextPreparation(ctx, owner, language)
}

// studyFrequencyReadBatch bounds how many identities one forms read asks the
// store about. Planning may reach past below-floor words, so it reads in
// batches rather than holding the whole stream's forms.
const studyFrequencyReadBatch = 1000

// planNewWords prepares the new-word targets when the language is Acquiring.
// Only an Acquiring language takes new words (ADR 0145): under Maintaining or
// Paused no new-word target is planned, so no provider is paid for a word that
// will not be offered. Re-introductions still run.
func (s *Service) planNewWords(ctx context.Context, owner, language string, stream domain.StudyStream, idiomCandidates []domain.StudyCandidate, progress []domain.StudyProgress, unoffered []domain.StudyItem, states map[domain.StudyItem]domain.StudyMaterialState, places domain.StudyPreparationPlaces, current map[domain.StudyItem]domain.StudyMaterial, pin, readingEvidence string) error {
	statuses, err := s.planning.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return err
	}
	if domain.StudyStatusOf(statuses, language) != domain.StudyStatusAcquiring {
		return nil
	}
	ordered, err := s.newWordsAboveFrequencyFloor(ctx, owner, language, domain.WithoutStudyProgress(stream.Ordered(idiomCandidates), progress, unoffered), states, places)
	if err != nil {
		return err
	}
	targets := domain.StudyPreparationTargets(ordered, states, places)
	return s.prepareTargets(ctx, owner, targets, current, func(item domain.StudyItem) string { return s.pinOf(item, pin) }, readingEvidence)
}

// newWordsAboveFrequencyFloor drops the items below the Study frequency floor
// from the ordered stream, reading only the forms of the identities the walk
// reaches. It stops once enough words that take a preparation place have passed
// to fill the preparation window; the words that take none still pass with it
// (issue #3315). A language with no table keeps every word.
func (s *Service) newWordsAboveFrequencyFloor(ctx context.Context, owner, language string, ordered []domain.StudyCandidate, states map[domain.StudyItem]domain.StudyMaterialState, places domain.StudyPreparationPlaces) ([]domain.StudyCandidate, error) {
	table := s.planning.StudyFrequencyTable(language)
	if table == nil {
		return ordered, nil
	}
	passing := make([]domain.StudyCandidate, 0, min(len(ordered), domain.StudyPreparationWindow))
	targets := 0
	for start := 0; start < len(ordered); start += studyFrequencyReadBatch {
		end := min(start+studyFrequencyReadBatch, len(ordered))
		forms, err := s.planning.ListStudyFrequencyForms(ctx, owner, language, studyCandidateIdentities(ordered[start:end]))
		if err != nil {
			return nil, err
		}
		for _, candidate := range ordered[start:end] {
			if domain.StudyFrequencyBelowFloor(candidate.StudyItem, forms[candidate.StudyItem], table) {
				continue
			}
			passing = append(passing, candidate)
			if domain.StudyTakesPreparationPlace(candidate.StudyItem, states, places) {
				targets++
			}
		}
		if targets >= domain.StudyPreparationWindow {
			break
		}
	}
	return passing, nil
}

// studyCandidateIdentities is the identities of a slice of candidates.
func studyCandidateIdentities(candidates []domain.StudyCandidate) []domain.StudyItem {
	identities := make([]domain.StudyItem, len(candidates))
	for i, candidate := range candidates {
		identities[i] = candidate.StudyItem
	}
	return identities
}

// reconcileBeforePlanning repairs a reported word's occurrence and applies any
// refresh prepared after an Analysis update changed a word's sentence, before
// planning reads the material (ADR 0154 §9).
func (s *Service) reconcileBeforePlanning(ctx context.Context, owner, language string) error {
	if err := ReconcileReports(ctx, s.reports, owner, language, s.now()); err != nil {
		return err
	}
	return s.refresh.CompleteStudyRefreshes(ctx, owner, language, s.now())
}

// studyHolds names the items a New-word batch passes over without a Study
// progress to say so: the words an open Wrong-word report holds and the items
// the learner discarded. They are returned separately because Primer selection
// keeps the two rules apart (ADR 0178 §3).
func (s *Service) studyHolds(ctx context.Context, owner, language string) (held, discarded []domain.StudyItem, err error) {
	reports, err := s.reports.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, nil, err
	}
	discards, err := s.planning.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	held = domain.StudyHeldIdentities(reports)
	discarded = domain.StudyDiscardedIdentities(discards)
	return held, discarded, nil
}

// currentStudyMaterial reads the learner's current material, replacing that of a
// word not yet introduced whose sentence an Analysis update changed, and starts
// a refresh for a word in study whose sentence changed (ADR 0154). It reads
// every material's place in the current analysis once, so planning costs one
// set-based read rather than two per word. It also names the words whose kept
// material lies outside Read text (ADR 0178 §6).
func (s *Service) currentStudyMaterial(ctx context.Context, owner, language string, progress []domain.StudyProgress) ([]domain.StudyMaterial, map[domain.StudyItem]bool, error) {
	material, err := s.materialRead.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	sentences, err := s.materialRead.ListStudyMaterialSentences(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	read, err := s.materialRead.StudyReadText(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	material, outsideReadText, err := s.refreshNotIntroducedMaterial(ctx, owner, progress, material, sentences, readText(read))
	if err != nil {
		return nil, nil, err
	}
	if err := s.refreshStudyMaterial(ctx, owner, language, progress, material, sentences); err != nil {
		return nil, nil, err
	}
	return material, outsideReadText, nil
}

// refreshNotIntroducedMaterial supersedes the current material of an item not
// yet in study whose sentence an Analysis update changed or, for an Idiom, now
// lies outside Read text, so it is prepared again like a new item, and moves one
// whose sentence is unchanged onto the new analysis. A word's material outside
// Read text is kept until the learner meets the word elsewhere, so Primer
// material prepared from unread text survives (ADR 0178 §6). An item in study
// keeps its material here and is refreshed separately (ADR 0154 §3); an Idiom is
// left as it is while its language's switch is off (ADR 0154 §7). An occurrence
// the stored material cannot locate, or one the current analysis no longer
// holds, is left to the correction check. It returns the material that is still
// current, and the words whose kept material lies outside Read text, which take
// no place in the new-word preparation window.
func (s *Service) refreshNotIntroducedMaterial(ctx context.Context, owner string, progress []domain.StudyProgress, material []domain.StudyMaterial, sentences map[string]persistence.StudyMaterialSentence, read readText) ([]domain.StudyMaterial, map[domain.StudyItem]bool, error) {
	inStudy := make(map[domain.StudyItem]struct{}, len(progress))
	for _, item := range progress {
		// An untouched legacy batch row is not yet in study: its obsolete
		// material may be refreshed or prepared again like a new word's
		// (ADR 0193 §10).
		if !domain.StudyNewWordProgressBlocks(item) {
			continue
		}
		inStudy[item.StudyItem] = struct{}{}
	}
	// One read of what the learner has met decides every word whose material
	// now lies outside Read text, so keeping them costs no per-word query.
	keptOutside, err := keepUnreadMaterial(ctx, s.materialRead, owner, s.unreadMaterials(material, inStudy, sentences, read))
	if err != nil {
		return nil, nil, err
	}
	kept := make([]domain.StudyMaterial, 0, len(material))
	for _, item := range material {
		if _, studied := inStudy[item.StudyItem]; studied || !s.refreshActive(item.StudyItem) {
			kept = append(kept, item)
			continue
		}
		keep, err := s.keepNotIntroduced(ctx, owner, item, sentences[item.ID], keptOutside, read)
		if err != nil {
			return nil, nil, err
		}
		if keep {
			kept = append(kept, item)
		}
	}
	outsideReadText := studyOutsideReadText(kept, keptOutside)
	return kept, outsideReadText, nil
}

// studyOutsideReadText names the words whose kept material lies outside Read
// text: they take no place in the new-word preparation window, because they
// cannot be offered until the learner reads their sentence (ADR 0178 §6).
func studyOutsideReadText(kept []domain.StudyMaterial, keptOutside map[string]bool) map[domain.StudyItem]bool {
	outside := make(map[domain.StudyItem]bool, len(keptOutside))
	for _, item := range kept {
		if keptOutside[item.ID] {
			outside[item.StudyItem] = true
		}
	}
	return outside
}

// unreadMaterials selects the items keeping an unmet word's material decides:
// those not in study, whose language lets Study refresh them, and whose current
// occurrence lies outside Read text.
func (s *Service) unreadMaterials(material []domain.StudyMaterial, inStudy map[domain.StudyItem]struct{}, sentences map[string]persistence.StudyMaterialSentence, read readText) []unreadMaterial {
	outside := make([]unreadMaterial, 0)
	for _, item := range material {
		if _, studied := inStudy[item.StudyItem]; studied || !s.refreshActive(item.StudyItem) {
			continue
		}
		sentence := sentences[item.ID]
		if unreadOutsideReadText(sentence, read) {
			outside = append(outside, unreadMaterial{material: item, sentence: sentence})
		}
	}
	return outside
}

// keepNotIntroduced applies one not-yet-introduced material's change: a
// material the learner gave no reason to replace is kept, and a word the
// learner met elsewhere was already superseded so it is prepared again.
func (s *Service) keepNotIntroduced(ctx context.Context, owner string, item domain.StudyMaterial, sentence persistence.StudyMaterialSentence, keptOutside map[string]bool, read readText) (bool, error) {
	if unreadOutsideReadText(sentence, read) && !keptOutside[item.ID] {
		return false, nil
	}
	return s.refreshNotIntroducedOne(ctx, owner, item, sentence)
}

// unreadMaterial is one item's current Study material whose sentence lies
// outside Read text, with the sentence holding its occurrence.
type unreadMaterial struct {
	material domain.StudyMaterial
	sentence persistence.StudyMaterialSentence
}

// unreadOutsideReadText reports whether the current analysis holds the
// material's occurrence in a sentence outside its Book's Read text. An
// occurrence the current analysis does not hold is left to the correction
// check, so it is not one of them.
func unreadOutsideReadText(sentence persistence.StudyMaterialSentence, read readText) bool {
	return sentence.Current.BookID != "" && !read.inReadText(sentence.Current.BookID, sentence.CurrentBookStartOffset)
}

// unreadMaterialStore is the store surface that keeping an unmet word's
// material needs: what the learner has met, and the one write that replaces a
// material.
type unreadMaterialStore interface {
	IdentityEncounters(ctx context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error)
	SupersedeStudyMaterial(ctx context.Context, owner, materialID string) error
}

// keepUnreadMaterial applies ADR 0178 §6 to the items whose material lies
// outside Read text: a word the learner has met at another sentence is prepared
// again from it, and every other word keeps its material. An Idiom prepares
// again from Read text as before, since priming never prepares one. It reports
// which materials are kept. A material another request replaced meanwhile is
// not kept and is not an error.
func keepUnreadMaterial(ctx context.Context, store unreadMaterialStore, owner string, items []unreadMaterial) (map[string]bool, error) {
	kept := make(map[string]bool, len(items))
	identities := make([]domain.LookupIdentity, 0, len(items))
	for _, item := range items {
		if item.material.IsIdiom() {
			continue
		}
		identities = append(identities, encounterIdentityOf(item.material.StudyItem))
	}
	var met map[domain.LookupIdentity]domain.EncounterStats
	if len(identities) > 0 {
		var err error
		if met, err = store.IdentityEncounters(ctx, owner, identities); err != nil {
			return nil, err
		}
	}
	for _, item := range items {
		own := domain.EncounterOccurrenceKey{
			BookID: item.sentence.Current.BookID, UnitID: item.sentence.Current.UnitID,
			Start: item.sentence.Current.StartOffset, End: item.sentence.Current.EndOffset,
		}
		if !item.material.IsIdiom() && domain.StudyKeepsUnreadMaterial(own, metOccurrences(met[encounterIdentityOf(item.material.StudyItem)].OccurrenceLast)) {
			kept[item.material.ID] = true
			continue
		}
		if err := store.SupersedeStudyMaterial(ctx, owner, item.material.ID); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
	}
	return kept, nil
}

// metOccurrences lists the occurrences a history of when each was last met
// names.
func metOccurrences(last map[domain.EncounterOccurrenceKey]time.Time) []domain.EncounterOccurrenceKey {
	occurrences := make([]domain.EncounterOccurrenceKey, 0, len(last))
	for occurrence := range last {
		occurrences = append(occurrences, occurrence)
	}
	return occurrences
}

// refreshNotIntroducedOne applies one not-yet-introduced material's change: an
// unchanged sentence moves it to the new analysis, a changed one is superseded
// for preparation, and anything else is kept.
func (s *Service) refreshNotIntroducedOne(ctx context.Context, owner string, item domain.StudyMaterial, sentence persistence.StudyMaterialSentence) (bool, error) {
	ref, action, holds := studySentenceChange(item, sentence, sentence.Current.AnalysisRunID != "")
	if !holds || action == domain.StudyRefreshNone {
		return true, nil
	}
	if action == domain.StudyRefreshRelocate {
		err := s.refresh.RelocateStudyMaterial(ctx, owner, item.ID, ref)
		if errors.Is(err, domain.ErrNotFound) {
			return true, nil // another request replaced it meanwhile
		}
		return true, err
	}
	if err := s.refresh.SupersedeStudyMaterial(ctx, owner, item.ID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return false, nil // another request replaced it meanwhile
		}
		return false, err
	}
	return false, nil
}

// studySentenceChange compares the material's stored sentence with the one that
// holds the same token in the Book's current analysis, returning that occurrence
// and what it needs (ADR 0154). found is false when the current analysis does
// not hold the token and the correction check owns it.
func studySentenceChange(material domain.StudyMaterial, sentence persistence.StudyMaterialSentence, found bool) (domain.StudyOccurrenceRef, domain.StudyRefreshAction, bool) {
	if material.State != domain.StudyMaterialReady || material.BookID == "" || !found {
		return domain.StudyOccurrenceRef{}, domain.StudyRefreshNone, false
	}
	ref, action := domain.ReviewStudySentence(domain.StudySentenceEvidence{
		Source: sentence.Source, Current: sentence.Current,
		Sentence: material.Sentence, CurrentSentence: sentence.CurrentSentence,
	})
	return ref, action, true
}

// refreshActive reports whether an item may be refreshed after an Analysis
// update: always for a word, and for an Idiom only while its language's idiom
// switch is on (ADR 0154 §7). With the switch off an Idiom keeps its material
// as it is, as no replacement could be prepared.
func (s *Service) refreshActive(item domain.StudyItem) bool {
	return !item.IsIdiom() || s.idioms.active(item.Language)
}

// refreshStudyMaterial starts a refresh for each word in study whose sentence an
// Analysis update changed, and leaves the earlier material current until the
// replacement is ready (ADR 0154 §3–4). A sentence the learner retired as an
// unsuitable context starts no refresh and discards one already in flight. A
// failed refresh is only tried again when its evidence or dictionary changes.
func (s *Service) refreshStudyMaterial(ctx context.Context, owner, language string, progress []domain.StudyProgress, material []domain.StudyMaterial, sentences map[string]persistence.StudyMaterialSentence) error {
	if len(progress) == 0 {
		return nil
	}
	current := make(map[domain.StudyItem]domain.StudyMaterial, len(material))
	for _, item := range material {
		current[item.StudyItem] = item
	}
	refreshes, err := s.materialRead.ListStudyRefreshes(ctx, owner, language)
	if err != nil {
		return err
	}
	inFlight := make(map[string]domain.StudyRefresh, len(refreshes))
	for _, refresh := range refreshes {
		inFlight[refresh.MaterialID] = refresh
	}
	pin := s.currentDictionaryPin(language)
	for _, word := range progress {
		if err := s.refreshWordMaterial(ctx, owner, word, current, inFlight, sentences, pin); err != nil {
			return err
		}
	}
	return nil
}

// refreshWordMaterial starts, re-enqueues or discards one word's refresh. An
// Idiom is refreshed from the same matched tokens in its new sentence, while
// its language's switch is on (ADR 0154 §7). An occurrence the current evidence
// no longer resolves to the item starts no refresh: the correction check owns
// it, and any replacement already preparing that occurrence is discarded.
func (s *Service) refreshWordMaterial(ctx context.Context, owner string, word domain.StudyProgress, current map[domain.StudyItem]domain.StudyMaterial, inFlight map[string]domain.StudyRefresh, sentences map[string]persistence.StudyMaterialSentence, pin string) error {
	if word.Withdrawn || word.Held || !s.refreshActive(word.StudyItem) {
		return nil
	}
	existing, ok := current[word.StudyItem]
	if !ok || existing.State != domain.StudyMaterialReady {
		return nil // the correction check decides a word with no usable material
	}
	sentence, found := sentences[existing.ID]
	refresh, refreshing := inFlight[existing.ID]
	if !found || !domain.StudyOccurrenceIdentifies(existing.StudyItem, sentence.Excluded, sentence.EffectiveLemma, sentence.UPOS) {
		return s.discardRefresh(ctx, owner, refresh, refreshing)
	}
	ref, action, _ := studySentenceChange(existing, sentence, found)
	if action == domain.StudyRefreshRelocate {
		if err := s.refresh.RelocateStudyMaterial(ctx, owner, existing.ID, ref); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		return nil
	}
	if action != domain.StudyRefreshRefresh {
		return nil
	}
	retired, err := s.refresh.ListRetiredStudyOccurrencesOfWord(ctx, owner, word.StudyItem)
	if err != nil {
		return err
	}
	if !refreshAllowed(retired, ref) {
		return s.discardRefresh(ctx, owner, refresh, refreshing)
	}
	return s.startRefresh(ctx, owner, word.StudyItem, existing.ID, ref, refresh, refreshing, s.pinOf(word.StudyItem, pin))
}

// discardRefresh drops a replacement that the current evidence can never use,
// keeping the earlier material.
func (s *Service) discardRefresh(ctx context.Context, owner string, refresh domain.StudyRefresh, refreshing bool) error {
	if !refreshing {
		return nil
	}
	if err := s.refresh.DeleteStudyRefresh(ctx, owner, refresh.ID); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	return nil
}

// startRefresh reserves the word's refresh and its job, or re-enqueues a pending
// one and leaves a failed one alone until its evidence or dictionary changes.
func (s *Service) startRefresh(ctx context.Context, owner string, identity domain.StudyItem, refreshOf string, ref domain.StudyOccurrenceRef, refresh domain.StudyRefresh, refreshing bool, pin string) error {
	if refreshing && refresh.State == domain.StudyMaterialReady {
		return nil // completion ran before this; the next plan applies it
	}
	if refreshing && !refreshRetryNeeded(refresh, ref, pin) {
		if refresh.State != domain.StudyMaterialPending {
			return nil
		}
		return s.enqueueWord(ctx, owner, identity, refresh.ID, false)
	}
	outdated := ""
	if refreshing {
		outdated = refresh.ID
	}
	return s.enqueueRefresh(ctx, owner, identity, refreshOf, ref, outdated)
}

// refreshAllowed reports whether the changed occurrence may start a refresh:
// its sentence must not be one the learner retired as an unsuitable context.
func refreshAllowed(retired []domain.StudyOccurrenceRef, current domain.StudyOccurrenceRef) bool {
	return !domain.RetiredStudyOccurrence(retired, current)
}

// refreshRetryNeeded reports whether a failed refresh may be tried again: its
// dictionary changed, or the pinned occurrence is no longer the one the attempt
// saw. A pending refresh still has its job.
func refreshRetryNeeded(refresh domain.StudyRefresh, current domain.StudyOccurrenceRef, pin string) bool {
	if refresh.State == domain.StudyMaterialPending {
		return false
	}
	return refresh.RetriesAgainstDictionary(pin) || refresh.EvidenceFingerprint != domain.StudyEvidenceFingerprint([]domain.StudyOccurrenceRef{current})
}

// enqueueRefresh reserves the word's refresh record, discarding an outdated one
// first, and inserts its preparation job in the same transaction.
func (s *Service) enqueueRefresh(ctx context.Context, owner string, identity domain.StudyItem, refreshOf string, ref domain.StudyOccurrenceRef, outdatedID string) (err error) {
	tx, err := s.refresh.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if outdatedID != "" {
		if err := s.refresh.DeleteStudyRefreshTx(ctx, tx, owner, outdatedID); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
	}
	id, created, err := s.refresh.ReserveStudyRefreshTx(ctx, tx, owner, identity, refreshOf, ref)
	if err != nil {
		return err
	}
	if !created {
		return nil
	}
	if _, err := s.client.InsertTx(ctx, tx, PrepareMaterialArgs{OwnerID: owner, MaterialID: id}, &river.InsertOpts{
		Queue: Queue, MaxAttempts: maxPreparationAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true},
	}); err != nil {
		return fmt.Errorf("enqueue study refresh preparation: %w", err)
	}
	return tx.Commit(ctx)
}

// prepareTargets enqueues each target whose material is not ready. A word
// skipped for having no dictionary entry against another pin is made pending
// again first, so it is prepared against the dictionary now loaded. A word left
// waiting for text outside Read text is skipped while the reading evidence is
// what its attempt saw (spec #3261, issue #3314); one whose
// evidence changed is enqueued again, and its recorded evidence is cleared so
// it counts as in progress until the job records a new outcome (issue #3315).
func (s *Service) prepareTargets(ctx context.Context, owner string, targets []domain.StudyCandidate, current map[domain.StudyItem]domain.StudyMaterial, pinOf func(domain.StudyItem) string, readingEvidence string) error {
	for _, target := range targets {
		existing, ok := current[target.StudyItem]
		if ok && existing.State == domain.StudyMaterialReady {
			continue
		}
		if err := s.reopenNoDictionaryEntry(ctx, owner, existing, pinOf(target.StudyItem)); err != nil {
			return err
		}
		if ok && existing.WaitingOnReading(readingEvidence) {
			continue
		}
		if err := s.enqueueWord(ctx, owner, target.StudyItem, existing.ID, existing.ReadingEvidenceFingerprint != ""); err != nil {
			return err
		}
	}
	return nil
}

// reopenNoDictionaryEntry makes a word omitted against another dictionary pin
// pending again, so it is prepared against the dictionary now loaded. A word
// with material that is not such an omission, or one omitted against the current
// pin, is left alone.
func (s *Service) reopenNoDictionaryEntry(ctx context.Context, owner string, existing domain.StudyMaterial, pin string) error {
	if !existing.RetriesAgainstDictionary(pin) {
		return nil
	}
	// A missing record means the omission was settled again meanwhile.
	if err := s.materialRead.ReopenStudyMaterialNoDictionaryEntry(ctx, owner, existing.ID, pin); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	return nil
}

// firstMaterialLeadTime is how long before a migrated word comes due its first
// Study material is prepared.
const firstMaterialLeadTime = 48 * time.Hour

// enqueueReintroductions prepares new material for the words in study whose
// material a correction replaced, so a due review is re-introduced in a sentence
// that belongs to the word. A word withdrawn by a correction waits. A word
// migrated from Known vocabulary gets its first material only when it is about
// to come due (firstMaterialLeadTime), so a migration of thousands of words
// queues no thousands of provider jobs at once. An Idiom gets no new material
// while its language's idiom switch is off: KeepIdiomReviewable returns it to
// its last material instead (#3143).
func (s *Service) enqueueReintroductions(ctx context.Context, owner string, progress []domain.StudyProgress, current map[domain.StudyItem]domain.StudyMaterial, now time.Time, readingEvidence string) error {
	for _, item := range progress {
		existing, ok := current[item.StudyItem]
		if !s.reintroductionDue(item, existing, ok, now) {
			continue
		}
		if ok && existing.WaitingOnReading(readingEvidence) {
			continue
		}
		if err := s.enqueueWord(ctx, owner, item.StudyItem, existing.ID, false); err != nil {
			return err
		}
	}
	return nil
}

// reintroductionDue reports whether a word in study needs its material prepared
// now, before the waiting rule is applied: it must not be withdrawn, its
// material must be missing or pending, an Idiom's switch must be on, and a
// migrated word's first material waits until it is about to come due.
func (s *Service) reintroductionDue(item domain.StudyProgress, existing domain.StudyMaterial, hasMaterial bool, now time.Time) bool {
	if item.Withdrawn || (hasMaterial && existing.State != domain.StudyMaterialPending) {
		return false
	}
	if item.IsIdiom() && !s.idioms.active(item.Language) {
		return false
	}
	if item.AwaitingFirstMaterial && item.Memory.Due.After(now.Add(firstMaterialLeadTime)) {
		return false
	}
	return true
}

// enqueueWord reserves the word's pending record, unless existingID names one,
// and inserts its preparation job in the same transaction.
func (s *Service) enqueueWord(ctx context.Context, owner string, identity domain.StudyItem, existingID string, clearReadingEvidence bool) (err error) {
	tx, err := s.material.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	id, enqueue, err := s.resolveStudyMaterialTx(ctx, tx, owner, identity, existingID, clearReadingEvidence)
	if err != nil {
		return err
	}
	if !enqueue {
		return nil
	}
	// A completed job must not stop a later plan from enqueueing a word again:
	// a word whose only passing sentences were unread stays pending and is tried
	// again when the Reading position moves (spec #3261). A live job still
	// coalesces.
	if _, err := s.client.InsertTx(ctx, tx, PrepareMaterialArgs{OwnerID: owner, MaterialID: id}, &river.InsertOpts{
		Queue: Queue, MaxAttempts: maxPreparationAttempts,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveUniqueStates},
	}); err != nil {
		return fmt.Errorf("enqueue study material preparation: %w", err)
	}
	return tx.Commit(ctx)
}

// resolveStudyMaterialTx returns the pending material id to enqueue a job for.
// With no existing id it reserves a record, reporting false when another caller
// already reserved one. With an existing id, a retried preparation first clears
// the reading evidence its previous attempt recorded.
func (s *Service) resolveStudyMaterialTx(ctx context.Context, tx pgx.Tx, owner string, identity domain.StudyItem, existingID string, clearReadingEvidence bool) (string, bool, error) {
	if existingID == "" {
		reserved, created, err := s.material.ReserveStudyMaterialTx(ctx, tx, owner, identity)
		if err != nil {
			return "", false, err
		}
		if !created {
			return "", false, nil
		}
		return reserved, true, nil
	}
	if clearReadingEvidence {
		// The retry is in progress now: until its job records a new outcome it
		// counts in the preparation window, even if the reading evidence returns
		// to what it was when the item first waited (issue #3315).
		if err := s.material.ClearStudyMaterialReadingEvidenceTx(ctx, tx, owner, existingID); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return "", false, err
		}
	}
	return existingID, true, nil
}
