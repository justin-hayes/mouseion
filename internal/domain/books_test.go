package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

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
