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
		h.refuseStudyPriority(w, r, http.StatusNotFound, "That language is not one of your study languages.")
		return
	}
	if !valid {
		h.refuseStudyPriority(w, r, http.StatusBadRequest, "The direction to move the language in was not recognised.")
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
	ordered := domain.OrderStudyPriority(studyPriorityLanguages(shell.Options, statuses, positions, shell.studyAvailable))
	result, err := domain.MoveStudyPriority(ordered, language, direction)
	outcome := studyPriorityMoved
	switch {
	case errors.Is(err, domain.ErrStudyMoveNotListed), errors.Is(err, domain.ErrStudyMoveUnserved):
		h.refuseStudyPriority(w, r, http.StatusNotFound, "Study priority applies only to the study languages Study serves.")
		return
	case errors.Is(err, domain.ErrStudyMoveAtEnd):
		outcome = studyPriorityFirst
		if direction == domain.StudyMoveDown {
			outcome = studyPriorityLast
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
	query := url.Values{"priority_language": {language}, "priority": {string(outcome)}}
	redirect(w, r, "/study?"+query.Encode()+"#"+url.PathEscape(studyOverviewRowID(language)))
}

// refuseStudyPriority answers a refused move with the error status and a page
// that says what happened and the way back to Study.
func (h *Handler) refuseStudyPriority(w http.ResponseWriter, r *http.Request, status int, message string) {
	renderStatus(w, r, status, StudyPriorityRefusedPage(user(r), h.csrf(w, r), message))
}

// studyPriorityOutcome is what a move did, carried to the overview in the
// redirect's query.
type studyPriorityOutcome string

const (
	studyPriorityMoved studyPriorityOutcome = "moved"
	studyPriorityFirst studyPriorityOutcome = "first"
	studyPriorityLast  studyPriorityOutcome = "last"
)

// parseStudyPriorityOutcome reads the redirect's outcome; ok is false for any
// other value.
func parseStudyPriorityOutcome(value string) (outcome studyPriorityOutcome, ok bool) {
	switch studyPriorityOutcome(value) {
	case studyPriorityMoved, studyPriorityFirst, studyPriorityLast:
		return studyPriorityOutcome(value), true
	default:
		return "", false
	}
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
	outcome, outcomeOK := parseStudyPriorityOutcome(query.Get("priority"))
	if !ok || !outcomeOK {
		return ""
	}
	switch outcome {
	case studyPriorityMoved:
		noun := "study languages"
		if row.Group == domain.StudyPriorityPaused {
			noun = "paused languages"
		}
		return row.Label + " is now number " + strconv.Itoa(row.Place) + " of " + strconv.Itoa(row.GroupSize) + " of your " + noun + "."
	case studyPriorityFirst:
		if !row.CanMoveUp {
			return row.Label + " is already first."
		}
	case studyPriorityLast:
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
	return ok && row.Group == domain.StudyPriorityPaused
}

func studyPriorityRow(query url.Values, rows []studyOverviewRow) (studyOverviewRow, bool) {
	for _, row := range rows {
		if row.Language == query.Get("priority_language") && row.Available {
			return row, true
		}
	}
	return studyOverviewRow{}, false
}
