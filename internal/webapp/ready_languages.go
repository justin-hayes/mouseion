package webapp

import (
	"context"
	"log"
	"sync"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// readyLanguagesRead is the page's ready-language set, read at most once per
// request so every Book on the page is classified with the same one.
type readyLanguagesRead struct {
	once      sync.Once
	languages domain.ReadyLanguages
}

// readyLanguages is the set of languages the NLP service reports ready for
// dependency parsing, read from the page's one capability read. A nil provider
// or a failed read is the empty set, so a Book is never offered a retry that
// cannot succeed.
func (h *Handler) readyLanguages(ctx context.Context) domain.ReadyLanguages {
	load := func() domain.ReadyLanguages {
		if h.services.Capabilities == nil {
			return domain.ReadyLanguages{}
		}
		capabilities, err := h.services.Capabilities.GetCapabilities(ctx)
		if err != nil {
			log.Printf("mouseion: read NLP capabilities for Book states: %v", err)
			return domain.ReadyLanguages{}
		}
		return domain.NewReadyLanguages(capabilities.ReadyLanguages())
	}
	if view := shellViewFromContext(ctx); view != nil {
		view.ready.once.Do(func() { view.ready.languages = load() })
		return view.ready.languages
	}
	return load()
}
