package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStudyCardActionsOrdersRecognitionCards holds the one pure rule that lists
// a card's secondary actions: production choice (word items only), Discard,
// Report, in the order every card type maps them.
func TestStudyCardActionsOrdersRecognitionCards(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		cardType StudyCardType
		itemKind StudyItemKind
		want     []StudyCardAction
	}{
		{
			name: "a recognition word offers production choice, discard and report", cardType: StudyCardRecognition, itemKind: StudyItemWord,
			want: []StudyCardAction{StudyCardActionProductionChoice, StudyCardActionDiscard, StudyCardActionReport},
		},
		{
			name: "a recognition idiom offers discard and report", cardType: StudyCardRecognition, itemKind: StudyItemIdiom,
			want: []StudyCardAction{StudyCardActionDiscard, StudyCardActionReport},
		},
		{
			name: "a Primer word offers discard and report", cardType: StudyCardPrimer, itemKind: StudyItemWord,
			want: []StudyCardAction{StudyCardActionDiscard, StudyCardActionReport},
		},
		{
			name: "a Production word offers production choice, discard and report", cardType: StudyCardProduction, itemKind: StudyItemWord,
			want: []StudyCardAction{StudyCardActionProductionChoice, StudyCardActionDiscard, StudyCardActionReport},
		},
		{
			name: "a Primer idiom is impossible and offers nothing", cardType: StudyCardPrimer, itemKind: StudyItemIdiom,
			want: nil,
		},
		{
			name: "a Production idiom is impossible and offers nothing", cardType: StudyCardProduction, itemKind: StudyItemIdiom,
			want: nil,
		},
		{
			name: "a Primer word with an unknown item kind offers nothing", cardType: StudyCardPrimer, itemKind: StudyItemKind(99),
			want: nil,
		},
		{
			name: "an unknown card type offers nothing", cardType: StudyCardType(99), itemKind: StudyItemWord,
			want: nil,
		},
		{
			name: "an unknown item kind offers nothing", cardType: StudyCardRecognition, itemKind: StudyItemKind(99),
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, StudyCardActions(tc.cardType, tc.itemKind))
		})
	}
}
