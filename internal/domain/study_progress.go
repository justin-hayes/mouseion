package domain

import (
	"errors"
	"time"
)

// StudyBatchSize is how many new words a New-word batch offers (spec #2691).
const StudyBatchSize = 10

// StudyGrade is the learner's answer to a Study card. Study has exactly two
// grades; they map to FSRS Again and Good, never Hard or Easy (ADR 0134 §5).
type StudyGrade string

const (
	// StudyGradeAgain keeps the word in learning and repeats it the same day.
	StudyGradeAgain StudyGrade = "again"
	// StudyGradeGotIt is a recalled answer.
	StudyGradeGotIt StudyGrade = "got-it"
)

// ParseStudyGrade reads a grade from its stored or submitted name.
func ParseStudyGrade(name string) (StudyGrade, bool) {
	switch grade := StudyGrade(name); grade {
	case StudyGradeAgain, StudyGradeGotIt:
		return grade, true
	}
	return "", false
}

// StudyCardState is where a word is in the FSRS lifecycle.
type StudyCardState string

const (
	// StudyStateNew is a word introduced but not yet graded.
	StudyStateNew StudyCardState = "new"
	// StudyStateLearning is a word still repeating on the day it was introduced.
	StudyStateLearning StudyCardState = "learning"
	// StudyStateReview is a word on a day-scale schedule.
	StudyStateReview StudyCardState = "review"
	// StudyStateRelearning is a reviewed word that was forgotten and repeats
	// on the same day.
	StudyStateRelearning StudyCardState = "relearning"
)

// StudyMemory is a word's scheduling state: the FSRS memory state and due time.
// It is plain values, so the domain stays free of the scheduling library. The
// review log stores it before and after every grade, which is enough to replay
// the history under other parameters.
type StudyMemory struct {
	State          StudyCardState `json:"state"`
	Due            time.Time      `json:"due"`
	Stability      float64        `json:"stability"`
	Difficulty     float64        `json:"difficulty"`
	ScheduledDays  int64          `json:"scheduled_days"`
	Reps           int64          `json:"reps"`
	Lapses         int64          `json:"lapses"`
	RemainingSteps int            `json:"remaining_steps"`
	LastReview     time.Time      `json:"last_review"`
}

// NewStudyMemory is the state of a word at introduction: new and due now.
func NewStudyMemory(now time.Time) StudyMemory {
	return StudyMemory{State: StudyStateNew, Due: now.UTC()}
}

// StudyWithdrawnNoSuitableContext is the reason a word is withdrawn when no
// other context passes the sentence-quality gate after an Unsuitable-context
// report (ADR 0135 §3).
const StudyWithdrawnNoSuitableContext = "no_suitable_context"

// StudyProgress is one word in study (ADR 0134 §2): its scheduling state, when
// it was introduced, the meaning it was learned with and the Study material it
// is currently reviewed in. It belongs to the word, never to a Book.
type StudyProgress struct {
	ID, OwnerID string
	StudyItem
	MaterialID     string
	IntroducedAt   time.Time
	LearnedMeaning string
	// LearnedCitations are the dictionary senses the Learned meaning was made
	// with, and the pin they were made against, copied from the material at
	// introduction and at every re-anchoring. A later pin change never
	// re-introduces the word. They are empty for a modern-language word.
	LearnedCitations StudyCitations
	Memory           StudyMemory
	// Withdrawn marks a word a correction left with no valid occurrence. Its
	// progress is kept and it is not due.
	Withdrawn bool
	// WithdrawnReason says why the word was withdrawn: empty for a withdrawal
	// by a correction, StudyWithdrawnNoSuitableContext when every context was
	// reported as unsuitable.
	WithdrawnReason string
	// Held marks a word with an open Wrong-word report (ADR 0135 §2) or a
	// discard (ADR 0146 §5). It is derived from the open reports and discards,
	// never stored on the word: a held word gets no reviews, is not
	// part of Today's finish line and does not fall overdue. Its progress is
	// kept.
	Held bool
	// ContextReportedAt is when the learner last reported the word's context as
	// unsuitable (ADR 0135 §3), zero when they never did. It is derived from the
	// open Unsuitable-context reports. The reported review is ungraded and the
	// word is re-introduced from another context, so it waits for the next Study
	// day (StudyContextReplaced).
	ContextReportedAt time.Time
	// CorrectedAt is when a correction re-introduced the word in new Study
	// material, zero for a word never corrected. Reintroducing is true while
	// the word's replacement material is still being prepared: the review is
	// due but there is no card to show yet.
	CorrectedAt time.Time
	// MeaningRefreshedAt is when a Study material refresh changed the word's
	// Learned meaning, zero for a word whose refresh kept the same meaning. The
	// card notes the change until the learner answers (MeaningChanged).
	MeaningRefreshedAt time.Time
	Reintroducing      bool
	// AwaitingFirstMaterial is true for a word answered Already known from Known
	// vocabulary, or on a Screening page (ADR 0179 §8), whose first Study
	// material is not prepared yet. It is Reintroducing too, but no correction:
	// the word shows no Corrected mark.
	AwaitingFirstMaterial bool
	// Screened is true for a word a Screening page answered Already known. It
	// never counts against the new-word allowance (ADR 0179 §1). It is derived
	// from the word's screening Already-known event, so it outlives the
	// placeholder the answer writes.
	Screened             bool
	CreatedAt, UpdatedAt time.Time
}

// StudyContextReplaced reports that the learner reported the word's context as
// unsuitable on the current Study day. The word is not shown again today, and
// is not part of Today's finish line: it is re-introduced from another context
// on the next Study day, with its schedule untouched.
func (p StudyProgress) StudyContextReplaced(now time.Time) bool {
	return !p.ContextReportedAt.IsZero() && !p.ContextReportedAt.Before(StudyDayStart(now))
}

// Corrected reports that the word's card is its re-introduction after a
// correction: it was moved to new material and has not been answered since.
func (p StudyProgress) Corrected() bool {
	return !p.CorrectedAt.IsZero() && (p.Memory.LastReview.IsZero() || p.Memory.LastReview.Before(p.CorrectedAt))
}

// MeaningChanged reports that a refresh changed the word's Learned meaning and
// the learner has not answered since. It is the note a refreshed card shows;
// it is never the Corrected mark.
func (p StudyProgress) MeaningChanged() bool {
	return !p.MeaningRefreshedAt.IsZero() && (p.Memory.LastReview.IsZero() || p.Memory.LastReview.Before(p.MeaningRefreshedAt))
}

// Graded reports whether the learner has answered the word at least once.
func (p StudyProgress) Graded() bool { return p.Memory.Reps > 0 }

// StudyAlreadyKnownDays is the interval an Already-known answer schedules the
// word with: the Mature threshold, so the word is Mature at once
// (ADR 0136 §1).
const StudyAlreadyKnownDays = MatureDays

// studyAlreadyKnownDifficulty is the FSRS difficulty an Already-known word
// starts with, the middle of the scale: the learner told us nothing about how
// hard it is.
const studyAlreadyKnownDifficulty = 5.0

// StudyAlreadyKnownOffered reports whether the word's card offers the Already
// known answer: only the review that introduces a word, never a later one. An
// introduction is a word or Idiom nobody has answered yet.
func StudyAlreadyKnownOffered(p StudyProgress) bool {
	return !p.Withdrawn && !p.Graded() && p.Memory.State == StudyStateNew
}

// StudyAlreadyKnownMemory is the scheduling state of a word the learner
// answered Already known on its introduction: in the review state with an
// interval of at least StudyAlreadyKnownDays, so it is Mature at once. It is
// an answered card (one rep), and ordinary reviews follow: a lapse sends it
// into relearning, which ends maturity.
func StudyAlreadyKnownMemory(before StudyMemory, now time.Time) StudyMemory {
	days := max(before.ScheduledDays, StudyAlreadyKnownDays)
	now = now.UTC()
	return StudyMemory{
		State: StudyStateReview, Due: now.AddDate(0, 0, int(days)),
		Stability: float64(days), Difficulty: studyAlreadyKnownDifficulty,
		ScheduledDays: days, Reps: max(before.Reps, 0) + 1, Lapses: before.Lapses, LastReview: now,
	}
}

// StudyAlreadyKnownSource is where an Already-known event came from.
type StudyAlreadyKnownSource string

const (
	// StudyAlreadyKnownIntroduction is the learner's answer on an introduction
	// review.
	StudyAlreadyKnownIntroduction StudyAlreadyKnownSource = "introduction"
	// StudyAlreadyKnownBackfill is a word carried over from the retired Known
	// vocabulary (spec #2727).
	StudyAlreadyKnownBackfill StudyAlreadyKnownSource = "backfill"
	// StudyAlreadyKnownScreening is the learner's answer on a Screening page
	// (ADR 0179 §6).
	StudyAlreadyKnownScreening StudyAlreadyKnownSource = "screening"
	// StudyAlreadyKnownPriming is a Pre-screened word entering study because the
	// learner met it in Read text (ADR 0190 §5).
	StudyAlreadyKnownPriming StudyAlreadyKnownSource = "priming"
)

// StudyAlreadyKnownEvent is one stored Already-known event. It is never a
// grade, so it is not in the review log. It is keyed like Study progress by
// the Study item, which lets Idioms and the backfill record it too.
type StudyAlreadyKnownEvent struct {
	ID, OwnerID string
	StudyItem
	// ProgressID and MaterialID are the word's progress and the Study material
	// it was answered in; empty when the event has none.
	ProgressID, MaterialID string
	Source                 StudyAlreadyKnownSource
	AnsweredAt             time.Time
	StudyDay               string
}

// StudyAlreadyKnownRecord is an Already-known answer ready to be stored: the
// state the word starts study with. ExpectedReps guards a repeated tap, as for
// a grade.
type StudyAlreadyKnownRecord struct {
	ProgressID   string
	ExpectedReps int64
	AnsweredAt   time.Time
	StudyDay     string
	After        StudyMemory
}

// StudyCard is a due word with the Study material it is shown in, and the
// Review context a Mature review rotates to when one is ready.
type StudyCard struct {
	Progress StudyProgress
	Material StudyMaterial
	Context  *ReviewContext
}

// StudyReviewLog is one append-only row per graded review: the grade, time,
// Study day and the scheduling state before and after. ContextKind names the
// kind of sentence shown and ReviewContextID the Review context when one was;
// both are empty for a review logged before D1.
type StudyReviewLog struct {
	ID, OwnerID, ProgressID, MaterialID string
	Grade                               StudyGrade
	ReviewedAt                          time.Time
	StudyDay                            string
	Before, After                       StudyMemory
	ContextKind                         ReviewContextKind
	ReviewContextID                     string
}

// StudyGradeRecord is a grade ready to be stored: the state the scheduler
// computed for it. ExpectedReps is the number of grades the learner saw
// recorded when the card was shown, so a repeated tap of the same card is
// rejected rather than graded twice. ContextKind and ReviewContextID say which
// sentence the card showed.
type StudyGradeRecord struct {
	ProgressID      string
	ExpectedReps    int64
	Grade           StudyGrade
	ReviewedAt      time.Time
	StudyDay        string
	After           StudyMemory
	ContextKind     ReviewContextKind
	ReviewContextID string
	// PlanID, PlanItemID and PlanItemKind name the daily plan entry this
	// committed answer completes or counts, empty for an answer outside the
	// day's plan.
	PlanID       string
	PlanItemID   string
	PlanItemKind StudyDayPlanItemKind
}

// StudyScheduler computes a word's next scheduling state from a grade. The
// FSRS adapter in internal/study is its only implementation.
type StudyScheduler interface {
	Schedule(memory StudyMemory, grade StudyGrade, now time.Time) (StudyMemory, error)
}

// StudyRecaller reports how likely a word is to be recalled at a time, from
// its scheduling state. It only reads: it never writes Study progress. The
// FSRS adapter in internal/study implements it alongside StudyScheduler.
type StudyRecaller interface {
	Recall(memory StudyMemory, now time.Time) (float64, error)
}

// StudyBatchItem is one word of a New-word batch with the Study material it
// is introduced in.
type StudyBatchItem struct {
	StudyItem
	MaterialID string
	// ProgressID is set for a word carried over from an earlier Study day: it
	// is already in study and is taken again rather than introduced.
	ProgressID string
}

// StudyBatchLedger is what Today has offered on one Study day: the batches
// offered, taken and declined.
type StudyBatchLedger struct {
	StudyDay                 string
	Offered, Taken, Declined int
}

// Decided is how many distinct batches the learner has answered on the day: a
// batch that was declined and then taken counts once, as taken.
func (l StudyBatchLedger) Decided() int { return l.Taken + l.Declined }

// OfferNumber is the ordinal among the day's batches of the batch on offer. A
// declined batch is still the one on offer, so it keeps its number.
func (l StudyBatchLedger) OfferNumber() int {
	if l.Declined > 0 {
		return l.Decided()
	}
	return l.Decided() + 1
}

// Take records one batch taken under the day's limit on distinct batches
// offered. A batch the learner declined earlier is taken in place of the
// declined one and consumes no other batch. ErrStudyBatchLimit means none is
// left to take.
func (l StudyBatchLedger) Take(limit int) (StudyBatchLedger, error) {
	if !StudyBatchTakeable(l, limit) {
		return l, ErrStudyBatchLimit
	}
	if l.Declined > 0 {
		l.Declined--
	}
	l.Taken++
	l.Offered = max(l.Offered, l.Decided())
	return l, nil
}

// Decline records one batch declined under the day's limit. ErrStudyBatchLimit
// means none is left to answer.
func (l StudyBatchLedger) Decline(limit int) (StudyBatchLedger, error) {
	if l.Decided() >= limit {
		return l, ErrStudyBatchLimit
	}
	l.Declined++
	l.Offered = max(l.Offered, l.Decided())
	return l, nil
}

// Errors of the Study progress store.
var (
	// ErrStudyBatchLimit rejects a batch answer beyond the day's batches.
	ErrStudyBatchLimit = errors.New("study: no batch left to answer today")
	// ErrStudyStale rejects a grade for a card that was already graded or is
	// no longer the learner's.
	ErrStudyStale = errors.New("study: the card was already graded")
)

// NextStudyBatch returns the words a New-word batch introduces. The words
// carried over from earlier Study days lead it, oldest first, and count
// towards its size; the first candidates in stream order that are not in study
// and whose current Study material is ready fill the rest, up to
// StudyBatchSize. A word whose material is still being prepared or is
// unpreparable is passed over, so a batch never holds a card with missing
// material. A held word (an open Wrong-word report, ADR 0135 §2) is passed
// over too: held names the identities held by a report that left no Study
// progress, and a held word in progress is never carried over. ordered must
// already be in stream order.
func NextStudyBatch(ordered []StudyCandidate, material []StudyMaterial, progress []StudyProgress, held []StudyItem, now time.Time) []StudyBatchItem {
	ready := make(map[StudyItem]string, len(material))
	for _, item := range material {
		if item.State == StudyMaterialReady {
			ready[item.StudyItem] = item.ID
		}
	}
	inStudy := studyIdentitySet(progress, held)
	batch := make([]StudyBatchItem, 0, StudyBatchSize)
	for _, item := range StudyCarryOver(progress, now) {
		if len(batch) == StudyBatchSize {
			return batch
		}
		batch = append(batch, StudyBatchItem{StudyItem: item.StudyItem, MaterialID: item.MaterialID, ProgressID: item.ID})
	}
	for _, candidate := range ordered {
		if len(batch) == StudyBatchSize {
			break
		}
		id, ok := ready[candidate.StudyItem]
		if !ok || inStudy[candidate.StudyItem] {
			continue
		}
		batch = append(batch, StudyBatchItem{StudyItem: candidate.StudyItem, MaterialID: id})
	}
	return batch
}

// StudyBatchLookup returns the identities NextStudyBatch can fill a batch
// with from the stream: words whose material is ready and that are not in
// study or held. Only these need their place in the stream, so a store need not
// read the other candidates.
func StudyBatchLookup(material []StudyMaterial, progress []StudyProgress, held []StudyItem) []StudyItem {
	inStudy := studyIdentitySet(progress, held)
	var identities []StudyItem
	for _, item := range material {
		if item.State == StudyMaterialReady && !inStudy[item.StudyItem] {
			identities = append(identities, item.StudyItem)
		}
	}
	return identities
}

// StudyNewWordCandidates is the current material of the items a New-word batch
// could still introduce: not in study, not held by a Wrong-word report and not
// discarded (held, from StudyUnofferedIdentities). Idioms are candidates only
// while the language's idiom switch is on. It is the one rule behind the
// "new words" figures on Today, and the batch's own lookup agrees with it for
// ready material. The Study frequency floor needs forms and is applied by the
// caller.
func StudyNewWordCandidates(material []StudyMaterial, progress []StudyProgress, held []StudyItem, idiomsActive bool) []StudyMaterial {
	inStudy := studyIdentitySet(progress, held)
	var candidates []StudyMaterial
	for _, item := range material {
		if inStudy[item.StudyItem] || (item.IsIdiom() && !idiomsActive) {
			continue
		}
		candidates = append(candidates, item)
	}
	return candidates
}

// CountStudyNewWords counts candidate material by state, and the Idioms among
// it separately.
func CountStudyNewWords(candidates []StudyMaterial) (all, idioms StudyMaterialCounts) {
	for _, item := range candidates {
		counts := []*StudyMaterialCounts{&all}
		if item.IsIdiom() {
			counts = append(counts, &idioms)
		}
		for _, c := range counts {
			switch item.State {
			case StudyMaterialReady:
				c.Ready++
			case StudyMaterialPending:
				c.Preparing++
			case StudyMaterialUnpreparable:
				c.Unpreparable++
			}
		}
	}
	return all, idioms
}

// StudyBatchNeedsStream is whether the stream's order can change the next
// batch: only when the lookup names a word and the carried-over words leave
// room for it. Otherwise NextStudyBatch gives the same batch with no ordered
// candidates, so the stream and its reading signals need not be read.
func StudyBatchNeedsStream(lookup []StudyItem, progress []StudyProgress, now time.Time) bool {
	return len(lookup) > 0 && len(StudyCarryOver(progress, now)) < StudyBatchSize
}

// WithoutStudyProgress drops the candidates already in study or held by a
// report, so preparation and batches only look ahead at new words that can be
// introduced.
func WithoutStudyProgress(candidates []StudyCandidate, progress []StudyProgress, held []StudyItem) []StudyCandidate {
	inStudy := studyIdentitySet(progress, held)
	remaining := make([]StudyCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if !inStudy[candidate.StudyItem] {
			remaining = append(remaining, candidate)
		}
	}
	return remaining
}

// studyIdentitySet is the words a batch cannot introduce: those in study and
// those held by a report.
func studyIdentitySet(progress []StudyProgress, held []StudyItem) map[StudyItem]bool {
	set := make(map[StudyItem]bool, len(progress)+len(held))
	for _, item := range progress {
		set[item.StudyItem] = true
	}
	for _, identity := range held {
		set[identity] = true
	}
	return set
}
