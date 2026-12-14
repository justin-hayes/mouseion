package domain

import "time"

// StudyPrimerBatchOutcome is where an offered Primer batch stands (ADR 0178 §7).
type StudyPrimerBatchOutcome string

const (
	// StudyPrimerBatchOffered is a batch Today has offered and the learner has
	// not taken or declined yet.
	StudyPrimerBatchOffered StudyPrimerBatchOutcome = "offered"
	// StudyPrimerBatchTaken is a batch the learner took. Its words are cards.
	StudyPrimerBatchTaken StudyPrimerBatchOutcome = "taken"
	// StudyPrimerBatchDeclined is a batch the learner declined. It introduces
	// nothing.
	StudyPrimerBatchDeclined StudyPrimerBatchOutcome = "declined"
)

// ParseStudyPrimerBatchOutcome reads a stored outcome. It reports false for any
// other text.
func ParseStudyPrimerBatchOutcome(text string) (StudyPrimerBatchOutcome, bool) {
	switch outcome := StudyPrimerBatchOutcome(text); outcome {
	case StudyPrimerBatchOffered, StudyPrimerBatchTaken, StudyPrimerBatchDeclined:
		return outcome, true
	}
	return "", false
}

// StudyPrimerBatch is one offered Primer batch or one Primer session: the
// learner's language and Study day, its outcome, and when it was offered and
// answered. AnsweredAt is zero while the outcome is offered (ADR 0178 §7). A
// session is written taken with the span the learner chose, in word tokens;
// Span is zero on an older Today batch (ADR 0190 §10).
type StudyPrimerBatch struct {
	ID, OwnerID, Language, StudyDay string
	Outcome                         StudyPrimerBatchOutcome
	Span                            int
	OfferedAt, AnsweredAt           time.Time
}

// Session reports whether the batch is a Primer session: taken with the span the
// learner chose (ADR 0190 §3, §10). A Today batch has no span.
func (b StudyPrimerBatch) Session() bool {
	return b.Outcome == StudyPrimerBatchTaken && b.Span > 0
}

// StudyPrimerBatchLedger is what one Study day has had of Primer batches: those
// offered, and those taken or declined.
type StudyPrimerBatchLedger struct {
	StudyDay                 string
	Offered, Taken, Declined int
}

// Decided is how many of the day's Primer batches the learner has taken or
// declined. Offered but unanswered batches take no part: the cap counts what was
// answered, as the New-word ledger counts its batches (ADR 0178 §7).
func (l StudyPrimerBatchLedger) Decided() int { return l.Taken + l.Declined }

// StudyPrimerBatchesLeft is how many more Primer batches Today may offer on a
// day whose ledger is given: the day's cap less those taken or declined, never
// below zero. A declined batch uses one up.
func StudyPrimerBatchesLeft(ledger StudyPrimerBatchLedger) int {
	return max(0, PrimerBatchesPerDay-ledger.Decided())
}

// StudyPrimerBatchOfferable reports whether Today may offer a Primer batch on a
// day whose ledger is given: only an Acquiring language, while fewer than
// PrimerBatchesPerDay batches are taken or declined. Declining a batch uses one
// of the day's places as taking one does, so the next offer follows until the
// day's cap is reached (ADR 0178 §4, §7). The backlog brake never applies: a
// Primer batch adds no reviews, and it counts against no New-word cap.
func StudyPrimerBatchOfferable(ledger StudyPrimerBatchLedger, status StudyStatus) bool {
	return status == StudyStatusAcquiring && StudyPrimerBatchesLeft(ledger) > 0
}

// StudyPrimerCard is one word of a taken Primer batch, and the word's first
// answer in it (ADR 0178 §5, §7). FirstAnswer is empty until the first showing
// is answered; a later Got it sets GotItAt and keeps the first answer. A later
// Again moves the card to the batch's end, which is its Position. Already known
// is a first answer only, and pre-screens the word (ADR 0190 §5).
type StudyPrimerCard struct {
	ID, OwnerID, BatchID string
	StudyItem
	MaterialID               string
	Position                 int
	FirstAnswer              StudyPrimerAnswer
	FirstAnsweredAt, GotItAt time.Time
}

// Complete reports whether the card is done: the learner answered it Got it,
// on its first showing or on a repeat, or answered it Already known, which
// completes it for selection and progress without setting GotItAt. Its undo
// clears the answer and the card is offered again.
func (c StudyPrimerCard) Complete() bool {
	return !c.GotItAt.IsZero() || c.FirstAnswer == StudyPrimerAnswerAlreadyKnown
}

// NextStudyPrimerCard returns the card a taken batch shows next, in the batch's
// order: the first word not yet answered, then a word answered Again that is
// not yet completed. An Again is shown again later in its batch, after the
// words the learner has not seen and, because a later Again moves the card to
// the batch's end, after its other repeats. cards are in batch and position
// order. ok is false when every card is complete.
func NextStudyPrimerCard(cards []StudyPrimerCard) (StudyPrimerCard, bool) {
	for _, card := range cards {
		if card.FirstAnswer == "" {
			return card, true
		}
	}
	for _, card := range cards {
		if !card.Complete() {
			return card, true
		}
	}
	return StudyPrimerCard{}, false
}

// StudyPrimerToday is what the day's Primer step holds for Today: a batch on
// offer awaiting its one tap, or a taken batch's cards still to answer.
type StudyPrimerToday struct {
	OfferOnHand      bool
	CardsOutstanding bool
}

// Awaiting reports whether the Primer step still holds work Today waits for: a
// batch on offer or a taken batch's cards. A declined batch is not awaiting on
// its own; the day's next offer is read as a fresh OfferOnHand.
func (p StudyPrimerToday) Awaiting() bool { return p.OfferOnHand || p.CardsOutstanding }

// StudyPrimerCardsWithoutDiscards drops the cards of the words the learner
// discarded: a discard takes the word out of the rest of its batch, and nothing
// replaces it (ADR 0146 §4, ADR 0178 §5). Undo deletes the discard, and the
// card returns where it was in the batch.
func StudyPrimerCardsWithoutDiscards(cards []StudyPrimerCard, discards []StudyDiscard) []StudyPrimerCard {
	if len(discards) == 0 {
		return cards
	}
	discarded := make(map[StudyItem]bool, len(discards))
	for _, discard := range discards {
		discarded[discard.StudyItem] = true
	}
	kept := make([]StudyPrimerCard, 0, len(cards))
	for _, card := range cards {
		if !discarded[card.StudyItem] {
			kept = append(kept, card)
		}
	}
	return kept
}

// StudyPrimerBatchProgress is where a card stands in its batch: how many cards
// the batch holds and how many are complete. It is the same segmentation the
// New-word batch progress uses.
func StudyPrimerBatchProgress(cards []StudyPrimerCard, cardID string) (total, answered int, current bool) {
	for _, card := range cards {
		total++
		if card.Complete() {
			answered++
		}
		if card.ID == cardID {
			current = true
		}
	}
	return total, answered, current
}
