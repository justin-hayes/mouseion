package domain

import (
	"strings"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// CatalogueReadResult reports the Book a Previously read assertion created or
// recorded. Changed is false when the Book was already read, so a replayed
// assertion writes nothing.
type CatalogueReadResult struct {
	Book    Book
	Created bool
	Changed bool
}

// CatalogueTextMatches compares one display field to an already folded search
// key, so "odyssee" finds "Odyssée" and "HOMER" finds "Hómēr". The Classical
// catalog search uses it.
func CatalogueTextMatches(value, searchKey string) bool {
	return searchKey != "" && strings.Contains(canonicalization.SearchKey(value), searchKey)
}
