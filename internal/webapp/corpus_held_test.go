package webapp

import (
	"bytes"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// The Discarded and Marked known page renders its heading, Back to Corpus link
// and both empty sections when it has no held rows and no receipt.
func TestCorpusHeldPageViewRendersTheEmptyListsAndBackLink(t *testing.T) {
	t.Parallel()
	var body bytes.Buffer
	require.NoError(t, CorpusHeldPageView(domain.User{Username: "learner"}, "csrf", "de", nil, nil).Render(t.Context(), &body))
	page := body.String()
	require.Contains(t, page, `<h1>Discarded and Marked known</h1>`)
	require.Contains(t, page, `<a href="/de/corpus">Back to Corpus</a>`)
	require.Contains(t, page, `id="study-discards-heading">Discarded</h2>`)
	require.Contains(t, page, `id="study-known-marks-heading">Marked known words</h2>`)
	require.Contains(t, page, "Nothing is discarded.")
	require.Contains(t, page, "No Marked known words.")
	require.NotContains(t, page, `id="study-known-mark-notice"`)
}
