package webapp

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/study"
)

// studyOverviewRow is one language on the Study overview.
type studyOverviewRow struct {
	Language string
	Label    string
	// Available is whether Study serves the language. An unserved language has
	// no count and does not link to Today.
	Available bool
	// Due is the reviews still due today; zero is Done.
	Due int
}

// studyOverview serves /study: every study language with the reviews still due
// today, in language-name order, languages Study does not serve last. It is a
// pure read: it prepares nothing, reconciles nothing, records no batch offer
// and leaves the Last study language alone (ADR 0131).
func (h *Handler) studyOverview(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	options := shellViewFromContext(r.Context()).Options
	due, err := h.services.Store.Study.CountStudyReviewsDueByLanguage(r.Context(), owner, h.now())
	if err != nil {
		fail(w, err)
		return
	}
	rows := make([]studyOverviewRow, 0, len(options))
	for _, option := range options {
		available := study.Available(option.Language)
		row := studyOverviewRow{Language: option.Language, Label: studyOverviewLabel(option), Available: available}
		if available {
			row.Due = due[option.Language]
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b studyOverviewRow) int {
		if a.Available != b.Available {
			if a.Available {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), cmp.Compare(a.Language, b.Language))
	})
	render(w, r, StudyOverviewPage(user(r), h.csrf(w, r), rows))
}

// studyOverviewDue is a served language's status: its count, or Done.
func studyOverviewDue(due int) string {
	switch due {
	case 0:
		return "Done"
	case 1:
		return "1 review due"
	default:
		return strconv.Itoa(due) + " reviews due"
	}
}

// studyOverviewLabel is the language's name as the picker spells it, without
// the picker's "(no books)" and "(new)" notes: the overview lists every language
// the same way.
func studyOverviewLabel(option activeStudyLanguageOption) string {
	option.HasBooks, option.NewArrival = true, false
	return activeStudyLanguageLabel(option)
}
