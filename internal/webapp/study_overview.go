package webapp

import (
	"cmp"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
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
	// DueUnavailable is true when the due count could not be read: the row
	// keeps its link and says so instead of a count.
	DueUnavailable bool
	// BatchesLeft is the New-word batches the cap and the backlog brake still
	// allow in the language today, less those taken or declined; zero is "None
	// today".
	BatchesLeft int
	// Status is the language's Study status (ADR 0145); Acquiring when none was
	// chosen. A language Study does not serve has none and no control.
	Status domain.StudyStatus
}

// studyOverview serves /study: every study language with the reviews still due
// today, in language-name order, languages Study does not serve last. It is a
// pure read: it prepares nothing, reconciles nothing, records no batch offer
// and leaves the Last study language alone (ADR 0131).
func (h *Handler) studyOverview(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	shell := shellViewFromContext(r.Context())
	options := shell.Options
	now := h.now()
	due, dueErr := shell.dueCounts(r.Context())
	if dueErr != nil {
		// A degraded capability, not a failed page: the rows and links stay.
		log.Printf("mouseion: count study reviews due: %v", dueErr)
	}
	statuses, err := h.services.Store.Study.StudyLanguageStatuses(r.Context(), owner)
	if err != nil {
		fail(w, err)
		return
	}
	rows := make([]studyOverviewRow, 0, len(options))
	for _, option := range options {
		available := study.Available(option.Language)
		row := studyOverviewRow{Language: option.Language, Label: studyOverviewLabel(option), Available: available}
		if available {
			row.Due, row.DueUnavailable = due[option.Language], dueErr != nil
			row.Status = domain.StudyStatusOf(statuses, option.Language)
			var batchesErr error
			if row.BatchesLeft, batchesErr = h.studyOverviewBatchesLeft(r, owner, option.Language, row.Status, now); batchesErr != nil {
				fail(w, batchesErr)
				return
			}
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b studyOverviewRow) int {
		if rank := studyOverviewRank(a); rank != studyOverviewRank(b) {
			return cmp.Compare(rank, studyOverviewRank(b))
		}
		return cmp.Or(cmp.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), cmp.Compare(a.Language, b.Language))
	})
	render(w, r, StudyOverviewPage(user(r), h.csrf(w, r), rows, studyStatusNotice(r.URL.Query(), rows)))
}

// studyOverviewRank orders the overview's groups: served languages that are not
// Paused, then Paused ones, then languages Study does not serve.
func studyOverviewRank(row studyOverviewRow) int {
	switch {
	case !row.Available:
		return 2
	case row.Status == domain.StudyStatusPaused:
		return 1
	default:
		return 0
	}
}

// studyOverviewGroups splits sorted rows into the groups the page shows.
func studyOverviewGroups(rows []studyOverviewRow) (active, paused, unserved []studyOverviewRow) {
	for _, row := range rows {
		switch studyOverviewRank(row) {
		case 0:
			active = append(active, row)
		case 1:
			paused = append(paused, row)
		default:
			unserved = append(unserved, row)
		}
	}
	return active, paused, unserved
}

// studyOverviewPaused is the Paused group's summary.
func studyOverviewPaused(count int) string {
	return strconv.Itoa(count) + " paused"
}

// studyOverviewBatchesLeft reads the day's ledger and the language's progress,
// never recording an offer, and applies the rule Today's offer reads.
func (h *Handler) studyOverviewBatchesLeft(r *http.Request, owner, language string, status domain.StudyStatus, now time.Time) (int, error) {
	ledger, err := h.services.Store.Study.StudyBatchLedger(r.Context(), owner, language, domain.StudyDay(now))
	if err != nil {
		return 0, err
	}
	progress, err := h.services.Store.Study.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		return 0, err
	}
	return domain.StudyBatchesLeft(ledger, status, domain.StudyForecast(progress, now)), nil
}

// studyOverviewBatches is the batches still on offer today: under Maintaining
// or Paused it says no new words are offered, whatever the cap.
func studyOverviewBatches(left int, status domain.StudyStatus) string {
	if status != domain.StudyStatusAcquiring {
		return "No new words (" + status.Label() + ")"
	}
	switch left {
	case 0:
		return "None today"
	case 1:
		return "1 batch left"
	default:
		return strconv.Itoa(left) + " batches left"
	}
}

// studyOverviewDue is a served language's status: its count, Done, or that the
// count is unavailable.
func studyOverviewDue(row studyOverviewRow) string {
	if row.DueUnavailable {
		return "Reviews due unavailable"
	}
	switch due := row.Due; due {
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
