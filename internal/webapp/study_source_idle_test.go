package webapp

import (
	"context"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// idleMaterialStore answers the idle Study page's material read; the embedded
// interface panics on any other read.
type idleMaterialStore struct {
	StudyStore
	material []domain.StudyMaterial
}

func (s idleMaterialStore) ListCurrentStudyMaterial(context.Context, string, string) ([]domain.StudyMaterial, error) {
	return s.material, nil
}

// TestStudyIdlePageCreditsTheDictionaryAndTranslationWithTheirPins holds that a
// source-evidence page with no card still credits the loaded dictionary with its
// pin and the translation of the passage the learner's material carries
// (ADR 0138 §3).
func TestStudyIdlePageCreditsTheDictionaryAndTranslationWithTheirPins(t *testing.T) {
	t.Parallel()
	material := []domain.StudyMaterial{{Passage: domain.StudyPassage{TranslationPin: brownsonPin}}}
	h := &Handler{services: Services{
		Store:      StoreDependencies{Study: idleMaterialStore{material: material}},
		Dictionary: lsjCardLexicon{pin: cardLSJPinOne},
	}}

	notices := strings.Join(h.pageSourceNotices(t.Context(), "owner", studyPageView{Language: "grc"}), "\n")
	require.Contains(t, notices, cardpolicy.GreekSourceNotice)
	require.Contains(t, notices, "PerseusDL/lexica@"+cardLSJPinOne, "the dictionary notice carries the loaded index's pin")
	require.Contains(t, notices, dictionary.BrownsonSourceNotice, "the translation notice carries the passage's pin")
}
