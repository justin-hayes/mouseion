package study

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"
)

// planStore is an in-memory store for the planner's decisions. It embeds the
// seams a test does not exercise, so a method a test did not set up panics
// rather than answering with an empty value. It records every write, so a test
// asserts what the planner decided and nothing about how a database stores it.
type planStore struct {
	ReportStore
	plannerTriggerStore

	stream      domain.StudyStream
	statuses    map[string]domain.StudyStatus
	statusesErr error
	table       domain.StudyFrequencyTable
	forms       map[domain.StudyItem][]string
	progress    []domain.StudyProgress
	material    []domain.StudyMaterial
	sentences   map[string]persistence.StudyMaterialSentence
	read        []domain.StudyBookReadText
	analyses    []domain.StudyAnalysisRef
	refreshes   []domain.StudyRefresh
	retired     []domain.StudyOccurrenceRef

	// preScreened is the language's Pre-screened words, keptMaterial the words
	// whose entry keeps their material, and entered what the entry stored.
	// #4147 removes these and the entrance.
	preScreened    []domain.StudyPreScreenedWord
	preScreenedErr error
	keptMaterial   map[domain.StudyItem]bool
	entered        []domain.StudyItem
	enteredErr     error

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
}

// reservedRefresh is a refresh the planner reserved.
type reservedRefresh struct {
	identity  domain.StudyItem
	refreshOf string
	ref       domain.StudyOccurrenceRef
}

func (s *planStore) Begin(context.Context) (pgx.Tx, error) {
	tx := &recordingTx{}
	s.txs = append(s.txs, tx)
	return tx, nil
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

func (s *planStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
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

func (s *planStore) ListStudyPreScreenedWords(context.Context, string, string) ([]domain.StudyPreScreenedWord, error) {
	inStudy := make(map[domain.StudyItem]bool, len(s.progress))
	for _, word := range s.progress {
		inStudy[word.StudyItem] = true
	}
	words := make([]domain.StudyPreScreenedWord, 0, len(s.preScreened))
	for _, word := range s.preScreened {
		if inStudy[word.StudyItem] {
			word.InStudy = true
		}
		words = append(words, word)
	}
	return words, s.preScreenedErr
}

func (s *planStore) RecordStudyPreScreenedEntrances(_ context.Context, _, _ string, identities []domain.StudyItem, now time.Time) ([]domain.StudyPreScreenedEntrance, error) {
	if s.enteredErr != nil {
		return nil, s.enteredErr
	}
	entrances := make([]domain.StudyPreScreenedEntrance, 0, len(identities))
	due := domain.NextStudyDayStart(now)
	for _, identity := range identities {
		kept := s.keptMaterial[identity]
		if !kept {
			for _, material := range s.material {
				if material.StudyItem == identity && !slices.Contains(s.superseded, material.ID) {
					s.superseded = append(s.superseded, material.ID)
					break
				}
			}
		}
		s.entered = append(s.entered, identity)
		entrances = append(entrances, domain.StudyPreScreenedEntrance{StudyItem: identity, MaterialKept: kept})
		s.progress = append(s.progress, domain.StudyProgress{
			StudyItem: identity, AwaitingFirstMaterial: true,
			Memory: domain.StudyMemory{State: domain.StudyStateReview, Due: due},
		})
	}
	return entrances, nil
}

func (s *planStore) SupersedeStudyMaterial(_ context.Context, _, id string) error {
	if s.supersedeErr != nil {
		return s.supersedeErr
	}
	s.superseded = append(s.superseded, id)
	return nil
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
}

func (t *recordingTx) Commit(context.Context) error {
	t.commits++
	return nil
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
}

func (r *recordingRiver) Insert(_ context.Context, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	r.jobs = append(r.jobs, args)
	return &rivertype.JobInsertResult{}, nil
}

func (r *recordingRiver) InsertTx(_ context.Context, _ pgx.Tx, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	r.jobs = append(r.jobs, args)
	if prepare, ok := args.(PrepareMaterialArgs); ok {
		r.store.inserted = append(r.store.inserted, prepare.MaterialID)
	}
	return &rivertype.JobInsertResult{}, nil
}

// newPlanner builds the Service over the planner seams a test exercises, with
// the lanes it does not turned off and a recording River client. The seams it
// does not wire stay nil, so a test that unexpectedly reaches one panics.
func newPlanner(t *testing.T, store *planStore) (*Service, *recordingRiver) {
	t.Helper()
	client := &recordingRiver{store: store}
	service := &Service{
		planning: store, materialRead: store, refresh: store, material: store,
		reports: store, client: client, now: testutil.NewManualClock(time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)).Func(),
	}
	return service.WithPrimer(false).WithReviewContexts(false), client
}

// plan runs one planning pass for the learner's German.
func plan(t *testing.T, service *Service) {
	t.Helper()
	require.NoError(t, service.PlanPreparation(t.Context(), "owner", "de"))
}
