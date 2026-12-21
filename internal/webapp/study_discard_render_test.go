package webapp

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The card offers Discard beside Report once the answer side shows, and never
// on a held card or a page with no card.
func TestStudyCardOffersDiscardBesideReport(t *testing.T) {
	t.Parallel()

	t.Run("the answer side hides it until Show answer", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.ShowAnswer = false
		page := renderStudyPage(t, view)
		require.Contains(t, page, `id="study-discard"`)
		require.Contains(t, page, `<div class="study-session__actions" data-study-answer hidden>`)
	})
	t.Run("it names the item, beside Report", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studySessionCardView())
		require.Contains(t, page, `<button id="study-discard"`)
		require.Contains(t, page, `<span>Never study <strong lang="de">Krieg</strong> (noun)<span class="sr-only"> everywhere</span></span>`)
		require.Contains(t, page, `id="study-report"`, "beside Report, not in its place")
	})
	t.Run("a held card offers none", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.DiscardLabel, view.Card.DiscardName, view.Card.DiscardPartOfSpeech = "", "", ""
		view.Card.MarkKnownLabel, view.Card.MarkKnownName, view.Card.MarkKnownPartOfSpeech = "", "", ""
		assert.NotContains(t, renderStudyPage(t, view), `id="study-discard"`)
	})
	t.Run("a page with no card due offers none", func(t *testing.T) {
		t.Parallel()
		view := studyPageView{Language: "de", LanguageLabel: "German", Available: true}
		assert.NotContains(t, renderStudyPage(t, view), `id="study-discard"`)
	})
}

// The Undo offer names the discarded item and posts its undo; the card without
// a discard carries no offer.
func TestStudyDiscardedOfferNamesTheItemAndUndoesIt(t *testing.T) {
	t.Parallel()
	assert.NotContains(t, renderStudyPage(t, studySessionCardView()), `id="study-discarded"`)

	view := studySessionCardView()
	view.Discarded = &studyDiscardedView{DiscardID: "d-1", Name: "Krieg (noun)"}
	page := renderStudyPage(t, view)
	require.Contains(t, page, `id="study-discarded"`)
	require.Contains(t, page, `action="/study/discards/d-1/undo"`)
	require.Contains(t, page, "Discarded Krieg (noun) everywhere.")
	require.Contains(t, page, `id="study-discarded-undo"`)
	require.Contains(t, page, ">Undo</button>")
}

// renderedDiscardsSection renders the Corpus page's Discarded list.
func renderedDiscardsSection(t *testing.T, discards *studyDiscardsView) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, studyDiscardsSection("csrf", "de", discards).Render(t.Context(), &body))
	return body.String()
}

// The Corpus page's Discarded list names each item with Restore, says when
// nothing is discarded, and says when the list could not be read instead of
// showing it as empty.
func TestStudyCorpusDiscardedListShowsRowsOrTheLoadFailure(t *testing.T) {
	t.Parallel()

	t.Run("each item names its Restore control", func(t *testing.T) {
		t.Parallel()
		page := renderedDiscardsSection(t, &studyDiscardsView{Rows: []studyDiscardRow{
			{ID: "d-1", Headword: "Haus", PartOfSpeech: "noun", RestoreLabel: "Restore Haus (noun)"},
			{ID: "d-2", Headword: "ins Gras beißen", PartOfSpeech: "idiom", RestoreLabel: "Restore ins Gras beißen (idiom)"},
		}})
		require.Contains(t, page, `id="study-discards"`)
		require.NotContains(t, page, `id="study-discards-empty"`)
		require.Contains(t, page, `id="study-discard-d-1"`)
		require.Contains(t, page, `<span lang="de"><strong>Haus</strong></span>`)
		require.Contains(t, page, `<span>(noun)</span>`)
		require.Contains(t, page, `action="/study/discards/d-1/restore"`)
		require.Contains(t, page, `aria-label="Restore Haus (noun)"`)
		require.Contains(t, page, `id="study-discard-d-2"`)
		require.Contains(t, page, `aria-label="Restore ins Gras beißen (idiom)"`)
	})
	t.Run("nothing discarded says so", func(t *testing.T) {
		t.Parallel()
		for _, discards := range []*studyDiscardsView{nil, {}} {
			page := renderedDiscardsSection(t, discards)
			require.Contains(t, page, `id="study-discards-empty"`)
			require.Contains(t, page, "Nothing is discarded.")
			require.NotContains(t, page, `id="study-discards-error"`)
		}
	})
	t.Run("an unread list is not an empty one", func(t *testing.T) {
		t.Parallel()
		page := renderedDiscardsSection(t, &studyDiscardsView{LoadFailed: true})
		require.Contains(t, page, `id="study-discards-error"`)
		require.Contains(t, page, "could not be loaded")
		require.Contains(t, page, "Reload the page to try again")
		require.NotContains(t, page, `id="study-discards-empty"`)
	})
}
