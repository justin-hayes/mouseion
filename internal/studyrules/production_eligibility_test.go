package studyrules

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestProductionEligibility holds the single-word Production eligibility rule:
// a Production choice decides without reading the frequency table or Corpus
// forms, no choice reads the table and sums the word's frequency from its
// forms, a language without frequency data reads no forms and has zero mass,
// and each failing read is returned.
func TestProductionEligibility(t *testing.T) {
	t.Parallel()
	identity := domain.WordItem("de", "haus", domain.UPOS("NOUN"), "")
	forms := map[domain.StudyItem][]string{identity: {"Häuser", "Hauses"}}
	table := domain.StudyFrequencyTable{"haus": 4.2, "häuser": 4.0, "hauses": 3.0}
	wantMass := domain.StudyFrequencyTotal(identity, forms[identity], table)

	tests := []struct {
		name       string
		choices    map[domain.StudyItem]domain.StudyProductionChoice
		choicesErr error
		table      domain.StudyFrequencyTable
		forms      map[domain.StudyItem][]string
		formsErr   error
		want       domain.StudyProductionEligibility
		wantErr    bool
	}{
		{
			name:    "an include choice decides without reading the table or forms",
			choices: map[domain.StudyItem]domain.StudyProductionChoice{identity: domain.StudyProductionInclude},
			table:   table, formsErr: errCardAdmission,
			want: domain.StudyProductionEligibility{Choice: domain.StudyProductionInclude},
		},
		{
			name:    "an exclude choice decides without reading the table or forms",
			choices: map[domain.StudyItem]domain.StudyProductionChoice{identity: domain.StudyProductionExclude},
			table:   table, formsErr: errCardAdmission,
			want: domain.StudyProductionEligibility{Choice: domain.StudyProductionExclude},
		},
		{
			name:    "no choice reads the word's forms and sums its language frequency",
			choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table:   table, forms: forms,
			want: domain.StudyProductionEligibility{FrequencyMass: wantMass},
		},
		{
			name:     "no frequency table reads no forms and gives zero mass",
			choices:  map[domain.StudyItem]domain.StudyProductionChoice{},
			formsErr: errCardAdmission,
			want:     domain.StudyProductionEligibility{},
		},
		{
			name:       "the choices read failure is returned",
			choicesErr: errCardAdmission,
			wantErr:    true,
		},
		{
			name:    "the forms read failure is returned",
			choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table:   table, formsErr: errCardAdmission,
			wantErr: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &cardAdmissionStore{
				choices: test.choices, table: test.table, forms: test.forms,
				choicesErr: test.choicesErr, formsErr: test.formsErr,
			}
			got, err := ProductionEligibility(t.Context(), store, "owner", "de", identity)
			if test.wantErr {
				require.ErrorIs(t, err, errCardAdmission)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.want, got)
		})
	}
}
