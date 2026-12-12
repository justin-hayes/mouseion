package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnitDisplayTitle(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		title       string
		titleSource string
		manifestID  string
		ordinal     int
		want        string
	}{
		{"a heading is unchanged", "Zwölftes Kapitel", UnitTitleHeading, "chapter-12", 12, "Zwölftes Kapitel"},
		{"a manifest-ID fallback reads as its place in reading order", "index_split_000.html", UnitTitleManifestID, "index_split_000.html", 1, "Section 1"},
		{"a later fallback keeps its own place", "id17", UnitTitleManifestID, "id17", 4, "Section 4"},
		{"a manifest title that is not the id is unchanged", "Anabasis", UnitTitleManifestID, "xen-anab-b1", 1, "Anabasis"},
		{"a blank title reads as its place", "", UnitTitleHeading, "", 2, "Section 2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, UnitDisplayTitle(tc.title, tc.titleSource, tc.manifestID, tc.ordinal))
		})
	}
}
