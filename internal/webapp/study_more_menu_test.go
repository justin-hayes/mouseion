package webapp

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyMoreMenuActionsKeepsRuleOrderAndDropsWithheldActions holds the
// menu's filtering over the domain rule: rule order is kept, an action the
// card withholds is left out, and an unmapped card type renders no actions.
func TestStudyMoreMenuActionsKeepsRuleOrderAndDropsWithheldActions(t *testing.T) {
	t.Parallel()
	choice := &productionChoiceActionView{ProgressID: "p-1", Choice: string(domain.StudyProductionInclude)}
	cases := []struct {
		name string
		menu studyMoreMenuView
		want []domain.StudyCardAction
	}{
		{
			name: "a full recognition word keeps the rule's order",
			menu: studyMoreMenuView{
				CardType: domain.StudyCardRecognition, ItemKind: domain.StudyItemWord,
				ProductionChoice: choice, DiscardLabel: "Discard Krieg (noun) everywhere",
			},
			want: []domain.StudyCardAction{domain.StudyCardActionProductionChoice, domain.StudyCardActionDiscard, domain.StudyCardActionReport},
		},
		{
			name: "no Production choice",
			menu: studyMoreMenuView{
				CardType: domain.StudyCardRecognition, ItemKind: domain.StudyItemWord,
				DiscardLabel: "Discard Krieg (noun) everywhere",
			},
			want: []domain.StudyCardAction{domain.StudyCardActionDiscard, domain.StudyCardActionReport},
		},
		{
			name: "a held item has no Discard",
			menu: studyMoreMenuView{
				CardType: domain.StudyCardRecognition, ItemKind: domain.StudyItemWord,
				ProductionChoice: choice,
			},
			want: []domain.StudyCardAction{domain.StudyCardActionProductionChoice, domain.StudyCardActionReport},
		},
		{
			name: "NoReport withholds Report",
			menu: studyMoreMenuView{
				CardType: domain.StudyCardRecognition, ItemKind: domain.StudyItemIdiom,
				DiscardLabel: "Discard ins Gras beißen (idiom) everywhere", NoReport: true,
			},
			want: []domain.StudyCardAction{domain.StudyCardActionDiscard},
		},
		{
			name: "every withheld action leaves the list empty",
			menu: studyMoreMenuView{
				CardType: domain.StudyCardRecognition, ItemKind: domain.StudyItemWord, NoReport: true,
			},
			want: []domain.StudyCardAction{},
		},
		{
			name: "a Primer word keeps Discard and Report",
			menu: studyMoreMenuView{
				CardType: domain.StudyCardPrimer, ItemKind: domain.StudyItemWord,
				ProductionChoice: choice, DiscardLabel: "Discard Krieg (noun) everywhere",
			},
			want: []domain.StudyCardAction{domain.StudyCardActionDiscard, domain.StudyCardActionReport},
		},
		{
			name: "a Production word keeps production choice, Discard and Report",
			menu: studyMoreMenuView{
				CardType: domain.StudyCardProduction, ItemKind: domain.StudyItemWord,
				ProductionChoice: choice, DiscardLabel: "Discard Krieg (noun) everywhere",
			},
			want: []domain.StudyCardAction{domain.StudyCardActionProductionChoice, domain.StudyCardActionDiscard, domain.StudyCardActionReport},
		},
		{
			name: "a Primer idiom is impossible and keeps no actions",
			menu: studyMoreMenuView{
				CardType: domain.StudyCardPrimer, ItemKind: domain.StudyItemIdiom,
				DiscardLabel: "Discard ins Gras beißen (idiom) everywhere",
			},
			want: []domain.StudyCardAction{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, tc.menu.Actions())
		})
	}
}

// TestStudyPrimerCardMoreMenuOffersDiscardThenReport checks the Primer card's
// menu view: a Primer card is a word, its Discard and Report labels name the
// item and part of speech as a recognition card's do, and it offers no
// Production choice.
func TestStudyPrimerCardMoreMenuOffersDiscardThenReport(t *testing.T) {
	t.Parallel()
	menu := studyPrimerCardView{
		Headword: "Garten", PartOfSpeech: "Noun", MaterialID: "material-1",
		DiscardName: "Garten", DiscardPartOfSpeech: "noun",
	}.moreMenu()
	require.Equal(t, domain.StudyCardPrimer, menu.CardType)
	require.Equal(t, domain.StudyItemWord, menu.ItemKind)
	require.Equal(t, "Discard Garten (noun) everywhere", menu.DiscardLabel)
	require.Nil(t, menu.ProductionChoice)
	require.False(t, menu.NoReport)
	require.Equal(t, "Report Garten (noun)", menu.ReportLabel)
	require.Equal(t, []domain.StudyCardAction{domain.StudyCardActionDiscard, domain.StudyCardActionReport}, menu.Actions())
}

// TestStudyReportActionLabelNamesTheItemAndPartOfSpeech checks the Report
// summary's wording for a word and an Idiom.
func TestStudyReportActionLabelNamesTheItemAndPartOfSpeech(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, headword, partOfSpeech string
		idiom                        bool
		want                         string
	}{
		{"a word lowercases the part of speech", "Krieg", "Noun", false, "Report Krieg (noun)"},
		{"an Idiom names itself an idiom", "ins Gras beißen", "", true, "Report ins Gras beißen (idiom)"},
		{"a word with no part of speech names only the word", "Krieg", "", false, "Report Krieg"},
		{"an unnamed item is still Report", " ", "Noun", false, "Report"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, studyReportActionLabel(tc.headword, tc.partOfSpeech, tc.idiom))
		})
	}
}

// requirePageOrder requires the page to contain each part in the given order,
// so a menu whose actions are reordered fails.
func requirePageOrder(t *testing.T, page string, parts ...string) {
	t.Helper()
	at, previous := -1, "the page start"
	for _, part := range parts {
		index := strings.Index(page, part)
		require.GreaterOrEqual(t, index, 0, "the page contains %q", part)
		require.Greater(t, index, at, "%q comes after %q", part, previous)
		at, previous = index, part
	}
}

// TestStudyCardMoreMenuOrdersItsActions holds the recognition card's More
// menu: hidden with the answer side before Show answer, and once shown it
// gathers the card's secondary actions in the rule's order with the labels
// naming the item.
func TestStudyCardMoreMenuOrdersItsActions(t *testing.T) {
	t.Parallel()

	t.Run("a word card's menu is hidden before the answer", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.ShowAnswer = false
		view.Card.ProductionChoice = &productionChoiceActionView{
			ProgressID: "p-1", Choice: string(domain.StudyProductionInclude),
			Source: studyProductionChoiceSourceRecognition, Headword: "Krieg", PartOfSpeech: "noun",
		}
		page := renderStudyPage(t, view)
		requirePageOrder(t, page,
			`<div class="study-session__actions" data-study-answer hidden>`,
			`id="study-more"`,
			`data-study-reveal-form`,
		)
	})

	t.Run("a word card orders production choice, Discard and Report", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.ProductionChoice = &productionChoiceActionView{
			ProgressID: "p-1", Choice: string(domain.StudyProductionInclude),
			Source: studyProductionChoiceSourceRecognition, Headword: "Krieg", PartOfSpeech: "noun",
		}
		page := renderStudyPage(t, view)
		requirePageOrder(t, page,
			`class="study-grades"`,
			`<details class="study-more" id="study-more" data-study-more>`,
			`<summary class="study-more__summary" data-study-key="m">More <kbd class="study-key">M</kbd></summary>`,
			`id="study-practise-producing"`,
			`id="study-discard"`,
			`<details class="study-report" id="study-report">`,
			`<summary class="study-quiet">Report Krieg (noun)</summary>`,
		)
		require.Contains(t, page, `<span>Practise producing <strong lang="de">Krieg</strong> (noun)</span>`)
		require.Contains(t, page, `<span>Never study <strong lang="de">Krieg</strong> (noun)<span class="sr-only"> everywhere</span>`)
		require.Contains(t, page, `action="/study/production/choices"`)
		require.Contains(t, page, `action="/study/discards"`)
		require.Contains(t, page, `action="/study/reports"`)
	})

	t.Run("an Idiom card orders Discard and Report with no production choice", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.Idiom = true
		view.Card.Headword = "ins Gras beißen"
		view.Card.DiscardLabel = "Discard ins Gras beißen (idiom) everywhere"
		view.Card.DiscardName, view.Card.DiscardPartOfSpeech = "ins Gras beißen", "idiom"
		page := renderStudyPage(t, view)
		requirePageOrder(t, page,
			`id="study-more"`,
			`id="study-discard"`,
			`<summary class="study-quiet">Report ins Gras beißen (idiom)</summary>`,
		)
		assert.NotContains(t, page, `id="study-practise-producing"`)
		assert.NotContains(t, page, `id="study-dont-practise-producing"`)
		require.NotContains(t, page, `value="wrong_word"`, "an Idiom's Report offers Unsuitable context only")
	})

	t.Run("a held item's menu has no Discard", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.DiscardLabel, view.Card.DiscardName, view.Card.DiscardPartOfSpeech = "", "", ""
		page := renderStudyPage(t, view)
		require.Contains(t, page, `id="study-more"`)
		require.Contains(t, page, `id="study-report"`)
		assert.NotContains(t, page, `id="study-discard"`)
	})

	t.Run("NoReport withholds Report from the menu", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.NoReport = true
		view.Card.ProductionChoice = &productionChoiceActionView{
			ProgressID: "p-1", Choice: string(domain.StudyProductionInclude),
			Source: studyProductionChoiceSourceRecognition, Headword: "Krieg", PartOfSpeech: "noun",
		}
		page := renderStudyPage(t, view)
		require.Contains(t, page, `id="study-more"`)
		require.Contains(t, page, `id="study-practise-producing"`)
		require.Contains(t, page, `id="study-discard"`)
		assert.NotContains(t, page, `id="study-report"`)
	})

	t.Run("an empty filtered list renders no More menu", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.DiscardLabel, view.Card.DiscardName, view.Card.DiscardPartOfSpeech = "", "", ""
		view.Card.NoReport = true
		page := renderStudyPage(t, view)
		assert.NotContains(t, page, `id="study-more"`)
		assert.NotContains(t, page, `data-study-more`)
	})

	t.Run("a page with no card renders no More menu", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, FinishedReceiptOnly: true})
		assert.NotContains(t, page, `id="study-more"`)
	})
}

// TestStudyCardMoreMenuServesOverHTTP checks the fixture server's recognition
// card over HTTP: the menu is inside the hidden answer region before Show
// answer and serves the three action forms after it.
func TestStudyCardMoreMenuServesOverHTTP(t *testing.T) {
	t.Parallel()
	h, cookies, _, _, _ := studyFixtureSession(t)

	front := getAs(t, h, "/de/study", cookies).Body.String()
	requirePageOrder(t, front,
		`<div class="study-session__actions" data-study-answer hidden>`,
		`id="study-more"`,
		`data-study-reveal-form`,
	)

	back := getAs(t, h, "/de/study?answer=1", cookies).Body.String()
	requirePageOrder(t, back,
		`<details class="study-more" id="study-more" data-study-more>`,
		`data-study-key="m"`,
		`action="/study/production/choices"`,
		`action="/study/discards"`,
		`action="/study/reports"`,
	)
	require.Contains(t, back, "Report ")
	require.Contains(t, back, "(noun)</summary>")
}
