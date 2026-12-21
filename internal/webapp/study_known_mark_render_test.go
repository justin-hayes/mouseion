package webapp

import (
	"bytes"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyMarkKnownLabelNamesTheWordAndWithholdsWhenNotOffered checks the
// label's wording and that held words and Idioms are not offered it.
func TestStudyMarkKnownLabelNamesTheWordAndWithholdsWhenNotOffered(t *testing.T) {
	t.Parallel()
	word := domain.StudyProgress{StudyItem: domain.WordItem("de", "haus", "NOUN", "")}
	assert.Equal(t, "Mark Haus (noun) as known for recognition everywhere", studyMarkKnownLabel("de", word))
	held := word
	held.Held = true
	assert.Empty(t, studyMarkKnownLabel("de", held), "a held word is not offered Mark as known")
	idiom := domain.StudyProgress{StudyItem: domain.IdiomItem("de", "ins gras beissen")}
	assert.Empty(t, studyMarkKnownLabel("de", idiom), "an Idiom is not offered Mark as known")
}

// TestStudyCardMoreMenuOffersMarkAsKnownOnWordsOnly checks the recognition
// card's More menu: a word offers Mark as known after Discard and before
// Report, named with its headword and part of speech, with no confirmation and
// no keyboard key hint; a held word and an Idiom offer none.
func TestStudyCardMoreMenuOffersMarkAsKnownOnWordsOnly(t *testing.T) {
	t.Parallel()

	t.Run("a word card offers Mark as known after Discard and before Report", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studySessionCardView())
		requirePageOrder(t, page,
			`id="study-discard"`,
			`id="study-mark-known"`,
			`id="study-report"`,
		)
		require.Contains(t, page, `id="study-mark-known" class="study-quiet" type="submit"><span>Mark <strong lang="de">Krieg</strong> (noun) as known for recognition everywhere</span>`)
		require.Contains(t, page, `action="/study/known-marks/card"`)
		form := studyKnownMarkFormHTML(t, page)
		assert.NotContains(t, form, "data-study-key", "Mark as known has no keyboard key")
		assert.NotContains(t, form, "<kbd", "Mark as known has no key hint")
		assert.NotContains(t, page, `data-study-key="3"`, "the retired 3 key is not reassigned")
		assert.NotContains(t, page, "Already known")
	})

	t.Run("a held word offers no Mark as known", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.DiscardLabel, view.Card.DiscardName, view.Card.DiscardPartOfSpeech = "", "", ""
		view.Card.MarkKnownLabel, view.Card.MarkKnownName, view.Card.MarkKnownPartOfSpeech = "", "", ""
		page := renderStudyPage(t, view)
		assert.NotContains(t, page, `id="study-mark-known"`)
	})

	t.Run("an Idiom card offers no Mark as known", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.Idiom = true
		view.Card.Headword = "ins Gras beißen"
		view.Card.DiscardLabel = "Discard ins Gras beißen (idiom) everywhere"
		view.Card.DiscardName, view.Card.DiscardPartOfSpeech = "ins Gras beißen", "idiom"
		view.Card.MarkKnownLabel, view.Card.MarkKnownName, view.Card.MarkKnownPartOfSpeech = "", "", ""
		page := renderStudyPage(t, view)
		require.Contains(t, page, `id="study-discard"`)
		assert.NotContains(t, page, `id="study-mark-known"`)
		assert.NotContains(t, page, `action="/study/known-marks/card"`)
	})
}

// studyKnownMarkFormHTML returns the rendered Mark as known form's markup from
// page.
func studyKnownMarkFormHTML(t *testing.T, page string) string {
	t.Helper()
	start := strings.Index(page, `action="/study/known-marks/card"`)
	require.GreaterOrEqual(t, start, 0, "the page has a Mark as known form")
	formStart := strings.LastIndex(page[:start], "<form")
	require.GreaterOrEqual(t, formStart, 0)
	formEnd := strings.Index(page[start:], "</form>")
	require.GreaterOrEqual(t, formEnd, 0)
	return page[formStart : start+formEnd]
}

// TestStudyProductionCardMoreMenuOmitsMarkAsKnown checks the Production card's
// More menu: the word offers Don't practise producing, Discard and Report, with
// no Mark as known action or form, while a held word still withholds Discard
// and Mark as known.
func TestStudyProductionCardMoreMenuOmitsMarkAsKnown(t *testing.T) {
	t.Parallel()

	t.Run("a Production word offers Don't practise producing, Discard and Report without Mark as known", func(t *testing.T) {
		t.Parallel()
		progress := productionCardWord()
		progress.MaterialID = "material-1"
		progress.Memory.Reps = 6
		view := productionCardView(progress, productionMaterialSentence(), true)
		view.Production.PlanKind = string(domain.StudyDayPlanFirstProduction)
		page := renderProductionView(t, view)
		requirePageOrder(t, page,
			`id="study-dont-practise-producing"`,
			`id="study-discard"`,
			`<details class="study-report" id="study-report">`,
		)
		assert.NotContains(t, page, `id="study-mark-known"`)
		assert.NotContains(t, page, `action="/study/known-marks/card"`)
		assert.NotContains(t, page, "as known everywhere")
		assert.NotContains(t, page, "as known for recognition everywhere")
	})

	t.Run("a held word offers no Discard or Mark as known", func(t *testing.T) {
		t.Parallel()
		progress := productionCardWord()
		progress.Held = true
		page := renderProductionView(t, productionCardView(progress, productionMaterialSentence(), true))
		assert.NotContains(t, page, `id="study-discard"`)
		assert.NotContains(t, page, `id="study-mark-known"`)
		assert.NotContains(t, page, `action="/study/known-marks/card"`)
	})

	t.Run("a recognition-only held word's Production card still offers Discard and Report", func(t *testing.T) {
		t.Parallel()
		progress := productionCardWord()
		progress.MaterialID = "material-1"
		progress.Memory.Reps = 6
		progress.Held = true
		progress.RecognitionOnlyHold = true
		page := renderProductionView(t, productionCardView(progress, productionMaterialSentence(), true))
		requirePageOrder(t, page,
			`id="study-dont-practise-producing"`,
			`id="study-discard"`,
			`<details class="study-report" id="study-report">`,
		)
		assert.NotContains(t, page, `id="study-mark-known"`)
		assert.NotContains(t, page, `action="/study/known-marks/card"`)
	})
}

// TestStudyKnownMarkOfferNamesTheHeadwordAndUndoesToStudy checks the next-card
// Undo offer of a Mark as known: it names the marked headword and posts to
// the batch Undo with the Study page as back; without an offer none renders.
func TestStudyKnownMarkOfferNamesTheHeadwordAndUndoesToStudy(t *testing.T) {
	t.Parallel()
	assert.NotContains(t, renderStudyPage(t, studySessionCardView()), `id="study-known-mark"`)

	view := studySessionCardView()
	view.KnownMark = &studyKnownMarkView{BatchID: "batch-1", Name: "Krieg"}
	page := renderStudyPage(t, view)
	require.Contains(t, page, `id="study-known-mark"`)
	require.Contains(t, page, `action="/study/known-marks/batches/batch-1/undo"`)
	require.Contains(t, page, `<input type="hidden" name="back" value="/de/study">`)
	require.Contains(t, page, `<span>Marked <strong lang="de">Krieg</strong> known.</span>`)
	require.Contains(t, page, `id="study-known-mark-undo"`)
	require.Contains(t, page, `>Undo</button>`)

	assert.True(t, studyFinishedViewKept(view), "an Undo offer keeps a finished Today")
	assert.True(t, studyFinishedReceiptOnly(view), "an offer alone is an Undo receipt")

	// Without JavaScript the offer is an ordinary form too.
	var noScript bytes.Buffer
	require.NoError(t, StudyKnownMarkOffer("csrf", view).Render(t.Context(), &noScript))
	require.Contains(t, noScript.String(), `action="/study/known-marks/batches/batch-1/undo"`)
}
