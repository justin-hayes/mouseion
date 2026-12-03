package persistence

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConcordanceFormsDecodesTheStoredCountsAndMarksTheAppliedForm(t *testing.T) {
	t.Parallel()
	raw := []byte(`[{"form":"Krieg","count":3},{"form":"Krieges","count":1}]`)
	forms, err := concordanceForms("de", raw, "krieges")
	require.NoError(t, err)
	assert.Equal(t, []domain.ConcordanceForm{{Surface: "Krieg", Count: 3}, {Surface: "Krieges", Count: 1, Applied: true}}, forms)

	forms, err = concordanceForms("de", raw, "")
	require.NoError(t, err)
	assert.Equal(t, []domain.ConcordanceForm{{Surface: "Krieg", Count: 3}, {Surface: "Krieges", Count: 1}}, forms, "no filter marks no form")

	forms, err = concordanceForms("de", nil, "")
	require.NoError(t, err)
	assert.Empty(t, forms, "a page with no rows has no forms")
}

func TestConcordanceFormsRejectsStoredCountsItCannotRead(t *testing.T) {
	t.Parallel()
	_, err := concordanceForms("de", []byte(`{"form":`), "")
	require.ErrorContains(t, err, "decode Concordance forms")
}

func TestApplyConcordancePageCopiesTheLookupWideFacts(t *testing.T) {
	t.Parallel()
	var result domain.ConcordanceResult
	page := concordanceRowPage{hasNext: true, continued: true, tocHidden: 4, forms: []byte(`[{"form":"Haus","count":2}]`)}
	require.NoError(t, applyConcordancePage(&result, "de", page, concordanceInterpretation{form: "haus"}))
	assert.True(t, result.HasNext)
	assert.True(t, result.Continued)
	assert.Equal(t, int64(4), result.TocHidden)
	assert.Equal(t, []domain.ConcordanceForm{{Surface: "Haus", Count: 2, Applied: true}}, result.Forms)

	page.forms = []byte(`not json`)
	require.Error(t, applyConcordancePage(&result, "de", page, concordanceInterpretation{}))
}
