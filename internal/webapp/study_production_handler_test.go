package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// productionRevealStore answers exactly the reads a Production card's Show
// answer makes: it is the reveal seam, so an unexpected read fails to compile.
type productionRevealStore struct {
	materials   []domain.StudyMaterial
	positions   map[string]domain.StudyMaterialPosition
	frequencies domain.StudyFrequencyTable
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

func (s *productionRevealStore) ListStudyProductionChoices(context.Context, string, string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	return map[domain.StudyItem]domain.StudyProductionChoice{}, nil
}

func (s *productionRevealStore) ListStudyFrequencyForms(context.Context, string, string, []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	return map[domain.StudyItem][]string{}, nil
}

func (s *productionRevealStore) StudyFrequencyTable(string) domain.StudyFrequencyTable {
	return s.frequencies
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

// failingProductionFormsStore answers the Production reveal's reads except the
// frequency forms, which fail.
type failingProductionFormsStore struct {
	*productionRevealStore
	err error
}

func (s failingProductionFormsStore) ListStudyFrequencyForms(context.Context, string, string, []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	return nil, s.err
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
		frequencies: domain.StudyFrequencyTable{"haus": 4.2, "buch": 4.2},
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

	t.Run("a frequency read failure is returned", func(t *testing.T) {
		t.Parallel()
		failing := failingProductionFormsStore{productionRevealStore: store, err: errors.New("database down")}
		view := view
		_, err := h.showStudyProductionReveal(request("p-1", "introducing", ""), failing, "owner", &view,
			[]domain.StudyProgress{first}, nil, selection, now)
		require.Error(t, err)
	})

	t.Run("a card outside the Production band is refused", func(t *testing.T) {
		t.Parallel()
		outside := *store
		outside.frequencies = domain.StudyFrequencyTable{"haus": 5.0, "buch": 4.2}
		view := view
		ok, err := h.showStudyProductionReveal(request("p-1", "introducing", ""), &outside, "owner", &view,
			[]domain.StudyProgress{first, second}, nil, selection, now)
		require.NoError(t, err)
		assert.False(t, ok, "a word outside the band gets no Production card")
	})

	t.Run("a word without current material is skipped", func(t *testing.T) {
		t.Parallel()
		orphan := domain.StudyProgress{
			ID: "p-3", StudyItem: domain.WordItem("de", "maus", "NOUN", ""), MaterialID: "m-3",
			Memory: domain.StudyMemory{State: domain.StudyStateReview, Stability: 5, ScheduledDays: domain.MatureDays},
		}
		view := view
		ok, err := h.showStudyProductionReveal(request("p-1", "introducing", ""), store, "owner", &view,
			[]domain.StudyProgress{orphan}, nil, selection, now)
		require.NoError(t, err)
		assert.False(t, ok)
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

// A Production grade refuses a language with no frequency table, recording
// nothing: it has no Production band.
func TestStudyProductionGradeRefusesAWordWithoutAFrequencyTable(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSessionWith(t, func(services *Services) {
		inner, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		inner.WithStudyFrequencies(func(string) domain.StudyFrequencyTable { return nil })
	})
	progressID := store.SeedMatureStudyWord(fixtures.OwnerID, domain.WordItem("de", "haus", "NOUN", ""), domain.StudyMaterialReadyContent{
		Sentence: "Hier steht das Haus.", TargetWord: "Haus", Gloss: "a building", SentenceTranslation: "Here stands the house.",
	}, time.Now())

	form := url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {progressID}, "reps": {"0"}, "grade": {"got-it"},
	}
	response := readingTestRequest(t, h, "/study/production/grades", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)

	production, err := store.ListStudyProduction(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, production, "a language without frequency data records no Production progress")
}

// A Production grade for a word not in the learner's Study progress returns to
// Keep going.
func TestStudyProductionGradeRedirectsForAWordNotInStudy(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _, _ := studyFixtureSessionWith(t, nil)
	form := url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {"missing"}, "reps": {"0"}, "grade": {"got-it"},
	}
	response := readingTestRequest(t, h, "/study/production/grades", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "/de/study")
}

// A Production grade answers a frequency read failure with an error and
// records nothing.
func TestStudyProductionGradeFailsWhenFrequencyCannotBeRead(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSessionWith(t, func(services *Services) {
		inner, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		inner.WithStudyFrequencies(func(string) domain.StudyFrequencyTable {
			return domain.StudyFrequencyTable{"haus": 4.2}
		})
		services.Store.Study = failingPageStudy{
			Store: inner,
			floor: failingStudy{studyFrequencyFormsStore: inner, frequencyFormsErr: errors.New("database down")},
		}
	})
	progressID := store.SeedMatureStudyWord(fixtures.OwnerID, domain.WordItem("de", "haus", "NOUN", ""), domain.StudyMaterialReadyContent{
		Sentence: "Hier steht das Haus.", TargetWord: "Haus", Gloss: "a building", SentenceTranslation: "Here stands the house.",
	}, time.Now())

	form := url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {progressID}, "reps": {"0"}, "grade": {"got-it"},
	}
	response := readingTestRequest(t, h, "/study/production/grades", form, cookies)
	require.Equal(t, http.StatusInternalServerError, response.Code)

	production, err := store.ListStudyProduction(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, production, "a failed frequency read records no Production progress")
}
