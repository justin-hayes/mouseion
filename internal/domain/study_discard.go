package domain

import "time"

// StudyDiscardDisposition says whether a study_discard row is a Discard or a
// Marked known word (ADR 0206 §11).
type StudyDiscardDisposition string

const (
	StudyDiscardDiscarded   StudyDiscardDisposition = "discarded"
	StudyDiscardMarkedKnown StudyDiscardDisposition = "marked_known"
)

// StudyDiscard is a learner's answer that Study never offers an item (ADR
// 0146). It is keyed by the item's identity like Study progress, claims no
// knowledge and never makes the item Mature; restoring the item deletes it.
// A discarded item is held out of everything Study would offer: it is not
// prepared and not offered in a New-word batch.
//
// Disposition is Discarded or MarkedKnown (ADR 0206 §11); a Marked known row
// is held the same way, and DispositionAt is when the row took that
// disposition.
type StudyDiscard struct {
	ID, OwnerID string
	StudyItem
	// MaterialID and IntroducedAt are the never-graded Study progress the
	// discard removed: the material the word was introduced with and when it
	// was introduced. Undo puts the word back into its batch from them. They
	// are empty when the discard removed no progress.
	MaterialID    string
	IntroducedAt  time.Time
	DiscardedAt   time.Time
	Disposition   StudyDiscardDisposition
	DispositionAt time.Time
	// ReplacedMarkAt is the disposition time of the Marked known row a
	// Discard replaced (ADR 0206 §6), so the Discard's Undo turns the row back
	// to Marked known; zero for every other row.
	ReplacedMarkAt time.Time
}

// RemovedProgress reports whether the discard removed the item's never-graded
// Study progress.
func (d StudyDiscard) RemovedProgress() bool { return d.MaterialID != "" }

// StudyCardOffersDiscard reports whether the word's card offers Discard: an
// unheld word, or a word held only by a Marked known claim (ADR 0207 §1). A
// word held by an open Wrong-word report or a Discard does not offer it.
func StudyCardOffersDiscard(progress StudyProgress) bool {
	return !progress.Held || progress.RecognitionOnlyHold
}

// StudyDiscardRecord is a discard ready to be stored. ExpectedReps is the
// number of grades the learner saw recorded when the card was shown, and
// MaterialID the material it showed, so a discard of a card answered since is
// ErrStudyStale, as is one naming unknown, another word's or a report- or
// correction-replaced material; material refreshed to another material of the
// same word counts (ADR 0193 §B3).
// ExpectedProductionReps, when set, is the Production rep count the learner saw
// on a Production card (0 for a first attempt); the store compares it under the
// word's lock as a Production report does. Nil leaves it unchecked, as a page
// from before the count existed.
type StudyDiscardRecord struct {
	ProgressID             string
	MaterialID             string
	ExpectedReps           int64
	ExpectedProductionReps *int64
	DiscardedAt            time.Time
}

// StudyUnofferedIdentities names the items a New-word batch and preparation
// pass over without a Study progress to say so: the words an open Wrong-word
// report holds and the items the learner discarded. It is the one place the
// two sources are merged.
func StudyUnofferedIdentities(reports []StudyReport, discards []StudyDiscard) []StudyItem {
	unoffered := StudyHeldIdentities(reports)
	return append(unoffered, StudyDiscardedIdentities(discards)...)
}

// StudyDiscardedIdentities names the items the learner discarded.
func StudyDiscardedIdentities(discards []StudyDiscard) []StudyItem {
	discarded := make([]StudyItem, 0, len(discards))
	for _, discard := range discards {
		discarded = append(discarded, discard.StudyItem)
	}
	return discarded
}

// StudyDiscardsOnly keeps the rows that are Discards, dropping Marked known
// rows (ADR 0206 §11). Every reader that means Discarded uses it; readers that
// mean held read every row. A zero-value Disposition reads as Discarded so a
// row built without it is never misread as Marked known.
func StudyDiscardsOnly(discards []StudyDiscard) []StudyDiscard {
	discarded := make([]StudyDiscard, 0, len(discards))
	for _, discard := range discards {
		if discard.Disposition == "" || discard.Disposition == StudyDiscardDiscarded {
			discarded = append(discarded, discard)
		}
	}
	return discarded
}

// StudyKnownMarksOnly keeps the rows that are Marked known, dropping Discards
// (ADR 0206 §9, §11). A zero-value Disposition reads as Discarded, so a row
// built without it is never misread as Marked known.
func StudyKnownMarksOnly(discards []StudyDiscard) []StudyDiscard {
	marked := make([]StudyDiscard, 0, len(discards))
	for _, discard := range discards {
		if discard.Disposition == StudyDiscardMarkedKnown {
			marked = append(marked, discard)
		}
	}
	return marked
}
