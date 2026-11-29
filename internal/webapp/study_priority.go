package webapp

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// setStudyPriority moves a study language one place up or down the Study
// overview (ADR 0145): it swaps the language with its neighbour in its group,
// first recording the group's displayed order when any of it was never placed.
// It changes no status, progress or material. A language Study does not serve,
// or that is not one of the learner's study languages, is refused as setStudyStatus
// does; a move past either end of its group changes nothing and says so.
func (h *Handler) setStudyPriority(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner := user(r).ID
	language := canonicalization.NormalizeLanguage(r.FormValue("language"))
	direction, valid := domain.ParseStudyMove(r.FormValue("direction"))
	if language == "" {
		http.NotFound(w, r)
		return
	}
	if !valid {
		http.Error(w, "unknown direction", http.StatusBadRequest)
		return
	}
	shell, err := h.loadShellView(r.Context(), owner)
	if err != nil {
		fail(w, err)
		return
	}
	statuses, err := h.services.Store.Study.StudyLanguageStatuses(r.Context(), owner)
	if err != nil {
		fail(w, err)
		return
	}
	positions, err := h.services.Store.Study.StudyLanguagePriorities(r.Context(), owner)
	if err != nil {
		fail(w, err)
		return
	}
	ordered := domain.OrderStudyPriority(studyPriorityLanguages(shell.Options, statuses, positions))
	result, err := domain.MoveStudyPriority(ordered, language, direction)
	outcome := "moved"
	switch {
	case errors.Is(err, domain.ErrStudyMoveNotListed), errors.Is(err, domain.ErrStudyMoveUnserved):
		http.Error(w, "Study priority applies only to the study languages Study serves.", http.StatusNotFound)
		return
	case errors.Is(err, domain.ErrStudyMoveAtEnd):
		outcome = "first"
		if direction == domain.StudyMoveDown {
			outcome = "last"
		}
	case err != nil:
		fail(w, err)
		return
	default:
		if err := h.services.Store.Study.SetStudyLanguagePriorities(r.Context(), owner, result.Positions, h.now()); err != nil {
			fail(w, err)
			return
		}
	}
	query := url.Values{"priority_language": {language}, "priority": {outcome}}
	redirect(w, r, "/study?"+query.Encode()+"#"+url.PathEscape(studyOverviewRowID(language)))
}

// studyOverviewRowID is the anchor of a language's row on the Study overview.
func studyOverviewRowID(language string) string {
	return "study-language-" + language
}

// studyPriorityNotice is the message the overview shows after a move, from the
// redirect's query. It names the place the saved order gives the language, not
// the one the query claims, and is empty unless the query names a served
// language on the overview.
func studyPriorityNotice(query url.Values, rows []studyOverviewRow) string {
	row, ok := studyPriorityRow(query, rows)
	if !ok {
		return ""
	}
	switch query.Get("priority") {
	case "moved":
		noun := "study languages"
		if row.Status == domain.StudyStatusPaused {
			noun = "paused languages"
		}
		return row.Label + " is now number " + strconv.Itoa(row.Place) + " of " + strconv.Itoa(row.GroupSize) + " of your " + noun + "."
	case "first":
		if !row.CanMoveUp {
			return row.Label + " is already first."
		}
	case "last":
		if !row.CanMoveDown {
			return row.Label + " is already last."
		}
	}
	return ""
}

// studyPriorityPausedOpen is whether the Paused group is shown open: the
// language just moved is in it, so its anchor shows the row.
func studyPriorityPausedOpen(query url.Values, rows []studyOverviewRow) bool {
	row, ok := studyPriorityRow(query, rows)
	return ok && row.Status == domain.StudyStatusPaused
}

func studyPriorityRow(query url.Values, rows []studyOverviewRow) (studyOverviewRow, bool) {
	for _, row := range rows {
		if row.Language == query.Get("priority_language") && row.Available {
			return row, true
		}
	}
	return studyOverviewRow{}, false
}
