package persistence

import (
	bytesbuffer "bytes"
	"log"
	"testing"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConstructionSentencesKeepsOutOfSetUPOSRawAndReportsTheSource pins the
// construction read boundary: the stored tag is kept verbatim and its
// out-of-set value is reported with the read path's source.
func TestConstructionSentencesKeepsOutOfSetUPOSRawAndReportsTheSource(t *testing.T) {
	var logged bytesbuffer.Buffer
	previous := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(previous) })

	sentences := constructionSentences([]sqlcgen.ListConstructionTokensRow{{
		SentenceOrdinal: 1, TokenOrdinal: 0, Surface: "x", RawLemma: "x", Upos: "SPACE", Dependency: "dep",
	}}, nil)
	require.Len(t, sentences, 1)
	require.Len(t, sentences[0].tokens, 1)
	assert.Equal(t, domain.UPOS("SPACE"), sentences[0].tokens[0].UPOS)
	assert.Contains(t, logged.String(), `tag="SPACE" source=construction-occurrences`)
}
