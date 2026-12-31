package webapp

import (
	"net/http"
	"slices"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyLanguageForm runs the shared guard of Today's plain settings forms: it
// checks the CSRF token, reads and validates the normalized language as one
// Study serves and the learner has, and loads the shell needed to confirm its
// membership. It answers the request and returns ok false when the form may
// not proceed.
func (h *Handler) studyLanguageForm(w http.ResponseWriter, r *http.Request) (owner, language string, ok bool) {
	if !h.checkCSRF(w, r) {
		return "", "", false
	}
	owner = user(r).ID
	language = canonicalization.NormalizeLanguage(r.FormValue("language"))
	if language == "" || !h.services.StudyAvailable(language) {
		http.NotFound(w, r)
		return "", "", false
	}
	shell, err := h.loadShellView(r.Context(), owner)
	if err != nil {
		fail(w, err)
		return "", "", false
	}
	if !slices.ContainsFunc(shell.Options, func(option domain.StudyLanguage) bool { return option.Language == language }) {
		http.NotFound(w, r)
		return "", "", false
	}
	return owner, language, true
}
