//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyScreeningOldAddressStillWorks keeps the old Screening page, its
// confirm form and the Study page's Screening link live until #4091 retires
// them. Substantive Screening coverage lives on the Checklist routes.
func TestStudyScreeningOldAddressStillWorks(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedScreeningWords()

	page := getAs(t, s.h, "/de/study/screening", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `id="study-screening-words"`)
	assert.Contains(t, body, "Haus")
	assert.Contains(t, body, `id="study-screening-count">3 words waiting to be screened.`)

	studyPage := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, studyPage, `id="study-checklist-link"`)
	assert.Contains(t, studyPage, `href="/de/study/checklist"`)
	assert.Contains(t, studyPage, `id="study-checklist-link-most-common">3 common words to check · 0 words checked`)
	assert.NotContains(t, studyPage, `id="study-screening-link"`)
	assert.NotContains(t, studyPage, `href="/de/study/screening"`)

	values := screeningFormWords(t, body)
	require.Len(t, values, 3)
	response := s.post("/study/screening", url.Values{"language": {"de"}, "word": values})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/screening", response.Header().Get("Location"))

	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 3)
	for _, event := range events {
		assert.Equal(t, domain.StudyAlreadyKnownScreening, event.Source)
	}
}
