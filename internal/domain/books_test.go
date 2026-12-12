package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseBookCoverStateReadsEveryStoredState(t *testing.T) {
	t.Parallel()
	tests := map[string]BookCoverState{
		"none":        BookCoverNone,
		"pending":     BookCoverPending,
		"available":   BookCoverAvailable,
		"unavailable": BookCoverUnavailable,
	}
	for value, want := range tests {
		t.Run(value, func(t *testing.T) {
			t.Parallel()
			got, err := ParseBookCoverState(value)
			require.NoError(t, err)
			require.Equal(t, want, got)
		})
	}
}

func TestParseBookCoverStateRefusesValuesOutsideTheStoredSet(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, value string }{
		{"unknown", "failed"},
		{"wrong case", "Available"},
		{"surrounding space", " none "},
		{"empty", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseBookCoverState(tt.value)
			require.Error(t, err)
			require.Empty(t, got)
			if tt.value != "" {
				require.ErrorContains(t, err, tt.value)
			}
		})
	}
}

func TestBookValidationLanguage(t *testing.T) {
	const provenance = MetadataProvenanceCatalogueSync
	valid := []struct {
		name string
		book Book
	}{
		{"canonical tag", Book{OwnerID: "owner", Title: "Canonical tag", MetadataProvenance: provenance, LanguageTag: "de"}},
	}
	for _, tt := range valid {
		t.Run("accepts "+tt.name, func(t *testing.T) {
			require.NoError(t, tt.book.Validate())
		})
	}
	invalid := []struct {
		name string
		book Book
	}{
		{"missing tag", Book{OwnerID: "owner", Title: "Missing tag", MetadataProvenance: provenance}},
		{"empty tag", Book{OwnerID: "owner", Title: "Empty tag", MetadataProvenance: provenance, LanguageTag: ""}},
		{"whitespace tag", Book{OwnerID: "owner", Title: "Whitespace tag", MetadataProvenance: provenance, LanguageTag: "   "}},
		{"regional tag", Book{OwnerID: "owner", Title: "Regional tag", MetadataProvenance: provenance, LanguageTag: "de-DE"}},
		{"uppercase tag", Book{OwnerID: "owner", Title: "Uppercase tag", MetadataProvenance: provenance, LanguageTag: "DE"}},
	}
	for _, tt := range invalid {
		t.Run("rejects "+tt.name, func(t *testing.T) {
			require.Error(t, tt.book.Validate())
		})
	}
}
