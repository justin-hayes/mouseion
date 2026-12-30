package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
)

// answerMaterialStore returns only the material records a pre-check test seeds.
type answerMaterialStore map[string]domain.StudyMaterial

func (s answerMaterialStore) GetStudyMaterial(_ context.Context, _, id string) (domain.StudyMaterial, error) {
	material, ok := s[id]
	if !ok {
		return domain.StudyMaterial{}, domain.ErrNotFound
	}
	return material, nil
}

// TestStudyAnswerMaterialPrecheckRefusesCorrectionAndSupersededMaterial holds
// the page's material check for a submitted card: the current material of a
// corrected or reintroducing word may answer, but an earlier material a report
// or correction replaced may not; a same-word refresh's earlier material may.
func TestStudyAnswerMaterialPrecheckRefusesCorrectionAndSupersededMaterial(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	identity := domain.WordItem("de", "haus", domain.UPOS("NOUN"), "")
	store := answerMaterialStore{
		"current": {ID: "current", OwnerID: "owner", StudyItem: identity},
		"earlier": {ID: "earlier", OwnerID: "owner", StudyItem: identity},
	}
	corrected := domain.StudyProgress{
		ID: "progress", OwnerID: "owner", StudyItem: identity, MaterialID: "current",
		CorrectedAt: now, Memory: domain.StudyMemory{LastReview: now.Add(-time.Hour)},
	}
	reintroducing := corrected
	reintroducing.CorrectedAt = time.Time{}
	reintroducing.Reintroducing = true
	refreshed := corrected
	refreshed.CorrectedAt = time.Time{}

	for _, tc := range []struct {
		name     string
		current  domain.StudyProgress
		material string
		want     bool
	}{
		{"the corrected card's current material answers", corrected, "current", true},
		{"an earlier material a correction replaced is refused", corrected, "earlier", false},
		{"a reintroducing word's material is refused", reintroducing, "earlier", false},
		{"an earlier material after a refresh answers", refreshed, "earlier", true},
		{"an unknown material is refused", refreshed, "missing", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			recorder := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/grades", http.NoBody)
			got := (&Handler{}).acceptStudyAnswerMaterial(recorder, request, store, "owner", tc.current, tc.material, "/de/study")
			assert.Equal(t, tc.want, got)
		})
	}
}
