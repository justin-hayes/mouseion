package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
)

// TestCardBoldsAMultiwordTokensWrittenFormForTheWordInsideIt pins that a card
// whose target word is dire marks dirglielo once, whole.
func TestCardBoldsAMultiwordTokensWrittenFormForTheWordInsideIt(t *testing.T) {
	t.Parallel()
	const sentence = "Mario non vuole dirglielo domani."
	multiwords := []analyzer.MultiwordToken{{FirstWord: 3, LastWord: 5, WrittenForm: "dirglielo"}}

	t.Run("the target word alone is not found in the sentence", func(t *testing.T) {
		face := newCardFace("it", domain.StudyProgress{}, sentence, "dire", "", nil, false)
		assert.False(t, face.Marked)
	})

	t.Run("the written form is marked for a word inside the token", func(t *testing.T) {
		face := newCardFace("it", domain.StudyProgress{}, sentence, "dire", "", nil, false)
		face.markWrittenForm(multiwords, 3)
		assert.True(t, face.Marked)
		assert.Equal(t, "Mario non vuole ", face.Before)
		assert.Equal(t, "dirglielo", face.Target)
		assert.Equal(t, " domani.", face.After)
	})

	t.Run("a word outside the token keeps its own marking", func(t *testing.T) {
		face := newCardFace("it", domain.StudyProgress{}, sentence, "domani", "", nil, false)
		face.markWrittenForm(multiwords, 6)
		assert.Equal(t, "domani", face.Target)
	})
}
