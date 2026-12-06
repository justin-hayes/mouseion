package study

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedPassFakeStore is the Review-context fake with the learners' words the
// seed pass reads.
type seedPassFakeStore struct {
	*reviewContextFakeStore
	words    []domain.StudyProgress
	discards []domain.StudyDiscard
	// staleContexts makes the pass's read of the Review contexts miss the
	// copies already stored, as a read made just before a concurrent one-ahead
	// job stored its copy would.
	staleContexts bool
	failTargets   bool
	failDiscards  bool
	failProgress  bool
}

func (s *seedPassFakeStore) GetStudyProgress(ctx context.Context, owner, id string) (domain.StudyProgress, error) {
	if s.failProgress {
		return domain.StudyProgress{}, errReviewContextStore
	}
	return s.reviewContextFakeStore.GetStudyProgress(ctx, owner, id)
}

func (s *seedPassFakeStore) ListStudyPlanningTargets(context.Context) ([]persistence.StudyPlanningTarget, error) {
	if s.failTargets {
		return nil, errReviewContextStore
	}
	return []persistence.StudyPlanningTarget{{Owner: "owner", Language: "de"}}, nil
}

func (s *seedPassFakeStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	if s.words != nil {
		return s.words, nil
	}
	return []domain.StudyProgress{s.progress}, nil
}

func (s *seedPassFakeStore) ListStudyDiscards(context.Context, string, string) ([]domain.StudyDiscard, error) {
	if s.failDiscards {
		return nil, errReviewContextStore
	}
	return s.discards, nil
}

func (s *seedPassFakeStore) ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error) {
	if s.staleContexts {
		return nil, nil
	}
	return s.reviewContextFakeStore.ListStudyReviewContexts(ctx, owner, language, progressID)
}

// newSeedPassFixture is the Review-context fixture's Mature word with three
// agreeing Fluency contexts in other forms: one met in reading (step 1), one in
// upcoming text (step 2) and one in any other form (step 3), listed worst
// first.
func newSeedPassFixture() (*ReviewContextSeedWorker, *seedPassFakeStore, *fluencyFakeEnricher) {
	_, inner, enricher := newReviewContextFixture()
	store := &seedPassFakeStore{reviewContextFakeStore: inner}
	other := seedFluencyContext("fluency-other", 4, "hause", "Case=Dat|Number=Sing")
	upcoming := seedFluencyContext("fluency-upcoming", 3, "hauses", "Case=Gen|Number=Sing")
	met := seedFluencyContext("fluency-met", 2, "haeuser", "Case=Nom|Number=Plur")
	inner.existing = []domain.FluencyContext{other, upcoming, met}
	inner.metForms = map[domain.LookupIdentity]domain.ReviewContextFormTimes{
		encounterIdentityOf(inner.progress.StudyItem): {"haeuser": time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)},
	}
	forms := domain.StudyUpcomingFormSet{}
	forms.Add(upcoming.Form)
	inner.upcomingForms = map[domain.StudyItem]domain.StudyUpcomingFormSet{inner.progress.StudyItem: forms}
	return &ReviewContextSeedWorker{Store: store}, store, enricher
}

// seedFluencyContext is a still-valid agreeing Fluency context of the
// fixture's word at a sentence ordinal, in a form.
func seedFluencyContext(id string, ordinal int64, surface, features string) domain.FluencyContext {
	item := fluencyContextForSeed(ordinal)
	item.ID = id
	item.TargetWord, item.Sentence = surface, "Ein "+surface+" steht am See."
	item.Form = domain.FluencyForm{Surface: surface, Features: features}
	return item
}

func seedWordWork(w *ReviewContextSeedWorker) error {
	return w.Work(context.Background(), &river.Job[SeedReviewContextsArgs]{Args: SeedReviewContextsArgs{OwnerID: "owner", ProgressID: "p1"}})
}

func seedEveryoneWork(w *ReviewContextSeedWorker) error {
	return w.Work(context.Background(), &river.Job[SeedReviewContextsArgs]{})
}

func seededFrom(records []domain.ReviewContextRecord) []string {
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.SeededFromFluencyContextID)
	}
	return ids
}

func TestReviewContextSeedPassCopiesEveryEligibleContextInRankOrder(t *testing.T) {
	worker, store, enricher := newSeedPassFixture()
	require.NoError(t, seedWordWork(worker))

	t.Run("no provider call is made", func(t *testing.T) {
		require.Empty(t, enricher.requests)
		require.Empty(t, enricher.passes)
		require.Empty(t, enricher.variant)
	})
	t.Run("every eligible context is copied, in rank order", func(t *testing.T) {
		require.Equal(t, []string{"fluency-met", "fluency-upcoming", "fluency-other"}, seededFrom(store.recorded))
	})
	t.Run("each copy keeps the step it would get one ahead", func(t *testing.T) {
		steps := make([]int, 0, len(store.recorded))
		for _, record := range store.recorded {
			steps = append(steps, record.RankingStep)
		}
		require.Equal(t, []int{1, 2, 3}, steps)
	})
	t.Run("the pass never records a scan", func(t *testing.T) {
		require.Empty(t, store.exhausted)
	})
}

func TestReviewContextSeedPassRunsOverEveryLearner(t *testing.T) {
	worker, store, enricher := newSeedPassFixture()

	require.NoError(t, seedEveryoneWork(worker))
	t.Run("every eligible context is copied", func(t *testing.T) {
		require.Len(t, store.recorded, 3)
	})
	t.Run("no provider call is made", func(t *testing.T) {
		require.Empty(t, enricher.requests)
	})
}

func TestReviewContextSeedPassRerunCopiesNothing(t *testing.T) {
	worker, store, _ := newSeedPassFixture()

	require.NoError(t, seedWordWork(worker))
	require.Len(t, store.recorded, 3)
	require.NoError(t, seedEveryoneWork(worker))
	assert.Len(t, store.recorded, 3, "a rerun copies nothing twice")
}

func TestReviewContextSeedPassBesideOneAheadPreparationCopiesNothingTwice(t *testing.T) {
	worker, store, enricher := newSeedPassFixture()
	// One-ahead preparation seeds the best-ranked context first.
	oneAhead := &ReviewContextWorker{Store: store.reviewContextFakeStore, Enricher: enricher, MaySend: func(string) error { return nil }}
	require.NoError(t, reviewContextWork(oneAhead))
	require.Equal(t, []string{"fluency-met"}, seededFrom(store.recorded))

	// The pass read the contexts before that copy was stored; the store
	// refuses the second copy and the pass carries on with the rest.
	store.staleContexts = true
	require.NoError(t, seedWordWork(worker))
	t.Run("each Fluency context is copied once", func(t *testing.T) {
		require.ElementsMatch(t, []string{"fluency-met", "fluency-upcoming", "fluency-other"}, seededFrom(store.recorded))
	})
	t.Run("no provider call is made", func(t *testing.T) {
		require.Empty(t, enricher.requests)
	})
}

func TestReviewContextSeedPassLeavesInvalidFluencyContexts(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*seedPassFakeStore, *domain.FluencyContext)
	}{
		{"disagreeing", func(_ *seedPassFakeStore, seed *domain.FluencyContext) {
			seed.Agreement, seed.Reason = domain.FluencyDisagrees, domain.FluencyReasonDifferentMeaning
		}},
		{"retired", func(store *seedPassFakeStore, seed *domain.FluencyContext) {
			store.retired = []domain.StudyOccurrenceRef{{
				BookID: seed.BookID, AnalysisRunID: seed.AnalysisRunID, CorpusID: seed.CorpusID,
				SentenceOrdinal: seed.SentenceOrdinal, TokenOrdinal: seed.TokenOrdinal,
			}}
		}},
		{"sentence changed", func(_ *seedPassFakeStore, seed *domain.FluencyContext) {
			seed.SentenceOrdinal = 1
			seed.Sentence = "An earlier sentence."
		}},
		{"stale meaning after a refresh", func(store *seedPassFakeStore, seed *domain.FluencyContext) {
			seed.CreatedAt = time.Now().Add(-time.Hour)
			store.progress.MeaningRefreshedAt = time.Now()
		}},
		{"stale meaning after a corrected re-introduction", func(store *seedPassFakeStore, seed *domain.FluencyContext) {
			seed.CreatedAt = time.Now().Add(-time.Hour)
			store.progress.CorrectedAt = time.Now()
		}},
		{"outside Read text", func(store *seedPassFakeStore, seed *domain.FluencyContext) {
			sentence := store.addOccurrence(seed.SentenceOrdinal, seed.Form.Surface, map[string]string{"Number": "Plur"})
			seed.Sentence = sentence
			seed.TokenOrdinal = store.occurrences[len(store.occurrences)-1].TokenOrdinal
			store.tokens[seed.SentenceOrdinal][seed.TokenOrdinal].Location.StartOffset = 900
			store.readText = []domain.StudyBookReadText{readUntil(otherBook, 900)}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			worker, store, enricher := newSeedPassFixture()
			seed := seedFluencyContext("fluency-1", 5, "haeuser", "Case=Nom|Number=Plur")
			test.mutate(store, &seed)
			store.existing = []domain.FluencyContext{seed}

			require.NoError(t, seedWordWork(worker))
			require.Empty(t, store.recorded, "nothing is copied")
			require.Empty(t, enricher.requests, "no provider call is made")
		})
	}
}

func TestReviewContextSeedPassSkipsIdiomsAndDiscardedWords(t *testing.T) {
	t.Run("idiom", func(t *testing.T) {
		worker, store, _ := newSeedPassFixture()
		store.progress.ItemKind = domain.StudyItemIdiom
		require.NoError(t, seedWordWork(worker))
		assert.Empty(t, store.recorded, "Review contexts are words only")
	})
	t.Run("discarded", func(t *testing.T) {
		worker, store, _ := newSeedPassFixture()
		store.discards = []domain.StudyDiscard{{StudyItem: store.progress.StudyItem}}
		require.NoError(t, seedEveryoneWork(worker))
		assert.Empty(t, store.recorded)
	})
}

func TestReviewContextSeedPassSeedsAWordThatIsNotRotatingNow(t *testing.T) {
	for name, mutate := range map[string]func(*domain.StudyProgress){
		"held for a Wrong-word report": func(p *domain.StudyProgress) { p.Held = true },
		"relearning after a lapse":     func(p *domain.StudyProgress) { p.Memory.State, p.Memory.ScheduledDays = domain.StudyStateRelearning, 1 },
	} {
		t.Run(name, func(t *testing.T) {
			worker, store, _ := newSeedPassFixture()
			mutate(&store.progress)
			require.NoError(t, seedWordWork(worker))
			assert.Len(t, store.recorded, 3, "the table drop would lose these contexts")
		})
	}
}

func TestReviewContextSeedPassSkipsAWordWithNoAgreeingContext(t *testing.T) {
	worker, store, _ := newSeedPassFixture()
	store.existing = nil
	store.failListContexts = true // never read when nothing could be copied

	require.NoError(t, seedWordWork(worker))
	assert.Empty(t, store.recorded)
}

func TestReviewContextSeedPassSkipsAContextOfABookThatLeftReading(t *testing.T) {
	worker, store, _ := newSeedPassFixture()
	store.removed = map[string]bool{otherBook: true}

	require.NoError(t, seedWordWork(worker))
	assert.Empty(t, store.recorded)
}

func TestReviewContextSeedPassStopsWhenItsWordIsGone(t *testing.T) {
	worker, store, _ := newSeedPassFixture()
	store.missingProgress = true
	require.NoError(t, seedWordWork(worker))
	assert.Empty(t, store.recorded)
}

func TestReviewContextSeedPassRequiresItsStore(t *testing.T) {
	require.Error(t, seedWordWork(&ReviewContextSeedWorker{}))
}

func TestReviewContextSeedPassReturnsItsReadFailures(t *testing.T) {
	for name, fail := range map[string]func(*seedPassFakeStore){
		"targets":            func(s *seedPassFakeStore) { s.failTargets = true },
		"discards":           func(s *seedPassFakeStore) { s.failDiscards = true },
		"Fluency contexts":   func(s *seedPassFakeStore) { s.failFluency = true },
		"Review contexts":    func(s *seedPassFakeStore) { s.failListContexts = true },
		"upcoming forms":     func(s *seedPassFakeStore) { s.failSignals = true },
		"Read text":          func(s *seedPassFakeStore) { s.readTextErr = errReviewContextStore },
		"the word's records": func(s *seedPassFakeStore) { s.failProgress = true },
	} {
		t.Run(name, func(t *testing.T) {
			worker, store, _ := newSeedPassFixture()
			fail(store)
			err := seedEveryoneWork(worker)
			if name == "the word's records" {
				err = seedWordWork(worker)
			}
			require.ErrorIs(t, err, errReviewContextStore)
		})
	}
}

// seedingQueue records the words the Fluency worker queued the pass for.
type seedingQueue struct {
	words []string
	err   error
}

func (q *seedingQueue) EnqueueReviewContextSeeding(_ context.Context, _, progressID string) error {
	q.words = append(q.words, progressID)
	return q.err
}

func TestFluencyWorkerQueuesTheSeedPassAfterStoringAnAgreeingContext(t *testing.T) {
	worker, store, _ := newFluencyFixture()
	queue := &seedingQueue{}
	worker.Seeding = queue
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur", "Case": "Nom"})

	require.NoError(t, fluencyWork(worker))
	assert.Equal(t, []string{"p1"}, queue.words)
}

// A run that stored its contexts but failed to queue the pass is retried; the
// retry finds the word at its quota, stores nothing, and still queues it.
func TestFluencyWorkerQueuesTheSeedPassForAWordAtItsQuota(t *testing.T) {
	worker, store, enricher := newFluencyFixture()
	queue := &seedingQueue{}
	worker.Seeding = queue
	for i := range domain.FluencyContextsPerWord {
		store.existing = append(store.existing, domain.FluencyContext{
			ProgressID: "p1", Agreement: domain.FluencyAgrees, AnalysisRunID: "run", SentenceOrdinal: int64(i + 10),
		})
	}

	require.NoError(t, fluencyWork(worker))
	t.Run("nothing is asked", func(t *testing.T) {
		require.Empty(t, enricher.requests)
	})
	t.Run("the pass is queued", func(t *testing.T) {
		require.Equal(t, []string{"p1"}, queue.words)
	})
}

func TestFluencyWorkerQueuesNoSeedPassWithoutAnAgreeingContext(t *testing.T) {
	worker, store, enricher := newFluencyFixture()
	queue := &seedingQueue{}
	worker.Seeding = queue
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur", "Case": "Nom"})
	enricher.disagree["haeuser"] = true

	require.NoError(t, fluencyWork(worker))
	assert.Empty(t, queue.words)
}

func TestFluencyWorkerReturnsAFailureToQueueTheSeedPass(t *testing.T) {
	worker, store, _ := newFluencyFixture()
	queue := &seedingQueue{err: errors.New("queue down")}
	worker.Seeding = queue
	store.addOccurrence(2, "haeuser", map[string]string{"Number": "Plur", "Case": "Nom"})

	require.ErrorIs(t, fluencyWork(worker), queue.err, "River retries the job")
}

// recordingRiver records the jobs the Service inserts.
type recordingRiver struct {
	args []river.JobArgs
	opts []*river.InsertOpts
}

func (r *recordingRiver) Insert(_ context.Context, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	r.args, r.opts = append(r.args, args), append(r.opts, opts)
	return &rivertype.JobInsertResult{}, nil
}

func (r *recordingRiver) InsertTx(ctx context.Context, _ pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	return r.Insert(ctx, args, opts)
}

func TestServiceQueuesTheSeedPass(t *testing.T) {
	client := &recordingRiver{}
	service := NewService(nil, client)
	require.NoError(t, service.EnqueueReviewContextSeedingEverywhere(context.Background()))
	require.NoError(t, service.EnqueueReviewContextSeeding(context.Background(), "owner", "p1"))

	t.Run("one pass for everyone and one for the word", func(t *testing.T) {
		require.Equal(t, []river.JobArgs{SeedReviewContextsArgs{}, SeedReviewContextsArgs{OwnerID: "owner", ProgressID: "p1"}}, client.args)
	})
	t.Run("a burst of triggers queues one live pass on the Study queue", func(t *testing.T) {
		for _, opts := range client.opts {
			require.Equal(t, Queue, opts.Queue)
			require.True(t, opts.UniqueOpts.ByArgs)
		}
	})
	t.Run("a finished pass never stops a later one", func(t *testing.T) {
		for _, opts := range client.opts {
			require.NotContains(t, opts.UniqueOpts.ByState, rivertype.JobStateCompleted)
		}
	})
	t.Run("a harness without Review contexts queues no pass", func(t *testing.T) {
		off := &recordingRiver{}
		require.NoError(t, NewService(nil, off).WithReviewContexts(false).EnqueueReviewContextSeedingEverywhere(context.Background()))
		require.Empty(t, off.args)
	})
}
