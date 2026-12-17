package study

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/studyrules"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
)

// WithdrawnReviewArgs asks for every withdrawn word of one learner and language
// to be checked against current evidence (ADR 0134 §6). It carries no source
// text.
type WithdrawnReviewArgs struct {
	OwnerID  string `json:"owner_id" river:"unique"`
	Language string `json:"language" river:"unique"`
	// Trigger is a value no other check has, so River never absorbs a trigger
	// into a running check, which may already have read the evidence the
	// trigger changed. Coalescing into a waiting check is decided by
	// insertWithdrawnReview.
	Trigger string `json:"trigger" river:"unique"`
}

// Kind names the job for River.
func (WithdrawnReviewArgs) Kind() string { return "study_review_withdrawn" }

// WithdrawnReviewer checks one learner's withdrawn words in a language.
type WithdrawnReviewer interface {
	ReviewWithdrawnWords(ctx context.Context, owner, language string, replan bool) error
}

// WithdrawnReviewWorker runs the check of a learner's withdrawn words. The
// River client the reviewer enqueues planning with exists only after the
// workers are registered, so Reviewer is attached afterwards. The worker calls
// no provider.
type WithdrawnReviewWorker struct {
	river.WorkerDefaults[WithdrawnReviewArgs]
	Reviewer WithdrawnReviewer
}

// AddWithdrawnReviewWorker registers the withdrawn-word check and returns it so
// the reviewer can be attached once the River client exists.
func AddWithdrawnReviewWorker(workers *river.Workers) *WithdrawnReviewWorker {
	worker := &WithdrawnReviewWorker{}
	river.AddWorker(workers, worker)
	return worker
}

// Work checks the learner's withdrawn words. An error is retried by River up to
// the job's bounded attempts; the check is idempotent, so a retry repeats only
// what the evidence still requires. A retry always queues the plan: an earlier
// attempt may have returned a word and failed before queueing it, and the
// returned word is no longer withdrawn for the retry to find.
func (w *WithdrawnReviewWorker) Work(ctx context.Context, job *river.Job[WithdrawnReviewArgs]) error {
	if job == nil || w.Reviewer == nil {
		return errors.New("study: withdrawn review worker is not configured")
	}
	return w.Reviewer.ReviewWithdrawnWords(ctx, job.Args.OwnerID, job.Args.Language, job.Attempt > 1)
}

// ReviewWithdrawnWords checks every withdrawn word of the learner's language
// against current evidence and applies what it requires (ADR 0134 §6). It is
// the only check of withdrawn words: opening Study verifies only the next due
// word, so its cost does not grow with them. A word whose evidence reappeared
// returns, and is re-introduced when it needs new Study material; a word with
// no valid occurrence stays withdrawn with its progress kept. A word another
// request changed meanwhile is skipped. When any word changed, or replan is
// set, a coalesced plan is queued so a returned word's new material is
// prepared.
func (s *Service) ReviewWithdrawnWords(ctx context.Context, owner, language string, replan bool) error {
	progress, err := s.planning.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	now := s.now()
	changed := replan
	for _, word := range progress {
		if !word.Withdrawn {
			continue
		}
		moved, err := s.reviewWithdrawnWord(ctx, owner, word, now)
		if err != nil {
			return err
		}
		changed = changed || moved
	}
	if !changed {
		return nil
	}
	return s.enqueueCoalescedPlan(ctx, owner, language)
}

// reviewWithdrawnWord checks one withdrawn word or Idiom; see
// studyrules.ReviewWord and ReviewIdiom.
func (s *Service) reviewWithdrawnWord(ctx context.Context, owner string, word domain.StudyProgress, now time.Time) (bool, error) {
	var (
		moved bool
		err   error
	)
	if word.IsIdiom() {
		moved, err = s.ReviewIdiom(ctx, owner, word, now)
	} else {
		moved, err = studyrules.ReviewWord(ctx, s.reports, owner, word, now)
	}
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	return moved, err
}

// EnqueueWithdrawnReview queues a check of the learner's withdrawn words in the
// language, in its own transaction; see EnqueueWithdrawnReviewTx.
func (s *Service) EnqueueWithdrawnReview(ctx context.Context, owner, language string) (err error) {
	tx, err := s.material.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if err := EnqueueWithdrawnReviewTx(ctx, s.material, tx, owner, language, s.now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// EnqueueWithdrawnReviewTx queues a check of the learner's withdrawn words in
// the language in the caller's transaction, so the check is durable exactly
// when the evidence change it follows is (ADR 0010). A check that has not
// started absorbs it, so a burst of triggers queues one check per learner and
// language; a running check never does, since it may already have read the
// evidence. It queues nothing for a language Study does not serve. now is the
// caller's clock.
func EnqueueWithdrawnReviewTx(ctx context.Context, store plannerTriggerStore, tx pgx.Tx, owner, language string, now func() time.Time) error {
	if language == "" || !studyrules.Available(language) {
		return nil
	}
	kind := (WithdrawnReviewArgs{}).Kind()
	waiting, err := lockWaitingJob(ctx, store, tx, kind, kind+":"+owner+":"+language, owner, language)
	if err != nil || waiting {
		return err
	}
	client, err := planInserter()
	if err != nil {
		return fmt.Errorf("create study withdrawn review inserter: %w", err)
	}
	if _, err := client.InsertTx(ctx, tx, WithdrawnReviewArgs{OwnerID: owner, Language: language, Trigger: uniqueTrigger(now)}, &river.InsertOpts{
		Queue: Queue, MaxAttempts: maxPreparationAttempts,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveUniqueStates},
	}); err != nil {
		return fmt.Errorf("enqueue study withdrawn review: %w", err)
	}
	return nil
}
