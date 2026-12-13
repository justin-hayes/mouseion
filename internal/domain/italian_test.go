package domain

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// italianFullLemmasPath is the shared fixture the Python producer test reads
// too, so the Go presentation list cannot drift from the producer's closed
// lists (ADR 0186 §2 and §3).
const italianFullLemmasPath = "../../nlp/testdata/italian_full_lemmas.txt"

func TestIsItalianFullLemma(t *testing.T) {
	t.Parallel()
	for _, lemma := range readItalianFullLemmas(t) {
		t.Run(lemma, func(t *testing.T) {
			t.Parallel()
			assert.True(t, IsItalianFullLemma("it", lemma), lemma)
			assert.True(t, IsItalianFullLemma("it-IT", lemma), "a regional tag is still Italian")
			assert.False(t, IsItalianFullLemma("de", lemma), "the list is Italian only")
		})
	}
	t.Run("base forms and empty strings are absent", func(t *testing.T) {
		t.Parallel()
		for _, lemma := range []string{"fare", "pentire", "avere", "", "far"} {
			assert.False(t, IsItalianFullLemma("it", lemma), lemma)
		}
	})
}

// TestItalianFullLemmasMatchTheSharedFixture pins the Go list to the fixture
// the Python test checks against the producer's lists, so a headword added to
// one side fails here until the fixture and the other side move with it.
func TestItalianFullLemmasMatchTheSharedFixture(t *testing.T) {
	t.Parallel()
	fixture := readItalianFullLemmas(t)
	require.Len(t, fixture, len(italianFullLemmas), "the fixture and the Go list have one entry each")
	for _, lemma := range fixture {
		_, ok := italianFullLemmas[lemma]
		assert.True(t, ok, "%s is in the shared fixture", lemma)
	}
}

func readItalianFullLemmas(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(italianFullLemmasPath)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	require.NotEmpty(t, lines)
	for index := range lines {
		lines[index] = strings.TrimSpace(lines[index])
		require.NotEmpty(t, lines[index])
	}
	return lines
}
