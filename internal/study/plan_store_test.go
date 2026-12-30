package study

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"
)

// unexercisedSeamStore answers every Study seam a test does not exercise with an
// immediate failure naming the seam. planStore and withdrawnReviewStore embed it
// and override the methods their tests exercise, so NewService can wire one
// store value to every seam while a test that strays still fails loudly.
type unexercisedSeamStore struct{}

// unexercisedSeam names the seam a test reached by mistake.
func unexercisedSeam(seam string) string {
	return "study test harness: test reached unexercised seam " + seam
}

func (unexercisedSeamStore) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	panic(unexercisedSeam("ReportStore.GetStudyMaterial"))
}

func (unexercisedSeamStore) StudyOccurrenceLocator(context.Context, string, domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
	panic(unexercisedSeam("CorrectionStore.StudyOccurrenceLocator"))
}

func (unexercisedSeamStore) FindStudyOccurrences(context.Context, string, domain.StudyItem, domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	panic(unexercisedSeam("CorrectionStore.FindStudyOccurrences"))
}

func (unexercisedSeamStore) ListStudyOccurrences(context.Context, string, domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	panic(unexercisedSeam("CorrectionStore.ListStudyOccurrences"))
}

func (unexercisedSeamStore) SetStudyWordWithdrawn(context.Context, string, string, bool, time.Time) error {
	panic(unexercisedSeam("CorrectionStore.SetStudyWordWithdrawn"))
}

func (unexercisedSeamStore) StudyOccurrenceState(context.Context, string, string, domain.StudyOccurrenceRef) (domain.StudyOccurrenceState, error) {
	panic(unexercisedSeam("ReportStore.StudyOccurrenceState"))
}

func (unexercisedSeamStore) ListOpenWrongWordReportsForBook(context.Context, string, string) ([]domain.StudyReport, error) {
	panic(unexercisedSeam("ReportStore.ListOpenWrongWordReportsForBook"))
}

func (unexercisedSeamStore) EndStudyReport(context.Context, string, string, domain.StudyReportEnd, time.Time) error {
	panic(unexercisedSeam("ReportStore.EndStudyReport"))
}

func (unexercisedSeamStore) ListStudyIdiomCandidates(context.Context, string, string, string) ([]domain.StudyCandidate, int64, error) {
	panic(unexercisedSeam("plannerStreamStore.ListStudyIdiomCandidates"))
}

func (unexercisedSeamStore) ListStudyEffectiveTokens(context.Context, string, string, string, string, []int64) (map[int64][]analyzer.Token, error) {
	panic(unexercisedSeam("idiomReviewReadStore.ListStudyEffectiveTokens"))
}

func (unexercisedSeamStore) ListStudyIdiomSentenceRefs(context.Context, string, string, string, []string) ([]persistence.StudyIdiomSentenceRef, error) {
	panic(unexercisedSeam("idiomReviewReadStore.ListStudyIdiomSentenceRefs"))
}

func (unexercisedSeamStore) StudyOccurrenceSentence(context.Context, string, domain.StudyOccurrenceRef) (domain.StudySentence, error) {
	panic(unexercisedSeam("idiomReviewReadStore.StudyOccurrenceSentence"))
}

func (unexercisedSeamStore) RestoreStudyMaterial(context.Context, string, domain.StudyProgress) error {
	panic(unexercisedSeam("idiomReviewWriteStore.RestoreStudyMaterial"))
}

func (unexercisedSeamStore) ListStudyReviewContexts(context.Context, string, string, string) ([]domain.ReviewContext, error) {
	panic(unexercisedSeam("plannerReviewContextStore.ListStudyReviewContexts"))
}

func (unexercisedSeamStore) ListStudyReviewContextScans(context.Context, string, string) ([]domain.ReviewContextScan, error) {
	panic(unexercisedSeam("plannerReviewContextStore.ListStudyReviewContextScans"))
}

func (unexercisedSeamStore) StudyCorpusChangedAt(context.Context, string, string) (time.Time, error) {
	panic(unexercisedSeam("plannerReviewContextStore.StudyCorpusChangedAt"))
}

func (unexercisedSeamStore) LockStudyPlannerTriggerTx(context.Context, pgx.Tx, string, string) error {
	panic(unexercisedSeam("plannerTriggerStore.LockStudyPlannerTriggerTx"))
}

func (unexercisedSeamStore) WaitingStudyJobTx(context.Context, pgx.Tx, string, []string, string, string) (bool, error) {
	panic(unexercisedSeam("plannerTriggerStore.WaitingStudyJobTx"))
}

func (unexercisedSeamStore) ListStudyPlanningTargets(context.Context) ([]persistence.StudyPlanningTarget, error) {
	panic(unexercisedSeam("plannerTargetStore.ListStudyPlanningTargets"))
}

func (unexercisedSeamStore) EnsureStudyDayPlan(context.Context, string, string, time.Time) (domain.StudyDayPlan, error) {
	panic(unexercisedSeam("studyDayPlanStore.EnsureStudyDayPlan"))
}

func (unexercisedSeamStore) SwapStaleStudyDayPlanNewWord(context.Context, string, string, string, time.Time) (domain.StudyDayPlanItem, bool, error) {
	panic(unexercisedSeam("studyDayPlanStore.SwapStaleStudyDayPlanNewWord"))
}

func (unexercisedSeamStore) PresentStudyDayPlanNewWord(context.Context, string, string, string, time.Time) (domain.StudyCard, error) {
	panic(unexercisedSeam("studyDayPlanStore.PresentStudyDayPlanNewWord"))
}

func (unexercisedSeamStore) SetStudyNewWordsPerDay(context.Context, string, string, domain.StudyNewWordsPerDay, time.Time) error {
	panic(unexercisedSeam("studyDayPlanStore.SetStudyNewWordsPerDay"))
}

func (unexercisedSeamStore) ChangeStudyNewWordsPerDay(context.Context, string, string, domain.StudyNewWordsPerDay, time.Time) (domain.StudyNewWordsPerDay, error) {
	panic(unexercisedSeam("studyDayPlanStore.ChangeStudyNewWordsPerDay"))
}

func (unexercisedSeamStore) SetStudyStatusAndReplan(context.Context, string, string, domain.StudyStatus, time.Time) error {
	panic(unexercisedSeam("studyDayPlanStore.SetStudyStatusAndReplan"))
}

func (unexercisedSeamStore) ChangeStudyStatus(context.Context, string, string, domain.StudyStatus, time.Time) (domain.StudyStatus, error) {
	panic(unexercisedSeam("studyDayPlanStore.ChangeStudyStatus"))
}

func (unexercisedSeamStore) StudyReviewForecast(context.Context, string, string, time.Time) (int, error) {
	panic(unexercisedSeam("studyDayPlanStore.StudyReviewForecast"))
}

func (unexercisedSeamStore) WithStudyIdioms(func(string) bool, string) {
	panic(unexercisedSeam("studyDayPlanStore.WithStudyIdioms"))
}

func (unexercisedSeamStore) Begin(context.Context) (pgx.Tx, error) {
	panic(unexercisedSeam("plannerRefreshStore.Begin"))
}

func (unexercisedSeamStore) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	panic(unexercisedSeam("ReportStore.ListOpenStudyReports"))
}

func (unexercisedSeamStore) CompleteStudyRefreshes(context.Context, string, string, time.Time) error {
	panic(unexercisedSeam("plannerRefreshStore.CompleteStudyRefreshes"))
}

func (unexercisedSeamStore) GetStudyStream(context.Context, string, string) (domain.StudyStream, error) {
	panic(unexercisedSeam("plannerStreamStore.GetStudyStream"))
}

func (unexercisedSeamStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	panic(unexercisedSeam("plannerStreamStore.ListStudyProgress"))
}

func (unexercisedSeamStore) ListCurrentStudyMaterial(context.Context, string, string) ([]domain.StudyMaterial, error) {
	panic(unexercisedSeam("plannerMaterialReadStore.ListCurrentStudyMaterial"))
}

func (unexercisedSeamStore) ListStudyMaterialSentences(context.Context, string, string) (map[string]persistence.StudyMaterialSentence, error) {
	panic(unexercisedSeam("plannerMaterialReadStore.ListStudyMaterialSentences"))
}

func (unexercisedSeamStore) StudyReadText(context.Context, string, string) ([]domain.StudyBookReadText, error) {
	panic(unexercisedSeam("readTextStore.StudyReadText"))
}

func (unexercisedSeamStore) StudyCurrentAnalyses(context.Context, string, string) ([]domain.StudyAnalysisRef, error) {
	panic(unexercisedSeam("readingEvidenceReader.StudyCurrentAnalyses"))
}

func (unexercisedSeamStore) SupersedeStudyMaterial(context.Context, string, string) error {
	panic(unexercisedSeam("CorrectionStore.SupersedeStudyMaterial"))
}

func (unexercisedSeamStore) SupersedeUnintroducedStudyMaterial(context.Context, string, string) (bool, error) {
	panic(unexercisedSeam("plannerRefreshStore.SupersedeUnintroducedStudyMaterial"))
}

func (unexercisedSeamStore) RelocateStudyMaterial(context.Context, string, string, domain.StudyOccurrenceRef) error {
	panic(unexercisedSeam("CorrectionStore.RelocateStudyMaterial"))
}

func (unexercisedSeamStore) ListStudyDiscards(context.Context, string, string) ([]domain.StudyDiscard, error) {
	panic(unexercisedSeam("plannerStreamStore.ListStudyDiscards"))
}

func (unexercisedSeamStore) StudyLanguageStatuses(context.Context, string) (map[string]domain.StudyStatus, error) {
	panic(unexercisedSeam("plannerStreamStore.StudyLanguageStatuses"))
}

func (unexercisedSeamStore) StudyFrequencyTable(string) domain.StudyFrequencyTable {
	panic(unexercisedSeam("plannerStreamStore.StudyFrequencyTable"))
}

func (unexercisedSeamStore) ListStudyFrequencyForms(context.Context, string, string, []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	panic(unexercisedSeam("plannerStreamStore.ListStudyFrequencyForms"))
}

func (unexercisedSeamStore) ListStudyRefreshes(context.Context, string, string) ([]domain.StudyRefresh, error) {
	panic(unexercisedSeam("plannerMaterialReadStore.ListStudyRefreshes"))
}

func (unexercisedSeamStore) ListRetiredStudyOccurrencesOfWord(context.Context, string, domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	panic(unexercisedSeam("plannerRefreshStore.ListRetiredStudyOccurrencesOfWord"))
}

func (unexercisedSeamStore) DeleteStudyRefresh(context.Context, string, string) error {
	panic(unexercisedSeam("plannerRefreshStore.DeleteStudyRefresh"))
}

func (unexercisedSeamStore) DeleteStudyRefreshTx(context.Context, pgx.Tx, string, string) error {
	panic(unexercisedSeam("plannerRefreshStore.DeleteStudyRefreshTx"))
}

func (unexercisedSeamStore) ReserveStudyMaterialTx(context.Context, pgx.Tx, string, domain.StudyItem) (string, bool, error) {
	panic(unexercisedSeam("plannerMaterialStore.ReserveStudyMaterialTx"))
}

func (unexercisedSeamStore) ReserveStudyRefreshTx(context.Context, pgx.Tx, string, domain.StudyItem, string, domain.StudyOccurrenceRef) (string, bool, error) {
	panic(unexercisedSeam("plannerRefreshStore.ReserveStudyRefreshTx"))
}

func (unexercisedSeamStore) ClearStudyMaterialReadingEvidenceTx(context.Context, pgx.Tx, string, string) error {
	panic(unexercisedSeam("plannerMaterialStore.ClearStudyMaterialReadingEvidenceTx"))
}

func (unexercisedSeamStore) ReopenStudyMaterialNoDictionaryEntry(context.Context, string, string, string) error {
	panic(unexercisedSeam("plannerMaterialReadStore.ReopenStudyMaterialNoDictionaryEntry"))
}

// planStore is an in-memory store for the planner's decisions. It embeds
// unexercisedSeamStore so a seam a test does not exercise panics with its name
// rather than answering with an empty value. It records every write, so a test
// asserts what the planner decided and nothing about how a database stores it.
type planStore struct {
	unexercisedSeamStore

	stream      domain.StudyStream
	statuses    map[string]domain.StudyStatus
	statusesErr error
	table       domain.StudyFrequencyTable
	forms       map[domain.StudyItem][]string
	progress    []domain.StudyProgress
	// progressByLanguage, when set, answers ListStudyProgress per language
	// instead of returning progress for every language.
	progressByLanguage map[string][]domain.StudyProgress
	targets            []persistence.StudyPlanningTarget
	targetsErr         error
	waiting            map[string]bool
	material           []domain.StudyMaterial
	sentences          map[string]persistence.StudyMaterialSentence
	read               []domain.StudyBookReadText
	analyses           []domain.StudyAnalysisRef
	refreshes          []domain.StudyRefresh
	retired            []domain.StudyOccurrenceRef

	// The Review-context reads and the transaction failures tests inject.
	contexts        []domain.ReviewContext
	scans           []domain.ReviewContextScan
	corpusChangedAt time.Time
	beginErr        error
	commitErr       error

	// The writes the planner made.
	superseded        []string
	relocated         map[string]domain.StudyOccurrenceRef
	reopened          []string
	clearedEvidence   []string
	discardedRefresh  []string
	reservedWords     []domain.StudyItem
	reservedRefreshes []reservedRefresh
	txs               []*recordingTx
	inserted          []string

	// Failures the tests inject into the material reads and writes.
	materialListErr error
	sentencesErr    error
	readTextErr     error
	refreshesErr    error
	reserveErr      error
	notReserved     bool
	clearErr        error
	supersedeErr    error
	// introducedAtWrite are words whose progress a learner created after the
	// planner read progress, before the conditional material write.
	introducedAtWrite []domain.StudyItem
}

// reservedRefresh is a refresh the planner reserved.
type reservedRefresh struct {
	identity  domain.StudyItem
	refreshOf string
	ref       domain.StudyOccurrenceRef
}

func (s *planStore) Begin(context.Context) (pgx.Tx, error) {
	if s.beginErr != nil {
		return nil, s.beginErr
	}
	tx := &recordingTx{commitErr: s.commitErr}
	s.txs = append(s.txs, tx)
	return tx, nil
}

func (s *planStore) ListStudyReviewContexts(_ context.Context, _, _, progressID string) ([]domain.ReviewContext, error) {
	var contexts []domain.ReviewContext
	for _, item := range s.contexts {
		if progressID == "" || item.ProgressID == progressID {
			contexts = append(contexts, item)
		}
	}
	return contexts, nil
}

func (s *planStore) ListStudyReviewContextScans(context.Context, string, string) ([]domain.ReviewContextScan, error) {
	return s.scans, nil
}

func (s *planStore) StudyCorpusChangedAt(context.Context, string, string) (time.Time, error) {
	return s.corpusChangedAt, nil
}

// WithStudyIdioms accepts the idiom switch WithIdioms hands the day-plan store.
// Planning reads the switch from the Service, so the fake keeps nothing.
func (s *planStore) WithStudyIdioms(func(string) bool, string) {}

func (s *planStore) ListStudyPlanningTargets(context.Context) ([]persistence.StudyPlanningTarget, error) {
	if s.targetsErr != nil {
		return nil, s.targetsErr
	}
	return s.targets, nil
}

func (s *planStore) LockStudyPlannerTriggerTx(context.Context, pgx.Tx, string, string) error {
	return nil
}

func (s *planStore) WaitingStudyJobTx(_ context.Context, _ pgx.Tx, kind string, _ []string, owner, language string) (bool, error) {
	return s.waiting[waitingJobKey(kind, owner, language)], nil
}

// markWaiting records that a job of kind is waiting for the owner and language,
// so a later coalesced trigger is absorbed by it.
func (s *planStore) markWaiting(kind, owner, language string) {
	if s.waiting == nil {
		s.waiting = map[string]bool{}
	}
	s.waiting[waitingJobKey(kind, owner, language)] = true
}

func waitingJobKey(kind, owner, language string) string {
	return kind + ":" + owner + ":" + language
}

func (s *planStore) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	return nil, nil
}

func (s *planStore) CompleteStudyRefreshes(context.Context, string, string, time.Time) error {
	return nil
}

func (s *planStore) GetStudyStream(context.Context, string, string) (domain.StudyStream, error) {
	return s.stream, nil
}

func (s *planStore) ListStudyIdiomCandidates(context.Context, string, string, string) ([]domain.StudyCandidate, int64, error) {
	return nil, 0, nil
}

func (s *planStore) ListStudyProgress(_ context.Context, _, language string) ([]domain.StudyProgress, error) {
	if s.progressByLanguage != nil {
		return s.progressByLanguage[language], nil
	}
	return s.progress, nil
}

func (s *planStore) ListCurrentStudyMaterial(context.Context, string, string) ([]domain.StudyMaterial, error) {
	if s.materialListErr != nil {
		return nil, s.materialListErr
	}
	current := make([]domain.StudyMaterial, 0, len(s.material))
	for _, item := range s.material {
		if !slices.Contains(s.superseded, item.ID) {
			current = append(current, item)
		}
	}
	return current, nil
}

func (s *planStore) ListStudyMaterialSentences(context.Context, string, string) (map[string]persistence.StudyMaterialSentence, error) {
	if s.sentencesErr != nil {
		return nil, s.sentencesErr
	}
	return s.sentences, nil
}

func (s *planStore) StudyReadText(context.Context, string, string) ([]domain.StudyBookReadText, error) {
	if s.readTextErr != nil {
		return nil, s.readTextErr
	}
	return s.read, nil
}

func (s *planStore) StudyCurrentAnalyses(context.Context, string, string) ([]domain.StudyAnalysisRef, error) {
	return s.analyses, nil
}

func (s *planStore) SupersedeStudyMaterial(_ context.Context, _, id string) error {
	if s.supersedeErr != nil {
		return s.supersedeErr
	}
	s.superseded = append(s.superseded, id)
	return nil
}

func (s *planStore) SupersedeUnintroducedStudyMaterial(_ context.Context, _, id string) (bool, error) {
	if s.supersedeErr != nil {
		return false, s.supersedeErr
	}
	for _, material := range s.material {
		if material.ID == id && slices.Contains(s.introducedAtWrite, material.StudyItem) {
			return false, nil
		}
	}
	s.superseded = append(s.superseded, id)
	return true, nil
}

func (s *planStore) RelocateStudyMaterial(_ context.Context, _, id string, ref domain.StudyOccurrenceRef) error {
	if s.relocated == nil {
		s.relocated = map[string]domain.StudyOccurrenceRef{}
	}
	s.relocated[id] = ref
	return nil
}

func (s *planStore) ListStudyDiscards(context.Context, string, string) ([]domain.StudyDiscard, error) {
	return nil, nil
}

func (s *planStore) StudyLanguageStatuses(context.Context, string) (map[string]domain.StudyStatus, error) {
	return s.statuses, s.statusesErr
}

func (s *planStore) StudyFrequencyTable(string) domain.StudyFrequencyTable { return s.table }

func (s *planStore) ListStudyFrequencyForms(context.Context, string, string, []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	return s.forms, nil
}

func (s *planStore) ListStudyRefreshes(context.Context, string, string) ([]domain.StudyRefresh, error) {
	if s.refreshesErr != nil {
		return nil, s.refreshesErr
	}
	return s.refreshes, nil
}

func (s *planStore) ListRetiredStudyOccurrencesOfWord(context.Context, string, domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	return s.retired, nil
}

func (s *planStore) DeleteStudyRefresh(_ context.Context, _, id string) error {
	s.discardedRefresh = append(s.discardedRefresh, id)
	return nil
}

func (s *planStore) DeleteStudyRefreshTx(_ context.Context, _ pgx.Tx, _, id string) error {
	s.discardedRefresh = append(s.discardedRefresh, id)
	return nil
}

func (s *planStore) ReserveStudyMaterialTx(_ context.Context, _ pgx.Tx, _ string, identity domain.StudyItem) (string, bool, error) {
	if s.reserveErr != nil {
		return "", false, s.reserveErr
	}
	s.reservedWords = append(s.reservedWords, identity)
	if s.notReserved {
		return "", false, nil
	}
	return "new-" + identity.CanonicalLemma, true, nil
}

func (s *planStore) ReserveStudyRefreshTx(_ context.Context, _ pgx.Tx, _ string, identity domain.StudyItem, refreshOf string, ref domain.StudyOccurrenceRef) (string, bool, error) {
	s.reservedRefreshes = append(s.reservedRefreshes, reservedRefresh{identity: identity, refreshOf: refreshOf, ref: ref})
	return "refresh-" + identity.CanonicalLemma, true, nil
}

func (s *planStore) ClearStudyMaterialReadingEvidenceTx(_ context.Context, _ pgx.Tx, _, id string) error {
	if s.clearErr != nil {
		return s.clearErr
	}
	s.clearedEvidence = append(s.clearedEvidence, id)
	return nil
}

func (s *planStore) ReopenStudyMaterialNoDictionaryEntry(_ context.Context, _, id, _ string) error {
	s.reopened = append(s.reopened, id)
	return nil
}

// committed counts the transactions the planner committed.
func (s *planStore) committed() int {
	n := 0
	for _, tx := range s.txs {
		if tx.commits > 0 {
			n++
		}
	}
	return n
}

// lemmas names the lemmas the planner reserved new material for, in order.
func (s *planStore) lemmas() []string {
	names := make([]string, 0, len(s.reservedWords))
	for _, word := range s.reservedWords {
		names = append(names, word.CanonicalLemma)
	}
	return names
}

// recordingTx is a transaction nothing is read or written through: the fake
// store's methods ignore it, and the planner only commits or rolls it back.
type recordingTx struct {
	pgx.Tx
	commits, rollbacks int
	commitErr          error
}

func (t *recordingTx) Commit(context.Context) error {
	t.commits++
	return t.commitErr
}

func (t *recordingTx) Rollback(context.Context) error {
	if t.commits > 0 {
		return pgx.ErrTxClosed
	}
	t.rollbacks++
	return nil
}

// recordingRiver records the job arguments the planner inserted, keeping the
// ones inserted inside a transaction apart from the planning job.
type recordingRiver struct {
	store *planStore
	jobs  []river.JobArgs
	// insertMany records the params of each InsertManyTx call, so a test can
	// assert the batch and every job's options.
	insertMany [][]river.InsertManyParams
	// insertManyErr, when set, fails InsertManyTx.
	insertManyErr error
	// insertTxErrs, when set, fails InsertTx for a planning job in the named
	// language.
	insertTxErrs map[string]error
}

func (r *recordingRiver) Insert(_ context.Context, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	r.jobs = append(r.jobs, args)
	return &rivertype.JobInsertResult{}, nil
}

func (r *recordingRiver) InsertTx(_ context.Context, _ pgx.Tx, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	if plan, ok := args.(PlanPreparationArgs); ok {
		if err := r.insertTxErrs[plan.Language]; err != nil {
			return nil, err
		}
		r.store.markWaiting(args.Kind(), plan.OwnerID, plan.Language)
	}
	r.jobs = append(r.jobs, args)
	if prepare, ok := args.(PrepareMaterialArgs); ok {
		r.store.inserted = append(r.store.inserted, prepare.MaterialID)
	}
	return &rivertype.JobInsertResult{}, nil
}

func (r *recordingRiver) InsertManyTx(_ context.Context, _ pgx.Tx, params []river.InsertManyParams) ([]*rivertype.JobInsertResult, error) {
	if r.insertManyErr != nil {
		return nil, r.insertManyErr
	}
	r.insertMany = append(r.insertMany, params)
	results := make([]*rivertype.JobInsertResult, len(params))
	for i := range results {
		results[i] = &rivertype.JobInsertResult{}
	}
	return results, nil
}

// newPlanner builds the Service through its constructor over the planner seams
// a test exercises, with the lanes it does not turned off and a recording River
// client. Unexercised seams fail with their name, so a test that unexpectedly
// reaches one fails loudly.
func newPlanner(t *testing.T, store *planStore) (*Service, *recordingRiver) {
	t.Helper()
	client := &recordingRiver{store: store}
	service := NewService(store, client, testutil.NewManualClock(time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)).Func())
	return service.WithReviewContexts(false), client
}

// plan runs one planning pass for the learner's German.
func plan(t *testing.T, service *Service) {
	t.Helper()
	require.NoError(t, service.PlanPreparation(t.Context(), "owner", "de"))
}

// Both Study test helpers wire every seam through the public constructor, so an
// unexercised seam must still fail with a message naming it.
func TestStudyTestHelpersFailLoudlyOnAnUnexercisedSeam(t *testing.T) {
	t.Parallel()
	planner, _ := newPlanner(t, &planStore{})
	withdrawn := newWithdrawnReviewer(&withdrawnReviewStore{planStore: &planStore{}})

	t.Run("planner", func(t *testing.T) {
		t.Parallel()
		require.PanicsWithValue(t, unexercisedSeam("studyDayPlanStore.EnsureStudyDayPlan"), func() {
			if _, err := planner.EnsureStudyDayPlan(t.Context(), "owner", "de", time.Time{}); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	})
	t.Run("withdrawn reviewer planner seam", func(t *testing.T) {
		t.Parallel()
		require.PanicsWithValue(t, unexercisedSeam("ReportStore.ListOpenStudyReports"), func() {
			if err := withdrawn.PlanPreparation(t.Context(), "owner", "de"); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	})
	t.Run("withdrawn reviewer river seam", func(t *testing.T) {
		t.Parallel()
		require.PanicsWithValue(t, unexercisedSeam("riverClient.Insert"), func() {
			if err := withdrawn.EnqueueStudyPreparation(t.Context(), "owner", "de"); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	})
}
