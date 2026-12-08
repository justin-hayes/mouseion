package webapp

import "net/http"

// The Study run is retired, but its addresses still work for a learner's old
// bookmarks and a page left open from before the change. Each is a small
// redirect handler that reads no run state.

// retiredStudyRunRedirect retires Start all: an overview page left open from
// before the change still posts here, and the learner returns to the overview.
func (h *Handler) retiredStudyRunRedirect(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	redirect(w, r, "/study")
}

// retiredStudyRunContinueRedirect retires the run's Continue: the learner
// returns to the overview, whatever query the old address carries.
func retiredStudyRunContinueRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/study", http.StatusMovedPermanently)
}

// retiredStudyRunDoneRedirect retires the run's "All done for today" page: the
// learner returns to the overview, whatever query the old address carries.
func retiredStudyRunDoneRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/study", http.StatusMovedPermanently)
}
