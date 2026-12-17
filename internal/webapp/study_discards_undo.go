package webapp

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyDiscardedParam names the discard whose Undo the Study page offers on the
// card after a discard.
const studyDiscardedParam = "discarded"

// studyDiscardedView is the Undo offer of a discard, shown above the next card:
// it names the discarded item.
type studyDiscardedView struct {
	DiscardID string
	Name      string
}

// undoStudyDiscard reverses the learner's discard while its Undo is offered
// (ADR 0146). Like a stale grade, a refused Undo changes nothing: the discard
// stays and the learner is sent back to Study. A discard already undone is
// treated the same way, so a second tap changes nothing.
func (h *Handler) undoStudyDiscard(w http.ResponseWriter, r *http.Request) {
	language, ok := h.studyFormLanguage(w, r)
	if !ok {
		return
	}
	back := studyLanguagePath(pageKindStudy, language)
	if strings.TrimSpace(r.FormValue(retiredStudySessionField)) != "" {
		// An old Coming-up card's Undo carried the session ID as a hidden
		// field: it is a retired form and sends the learner on recording
		// nothing (ADR 0196 §6).
		h.redirectRetiredStudyPage(w, r, language)
		return
	}
	if retiredStudyStreamFormMarker(r.Form) {
		redirect(w, r, back)
		return
	}
	err := h.services.Store.Study.UndoStudyDiscard(r.Context(), user(r).ID, r.PathValue("id"), h.now())
	switch {
	case err == nil || errors.Is(err, domain.ErrStudyStale) || errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// redirectAfterDiscard sends the learner to the next card, with the Undo offer
// of the discard.
func redirectAfterDiscard(w http.ResponseWriter, r *http.Request, back string, discard domain.StudyDiscard) {
	redirect(w, r, studyBackWith(back, url.Values{studyDiscardedParam: {discard.ID}}.Encode()))
}

// loadDiscardedOffer reads the discard the Study page was asked to offer Undo
// of. It is nothing unless the discard is the learner's, in this language, and
// no other Study action followed it.
func (h *Handler) loadDiscardedOffer(r *http.Request, owner string, view *studyPageView) error {
	id := strings.TrimSpace(r.URL.Query().Get(studyDiscardedParam))
	if id == "" {
		return nil
	}
	discard, undoable, err := h.services.Store.Study.StudyDiscardUndoable(r.Context(), owner, id)
	if err != nil {
		return err
	}
	if !undoable || discard.Language != view.Language {
		return nil
	}
	headword, partOfSpeech := studyDiscardName(view.Language, discard.StudyItem)
	view.Discarded = &studyDiscardedView{DiscardID: discard.ID, Name: headword + " (" + partOfSpeech + ")"}
	return nil
}
