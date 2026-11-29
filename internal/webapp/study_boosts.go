package webapp

import (
	"errors"
	"net/http"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyBoostRemoveURL is the action that removes a Boost from Today.
func studyBoostRemoveURL(boostID string) string {
	return "/study/boosts/" + boostID + "/remove"
}

// removeStudyBoost ends a Boost the learner no longer wants (ADR 0141 §4) and
// returns to Today with a notice. Words already in study stay in study and the
// rest return to the usual order. A Boost that is already gone, ended, of
// another learner or of another language leaves Today current.
func (h *Handler) removeStudyBoost(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	err := h.services.Store.Study.EndStudyBoost(r.Context(), user(r).ID, language, r.PathValue("id"), h.now())
	switch {
	case err == nil:
		redirect(w, r, studyBackWith(back, "boost=removed"))
	case errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}
