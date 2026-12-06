package study

import (
	"context"
	"errors"
	"fmt"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/riverqueue/river"
)

// SeedReviewContextsArgs asks for every remaining Fluency context that could
// seed a Review context to be copied as one, before D2 drops the Fluency tables
// (ADR 0157 §8, amended 2026-12-06; #3438). An empty OwnerID covers every
// learner and Study language with progress, as queued at server start; an
// OwnerID with a ProgressID covers one word, as queued after Fluency
// preparation stores an agreeing context. It carries no source text, sentence
// or Gloss. #3299 removes the pass along with seeding.
type SeedReviewContextsArgs struct {
	OwnerID    string `json:"owner_id,omitempty"    river:"unique"`
	ProgressID string `json:"progress_id,omitempty" river:"unique"`
}

// Kind names the job for River.
func (SeedReviewContextsArgs) Kind() string { return "study_seed_review_contexts" }

// seedInsertOpts makes a pass unique while it is live, so a burst of triggers
// queues one, and a finished pass never stops a later server start or Fluency
// job from queueing another.
func seedInsertOpts() *river.InsertOpts {
	return &river.InsertOpts{
		Queue: Queue, MaxAttempts: maxPreparationAttempts,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveUniqueStates},
	}
}

// EnqueueReviewContextSeedingEverywhere queues the seed pass over every learner
// and Study language. It runs at server start, so a deploy before D2 copies the
// Fluency contexts created since the last one.
func (s *Service) EnqueueReviewContextSeedingEverywhere(ctx context.Context) error {
	return s.enqueueSeeding(ctx, SeedReviewContextsArgs{})
}

// EnqueueReviewContextSeeding queues the seed pass for one word, after Fluency
// preparation stored an agreeing context for it.
func (s *Service) EnqueueReviewContextSeeding(ctx context.Context, owner, progressID string) error {
	return s.enqueueSeeding(ctx, SeedReviewContextsArgs{OwnerID: owner, ProgressID: progressID})
}

func (s *Service) enqueueSeeding(ctx context.Context, args SeedReviewContextsArgs) error {
	if !s.reviewContexts {
		return nil
	}
	if _, err := s.client.Insert(ctx, args, seedInsertOpts()); err != nil {
		return fmt.Errorf("enqueue study review context seeding: %w", err)
	}
	return nil
}

// ReviewContextSeeding queues the seed pass for one word. The Fluency worker
// calls it after storing an agreeing context; Service implements it.
type ReviewContextSeeding interface {
	EnqueueReviewContextSeeding(ctx context.Context, owner, progressID string) error
}

// ReviewContextSeedStore is what the seed pass needs from the store: the
// Review-context worker's reads and settles, and the learners' words.
type ReviewContextSeedStore interface {
	ReviewContextStore
	// ListStudyPlanningTargets names every learner and Study language with
	// progress.
	ListStudyPlanningTargets(ctx context.Context) ([]persistence.StudyPlanningTarget, error)
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
	// ListStudyDiscards names the discarded items, whose Fluency contexts are
	// not copied.
	ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error)
}

// ReviewContextSeedWorker copies every Fluency context that one-ahead seeding
// would accept as a Review context, all at once rather than one ahead. It makes
// no provider call. Its dependencies are optional so worker registration tests
// can validate the job type without a database.
type ReviewContextSeedWorker struct {
	river.WorkerDefaults[SeedReviewContextsArgs]
	Store ReviewContextSeedStore
}

// AddReviewContextSeedWorker registers the seed pass.
func AddReviewContextSeedWorker(workers *river.Workers, store ReviewContextSeedStore) {
	river.AddWorker(workers, &ReviewContextSeedWorker{Store: store})
}

// Work runs the pass for every learner and language, or for one word.
func (w *ReviewContextSeedWorker) Work(ctx context.Context, job *river.Job[SeedReviewContextsArgs]) error {
	if job == nil || w.Store == nil {
		return errors.New("study: review context seed worker is not configured")
	}
	owner := job.Args.OwnerID
	if owner == "" {
		return w.seedEveryone(ctx)
	}
	word, err := w.Store.GetStudyProgress(ctx, owner, job.Args.ProgressID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return w.seedWords(ctx, owner, word.Language, []domain.StudyProgress{word})
}

// seedEveryone runs the pass over every learner's words in every Study
// language.
func (w *ReviewContextSeedWorker) seedEveryone(ctx context.Context) error {
	targets, err := w.Store.ListStudyPlanningTargets(ctx)
	if err != nil {
		return err
	}
	for _, target := range targets {
		words, err := w.Store.ListStudyProgress(ctx, target.Owner, target.Language)
		if err != nil {
			return err
		}
		if err := w.seedWords(ctx, target.Owner, target.Language, words); err != nil {
			return err
		}
	}
	return nil
}

// seedWords copies the eligible Fluency contexts of a language's words. The
// language-wide reads are made once. A Discarded item and an Idiom are skipped:
// Review contexts are words only (ADR 0157 §13). A word that is held for a
// Wrong-word report, or not Mature now, is still seeded, so nothing the table
// drop would lose is left behind.
func (w *ReviewContextSeedWorker) seedWords(ctx context.Context, owner, language string, words []domain.StudyProgress) error {
	words, err := w.seedableWords(ctx, owner, language, words)
	if err != nil || len(words) == 0 {
		return err
	}
	fluency, err := w.Store.ListStudyFluencyContexts(ctx, owner, language)
	if err != nil {
		return err
	}
	byWord := map[string][]domain.FluencyContext{}
	for _, item := range fluency {
		if item.Agreement == domain.FluencyAgrees {
			byWord[item.ProgressID] = append(byWord[item.ProgressID], item)
		}
	}
	if len(byWord) == 0 {
		return nil
	}
	pass, err := w.newSeedPass(ctx, owner, language)
	if err != nil {
		return err
	}
	for _, word := range words {
		if err := pass.seedWord(ctx, word, byWord[word.ID]); err != nil {
			return err
		}
	}
	return nil
}

// seedableWords leaves out the Idioms and the Discarded items.
func (w *ReviewContextSeedWorker) seedableWords(ctx context.Context, owner, language string, words []domain.StudyProgress) ([]domain.StudyProgress, error) {
	discards, err := w.Store.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	discarded := make(map[domain.StudyItem]bool, len(discards))
	for _, discard := range discards {
		discarded[discard.StudyItem] = true
	}
	kept := make([]domain.StudyProgress, 0, len(words))
	for _, word := range words {
		if !word.IsIdiom() && !discarded[word.StudyItem] {
			kept = append(kept, word)
		}
	}
	return kept, nil
}

// seedPass holds one language's reads for the pass: its Review contexts, the
// Fluency contexts already seeded, its Read text, the forms Study has shown and
// the forms in upcoming text.
type seedPass struct {
	prep     *ReviewContextWorker
	owner    string
	contexts []domain.ReviewContext
	seeded   map[string]bool
	read     readText
	shown    domain.StudyEvidenceForms
	signals  domain.StudyReadingSignals
}

func (w *ReviewContextSeedWorker) newSeedPass(ctx context.Context, owner, language string) (*seedPass, error) {
	contexts, err := w.Store.ListStudyReviewContexts(ctx, owner, language, "")
	if err != nil {
		return nil, err
	}
	seeded := map[string]bool{}
	for _, item := range contexts {
		if item.SeededFromFluencyContextID != "" {
			seeded[item.SeededFromFluencyContextID] = true
		}
	}
	read, err := readReadText(ctx, w.Store, owner, language)
	if err != nil {
		return nil, err
	}
	shown, err := w.Store.StudyEvidenceForms(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	signals, err := w.Store.StudyReadingSignals(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	return &seedPass{
		prep: &ReviewContextWorker{Store: w.Store}, owner: owner,
		contexts: contexts, seeded: seeded, read: read, shown: shown, signals: signals,
	}, nil
}

// seedWord copies every eligible Fluency context of one word, in rank order,
// each keeping the ranking step it would get one ahead (ADR 0157 §4). Each copy
// is stored on its own, so a copy one-ahead preparation stored meanwhile, or a
// rerun's, is refused by the store and the rest still store.
func (p *seedPass) seedWord(ctx context.Context, word domain.StudyProgress, fluency []domain.FluencyContext) error {
	assessed, _ := reviewContextState(p.contexts, word.ID)
	var seeds []domain.FluencyContext
	for _, item := range fluency {
		if p.seeded[item.ID] || !seedCandidate(item, word, assessed) {
			continue
		}
		readable, err := p.prep.seedInReadText(ctx, p.owner, item, p.read)
		if err != nil {
			return err
		}
		if readable {
			seeds = append(seeds, item)
		}
	}
	if len(seeds) == 0 {
		return nil
	}
	introduced := p.prep.introducedForm(ctx, p.owner, word)
	lookup := encounterIdentityOf(word.StudyItem)
	met, err := p.prep.Store.IdentityEncounterForms(ctx, p.owner, []domain.LookupIdentity{lookup})
	if err != nil {
		return err
	}
	shown := domain.ReviewContextFormTimes(p.shown[word.StudyItem])
	upcoming := p.signals.UpcomingForms[word.StudyItem].ReviewContextForms()
	for _, ranked := range rankSeeds(introduced, seeds, met[lookup], shown, upcoming) {
		stored, err := p.prep.recordSeed(ctx, p.owner, word, ranked.item, ranked.step)
		if err != nil {
			return err
		}
		if stored {
			p.seeded[ranked.item.ID] = true
		}
	}
	return nil
}
