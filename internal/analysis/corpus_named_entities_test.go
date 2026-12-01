package analysis

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/stretchr/testify/require"
)

func TestValidateNamedEntitiesRefusesBrokenSpans(t *testing.T) {
	cases := []struct {
		name     string
		entities []analyzer.NamedEntity
		wantErr  string
	}{
		{"none", nil, ""},
		{"valid", []analyzer.NamedEntity{{FirstWord: 0, LastWord: 0, Type: analyzer.NamedEntityPerson}, {FirstWord: 3, LastWord: 4, Type: analyzer.NamedEntityPlace}}, ""},
		{"valid out of order", []analyzer.NamedEntity{{FirstWord: 3, LastWord: 4, Type: analyzer.NamedEntityPlace}, {FirstWord: 0, LastWord: 0, Type: analyzer.NamedEntityPerson}}, ""},
		{"reversed range", []analyzer.NamedEntity{{FirstWord: 2, LastWord: 1, Type: analyzer.NamedEntityPerson}}, "follows last word"},
		{"past the sentence", []analyzer.NamedEntity{{FirstWord: 4, LastWord: 5, Type: analyzer.NamedEntityPerson}}, "out of range"},
		{"unknown type", []analyzer.NamedEntity{{FirstWord: 0, LastWord: 0, Type: "PER"}}, "is not one of"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateNamedEntities(0, 5, tc.entities)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
