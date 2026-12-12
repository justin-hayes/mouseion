package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// productionRevealStore answers exactly the reads a Production card's Show
// answer makes: it is the reveal seam, so an unexpected read fails to compile.
type productionRevealStore struct {
	materials []domain.StudyMaterial
	positions map[string]domain.StudyMaterialPosition
}

func (s *productionRevealStore) ListStudyProduction(context.Context, string, string) ([]domain.ProductionProgress, error) {
	return []domain.ProductionProgress{}, nil
}

func (s *productionRevealStore) ListCurrentStudyMaterial(context.Context, string, string) ([]domain.StudyMaterial, error) {
	return s.materials, nil
}

func (s *productionRevealStore) ListStudyMaterialPositions(context.Context, string, string) (map[string]domain.StudyMaterialPosition, error) {
	return s.positions, nil
}

func (s *productionRevealStore) ListStudyProductionSentenceUses(context.Context, string, string) (map[string][]domain.StudyProductionSentenceUse, error) {
	return map[string][]domain.StudyProductionSentenceUse{}, nil
}

func (s *productionRevealStore) StudyReadingSignals(context.Context, string, string) (domain.StudyReadingSignals, error) {
	return domain.StudyReadingSignals{}, nil
}

func (s *productionRevealStore) ListStudyCandidatesAmong(context.Context, string, string, []domain.StudyItem) ([]domain.StudyCandidate, error) {
	return []domain.StudyCandidate{}, nil
}

func (s *productionRevealStore) ListCorpusSentences(context.Context, string, string, []int64) (map[int64]analyzer.Sentence, error) {
	return map[int64]analyzer.Sentence{}, nil
}

func (s *productionRevealStore) ListStudyReviewLog(context.Context, string, string) ([]domain.StudyReviewLog, error) {
	return nil, nil
}

// revealWord is a Mature word with one translated Study material, so Keep going
// may serve it a Production card.
func revealWord(id, materialID, lemma, sentence, target, gloss, translation string) (domain.StudyProgress, domain.StudyMaterial) {
	word := domain.StudyProgress{
		ID: id, StudyItem: domain.WordItem("de", lemma, "NOUN", ""), MaterialID: materialID,
		Memory: domain.StudyMemory{State: domain.StudyStateReview, Stability: 5, ScheduledDays: domain.MatureDays},
	}
	material := domain.StudyMaterial{
		ID: materialID, State: domain.StudyMaterialReady,
		BookID: "book", AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 1, TokenOrdinal: 1,
		Sentence: sentence, TargetWord: target, Gloss: gloss,
		SentenceTranslation: translation, SentenceTranslationTargets: []string{target},
	}
	return word, material
}

// TestStudyProductionRevealShowsTheCardItsFormNamed holds what the handler
// decides from the query a Production card's Show answer carries: the named
// card's answer is shown while its sentence is still usable, and a card that is
// no longer eligible falls back to the selector.
func TestStudyProductionRevealShowsTheCardItsFormNamed(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	first, firstMaterial := revealWord("p-1", "m-1", "haus", "Das Haus steht hier.", "Haus", "a building", "The house stands here.")
	second, secondMaterial := revealWord("p-2", "m-2", "buch", "Das Buch liegt dort.", "Buch", "a book", "The book lies there.")
	store := &productionRevealStore{
		materials: []domain.StudyMaterial{firstMaterial, secondMaterial},
		positions: map[string]domain.StudyMaterialPosition{
			"m-1": {BookID: "book"},
			"m-2": {BookID: "book"},
		},
	}
	h := &Handler{}
	view := studyPageView{Language: "de", KeepGoing: true}
	selection := studyReviewSelectionInput{ReadText: []domain.StudyBookReadText{
		{BookID: "book", Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}}},
	}}

	request := func(card, kind, contextID string) *http.Request {
		target := "/de/study/keep-going?answer=1&keep-going=1&production=1&card=" + card + "&context_kind=" + kind
		if contextID != "" {
			target += "&context_id=" + contextID
		}
		return httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	}

	t.Run("the answer is the card the form named", func(t *testing.T) {
		t.Parallel()
		view := view
		ok, err := h.showStudyProductionReveal(request("p-1", "introducing", ""), store, "owner", &view,
			[]domain.StudyProgress{first, second}, nil, selection, now)
		require.NoError(t, err)
		require.True(t, ok)
		require.NotNil(t, view.Production)
		assert.Equal(t, "p-1", view.Production.ProgressID)
		assert.Equal(t, domain.ReviewContextIntroducing, domain.ReviewContextKind(view.Production.ContextKind))
		assert.Equal(t, firstMaterial.SentenceTranslation, view.Production.Translation, "the named card's answer is shown")
		assert.NotEqual(t, secondMaterial.SentenceTranslation, view.Production.Translation, "not the card the selector would now choose")
	})

	t.Run("a card no longer eligible is refused, so the selector picks the next card", func(t *testing.T) {
		t.Parallel()
		view := view
		ok, err := h.showStudyProductionReveal(request("p-1", "introducing", ""), store, "owner", &view,
			[]domain.StudyProgress{second}, nil, selection, now)
		require.NoError(t, err)
		assert.False(t, ok, "the caller treats a refusal as the selector's turn")
		assert.Nil(t, view.Production)

		// The other card is still available to the selector.
		next := view
		ok, err = h.showStudyProductionReveal(request("p-2", "introducing", ""), store, "owner", &next,
			[]domain.StudyProgress{second}, nil, selection, now)
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, secondMaterial.SentenceTranslation, next.Production.Translation)
	})

	t.Run("a named Review context reveals its own sentence", func(t *testing.T) {
		t.Parallel()
		context := domain.ReviewContext{
			ID: "ctx-1", ProgressID: first.ID, Agreement: domain.LearnedMeaningAgrees, Used: true,
			BookID: "book", AnalysisRunID: "run", CorpusID: "corpus",
			SentenceOrdinal: 4, TokenOrdinal: 2,
			Sentence: "Ein Haus steht dort.", TargetWord: "Haus",
			Gloss:               "a house there",
			SentenceTranslation: "A house stands there.", SentenceTranslationTargets: []string{"house"},
			BookStartOffset: 10,
		}
		view := view
		named := selection
		named.Contexts = []domain.ReviewContext{context}
		ok, err := h.showStudyProductionReveal(request("p-1", "review-context", context.ID), store, "owner", &view,
			[]domain.StudyProgress{first}, nil, named, now)
		require.NoError(t, err)
		require.True(t, ok)
		require.NotNil(t, view.Production)
		assert.Equal(t, domain.ReviewContextReview, domain.ReviewContextKind(view.Production.ContextKind))
		assert.Equal(t, context.ID, view.Production.ContextID)
		assert.Equal(t, context.SentenceTranslation, view.Production.Translation)
	})
}
