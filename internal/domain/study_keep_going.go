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
	// KeepGoingContextPlanLimit bounds how many Mature candidates Keep going
	// prepares a Review context for when it is opened (ADR 0164 decision 4).
	KeepGoingContextPlanLimit = 10

	// KeepGoingProductionSeconds is the expected time one Production card takes,
	// the time cost a production review's score divides by (ADR 0166 decision 7,
	// provisional).
	KeepGoingProductionSeconds = 12
	// KeepGoingFirstProductionReviews is how many production reviews a first
	// production attempt is expected to need over its first 30 days, at the
	// default FSRS parameters and 0.9 target recall (spec #3505, Further Notes).
	KeepGoingFirstProductionReviews = 4.4
	// KeepGoingFirstProductionCost is a first production attempt's full time
	// cost: the card and the production reviews it will need.
	KeepGoingFirstProductionCost = KeepGoingProductionSeconds + KeepGoingFirstProductionReviews*KeepGoingProductionSeconds
	// KeepGoingFirstProductionGain is the memory a first production attempt
	// gains, on the log scale: the simulation's 60%-Got-it row, ln(1 + S).
	KeepGoingFirstProductionGain = 0.80
	// KeepGoingFirstProductionsPerDay is how many first production attempts
	// Keep going offers a Study day; production reviews are not capped
	// (ADR 0166 decision 7, provisional).
	KeepGoingFirstProductionsPerDay = 10

	// The reading weight's coefficients are provisional (ADR 0164 decision 2).
	// The Current reading matters most, then the other Started Books and the
	// Lookup count equally, then the library occurrence count.
	// KeepGoingUpcomingCurrentCoefficient weights the Current reading's upcoming
	// count, the one the learner is about to read.
	KeepGoingUpcomingCurrentCoefficient = 1.0
	// KeepGoingUpcomingOtherCoefficient weights the sum of the other Started
	// Books' upcoming counts.
	KeepGoingUpcomingOtherCoefficient = 0.5
	// KeepGoingLookupCoefficient weights the language-wide Lookup count.
	KeepGoingLookupCoefficient = 0.5
	// KeepGoingOccurrenceCoefficient weights the library occurrence count.
	KeepGoingOccurrenceCoefficient = 0.25

	// DistinctFormWeight multiplies a Mature Early review's reading weight when
	// its ready Review context shows a Distinct form; UpcomingDistinctFormWeight
	// multiplies it instead when that form is in a Started Book's upcoming text
	// (ADR 0165 decision 4, provisional).
	DistinctFormWeight         = 1.5
	UpcomingDistinctFormWeight = 2
)

// KeepGoingReading is the reading evidence that weights Keep going's score: the
// language-wide reading signals, each item's library occurrence count, and the
// forms Study has shown each word. The page reads them when the card is chosen
// and stores none of them.
type KeepGoingReading struct {
	Signals StudyReadingSignals
	// Occurrences is each item's count across the learner's currently analyzed
	// Books in Reading, by identity. An item absent here has none.
	Occurrences map[StudyItem]int64
	// Shown is every form Study has shown each word, the surfaces the
	// Distinct-form predicate compares against (ADR 0165 decision 2).
	Shown StudyEvidenceForms
}

// weight is the reading weight of an item: one plus the log-scaled reading
// evidence a word in study has. A word with no reading evidence weighs 1, so its
// score is its expected memory gain per second; the library occurrence count
// lifts every word by its own term.
func (r KeepGoingReading) weight(item StudyItem) float64 {
	var other int
	for _, book := range r.Signals.UpcomingOther {
		if book.BookID == r.Signals.CurrentBookID {
			continue
		}
		other += book.Counts[item]
	}
	return 1 +
		KeepGoingUpcomingCurrentCoefficient*math.Log1p(float64(r.Signals.UpcomingCurrent[item])) +
		KeepGoingUpcomingOtherCoefficient*math.Log1p(float64(other)) +
		KeepGoingLookupCoefficient*math.Log1p(float64(r.Signals.LookupCounts[item])) +
		KeepGoingOccurrenceCoefficient*math.Log1p(float64(r.Occurrences[item]))
}

// distinctFormWeight is the multiplier an Early review of the item earns for the
// form its ready Review context shows: UpcomingDistinctFormWeight when that form
// is in a Started Book's upcoming text, DistinctFormWeight when it is Distinct,
// and 1 otherwise (ADR 0165 decision 4).
func (r KeepGoingReading) distinctFormWeight(item StudyProgress, context ReviewContext) float64 {
	if !r.showsDistinctForm(item, context) {
		return 1
	}
	if r.Signals.UpcomingForms[item.StudyItem].Contains(context.Form) {
		return UpcomingDistinctFormWeight
	}
	return DistinctFormWeight
}

// showsDistinctForm reports whether the context shows a Distinct form of the
// word against every form Study has shown it (ADR 0165 decision 2).
func (r KeepGoingReading) showsDistinctForm(item StudyProgress, context ReviewContext) bool {
	return IsDistinctForm(item.Language, context.Form.Surface, r.Shown.Surfaces(item.StudyItem))
}

// KeepGoingReason is the reading evidence for why Keep going offered an Early
// review, from the same signals its score was weighted by. The caller shows the
// first fact it can name: the Started Book the word is upcoming in most, else its
// Lookup count, else how many Study days until it is due.
type KeepGoingReason struct {
	// Count is the word's upcoming occurrences in BookID, the Started Book
	// with the most. Both are zero when no Started Book is about to need the
	// word.
	Count  int
	BookID string
	// LookupCount is the language-wide resolved Lookup count; zero when the
	// word was never looked up.
	LookupCount int
	// DueInDays is how many Study days until the word is due, at least 1: an
	// Early-review candidate is outside Today's due set.
	DueInDays int
}

// StudyKeepGoingReason reads why Keep going may offer the Early review of p at
// now: "Coming up N× in Title" when a Started Book is about to need the word,
// else "You looked this up M×", else "Due in N days". The Book comes first
// whether it is the Current reading or another Started Book; among Books only
// the count decides, ties going to the Current reading, then the lower Book ID.
func StudyKeepGoingReason(p StudyProgress, signals StudyReadingSignals, now time.Time) KeepGoingReason {
	bookID, count := keepGoingUpcomingBook(p.StudyItem, signals)
	return KeepGoingReason{
		Count:       count,
		BookID:      bookID,
		LookupCount: signals.LookupCounts[p.StudyItem],
		// A word in Today's due set never reaches here; the floor keeps a word
		// that is due later today from reading as "Due in 0 days".
		DueInDays: max(1, studyDaysUntil(p.Memory.Due, now)),
	}
}

// keepGoingUpcomingBook is the Started Book about to need the item most, with
// the count it is upcoming there. The Current reading keeps a tie against the
// other Books; among them the lower Book ID wins, so the named Book does not
// depend on read order. A Book with no upcoming occurrence is named only when
// another Book has one too: a count of zero is no reason to name a Book.
func keepGoingUpcomingBook(item StudyItem, signals StudyReadingSignals) (bookID string, count int) {
	if signals.CurrentBookID != "" {
		if current := signals.UpcomingCurrent[item]; current > 0 {
			bookID, count = signals.CurrentBookID, current
		}
	}
	for _, book := range signals.UpcomingOther {
		if book.BookID == signals.CurrentBookID {
			continue
		}
		upcoming := book.Counts[item]
		if upcoming > count || (upcoming == count && upcoming > 0 && book.BookID < bookID) {
			bookID, count = book.BookID, upcoming
		}
	}
	return bookID, count
}

// KeepGoingFormReason is why an Early review that would show a Distinct form was
// offered: the form and the Started Book about to need it most (ADR 0165
// decision 4). It replaces the word's reading reason on that card.
type KeepGoingFormReason struct {
	// Surface is the Distinct form as the ready Review context would show it.
	Surface string
	// Count is the form's upcoming occurrences in BookID, the Started Book with
	// the most. Both are zero when no Started Book is about to need the form,
	// so the card says "New form" instead of "Coming up".
	Count  int
	BookID string
}

// StudyKeepGoingFormReason returns the Distinct form the Early review of p would
// show in its ready Review context, with the Started Book about to need it most.
// ok is false when the context shows no Distinct form, so the card keeps the
// word's reading reason.
func StudyKeepGoingFormReason(p StudyProgress, context ReviewContext, reading KeepGoingReading) (KeepGoingFormReason, bool) {
	if !reading.showsDistinctForm(p, context) {
		return KeepGoingFormReason{}, false
	}
	bookID, count := keepGoingFormBook(p.StudyItem, context.Form, reading.Signals)
	return KeepGoingFormReason{Surface: context.Form.Surface, Count: count, BookID: bookID}, true
}

// keepGoingFormBook is the Started Book about to need the form most, with the
// count it is upcoming there. Surfaces fold as the Review-context ranking folds
// them, so a sentence-initial "Sah" adds to "sah". It applies the word reason's
// tie rule: the Current reading keeps a tie against the other Books, and among
// them the lower Book ID wins, so the named Book does not depend on read order.
func keepGoingFormBook(item StudyItem, form StudyContextForm, signals StudyReadingSignals) (bookID string, count int) {
	counts := signals.UpcomingForms[item].BookCounts(form)
	for id, occurrences := range counts {
		if occurrences <= 0 {
			continue
		}
		if occurrences > count || (occurrences == count && keepGoingBookTieBefore(id, bookID, signals.CurrentBookID)) {
			bookID, count = id, occurrences
		}
	}
	return bookID, count
}

// keepGoingBookTieBefore reports whether a Book with the same upcoming count
// should be named instead of the best so far: the Current reading keeps the tie,
// and among the others the lower Book ID wins.
func keepGoingBookTieBefore(bookID, bestID, current string) bool {
	if bestID == "" {
		return true
	}
	if bookID == current || bestID == current {
		return bookID == current
	}
	return bookID < bestID
}

// studyDaysUntil is how many Study days lie between now and due: 1 when due falls
// on the next Study day, 0 when it falls today or earlier. Counting Study day
// starts keeps it right across daylight-saving changes.
func studyDaysUntil(due, now time.Time) int {
	start := StudyDayStart(now)
	end := StudyDayStart(due)
	days := 0
	for end.After(start) {
		start = start.AddDate(0, 0, 1)
		days++
	}
	return days
}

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
// text (ADR 0157 §3, §5), in the rank order NextReadyReviewContext applies. It
// groups the contexts by word, so each word's contexts are filtered once however
// many candidates read them. A word with no usable context is absent.
func StudyKeepGoingReadyContexts(progress []StudyProgress, contexts []ReviewContext, readText []StudyBookReadText, shown StudyEvidenceForms) map[string]ReviewContext {
	byWord := map[string][]ReviewContext{}
	for _, context := range contexts {
		byWord[context.ProgressID] = append(byWord[context.ProgressID], context)
	}
	ready := map[string]ReviewContext{}
	for _, item := range progress {
		if !StudyReviewRotates(item) {
			continue
		}
		if context, ok := NextReadyReviewContext(item.Language, byWord[item.ID], readText, shown.Surfaces(item.StudyItem)); ok {
			ready[item.ID] = context
		}
	}
	return ready
}

// StudyTodayDoneForKeepGoing reports whether Today is Done as Keep going reads
// it: no review is due in Today, the day's Primer step holds nothing more, and
// no New-word batch on offer awaits an answer. offerOnHand is whether Today
// holds such a batch, whose declined instance keeps Today Done; primer is the
// day's Primer state, which Keep going never serves. A same-day repeat (a
// learning or relearning word) does not count: Keep going serves it, as Today
// does, so a review graded Again in Keep going stays in the stream rather than
// handing the learner back to Today. Cards Today still shows now, and words a
// taken batch has not introduced, are checked before this rule.
func StudyTodayDoneForKeepGoing(progress []StudyProgress, ledger StudyBatchLedger, offerOnHand bool, primer StudyPrimerToday, now time.Time) bool {
	today := StudyToday{Finished: true}
	for _, item := range progress {
		if item.Memory.State == StudyStateReview && StudyCountsToday(item, now) {
			today.Finished = false
			break
		}
	}
	return TodayDone(today, ledger, offerOnHand, primer)
}

// StudyKeepGoingChoice is what Keep going serves next: a review, a Production
// card, or a new word to introduce. Exactly one of Progress, Production and
// NewWord is set.
type StudyKeepGoingChoice struct {
	Progress StudyProgress
	// NewWord is the word to introduce, in stream order. The page introduces it
	// and serves it at once on Today's introduction card.
	NewWord *StudyBatchItem
	// Production is the Production card to serve: a Mature word's second
	// memory, with the sentences it may show and each one's last production use.
	Production *StudyProductionCandidate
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
// under Acquiring and only below the day's new-word allowance. production are
// the words a Production card may be served for, with their usable sentences;
// they are scored beside Early reviews and new words and offered under Acquiring
// and Maintaining. productionProgress is every Production progress row Keep
// going reads, which the day's first-attempt cap counts: once
// KeepGoingFirstProductionsPerDay first attempts were made in the current Study
// day, only words that already have Production progress are offered, so
// production reviews stay uncapped. The caller has already checked each
// Production sentence against Read text; this function still drops a word that
// is no longer Mature, is held, withdrawn or re-introducing, or is an Idiom. It
// is a pure function of the progress, the candidates, the Production progress,
// the language's Study status, each Mature word's ready Review context, the
// reading evidence, the time and the scheduler, and it writes nothing. When no
// candidate is worth the time, it serves the soonest same-day repeat that is
// still to come rather than stopping, so an Again in Keep going is never left
// unanswered. ok is false when not even a repeat is pending: no candidate
// remains or the best score is below KeepGoingStopScore, and no same-day repeat
// waits later in the current Study day. A language that is Paused offers
// nothing (ADR 0164 decision 7).
func NextStudyKeepGoing(progress []StudyProgress, newWords []StudyBatchItem, production []StudyProductionCandidate, productionProgress []ProductionProgress, status StudyStatus, readyContexts map[string]ReviewContext, reading KeepGoingReading, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) (choice StudyKeepGoingChoice, ok bool, err error) {
	if status == StudyStatusPaused {
		return StudyKeepGoingChoice{}, false, nil
	}
	eligibleProduction := keepGoingProductionCandidates(production)
	if !StudyKeepGoingFirstProductionsAllowed(productionProgress, now) {
		eligibleProduction = keepGoingProductionReviews(eligibleProduction)
	}
	if repeat, ok := keepGoingRepeatChoice(progress, eligibleProduction, now); ok {
		return repeat, true, nil
	}
	if scheduler == nil || recaller == nil {
		return StudyKeepGoingChoice{}, false, errKeepGoingNoScheduling
	}
	scored, err := StudyKeepGoingEarlyReviews(progress, readyContexts, reading, now, scheduler, recaller)
	if err != nil {
		return StudyKeepGoingChoice{}, false, err
	}
	productionScored, err := StudyKeepGoingProductionScores(eligibleProduction, reading, now, scheduler, recaller)
	if err != nil {
		return StudyKeepGoingChoice{}, false, err
	}
	chosen, chosenScore, hasChoice := keepGoingScoredChoice(progress, scored, productionScored, newWords, status, reading, now)
	if hasChoice && chosenScore >= KeepGoingStopScore {
		return chosen, true, nil
	}
	if repeat, ok := keepGoingPendingRepeatChoice(progress, eligibleProduction, now); ok {
		return repeat, true, nil
	}
	return StudyKeepGoingChoice{}, false, nil
}

// keepGoingRepeatChoice is the due same-day repeat Keep going serves before any
// scored card: a production repeat first, then a recognition one.
func keepGoingRepeatChoice(progress []StudyProgress, production []StudyProductionCandidate, now time.Time) (StudyKeepGoingChoice, bool) {
	if repeats := productionRepeats(production, now); len(repeats) > 0 {
		repeat := repeats[0]
		return StudyKeepGoingChoice{Production: &repeat}, true
	}
	if repeats := keepGoingRepeats(progress, now); len(repeats) > 0 {
		return StudyKeepGoingChoice{Progress: repeats[0]}, true
	}
	return StudyKeepGoingChoice{}, false
}

// keepGoingPendingRepeatChoice is the same-day repeat Keep going serves when it
// would otherwise stop: none is due yet, but one comes back later in the
// current Study day. The soonest due wins, whether it is a recognition or a
// Production repeat; on equal due times a Production repeat keeps the order the
// due-repeat rule pins.
func keepGoingPendingRepeatChoice(progress []StudyProgress, production []StudyProductionCandidate, now time.Time) (StudyKeepGoingChoice, bool) {
	recognition, hasRecognition := keepGoingPendingRepeat(progress, now)
	pendingProduction, hasProduction := productionPendingRepeatChoice(production, now)
	switch {
	case hasRecognition && hasProduction:
		if !pendingProduction.Production.Memory.Due.After(StudyReviewDue(recognition)) {
			return StudyKeepGoingChoice{Production: &pendingProduction}, true
		}
		return StudyKeepGoingChoice{Progress: recognition}, true
	case hasProduction:
		return StudyKeepGoingChoice{Production: &pendingProduction}, true
	case hasRecognition:
		return StudyKeepGoingChoice{Progress: recognition}, true
	}
	return StudyKeepGoingChoice{}, false
}

// keepGoingPendingRepeat is the soonest same-day repeat that is not due yet, or
// none.
func keepGoingPendingRepeat(progress []StudyProgress, now time.Time) (StudyProgress, bool) {
	soonest := StudyProgress{}
	found := false
	for _, item := range progress {
		if !studyPendingRepeat(item, now) {
			continue
		}
		if !found || pendingRepeatBefore(item, soonest, now) {
			soonest, found = item, true
		}
	}
	return soonest, found
}

// pendingRepeatBefore orders two pending repeats: the sooner due first, ties
// broken by the order Today's repeats use.
func pendingRepeatBefore(a, b StudyProgress, now time.Time) bool {
	da, db := StudyReviewDue(a), StudyReviewDue(b)
	if !da.Equal(db) {
		return da.Before(db)
	}
	return studyReviewBefore(a, b, now)
}

// studyPendingRepeat reports whether the word is a same-day repeat that is not
// due yet but comes back later in the current Study day: a learning or
// relearning word. The guards are StudyCardIsDue's, with the due-time check
// relaxed; a repeat capped at the next Study-day boundary belongs to the day it
// falls in and is not pulled forward.
func studyPendingRepeat(item StudyProgress, now time.Time) bool {
	if item.Memory.State != StudyStateLearning && item.Memory.State != StudyStateRelearning {
		return false
	}
	if item.Withdrawn || item.Held || item.StudyContextReplaced(now) || item.Reintroducing || studyCarriedOver(item, now) {
		return false
	}
	due := StudyReviewDue(item)
	return due.After(now) && due.Before(NextStudyDayStart(now))
}

// StudyKeepGoingPendingRepeat reports whether Keep going may serve the word
// before its due time: a learning or relearning word whose card comes due later
// in the current Study day. It is the recognition half of the pending-repeat
// rule NextStudyKeepGoing applies at its stop, so the page accepts a grade for
// exactly the card the selector serves.
func StudyKeepGoingPendingRepeat(p StudyProgress, now time.Time) bool {
	return studyPendingRepeat(p, now)
}

// keepGoingScoredChoice is the highest-scoring of an Early review, a Production
// card and a new word. A tie keeps the order Early review, production, new
// word: an Early review never gives way to an equally good candidate, as it has
// never given way to an equal new word.
func keepGoingScoredChoice(progress []StudyProgress, scored []StudyKeepGoingScored, production []StudyKeepGoingProduction, newWords []StudyBatchItem, status StudyStatus, reading KeepGoingReading, now time.Time) (StudyKeepGoingChoice, float64, bool) {
	best, bestScore, found := keepGoingBestEarlyReview(scored, now)
	productionWord, productionScore, hasProduction := keepGoingBestProduction(production)
	newWord, newWordScore, hasNewWord := keepGoingBestNewWord(newWords, reading)
	hasNewWord = hasNewWord && StudyKeepGoingNewWordsAllowed(progress, status, now)
	var chosen StudyKeepGoingChoice
	chosenScore := 0.0
	hasChoice := false
	if found {
		chosen, chosenScore, hasChoice = StudyKeepGoingChoice{Progress: best}, bestScore, true
	}
	if hasProduction && (!hasChoice || productionScore > chosenScore) {
		word := productionWord
		chosen, chosenScore, hasChoice = StudyKeepGoingChoice{Production: &word}, productionScore, true
	}
	if hasNewWord && (!hasChoice || newWordScore > chosenScore) {
		word := newWord
		chosen, chosenScore, hasChoice = StudyKeepGoingChoice{NewWord: &word}, newWordScore, true
	}
	return chosen, chosenScore, hasChoice
}

// keepGoingProductionCandidates keeps the Production candidates that are still
// eligible: Mature, not held, withdrawn or re-introducing, not an Idiom, with a
// usable sentence. Read text is checked by the caller, which is the only one
// that reads the sentences' positions.
func keepGoingProductionCandidates(candidates []StudyProductionCandidate) []StudyProductionCandidate {
	eligible := make([]StudyProductionCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if !StudyProductionEligible(candidate.Progress, candidate.Sentences) {
			continue
		}
		eligible = append(eligible, candidate)
	}
	return eligible
}

// keepGoingProductionReviews keeps only the candidates that already have
// Production progress: once the day's first attempts are spent, Keep going still
// offers production reviews, which the cap never limits.
func keepGoingProductionReviews(candidates []StudyProductionCandidate) []StudyProductionCandidate {
	reviews := make([]StudyProductionCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.Production.ID != "" {
			reviews = append(reviews, candidate)
		}
	}
	return reviews
}

// keepGoingBestNewWord is the highest-scoring new word, or none. They all gain
// the same memory for the same time, so their reading weight decides; equal
// scores keep stream order.
func keepGoingBestNewWord(newWords []StudyBatchItem, reading KeepGoingReading) (StudyBatchItem, float64, bool) {
	best := StudyBatchItem{}
	bestScore := 0.0
	found := false
	for _, word := range newWords {
		score := reading.weight(word.StudyItem) * KeepGoingNewWordGain / KeepGoingNewWordSeconds
		if !found || score > bestScore {
			best, bestScore, found = word, score, true
		}
	}
	return best, bestScore, found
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
// the words a second time. A ready context that shows a Distinct form multiplies
// the word's reading weight (ADR 0165 decision 4). Words above the recall floor
// are left out: Keep going never offers them.
func StudyKeepGoingEarlyReviews(progress []StudyProgress, readyContexts map[string]ReviewContext, reading KeepGoingReading, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) ([]StudyKeepGoingScored, error) {
	if scheduler == nil || recaller == nil {
		return nil, errKeepGoingNoScheduling
	}
	scored := make([]StudyKeepGoingScored, 0, len(progress))
	for _, candidate := range progress {
		if !studyKeepGoingEligible(candidate, now) {
			continue
		}
		formWeight := 1.0
		needsContext := StudyReviewRotates(candidate)
		if needsContext {
			context, ready := readyContexts[candidate.ID]
			needsContext = !ready
			if ready {
				formWeight = reading.distinctFormWeight(candidate, context)
			}
		}
		score, kept, err := keepGoingEarlyScore(candidate, reading, now, scheduler, recaller)
		if err != nil {
			return nil, err
		}
		if !kept {
			continue
		}
		scored = append(scored, StudyKeepGoingScored{Progress: candidate, Score: score * formWeight, NeedsContext: needsContext})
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

// keepGoingBestEarlyReview is the highest-scoring candidate with a ready
// context. The caller decides whether its score is worth offering against the
// stop score and any new word.
func keepGoingBestEarlyReview(scored []StudyKeepGoingScored, now time.Time) (StudyProgress, float64, bool) {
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
	return best, bestScore, found
}

// StudyKeepGoingProduction is one Production candidate with its score.
type StudyKeepGoingProduction struct {
	Candidate StudyProductionCandidate
	Score     float64
}

// StudyKeepGoingProductionScores scores every Production candidate at now. A
// first production attempt (a word with no Production progress) gains
// KeepGoingFirstProductionGain over its full cost, KeepGoingFirstProductionCost.
// A production review scores the FSRS gain on the log scale times the predicted
// recall, per KeepGoingProductionSeconds, as an Early review does; a word above
// the recall floor is left out, because Keep going never offers it.
func StudyKeepGoingProductionScores(candidates []StudyProductionCandidate, reading KeepGoingReading, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) ([]StudyKeepGoingProduction, error) {
	if scheduler == nil || recaller == nil {
		return nil, errKeepGoingNoScheduling
	}
	scored := make([]StudyKeepGoingProduction, 0, len(candidates))
	for _, candidate := range candidates {
		if productionDueRepeat(candidate.Production, now) {
			continue
		}
		score, kept, err := keepGoingProductionScore(candidate, reading, now, scheduler, recaller)
		if err != nil {
			return nil, err
		}
		if !kept {
			continue
		}
		scored = append(scored, StudyKeepGoingProduction{Candidate: candidate, Score: score})
	}
	return scored, nil
}

// keepGoingProductionScore is one Production candidate's score: a first attempt
// gains KeepGoingFirstProductionGain over its full cost, and a production review
// the FSRS gain on the log scale, both times the word's reading weight. kept is
// false when the production review is above the recall floor, which the caller
// must not offer.
func keepGoingProductionScore(candidate StudyProductionCandidate, reading KeepGoingReading, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) (float64, bool, error) {
	weight := reading.weight(candidate.Progress.StudyItem)
	production := candidate.Production
	if production.ID == "" {
		return weight * KeepGoingFirstProductionGain / KeepGoingFirstProductionCost, true, nil
	}
	// A production memory still repeating is served as a repeat when due, and
	// is not scored as a review before then.
	if production.Memory.State != StudyStateReview {
		return 0, false, nil
	}
	recall, gain, kept, err := keepGoingRecallGain(production.Memory, now, scheduler, recaller)
	if err != nil || !kept {
		return 0, false, err
	}
	return weight * recall * gain / KeepGoingProductionSeconds, true, nil
}

// keepGoingBestProduction is the highest-scoring Production candidate, or none.
// Equal scores keep the candidate order, so the choice does not depend on read
// order.
func keepGoingBestProduction(scored []StudyKeepGoingProduction) (StudyProductionCandidate, float64, bool) {
	best := StudyProductionCandidate{}
	bestScore := 0.0
	found := false
	for _, candidate := range scored {
		if !found || candidate.Score > bestScore {
			best, bestScore, found = candidate.Candidate, candidate.Score, true
		}
	}
	return best, bestScore, found
}

// StudyKeepGoingDueRepeat reports whether Keep going serves a due same-day
// repeat before any scored candidate. It lets the page skip reading new-word
// candidates for a pull that will serve the repeat.
func StudyKeepGoingDueRepeat(progress []StudyProgress, now time.Time) bool {
	for _, item := range progress {
		if studyDueRepeat(item, now) {
			return true
		}
	}
	return false
}

// studyDueRepeat reports whether the word is a due same-day repeat: a new,
// learning or relearning word whose card is due now. A Review-state word due now
// is part of Today's due set and stays there, so it is not one.
func studyDueRepeat(item StudyProgress, now time.Time) bool {
	return item.Memory.State != StudyStateReview && StudyCardIsDue(item, now)
}

// keepGoingRepeats are the due cards Keep going serves before an Early review:
// the same-day repeats of words it introduced or reviewed, which Today has
// already handed over. Only a new, learning or relearning word can be one; a
// Review-state word due now is part of Today's due set and stays there.
func keepGoingRepeats(progress []StudyProgress, now time.Time) []StudyProgress {
	var repeats []StudyProgress
	for _, item := range progress {
		if studyDueRepeat(item, now) {
			repeats = append(repeats, item)
		}
	}
	sort.SliceStable(repeats, func(i, j int) bool { return studyReviewBefore(repeats[i], repeats[j], now) })
	return repeats
}

// keepGoingEarlyScore is an Early review's score: its predicted recall times the
// memory it gains, divided by the seconds a review takes, times the word's
// reading weight. kept is false when the word is above the recall floor, which
// the caller must not offer.
func keepGoingEarlyScore(item StudyProgress, reading KeepGoingReading, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) (float64, bool, error) {
	recall, gain, kept, err := keepGoingRecallGain(item.Memory, now, scheduler, recaller)
	if err != nil || !kept {
		return 0, false, err
	}
	return reading.weight(item.StudyItem) * recall * gain / KeepGoingReviewSeconds, true, nil
}

// keepGoingRecallGain previews a Got it for a memory: the predicted recall now
// and the stability it would gain. kept is false when recall is above
// KeepGoingRecallFloor, which Keep going must not offer.
func keepGoingRecallGain(memory StudyMemory, now time.Time, scheduler StudyScheduler, recaller StudyRecaller) (recall, gain float64, kept bool, err error) {
	recall, err = recaller.Recall(memory, now)
	if err != nil {
		return 0, 0, false, err
	}
	if recall > KeepGoingRecallFloor {
		return 0, 0, false, nil
	}
	after, err := scheduler.Schedule(memory, StudyGradeGotIt, now)
	if err != nil {
		return 0, 0, false, err
	}
	return recall, math.Log1p(after.Stability) - math.Log1p(memory.Stability), true, nil
}
