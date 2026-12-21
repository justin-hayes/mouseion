package domain

// StudyCardType is which kind of word card a learner is looking at. The zero
// value is StudyCardRecognition, the Today recognition card.
type StudyCardType int

const (
	// StudyCardRecognition is a Today recognition card: a word's sentence with
	// the word marked, introduced or reviewed (ADR 0135).
	StudyCardRecognition StudyCardType = iota
	// StudyCardProduction is a Today Production card (ADR 0166).
	StudyCardProduction
)

// StudyCardAction is one secondary action a card's More menu may offer.
type StudyCardAction int

const (
	// StudyCardActionProductionChoice is Practise producing or Don't practise
	// producing (ADR 0192), offered for word items only.
	StudyCardActionProductionChoice StudyCardAction = iota
	// StudyCardActionDiscard is Discard the item everywhere (ADR 0146).
	StudyCardActionDiscard
	// StudyCardActionMarkKnown is Mark as known for recognition everywhere,
	// offered for
	// recognition word cards only (ADR 0206 §10, ADR 0207 §1).
	StudyCardActionMarkKnown
	// StudyCardActionReport is a Study report: Wrong word or Unsuitable
	// context (ADR 0135, ADR 0137).
	StudyCardActionReport
)

// StudyCardActions is the one rule that lists a card's secondary actions in
// their fixed order: production choice (word items only), Discard, Mark as
// known (recognition word items only), Report. It depends only on the card type
// and the item kind; the webapp suppresses an action the card withholds, such
// as Report while the language's idiom switch is off. Card types and pairs not
// mapped yet return no actions.
func StudyCardActions(cardType StudyCardType, itemKind StudyItemKind) []StudyCardAction {
	switch cardType {
	case StudyCardRecognition:
		switch itemKind {
		case StudyItemWord:
			return []StudyCardAction{StudyCardActionProductionChoice, StudyCardActionDiscard, StudyCardActionMarkKnown, StudyCardActionReport}
		case StudyItemIdiom:
			return []StudyCardAction{StudyCardActionDiscard, StudyCardActionReport}
		default:
			return nil
		}
	case StudyCardProduction:
		if itemKind == StudyItemWord {
			return []StudyCardAction{StudyCardActionProductionChoice, StudyCardActionDiscard, StudyCardActionReport}
		}
	}
	return nil
}
