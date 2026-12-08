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
)

// studyKeepGoingWeight is an Early review's reading weight. Until Keep going
// reads the reading signals, every word's weight is 1, so the score is a word's
// expected memory gain per second.
const studyKeepGoingWeight = 1.0

// StudyKeepGoingCandidate reports whether Keep going may offer the word as an
// Early review at now: it is in the Review state (never a new word, a same-day
// repeat, learning or relearning), it is not due in Today, and it is not held,
// withdrawn, reintroducing or re-introduced today. Mature words join once a
// Review context is ready for them, in a later ticket. An Idiom qualifies: it
// never rotates, so it needs no context.
func StudyKeepGoingCandidate(p StudyProgress, now time.Time) bool {
	if p.Memory.State != StudyStateReview || IsStudyMature(p) {
		return false
	}
	if p.Withdrawn || p.Held || p.Reintroducing || p.StudyContextReplaced(now) || studyCarriedOver(p, now) {
		return false
	}
	return !studyReviewInToday(p, now)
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
// status, the time and the scheduler, and it writes nothing. ok is false when
// nothing is worth studying now: no candidate remains, or the best Early review
// scores below KeepGoingStopScore. A language that is Paused offers nothing
// (ADR 0164 decision 7).
func NextStudyKeepGoing(progress []StudyProgress, status StudyStatus, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) (item StudyProgress, ok bool, err error) {
	if status == StudyStatusPaused {
		return StudyProgress{}, false, nil
	}
	if repeats := keepGoingRepeats(progress, now); len(repeats) > 0 {
		return repeats[0], true, nil
	}
	if scheduler == nil || recaller == nil {
		return StudyProgress{}, false, errKeepGoingNoScheduling
	}
	return keepGoingBestEarlyReview(progress, now, scheduler, recaller)
}

// keepGoingBestEarlyReview is the highest-scoring Early review above the stop
// score, or nothing.
func keepGoingBestEarlyReview(progress []StudyProgress, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) (StudyProgress, bool, error) {
	best := StudyProgress{}
	bestScore := 0.0
	found := false
	for _, candidate := range progress {
		if !StudyKeepGoingCandidate(candidate, now) {
			continue
		}
		score, kept, err := keepGoingEarlyScore(candidate, now, scheduler, recaller)
		if err != nil {
			return StudyProgress{}, false, err
		}
		if !kept {
			continue
		}
		if !found || score > bestScore || (score == bestScore && studyReviewBefore(candidate, best, now)) {
			best, bestScore, found = candidate, score, true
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
