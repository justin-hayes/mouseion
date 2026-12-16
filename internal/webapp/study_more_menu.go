package webapp

import (
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyMoreMenuView is the More menu's data for one card: the card type and
// item kind that domain.StudyCardActions orders the actions for, and the action
// data the menu renders. A withheld action's data is empty or nil, so the menu
// drops it; if no action remains it renders no disclosure at all.
type studyMoreMenuView struct {
	CardType domain.StudyCardType
	ItemKind domain.StudyItemKind
	// ProductionChoice is the card's Production choice control, or nil when
	// the card does not offer one.
	ProductionChoice *productionChoiceActionView
	// DiscardLabel withholds Discard when empty, as on an item already held.
	DiscardLabel string
	// NoReport withholds Report, as for an Idiom while the idiom switch is off.
	NoReport bool
	// ReportLabel names the Report action: "Report <word> (<part of speech>)".
	ReportLabel string
}

// Actions is the card's secondary actions in the rule's order, without the
// actions its data withholds.
func (m studyMoreMenuView) Actions() []domain.StudyCardAction {
	actions := domain.StudyCardActions(m.CardType, m.ItemKind)
	kept := make([]domain.StudyCardAction, 0, len(actions))
	for _, action := range actions {
		switch {
		case action == domain.StudyCardActionProductionChoice && m.ProductionChoice == nil:
			continue
		case action == domain.StudyCardActionDiscard && m.DiscardLabel == "":
			continue
		case action == domain.StudyCardActionReport && m.NoReport:
			continue
		}
		kept = append(kept, action)
	}
	return kept
}

// moreMenu builds a recognition card's More menu view from the card's fields.
func (c studyCardView) moreMenu() studyMoreMenuView {
	kind := domain.StudyItemWord
	if c.Idiom {
		kind = domain.StudyItemIdiom
	}
	return studyMoreMenuView{
		CardType:         domain.StudyCardRecognition,
		ItemKind:         kind,
		ProductionChoice: c.ProductionChoice,
		DiscardLabel:     c.DiscardLabel,
		NoReport:         c.NoReport,
		ReportLabel:      studyReportActionLabel(c.Headword, c.PartOfSpeech, c.Idiom),
	}
}

// moreMenu builds a Primer card's More menu view: Primer cards are always
// words and offer Discard then Report once on the revealed back, never on the
// front (ADR 0178 §5, ADR 0190 §5 as amended 2026-12-16).
func (c studyPrimerCardView) moreMenu() studyMoreMenuView {
	return studyMoreMenuView{
		CardType:     domain.StudyCardPrimer,
		ItemKind:     domain.StudyItemWord,
		DiscardLabel: studyDiscardActionLabel(c.DiscardName, c.DiscardPartOfSpeech),
		ReportLabel:  studyReportActionLabel(c.Headword, c.PartOfSpeech, false),
	}
}

// studyReportActionLabel names the Report action in a card's More menu:
// "Report <word> (<part of speech>)", or "Report <headword> (idiom)" for an
// Idiom. The part of speech is the lowercase name the Discard and Production
// choice labels use.
func studyReportActionLabel(headword, partOfSpeech string, idiom bool) string {
	headword = strings.TrimSpace(headword)
	if headword == "" {
		return "Report"
	}
	if idiom {
		partOfSpeech = "idiom"
	} else {
		partOfSpeech = strings.ToLower(strings.TrimSpace(partOfSpeech))
	}
	if partOfSpeech == "" {
		return "Report " + headword
	}
	return "Report " + headword + " (" + partOfSpeech + ")"
}
