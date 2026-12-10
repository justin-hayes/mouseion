package domain

import (
	"sort"
	"time"
)

// StudyReviewDue is the time a word's review is due for Today's purposes. A
// word still repeating (learning or relearning) never waits past the start of
// the Study day after its last answer: an Again graded in the last minutes
// before the boundary would otherwise come due a few minutes after it and
// miss the day's due set, so it is due at the boundary instead. Every other
// word is due when its scheduling state says.
func StudyReviewDue(p StudyProgress) time.Time {
	due := p.Memory.Due
	repeating := p.Memory.State == StudyStateLearning || p.Memory.State == StudyStateRelearning
	if repeating && !p.Memory.LastReview.IsZero() {
		if boundary := NextStudyDayStart(p.Memory.LastReview); boundary.Before(due) {
			return boundary
		}
	}
	return due
}

// studyReviewInToday reports whether a word on a day-scale schedule belongs to
// Today's due set: its due time falls in the current Study day or an earlier
// one, so a review due at 20:00 is due from the day's start and every overdue
// review is due after missed days. A word already answered in the current
// Study day is not due again, whatever the length of the day.
func studyReviewInToday(p StudyProgress, now time.Time) bool {
	if !StudyReviewDue(p).Before(NextStudyDayStart(now)) {
		return false
	}
	return p.Memory.LastReview.IsZero() || p.Memory.LastReview.Before(StudyDayStart(now))
}

// StudyCardIsDue reports whether Today shows the word at now. A word on a
// day-scale schedule belongs to the Study day that contains its due time and
// is due once that Study day is today or earlier; the day's set is fixed when
// the day begins. A word still repeating, and a word just introduced, is due
// when its due time arrives.
func StudyCardIsDue(p StudyProgress, now time.Time) bool {
	if studyCardExcluded(p, now) {
		return false
	}
	if p.Memory.State == StudyStateReview {
		return studyReviewInToday(p, now)
	}
	return !StudyReviewDue(p).After(now)
}

// StudyCountsToday reports whether the word is part of Today's finish line: a
// review whose due Study day is today or earlier, or a review the learner
// forgot and is repeating. New-word introductions and their repeats are never
// part of it (spec #2691), so a word still new or learning is not counted. A
// review waiting for new Study material after a correction is not counted
// either, since it cannot be shown; it joins Today once its material is ready.
// A held word (an open Wrong-word report) is not counted: it gets no reviews, so
// Today can finish with a held word outstanding.
func StudyCountsToday(p StudyProgress, now time.Time) bool {
	return !p.Reintroducing && studyInTodaysDueSet(p, now)
}

// StudyAwaitsMaterial reports whether the word is part of Today's due set but
// waits for new Study material after a correction.
func StudyAwaitsMaterial(p StudyProgress, now time.Time) bool {
	return p.Reintroducing && studyInTodaysDueSet(p, now)
}

func studyInTodaysDueSet(p StudyProgress, now time.Time) bool {
	if p.Withdrawn || p.Held || p.StudyContextReplaced(now) {
		return false
	}
	if p.Memory.State == StudyStateReview {
		return studyReviewInToday(p, now)
	}
	return p.Memory.State == StudyStateRelearning
}

// StudyToday is where the learner stands on the finish line.
type StudyToday struct {
	// Remaining is how many reviews of Today's due set are still unanswered,
	// the same-day repeats they caused included.
	Remaining int
	// Finished is true once none remains. It is derived from the words'
	// scheduling state alone: a Study day's due set is fixed when the day
	// begins and an answered review is never due again that day, so new
	// material never reopens it.
	Finished bool
}

// StudyFinishLine counts what is left of Today's due set.
func StudyFinishLine(progress []StudyProgress, now time.Time) StudyToday {
	remaining := 0
	for _, item := range progress {
		if StudyCountsToday(item, now) {
			remaining++
		}
	}
	return StudyToday{Remaining: remaining, Finished: remaining == 0}
}

// StudyRepeatWaiting reports whether the word is a learning or relearning
// repeat that is not due yet but comes back later in the same Study day.
// Selection serves it ahead of its due time (learn-ahead) once nothing else is
// due, so a session never waits on an empty page; it still comes after every
// card already due. The guards are StudyCardIsDue's, with the due-time check
// relaxed: the repeat need only fall before the Study day ends, since
// StudyReviewDue caps it at the next Study-day boundary. A repeat capped there
// is still a same-day repeat, so it qualifies.
func StudyRepeatWaiting(p StudyProgress, now time.Time) bool {
	if studyCardExcluded(p, now) {
		return false
	}
	if p.Memory.State != StudyStateLearning && p.Memory.State != StudyStateRelearning {
		return false
	}
	due := StudyReviewDue(p)
	return due.After(now) && !due.After(NextStudyDayStart(now))
}

// studyCardExcluded reports the words StudyCardIsDue never shows whatever
// their due time: held, withdrawn, re-introducing, carried over, or with a
// context reported today.
func studyCardExcluded(p StudyProgress, now time.Time) bool {
	return p.Withdrawn || p.Held || p.StudyContextReplaced(now) || p.Reintroducing || studyCarriedOver(p, now)
}

// NextStudyReview picks the word to show at now: the earliest due, ties
// broken by introduction time and then identity so the order is deterministic.
// Reviews of the finish line come before introductions, and an introduction
// is held back while a repeat of those reviews is still to come. When nothing
// of the finish line is due, the soonest waiting repeat is served early
// instead, so the session never stops on an empty page; a waiting introduction
// repeat is served the same way once no card at all is due. ok is false when
// there is nothing to show.
func NextStudyReview(progress []StudyProgress, now time.Time) (StudyProgress, bool) {
	due, waiting := dueStudyWords(progress, now)
	serve := due
	if len(waiting) > 0 {
		// A repeat of Today's reviews outranks introductions even before its
		// step ends: keep only finish-line cards, and learn ahead to the
		// soonest waiting repeat when none of them is due yet.
		serve = finishLineWords(due, now)
		if len(serve) == 0 {
			serve = waitingRepeats(waiting, now)
		}
	}
	if len(serve) == 0 {
		// Nothing is due: serve the soonest introduction repeat, so a batch
		// ends only when every word in it is Got it. An unanswered batch word
		// is due now, so it still comes before a repeat that is not.
		serve = waitingRepeats(progress, now)
	}
	if len(serve) == 0 {
		return StudyProgress{}, false
	}
	sort.SliceStable(serve, func(i, j int) bool { return studyReviewBefore(serve[i], serve[j], now) })
	return serve[0], true
}

// StudyCardAnswerable reports whether an answer may be recorded for the card a
// request names: a card due in Today, a waiting same-day repeat either page may
// serve ahead of its step, or, in Keep going, an Early review. It never loosens
// Today's own protection: a stale, finished or held card is still refused
// there. readyContexts is the Keep going page's bulk readiness read; a Mature
// word's form is only answerable while its Review context is ready.
func StudyCardAnswerable(p StudyProgress, keepGoing bool, readyContexts map[string]ReviewContext, now time.Time) bool {
	if StudyCardIsDue(p, now) || StudyRepeatWaiting(p, now) {
		return true
	}
	return keepGoing && StudyKeepGoingCandidate(p, readyContexts, now)
}

// finishLineWords keeps the words that count towards Today's finish line.
func finishLineWords(words []StudyProgress, now time.Time) []StudyProgress {
	counted := words[:0:0]
	for _, item := range words {
		if StudyCountsToday(item, now) {
			counted = append(counted, item)
		}
	}
	return counted
}

// waitingRepeats keeps the words StudyRepeatWaiting reports.
func waitingRepeats(words []StudyProgress, now time.Time) []StudyProgress {
	repeats := words[:0:0]
	for _, item := range words {
		if StudyRepeatWaiting(item, now) {
			repeats = append(repeats, item)
		}
	}
	return repeats
}

// dueStudyWords splits out the words due at now and the finish-line repeats
// still to come, whether or not their step has ended.
func dueStudyWords(progress []StudyProgress, now time.Time) (due, waiting []StudyProgress) {
	for _, item := range progress {
		switch {
		case StudyCardIsDue(item, now):
			due = append(due, item)
		case StudyCountsToday(item, now):
			waiting = append(waiting, item)
		}
	}
	return due, waiting
}

func studyReviewBefore(a, b StudyProgress, now time.Time) bool {
	if ca, cb := StudyCountsToday(a, now), StudyCountsToday(b, now); ca != cb {
		return ca
	}
	if da, db := StudyReviewDue(a), StudyReviewDue(b); !da.Equal(db) {
		return da.Before(db)
	}
	if !a.IntroducedAt.Equal(b.IntroducedAt) {
		return a.IntroducedAt.Before(b.IntroducedAt)
	}
	if a.CanonicalLemma != b.CanonicalLemma {
		return a.CanonicalLemma < b.CanonicalLemma
	}
	if a.UPOS != b.UPOS {
		return a.UPOS < b.UPOS
	}
	return a.LexicalDiscriminator < b.LexicalDiscriminator
}
