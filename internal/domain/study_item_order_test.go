package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyItemKindsAreReadAsStored(t *testing.T) {
	t.Run("an unknown kind is refused", func(t *testing.T) {
		_, ok := ParseStudyItemKind("phrase")
		require.False(t, ok)
	})
	t.Run("a word has no headword", func(t *testing.T) {
		_, ok := WordItem("de", "haus", "NOUN", "").Headword()
		require.False(t, ok)
	})
	t.Run("an Idiom's headword is its key", func(t *testing.T) {
		headword, ok := IdiomItem("de", "mit dem haus").Headword()
		require.True(t, ok)
		assert.Equal(t, "mit dem haus", headword)
	})
}
