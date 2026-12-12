package persistence

import (
	"log"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// parseStoredUPOS reads one UPOS tag from a stored row. Persistence keeps the
// stored value verbatim; a tag outside the domain's closed set is reported once
// per read path, naming the value and its source, rather than failing the read.
// The caller owns reported so a run that reads many rows logs each distinct
// out-of-set value once.
func parseStoredUPOS(tag, source string, reported map[string]bool) domain.UPOS {
	upos, known := domain.ParseUPOS(tag)
	if !known && !reported[tag] {
		reported[tag] = true
		log.Printf("mouseion: persistence kept out-of-set UPOS tag=%q source=%s", tag, source)
	}
	return upos
}
