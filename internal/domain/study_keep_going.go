package domain

import (
	"errors"
	"math"
	"sort"
	"time"
)

// errKeepGoingNoScheduling means Keep going was asked to score a card without
// the scheduler and recaller it needs. The server always provides both.
var errKeepGoingNoScheduling = errors.New("study: keep going needs a scheduler")

// Keep going is the optional stream after Today is Done (ADR 0164, spec #3489).
// It serves the item most worth the learner's time next: a due same-day repeat,
// or an Early review of a word not yet due. The constants are provisional and
// tuned in the specification; they sit here so tuning them is a one-line change.
const (
	// KeepGoingRecallFloor is the predicted recall above which Keep going never
	// offers a review: reviewing a word the learner is almost sure to recall
	// teaches them nothing.
	KeepGoingRecallFloor = 0.97
	// KeepGoingReviewSeconds is the expected time one review takes, the time
	// cost the Early-review score divides by.
	KeepGoingReviewSeconds = 8
	// KeepGoingStopScore is the expected memory gain per second below which
	// Keep going stops rather than offer a card: half an unweighted new word's
	// score. In practice the recall floor ends most sessions; it is a backstop.
	KeepGoingStopScore = 0.0097
	// KeepGoingContextPlanLimit bounds how many Mature candidates Keep going
	// prepares a Review context for when it is opened (ADR 0164 decision 4).
	KeepGoingContextPlanLimit = 10
)

// studyKeepGoingWeight is an Early review's reading weight. Until Keep going
// reads the reading signals, every word's weight is 1, so the score is a word's
// expected memory gain per second.
const studyKeepGoingWeight = 1.0

// StudyKeepGoingCandidate reports whether Keep going may offer the word as an
// Early review at now: it is in the Review state (never a new word, a same-day
// repeat, learning or relearning), it is not due in Today, and it is not held,
// withdrawn, reintroducing or re-introduced today. A Mature word needs a ready
// Review context in Read text, which readyContexts holds by progress ID; a
// non-Mature word does not rotate, and an Idiom never does, so neither needs
// one.
func StudyKeepGoingCandidate(p StudyProgress, readyContexts map[string]ReviewContext, now time.Time) bool {
	if !studyKeepGoingEligible(p, now) {
		return false
	}
	if !StudyReviewRotates(p) {
		return true
	}
	_, ready := readyContexts[p.ID]
	return ready
}

// studyKeepGoingEligible reports whether the word is the state Keep going may
// offer at all, before asking whether a Mature word has a ready context.
func studyKeepGoingEligible(p StudyProgress, now time.Time) bool {
	if p.Memory.State != StudyStateReview {
		return false
	}
	if p.Withdrawn || p.Held || p.Reintroducing || p.StudyContextReplaced(now) || studyCarriedOver(p, now) {
		return false
	}
	return !studyReviewInToday(p, now)
}

// StudyKeepGoingReadyContexts returns, by progress ID, the Review context a
// Mature word's Early review uses next: one that is ready and in the Book's Read
// text (ADR 0157 §3, §5). It groups the contexts by word, so each word's
// contexts are filtered once however many candidates read them. A word with no
// usable context is absent.
func StudyKeepGoingReadyContexts(progress []StudyProgress, contexts []ReviewContext, readText []StudyBookReadText) map[string]ReviewContext {
	byWord := map[string][]ReviewContext{}
	for _, context := range contexts {
		byWord[context.ProgressID] = append(byWord[context.ProgressID], context)
	}
	ready := map[string]ReviewContext{}
	for _, item := range progress {
		if !StudyReviewRotates(item) {
			continue
		}
		if context, ok := NextReadyReviewContext(byWord[item.ID], readText); ok {
			ready[item.ID] = context
		}
	}
	return ready
}

// StudyTodayDoneForKeepGoing reports whether Today is Done as Keep going reads
// it: no review is due in Today, and no New-word batch on offer awaits an
// answer. offerOnHand is whether Today holds such a batch, whose declined
// instance keeps Today Done. A same-day repeat (a learning or relearning word)
// does not count: Keep going serves it, as Today does, so a review graded Again
// in Keep going stays in the stream rather than handing the learner back to
// Today. Cards Today still shows now, and words a taken batch has not
// introduced, are checked before this rule.
func StudyTodayDoneForKeepGoing(progress []StudyProgress, ledger StudyBatchLedger, offerOnHand bool, now time.Time) bool {
	today := StudyToday{Finished: true}
	for _, item := range progress {
		if item.Memory.State == StudyStateReview && StudyCountsToday(item, now) {
			today.Finished = false
			break
		}
	}
	return TodayDone(today, ledger, offerOnHand)
}

// NextStudyKeepGoing picks what Keep going serves next at now: a due same-day
// repeat first, as in Today, then the highest-scoring Early review above the
// stop score. It is a pure function of the progress, the language's Study
// status, each Mature word's ready Review context, the time and the scheduler,
// and it writes nothing. ok is false when nothing is worth studying now: no
// candidate remains, or the best Early review scores below KeepGoingStopScore. A
// language that is Paused offers nothing (ADR 0164 decision 7).
func NextStudyKeepGoing(progress []StudyProgress, status StudyStatus, readyContexts map[string]ReviewContext, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) (item StudyProgress, ok bool, err error) {
	if status == StudyStatusPaused {
		return StudyProgress{}, false, nil
	}
	if repeats := keepGoingRepeats(progress, now); len(repeats) > 0 {
		return repeats[0], true, nil
	}
	if scheduler == nil || recaller == nil {
		return StudyProgress{}, false, errKeepGoingNoScheduling
	}
	scored, err := StudyKeepGoingEarlyReviews(progress, readyContexts, now, scheduler, recaller)
	if err != nil {
		return StudyProgress{}, false, err
	}
	return keepGoingBestEarlyReview(scored, now)
}

// StudyKeepGoingScored is one Early-review candidate with its score.
type StudyKeepGoingScored struct {
	Progress StudyProgress
	Score    float64
	// NeedsContext is true for a Mature word scored without a ready Review
	// context: Keep going may prepare one for it so a later pull can offer it.
	NeedsContext bool
}

// StudyKeepGoingEarlyReviews scores every Early-review candidate at now. A
// Mature word without a ready Review context is scored as if it had one and
// marked NeedsContext, so Keep going can plan a context for it without reading
// the words a second time. Words above the recall floor are left out: Keep going
// never offers them.
func StudyKeepGoingEarlyReviews(progress []StudyProgress, readyContexts map[string]ReviewContext, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) ([]StudyKeepGoingScored, error) {
	if scheduler == nil || recaller == nil {
		return nil, errKeepGoingNoScheduling
	}
	scored := make([]StudyKeepGoingScored, 0, len(progress))
	for _, candidate := range progress {
		if !studyKeepGoingEligible(candidate, now) {
			continue
		}
		needsContext := StudyReviewRotates(candidate)
		if needsContext {
			_, ready := readyContexts[candidate.ID]
			needsContext = !ready
		}
		score, kept, err := keepGoingEarlyScore(candidate, now, scheduler, recaller)
		if err != nil {
			return nil, err
		}
		if !kept {
			continue
		}
		scored = append(scored, StudyKeepGoingScored{Progress: candidate, Score: score, NeedsContext: needsContext})
	}
	return scored, nil
}

// KeepGoingContextPlan returns the words to prepare a Review context for: the
// scored candidates that need one, leading by score, at most limit. It is pure,
// so the ordering and the limit are tested without a store or scheduler.
func KeepGoingContextPlan(scored []StudyKeepGoingScored, limit int) []StudyProgress {
	if limit <= 0 {
		return nil
	}
	leading := make([]StudyKeepGoingScored, 0, len(scored))
	for _, candidate := range scored {
		if candidate.NeedsContext {
			leading = append(leading, candidate)
		}
	}
	sort.SliceStable(leading, func(i, j int) bool { return leading[i].Score > leading[j].Score })
	if len(leading) > limit {
		leading = leading[:limit]
	}
	words := make([]StudyProgress, 0, len(leading))
	for _, candidate := range leading {
		words = append(words, candidate.Progress)
	}
	return words
}

// keepGoingBestEarlyReview is the highest-scoring candidate with a ready context
// above the stop score, or nothing.
func keepGoingBestEarlyReview(scored []StudyKeepGoingScored, now time.Time) (StudyProgress, bool, error) {
	best := StudyProgress{}
	bestScore := 0.0
	found := false
	for _, candidate := range scored {
		if candidate.NeedsContext {
			continue
		}
		if !found || candidate.Score > bestScore || (candidate.Score == bestScore && studyReviewBefore(candidate.Progress, best, now)) {
			best, bestScore, found = candidate.Progress, candidate.Score, true
		}
	}
	if !found || bestScore < KeepGoingStopScore {
		return StudyProgress{}, false, nil
	}
	return best, true, nil
}

// keepGoingRepeats are the due cards Keep going serves before an Early review:
// the same-day repeats of words it introduced or reviewed, which Today has
// already handed over. Only a new, learning or relearning word can be one; a
// Review-state word due now is part of Today's due set and stays there.
func keepGoingRepeats(progress []StudyProgress, now time.Time) []StudyProgress {
	var repeats []StudyProgress
	for _, item := range progress {
		if item.Memory.State != StudyStateReview && StudyCardIsDue(item, now) {
			repeats = append(repeats, item)
		}
	}
	sort.SliceStable(repeats, func(i, j int) bool { return studyReviewBefore(repeats[i], repeats[j], now) })
	return repeats
}

// keepGoingEarlyScore is an Early review's score: its predicted recall times the
// memory it gains, divided by the seconds a review takes. R is the predicted
// recall now, S the current stability and S_gotit the stability after a Got it
// previewed through the scheduler. kept is false when the word is above the
// recall floor, which the caller must not offer.
func keepGoingEarlyScore(item StudyProgress, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) (float64, bool, error) {
	recall, err := recaller.Recall(item.Memory, now)
	if err != nil {
		return 0, false, err
	}
	if recall > KeepGoingRecallFloor {
		return 0, false, nil
	}
	after, err := scheduler.Schedule(item.Memory, StudyGradeGotIt, now)
	if err != nil {
		return 0, false, err
	}
	gain := math.Log1p(after.Stability) - math.Log1p(item.Memory.Stability)
	// The reading weight is the one multiplication point: a later ticket
	// replaces the constant with the word's own weight.
	return studyKeepGoingWeight * recall * gain / KeepGoingReviewSeconds, true, nil
}
