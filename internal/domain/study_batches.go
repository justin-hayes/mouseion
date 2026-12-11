package domain

import (
	"sort"
	"time"
)

// Pilot starting values for how many New-word batches Today offers (spec
// #2691). They are constants, not learner settings.
const (
	// StudyBatchesPerDay is the most New-word batches offered on one Study day
	// (three batches of ten words).
	StudyBatchesPerDay = 3
	// StudyBrakeOneBatchForecast is the forecast review count from which at
	// most one batch is offered on the Study day.
	StudyBrakeOneBatchForecast = 100
	// StudyBrakeNoBatchForecast is the forecast review count from which no
	// batch is offered.
	StudyBrakeNoBatchForecast = 150
)

// StudyForecast is the number of reviews forecast for the next Study day: the
// words in study, other than those introduced and not yet answered, whose
// review is due on the next Study day or earlier. It applies the rule Today
// uses (a review is due on the Study day containing its due time), so what is
// counted here is what Today then shows. A held word gets no reviews, so it
// is not counted. A word repeating today counts, since
// it becomes a review the next day.
func StudyForecast(progress []StudyProgress, now time.Time) int {
	end := NextStudyDayStart(NextStudyDayStart(now))
	count := 0
	for _, item := range progress {
		if item.Withdrawn || item.Held || item.Memory.State == StudyStateNew {
			continue
		}
		if StudyReviewDue(item).Before(end) {
			count++
		}
	}
	return count
}

// StudyBatchesAllowed is how many New-word batches may be offered on a Study
// day to a language with the given Study status and forecast review load. A
// language that is not Acquiring takes none (ADR 0145). An Acquiring one gets
// the daily cap, lowered to one at StudyBrakeOneBatchForecast reviews and to
// none at StudyBrakeNoBatchForecast.
func StudyBatchesAllowed(status StudyStatus, forecast int) int {
	switch {
	case status != StudyStatusAcquiring:
		return 0
	case forecast >= StudyBrakeNoBatchForecast:
		return 0
	case forecast >= StudyBrakeOneBatchForecast:
		return 1
	}
	return StudyBatchesPerDay
}

// studyBatchesLeftUnder is how many more batches the limit allows on a day
// whose ledger is given: the limit less the batches taken or declined. Offering
// alone uses none.
func studyBatchesLeftUnder(ledger StudyBatchLedger, limit int) int {
	return max(0, limit-ledger.Decided())
}

// StudyBatchTakeable reports whether a batch may be taken on a day whose
// ledger is given under a limit on the batches offered (StudyBatchesAllowed).
// The limit counts distinct batches offered, declined ones included, but a
// batch the learner declined may still be taken: it is that same batch, so it
// consumes no other. A batch left under the limit is takeable; so is a declined
// one while fewer than the limit are taken. It is the one rule the page and
// both stores read.
func StudyBatchTakeable(ledger StudyBatchLedger, limit int) bool {
	return studyBatchesLeftUnder(ledger, limit) > 0 || (ledger.Declined > 0 && ledger.Taken < limit)
}

// StudyBatchOfferable reports whether a batch may be offered or taken on a day
// whose ledger is given. Declining ends only Today's own offers, not the batch
// itself (see TodayDone): the learner may still take the declined batch, or a
// remaining one, while the cap and the backlog brake allow it. A batch left
// (StudyBatchesLeft) is always offerable.
func StudyBatchOfferable(ledger StudyBatchLedger, status StudyStatus, forecast int) bool {
	return StudyBatchTakeable(ledger, StudyBatchesAllowed(status, forecast))
}

// StudyBatchesLeft is how many New-word batches Today can still offer on a day
// whose ledger is given: the batches StudyBatchesAllowed lets the forecast
// allow, less those already taken or declined. Today's offer and the Study
// overview read it alongside the day's new-word allowance
// (StudyNewWordAllowance): a batch is offered exactly when one is left or a
// declined one is still takeable (StudyBatchOfferable) and a full batch fits in
// the allowance. It ignores the reviews still due, so before they are answered
// it is the figure that will be on offer after them. It counts a declined batch
// as used, though StudyBatchTakeable still lets the learner take it.
func StudyBatchesLeft(ledger StudyBatchLedger, status StudyStatus, forecast int) int {
	return studyBatchesLeftUnder(ledger, StudyBatchesAllowed(status, forecast))
}

// StudyNewWordAllowance is how many new words may enter study on one Study day:
// the batch size for every New-word batch the Study status and the backlog
// brake allow. Keep going introduces new words one at a time, and they count
// against this same allowance (ADR 0164 decision 3).
func StudyNewWordAllowance(status StudyStatus, forecast int) int {
	return StudyBatchesAllowed(status, forecast) * StudyBatchSize
}

// StudyNewWordCount is how many new words entered study on the current Study
// day: the words whose introduction falls on or after the day's start and
// before the next day's start, however they were introduced, except by
// Screening, which takes no part in the new-word allowance (ADR 0179 §1). The
// words of a taken batch, an Already-known answer and a carried-over word
// re-taken today all count, because each sets the introduction time to when it
// was taken. A word whose progress row goes drops out. It reads the progress
// already loaded, so it needs no stored count.
func StudyNewWordCount(progress []StudyProgress, now time.Time) int {
	start, end := StudyDayStart(now), NextStudyDayStart(now)
	count := 0
	for _, item := range progress {
		if item.Screened {
			continue
		}
		if !item.IntroducedAt.Before(start) && item.IntroducedAt.Before(end) {
			count++
		}
	}
	return count
}

// StudyNewWordBatchesLeft is how many more full New-word batches the day's
// new-word allowance leaves: the allowance less the words already introduced,
// in whole batches, never below zero. Today offers a batch only while one is
// left, so a batch never takes the count past the allowance.
func StudyNewWordBatchesLeft(introduced, allowance int) int {
	return max(0, (allowance-introduced)/StudyBatchSize)
}

// StudyWaitingCounts is the prepared new items a future New-word batch could
// still offer, by kind: ready current Study material of words and Idioms not in
// study, not held by an open Wrong-word report and not Discarded.
type StudyWaitingCounts struct {
	Words, Idioms int
}

// Total is the items of both kinds.
func (c StudyWaitingCounts) Total() int { return c.Words + c.Idioms }

// StudyWaitingBeyondToday is what waits beyond today's batches: the offerable
// ready items less what the batches left today will take (batchesLeft x
// StudyBatchSize), never below zero. Today's batches take words before Idioms,
// so a shortfall comes off the words first.
func StudyWaitingBeyondToday(offerable StudyWaitingCounts, batchesLeft int) StudyWaitingCounts {
	taken := max(batchesLeft, 0) * StudyBatchSize
	fromWords := min(taken, offerable.Words)
	return StudyWaitingCounts{
		Words:  offerable.Words - fromWords,
		Idioms: max(0, offerable.Idioms-(taken-fromWords)),
	}
}

// studyCarriedOver reports whether the word was taken in an earlier Study
// day's batch and never answered. It is held out of Today until the batch it
// now belongs to is taken.
func studyCarriedOver(p StudyProgress, now time.Time) bool {
	return !p.Withdrawn && !p.Held && p.Memory.State == StudyStateNew && !p.Graded() && p.IntroducedAt.Before(StudyDayStart(now))
}

// StudyCarryOver returns the words taken on an earlier Study day and not yet
// introduced, oldest first. They lead the next batch and count towards its
// size, the daily cap and the backlog brake. A held word is not carried over. While no batch is taken they are
// not shown, so under the brake they wait at the front of the stream.
func StudyCarryOver(progress []StudyProgress, now time.Time) []StudyProgress {
	var carried []StudyProgress
	for _, item := range progress {
		if studyCarriedOver(item, now) {
			carried = append(carried, item)
		}
	}
	sort.SliceStable(carried, func(i, j int) bool { return studyIntroducedBefore(carried[i], carried[j]) })
	return carried
}

// StudyUnintroduced returns the words of a batch taken on the current Study
// day that the learner has not yet answered. Another batch is offered only
// once they are answered.
func StudyUnintroduced(progress []StudyProgress, now time.Time) []StudyProgress {
	var pending []StudyProgress
	for _, item := range progress {
		if !item.Withdrawn && !item.Held && !item.Graded() && !studyCarriedOver(item, now) && !item.StudyContextReplaced(now) {
			pending = append(pending, item)
		}
	}
	sort.SliceStable(pending, func(i, j int) bool { return studyIntroducedBefore(pending[i], pending[j]) })
	return pending
}

// StudyUnintroducedBatchWords returns the unintroduced words that belong to a
// New-word batch taken today, which are still Today's cards. A batch introduces
// all its words at one instant and records itself in the day's ledger; a Keep
// going introduction introduces one word at a time and takes no batch slot. So
// an unintroduced word that keeps an introduction instant of its own, on a day
// with more introduction instants than batch takes, is a Keep going
// introduction, not a batch word. A one-word batch looks the same as a Keep
// going introduction when more introduction instants than takes exist; its card
// is the same either way.
func StudyUnintroducedBatchWords(progress []StudyProgress, ledger StudyBatchLedger, now time.Time) []StudyProgress {
	pending := StudyUnintroduced(progress, now)
	if len(pending) == 0 || ledger.Taken == 0 {
		return nil
	}
	start := StudyDayStart(now)
	instants := map[int64]int{}
	for _, item := range progress {
		if item.Screened || item.IntroducedAt.Before(start) {
			continue // Screening is not a batch introduction (ADR 0179 §1)
		}
		instants[item.IntroducedAt.UnixNano()]++
	}
	// While no more introduction instants exist than batch takes, every
	// instant is a batch's: the learner has introduced no word from Keep going
	// today.
	allTaken := len(instants) <= ledger.Taken
	var batch []StudyProgress
	for _, item := range pending {
		if allTaken || instants[item.IntroducedAt.UnixNano()] > 1 {
			batch = append(batch, item)
		}
	}
	return batch
}

// StudyNotYetIntroduced reports whether the word was taken in a New-word batch
// and the learner has not answered it yet, whether the batch was taken earlier
// or on the current Study day. A held, withdrawn or answered word is not: it
// has no introduction still to come.
func StudyNotYetIntroduced(p StudyProgress) bool {
	return !p.Withdrawn && !p.Held && !p.Graded() && p.Memory.State == StudyStateNew
}

func studyIntroducedBefore(a, b StudyProgress) bool {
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

// StudyCurrentBatch returns the words of the latest New-word batch taken on the
// current Study day, in introduction order. A batch's words are introduced
// together, so they share the take's introduction time. A withdrawn or held
// word is left out: it has no card to answer. A screened word was introduced
// outside a batch, so it is never part of one (ADR 0179 §1). The batch is empty
// when none was taken on the current Study day.
func StudyCurrentBatch(progress []StudyProgress, now time.Time) []StudyProgress {
	start := StudyDayStart(now)
	var latest time.Time
	for _, item := range progress {
		if item.Screened {
			continue
		}
		if !item.IntroducedAt.Before(start) && item.IntroducedAt.After(latest) {
			latest = item.IntroducedAt
		}
	}
	if latest.IsZero() {
		return nil
	}
	var batch []StudyProgress
	for _, item := range progress {
		if item.Screened {
			continue
		}
		if item.IntroducedAt.Equal(latest) && !item.Withdrawn && !item.Held {
			batch = append(batch, item)
		}
	}
	sort.SliceStable(batch, func(i, j int) bool { return studyIntroducedBefore(batch[i], batch[j]) })
	return batch
}

// StudyBatchCompletedBy reports whether answering the word completes the current
// batch: the word is in it and not yet answered, and every other word of the
// batch is.
func StudyBatchCompletedBy(progress []StudyProgress, progressID string, now time.Time) bool {
	batch := StudyCurrentBatch(progress, now)
	found := false
	for _, item := range batch {
		switch {
		case item.ID == progressID:
			if item.Graded() {
				return false
			}
			found = true
		case !item.Graded():
			return false
		}
	}
	return found
}

// StudyBatchIsShort reports whether a batch holds fewer words than a full
// batch while more words are still being prepared, so Today says why.
func StudyBatchIsShort(batch []StudyBatchItem, preparing int) bool {
	return len(batch) < StudyBatchSize && preparing > 0
}
