package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// Today names the words being prepared and the words skipped for having no
// usable sentence (ADR 0160, ADR 0159).
func TestStudyPageNamesPreparingAndSkippedWords(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		Finished: true, Status: domain.StudyStatusAcquiring,
		Counts: domain.StudyMaterialCounts{Ready: 1, Preparing: 1, Unpreparable: 1},
	}

	page := renderStudyPage(t, view)

	t.Run("a word being prepared", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "1 more word is being prepared.")
	})
	t.Run("a word skipped for lack of a usable sentence", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "1 word was skipped because it has no usable sentence or meaning.")
	})
	t.Run("the ready item is counted", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "1 new word is ready.")
	})
}
