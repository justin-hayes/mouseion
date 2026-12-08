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
// an Early review of a word not yet due, or under Acquiring a new word. The
// constants are provisional and tuned in the specification; they sit here so
// tuning them is a one-line change.
const (
	// KeepGoingRecallFloor is the predicted recall above which Keep going never
	// offers a review: reviewing a word the learner is almost sure to recall
	// teaches them nothing.
	KeepGoingRecallFloor = 0.97
	// KeepGoingReviewSeconds is the expected time one review takes, the time
	// cost the Early-review score divides by.
	KeepGoingReviewSeconds = 8
	// KeepGoingIntroductionSeconds is the expected time one introduction takes.
	KeepGoingIntroductionSeconds = 20
	// KeepGoingNewWordReviews is how many reviews a new word is expected to
	// need over its first 30 days, at the default FSRS parameters and 0.9
	// target recall (spec #3489, Further Notes).
	KeepGoingNewWordReviews = 3.9
	// KeepGoingNewWordSeconds is a new word's full time cost: its introduction
	// and the reviews it will need.
	KeepGoingNewWordSeconds = KeepGoingIntroductionSeconds + KeepGoingNewWordReviews*KeepGoingReviewSeconds
	// KeepGoingNewWordGain is the memory a new word gains when introduced:
	// ln(1 + 1.7).
	KeepGoingNewWordGain = 0.99
	// KeepGoingStopScore is the expected memory gain per second below which
	// Keep going stops rather than offer a card: half an unweighted new word's
	// score. In practice the recall floor ends most sessions; it is a backstop.
	KeepGoingStopScore = 0.0097
)

// studyKeepGoingWeight is the reading weight of a Keep going item. Until Keep
// going reads the reading signals, every word's weight is 1, so the score is a
// word's expected memory gain per second.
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

// StudyKeepGoingChoice is what Keep going serves next: a review, or a new word
// to introduce. Exactly one of Progress and NewWord is set.
type StudyKeepGoingChoice struct {
	Progress StudyProgress
	// NewWord is the word to introduce, in stream order. The page introduces it
	// and serves it at once on Today's introduction card.
	NewWord *StudyBatchItem
}

// StudyKeepGoingNewWordsAllowed reports whether Keep going may introduce a new
// word at now: the language is Acquiring, and the day's new-word count is below
// the allowance its Study status and forecast review load give. It is the one
// rule behind Keep going's new-word rail and the same cap Today's New-word
// batches share (ADR 0164 decision 3).
func StudyKeepGoingNewWordsAllowed(progress []StudyProgress, status StudyStatus, now time.Time) bool {
	if status != StudyStatusAcquiring {
		return false
	}
	forecast := StudyForecast(progress, now)
	return StudyNewWordCount(progress, now) < StudyNewWordAllowance(status, forecast)
}

// NextStudyKeepGoing picks what Keep going serves next at now: a due same-day
// repeat first, as in Today, then the highest-scoring candidate above the stop
// score. newWords are the ready new words at the front of the stream, carried
// over words first, as a New-word batch would take them; they are offered only
// under Acquiring and only below the day's new-word allowance. It is a pure
// function of the progress, the candidates, the language's Study status, the
// time and the scheduler, and it writes nothing. ok is false when nothing is
// worth studying now: no candidate remains, or the best score is below
// KeepGoingStopScore. A language that is Paused offers nothing (ADR 0164
// decision 7).
func NextStudyKeepGoing(progress []StudyProgress, newWords []StudyBatchItem, status StudyStatus, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) (choice StudyKeepGoingChoice, ok bool, err error) {
	if status == StudyStatusPaused {
		return StudyKeepGoingChoice{}, false, nil
	}
	if repeats := keepGoingRepeats(progress, now); len(repeats) > 0 {
		return StudyKeepGoingChoice{Progress: repeats[0]}, true, nil
	}
	if scheduler == nil || recaller == nil {
		return StudyKeepGoingChoice{}, false, errKeepGoingNoScheduling
	}
	best, bestScore, found, err := keepGoingBestEarlyReview(progress, now, scheduler, recaller)
	if err != nil {
		return StudyKeepGoingChoice{}, false, err
	}
	newWord := len(newWords) > 0 && StudyKeepGoingNewWordsAllowed(progress, status, now)
	// An Early review that scores at least as well as a new word is served; a
	// weaker one gives way to the new word, whose score is fixed.
	if found && (!newWord || bestScore >= keepGoingNewWordScore()) {
		if bestScore < KeepGoingStopScore {
			return StudyKeepGoingChoice{}, false, nil
		}
		return StudyKeepGoingChoice{Progress: best}, true, nil
	}
	if newWord {
		word := newWords[0]
		return StudyKeepGoingChoice{NewWord: &word}, true, nil
	}
	return StudyKeepGoingChoice{}, false, nil
}

// keepGoingNewWordScore is a new word's score: the memory it gains for the time
// it costs, times its reading weight. Before a word has one, the weight is 1.
func keepGoingNewWordScore() float64 {
	return studyKeepGoingWeight * KeepGoingNewWordGain / KeepGoingNewWordSeconds
}

// keepGoingBestEarlyReview is the highest-scoring Early review, or nothing. The
// caller decides whether its score is worth offering against the stop score and
// any new word.
func keepGoingBestEarlyReview(progress []StudyProgress, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) (StudyProgress, float64, bool, error) {
	best := StudyProgress{}
	bestScore := 0.0
	found := false
	for _, candidate := range progress {
		if !StudyKeepGoingCandidate(candidate, now) {
			continue
		}
		score, kept, err := keepGoingEarlyScore(candidate, now, scheduler, recaller)
		if err != nil {
			return StudyProgress{}, 0, false, err
		}
		if !kept {
			continue
		}
		if !found || score > bestScore || (score == bestScore && studyReviewBefore(candidate, best, now)) {
			best, bestScore, found = candidate, score, true
		}
	}
	return best, bestScore, found, nil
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
