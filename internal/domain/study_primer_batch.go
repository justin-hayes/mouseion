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
// learner chose (ADR 0190 §3, §10). A today batch from before the retirement has
// no span.
func (b StudyPrimerBatch) Session() bool {
	return b.Outcome == StudyPrimerBatchTaken && b.Span > 0
}

// StudyPrimerCard is one word of a taken Primer batch, and the word's first
// answer in it (ADR 0178 §5, §7). FirstAnswer is empty until the first showing
// is answered; a later Got it sets GotItAt and keeps the first answer. A later
// Again moves the card to the batch's end, which is its Position. Already known
// is a first answer only, recorded by a confirmed Coming-up Checklist page, and
// pre-screens the word (ADR 0190 §5; ADR 0191 §4, §6). RevealedAt is when the
// front was turned, set by the server, so the back stays shown across a reload;
// an Again answer clears it, since the repeat starts on the front (ADR 0190 §7,
// §10). CheckedAt is when the card's
// word was confirmed on its Coming-up Checklist page; zero means the card is
// still waiting for its Checklist page (ADR 0191 §3, §8). MaterialID is the
// card's Study material; empty is the stored null, for a word whose material
// was not ready when the session started and has not been taken yet (ADR 0191
// §6, §8).
type StudyPrimerCard struct {
	ID, OwnerID, BatchID string
	StudyItem
	MaterialID               string
	Position                 int
	FirstAnswer              StudyPrimerAnswer
	FirstAnsweredAt, GotItAt time.Time
	RevealedAt               time.Time
	CheckedAt                time.Time
}

// Complete reports whether the card is done: the learner answered it Got it,
// on its first showing or on a repeat, or answered it Already known on a
// Coming-up Checklist page, which completes it for selection and progress
// without setting GotItAt.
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
