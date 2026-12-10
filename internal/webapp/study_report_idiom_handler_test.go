package webapp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The reported card of an Idiom is its in-study card: every matched word is
// marked, and an Undo is offered (ADR 0137).
func TestStudyReportedCardOfAnIdiomMarksItsMatchedWords(t *testing.T) {
	t.Parallel()
	source := domain.StudyOccurrenceRef{BookID: "book", AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 4, TokenOrdinal: 2}
	const sentence = "Er geht mit dem Haus."
	store := reportedCardStore{
		report: domain.StudyReport{
			ID: "report-1", OwnerID: "owner", StudyItem: domain.IdiomItem("de", "mit dem haus"),
			ProgressID: "progress-1", MaterialID: "material-1", Kind: domain.StudyReportUnsuitableContext,
			Source: source, Sentence: sentence, TargetWord: "mit dem Haus",
			Gloss: "the idiom mit dem haus", SentenceTranslation: "He goes with the house.",
		},
		undoable: true,
		material: domain.StudyMaterial{
			ID: "material-1", StudyItem: domain.IdiomItem("de", "mit dem haus"),
			BookID: source.BookID, AnalysisRunID: source.AnalysisRunID, CorpusID: source.CorpusID,
			SentenceOrdinal: source.SentenceOrdinal, TokenOrdinal: source.TokenOrdinal,
			Sentence: sentence, TargetWord: "mit dem Haus",
		},
	}

	h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
	view := &studyPageView{Language: "de"}
	require.NoError(t, h.loadReportedCard(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study?reported=report-1", nil), "owner", view))
	require.NotNil(t, view.Reported)
	assert.True(t, view.Reported.Idiom)
	assert.NotEmpty(t, view.Reported.TranslationHTML, "the Idiom's reported card carries its translation")

	page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Reported: view.Reported})
	assert.Contains(t, page, `id="study-reported-undo"`)
	for _, word := range []string{"mit", "dem", "Haus"} {
		assert.Contains(t, page, `<mark class="study-card__target"><strong>`+word+`</strong></mark>`, "every matched word is marked")
	}
}
