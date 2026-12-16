package webapp

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/enrichment"
)

var primerTestNow = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

func newPrimerTestHandler(dictionary enrichment.LexicalProvider) *Handler {
	return &Handler{services: Services{
		Store:      StoreDependencies{MyBooks: newWordReasonLibrary},
		Dictionary: dictionary, Clock: func() time.Time { return primerTestNow },
		StudyAvailable: func(string) bool { return true }, SessionLifetime: time.Hour,
	}}
}
