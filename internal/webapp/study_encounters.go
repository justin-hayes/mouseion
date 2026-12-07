package webapp

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// loadCardEncounters sets the answer-side Encounters line on a word card: how
// many times the learner met the word across all Books, and when they last did.
// The line is hidden until the answer is revealed, and is absent on an Idiom or
// for a word met 0 times. A failed or absent read leaves the card without the
// line rather than failing the page. The line is display only; it never changes
// Study.
func (h *Handler) loadCardEncounters(ctx context.Context, owner, language string, progress domain.StudyProgress, face *cardFace) {
	if face == nil || progress.IsIdiom() || h.services.Store.Encounters == nil {
		return
	}
	identity := domain.LookupIdentity{
		Language: language, CanonicalLemma: progress.CanonicalLemma, UPOS: progress.UPOS, LexicalDiscriminator: progress.LexicalDiscriminator,
	}
	stats, err := h.services.Store.Encounters.IdentityEncounters(ctx, owner, []domain.LookupIdentity{identity})
	if err != nil {
		return
	}
	encounter, ok := stats[identity]
	if !ok || encounter.Count == 0 {
		return
	}
	face.EncounterLine = encounterMetLine(encounter.Count, encounter.Last, h.now())
}

// encounterMetLine is the Study card's "Met N× in your reading · last <age>"
// line, reusing the Reading position's age wording.
func encounterMetLine(count int64, last, now time.Time) string {
	return fmt.Sprintf("Met %d× in your reading · last %s", count, positionAge(last, now))
}
