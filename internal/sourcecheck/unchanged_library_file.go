package sourcecheck

import (
	"bytes"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
)

// IsUnchangedLibraryFile reports whether pending is an Unchanged Library file
// against retained, the current content revision's stored Retained EPUB: both
// extract to the same identity under the current contract, and every content
// document extraction reads from the spine is byte-identical between them,
// compared by path. Metadata, the cover and resources outside the spine do not
// count. An extraction error on either side is changed, never unchanged.
func IsUnchangedLibraryFile(pending, retained []byte) bool {
	extract := func(data []byte) (domain.ExtractedSnapshot, bool) {
		extraction, err := epub.ExtractV2(data)
		if err != nil {
			return domain.ExtractedSnapshot{}, false
		}
		return domain.ExtractedSnapshot{
			Units:     extraction.Book.ExtractedUnits,
			Structure: extraction.Structure,
		}, true
	}
	pendingSnapshot, ok := extract(pending)
	if !ok {
		return false
	}
	retainedSnapshot, ok := extract(retained)
	if !ok {
		return false
	}
	if ResultIdentity(pendingSnapshot) != ResultIdentity(retainedSnapshot) {
		return false
	}
	pendingDocuments, err := epub.ContentDocuments(pending)
	if err != nil {
		return false
	}
	retainedDocuments, err := epub.ContentDocuments(retained)
	if err != nil || len(pendingDocuments) != len(retainedDocuments) {
		return false
	}
	for name, document := range pendingDocuments {
		other, ok := retainedDocuments[name]
		if !ok || !bytes.Equal(document, other) {
			return false
		}
	}
	return true
}
