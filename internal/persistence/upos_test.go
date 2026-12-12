package persistence

import (
	bytesbuffer "bytes"
	"log"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseStoredUPOSKeepsTheRawValueAndReportsItOnce pins the persistence
// boundary contract (#3721, #3799): a stored tag outside the closed set is kept
// verbatim and reported once per read path, naming the value and its source.
func TestParseStoredUPOSKeepsTheRawValueAndReportsItOnce(t *testing.T) {
	var logged bytesbuffer.Buffer
	previous := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(previous) })

	reported := map[string]bool{}
	require.Equal(t, domain.UPOS("SPACE"), parseStoredUPOS("SPACE", "corpus-sentences", reported))
	require.Equal(t, domain.UPOS("SPACE"), parseStoredUPOS("SPACE", "corpus-sentences", reported))
	require.Equal(t, domain.UPOSNoun, parseStoredUPOS("NOUN", "corpus-sentences", reported))
	require.Equal(t, domain.UPOS("noun"), parseStoredUPOS("noun", "corpus-sentences", reported))

	output := logged.String()
	assert.Equal(t, 1, strings.Count(output, `tag="SPACE"`), "an out-of-set tag is reported once per read path")
	assert.Equal(t, 1, strings.Count(output, `tag="noun"`))
	assert.Contains(t, output, "source=corpus-sentences")
	assert.NotContains(t, output, `tag="NOUN"`, "a known tag is not reported")
}
