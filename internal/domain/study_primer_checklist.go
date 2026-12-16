package domain

import "time"

// StudyPrimerChecklistAnswer is one confirmed Coming-up Checklist page: the
// card IDs the page showed in order, the ones the learner turned to Not yet,
// the ones they Discarded, and when the learner confirmed it. Every card in
// Cards in neither other answer is Already known.
type StudyPrimerChecklistAnswer struct {
	Cards      []string
	NotYet     []string
	Discarded  []string
	AnsweredAt time.Time
}

// NextStudyPrimerChecklistPage returns the session's next Checklist page: its
// unchecked cards whose word is currently eligible, in the session's position
// order, capped at ScreeningPageSize (40). A stale card whose word is no longer
// eligible is left out and never blocks the card step (ADR 0191 §3).
func NextStudyPrimerChecklistPage(cards []StudyPrimerCard, eligible map[StudyItem]bool) []StudyPrimerCard {
	page := make([]StudyPrimerCard, 0, min(len(cards), ScreeningPageSize))
	for _, card := range cards {
		if !studyPrimerChecklistCardReady(card, eligible) {
			continue
		}
		page = append(page, card)
		if len(page) == ScreeningPageSize {
			break
		}
	}
	return page
}

// StudyPrimerCardStepReady reports whether the session's card step has begun:
// no unchecked card whose word is still eligible remains. A session with no
// cards is ready (ADR 0191 §6).
func StudyPrimerCardStepReady(cards []StudyPrimerCard, eligible map[StudyItem]bool) bool {
	for _, card := range cards {
		if studyPrimerChecklistCardReady(card, eligible) {
			return false
		}
	}
	return true
}

// studyPrimerChecklistCardReady reports whether the card is still waiting for
// its Checklist page: unchecked and its word still eligible.
func studyPrimerChecklistCardReady(card StudyPrimerCard, eligible map[StudyItem]bool) bool {
	return card.CheckedAt.IsZero() && eligible[card.StudyItem]
}

// StudyPrimerCardStepCards returns the checked cohort the card step serves and
// counts in position order: checked cards that were not pre-screened on a
// Checklist page, whose word is not unoffered (held by an open Wrong-word
// report or discarded), and whose stored material has not been retired by an
// Unsuitable-context report. A card keeps a material taken earlier across an
// ordinary refresh or replacement; only a report retiring that material takes
// it out, and an undone report returns it. A Got-it card stays in the cohort:
// NextStudyPrimerCard skips it because it is Complete, while the progress
// denominator M and numerator still count it.
func StudyPrimerCardStepCards(cards []StudyPrimerCard, unoffered []StudyItem, retiredMaterials map[string]bool) []StudyPrimerCard {
	unofferedSet := make(map[StudyItem]bool, len(unoffered))
	for _, item := range unoffered {
		unofferedSet[item] = true
	}
	cohort := make([]StudyPrimerCard, 0, len(cards))
	for _, card := range cards {
		if card.CheckedAt.IsZero() || card.FirstAnswer == StudyPrimerAnswerAlreadyKnown {
			continue
		}
		if unofferedSet[card.StudyItem] {
			continue
		}
		if card.MaterialID != "" && retiredMaterials[card.MaterialID] {
			continue
		}
		cohort = append(cohort, card)
	}
	return cohort
}

// StudyPrimerCardQueue is the card step's queue: Cohort is every card that
// remains in the step for "N of M" progress, in position order, with waiting
// cards whose preparation can no longer produce a card removed; Ready holds the
// cards ready to serve now, in order, and Waiting the cards still being
// prepared, in order. Every ready card comes before every waiting one (ADR 0191
// §6).
type StudyPrimerCardQueue struct {
	Cohort, Ready, Waiting []StudyPrimerCard
}

// StudyPrimerCardStepQueue divides the card step's checked cohort into ready
// and waiting cards and drops the waiting cards whose word can no longer
// produce a card (ADR 0191 §6). A card already holding material is ready and
// keeps it; a card with no material whose word has current ready material is
// ready and will take that material when served; a waiting card whose pending
// material was already tried against this source without a passing upcoming
// sentence, or whose material is unpreparable, leaves the step and its "N of
// M" count.
func StudyPrimerCardStepQueue(cards []StudyPrimerCard, material []StudyMaterial, source StudyPrimerSource) StudyPrimerCardQueue {
	current := studyMaterialByItem(material)
	queue := StudyPrimerCardQueue{
		Cohort: make([]StudyPrimerCard, 0, len(cards)),
		Ready:  make([]StudyPrimerCard, 0, len(cards)),
	}
	for _, card := range cards {
		if card.MaterialID != "" {
			queue.Cohort = append(queue.Cohort, card)
			queue.Ready = append(queue.Ready, card)
			continue
		}
		item := current[card.StudyItem]
		switch {
		case item.State == StudyMaterialReady:
			queue.Cohort = append(queue.Cohort, card)
			queue.Ready = append(queue.Ready, card)
		case item.State == StudyMaterialUnpreparable || StudyPrimerTriedWithoutSentence(item, source):
			// Preparation can no longer produce this card: it leaves the step.
		default:
			queue.Cohort = append(queue.Cohort, card)
			queue.Waiting = append(queue.Waiting, card)
		}
	}
	return queue
}

// StudyPrimerQualifyingWords returns the ranked Primer words that can still
// become Primer words against source: every word in rank order except one whose
// preparation was already tried against this source and found no passing
// upcoming sentence, which the lane does not retry until the reading moves
// (ADR 0178 §6, ADR 0191 §2). The picker, Study link and session selection all
// count and choose from these words.
func StudyPrimerQualifyingWords(words []StudyPrimerWord, material []StudyMaterial, source StudyPrimerSource) []StudyPrimerWord {
	current := studyMaterialByItem(material)
	qualifying := make([]StudyPrimerWord, 0, len(words))
	for _, word := range words {
		if StudyPrimerTriedWithoutSentence(current[word.StudyItem], source) {
			continue
		}
		qualifying = append(qualifying, word)
	}
	return qualifying
}

// studyMaterialByItem indexes current material by its vocabulary identity, so
// selection can look up each word's material state and pending source once.
func studyMaterialByItem(material []StudyMaterial) map[StudyItem]StudyMaterial {
	current := make(map[StudyItem]StudyMaterial, len(material))
	for _, item := range material {
		current[item.StudyItem] = item
	}
	return current
}
