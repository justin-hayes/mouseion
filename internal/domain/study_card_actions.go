package domain

// StudyCardType is which kind of word card a learner is looking at. The zero
// value is StudyCardRecognition, the Today recognition card.
type StudyCardType int

const (
	// StudyCardRecognition is a Today recognition card: a word's sentence with
	// the word marked, introduced or reviewed (ADR 0135).
	StudyCardRecognition StudyCardType = iota
	// StudyCardPrimer is a Primer card in a Coming-up Checklist session (ADR
	// 0178, ADR 0190).
	StudyCardPrimer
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
	// StudyCardActionReport is a Study report: Wrong word or Unsuitable
	// context (ADR 0135, ADR 0137).
	StudyCardActionReport
)

// StudyCardActions is the one rule that lists a card's secondary actions in
// their fixed order: production choice (word items only), Discard, Report. It
// depends only on the card type and the item kind; the webapp suppresses an
// action the card withholds, such as Report while the language's idiom switch
// is off. Card types and pairs not mapped yet return no actions.
func StudyCardActions(cardType StudyCardType, itemKind StudyItemKind) []StudyCardAction {
	switch cardType {
	case StudyCardRecognition:
		switch itemKind {
		case StudyItemWord:
			return []StudyCardAction{StudyCardActionProductionChoice, StudyCardActionDiscard, StudyCardActionReport}
		case StudyItemIdiom:
			return []StudyCardAction{StudyCardActionDiscard, StudyCardActionReport}
		default:
			return nil
		}
	case StudyCardPrimer:
		if itemKind == StudyItemWord {
			return []StudyCardAction{StudyCardActionDiscard, StudyCardActionReport}
		}
	case StudyCardProduction:
		if itemKind == StudyItemWord {
			return []StudyCardAction{StudyCardActionProductionChoice, StudyCardActionDiscard, StudyCardActionReport}
		}
	}
	return nil
}
