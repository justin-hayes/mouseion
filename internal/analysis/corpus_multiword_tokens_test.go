package analysis

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/stretchr/testify/require"
)

func TestValidateMultiwordTokensRefusesBrokenRanges(t *testing.T) {
	cases := []struct {
		name    string
		tokens  []analyzer.MultiwordToken
		wantErr string
	}{
		{"none", nil, ""},
		{"valid", []analyzer.MultiwordToken{{FirstWord: 0, LastWord: 1, WrittenForm: "zum"}, {FirstWord: 2, LastWord: 2, WrittenForm: "x"}}, ""},
		{"valid out of order", []analyzer.MultiwordToken{{FirstWord: 2, LastWord: 3, WrittenForm: "b"}, {FirstWord: 0, LastWord: 1, WrittenForm: "a"}}, ""},
		{"empty written form", []analyzer.MultiwordToken{{FirstWord: 0, LastWord: 1}}, "written form is required"},
		{"reversed range", []analyzer.MultiwordToken{{FirstWord: 2, LastWord: 1, WrittenForm: "zum"}}, "follows last word"},
		{"past the sentence", []analyzer.MultiwordToken{{FirstWord: 3, LastWord: 4, WrittenForm: "zum"}}, "out of range"},
		{"overlap", []analyzer.MultiwordToken{{FirstWord: 0, LastWord: 1, WrittenForm: "a"}, {FirstWord: 1, LastWord: 2, WrittenForm: "b"}}, "overlap"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateMultiwordTokens(0, 4, tc.tokens)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
