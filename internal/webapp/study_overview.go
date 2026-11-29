package webapp

import (
	"log"
	"net/http"
	"strconv"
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
	// Position is the learner's Study priority position; zero is not placed.
	Position int
	// Place is the row's place among the served languages of its group (the
	// Paused ones or the rest) and GroupSize that group's size; CanMoveUp and
	// CanMoveDown are whether a move applies. All are zero for a language Study
	// does not serve.
	Place, GroupSize       int
	CanMoveUp, CanMoveDown bool
}

// studyOverview serves /study: every study language with the reviews still due
// today, in the learner's Study priority order, languages Study does not serve last. It is a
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
	statuses, err := shell.statuses(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	positions, err := h.services.Store.Study.StudyLanguagePriorities(r.Context(), owner)
	if err != nil {
		fail(w, err)
		return
	}
	byLanguage := make(map[string]activeStudyLanguageOption, len(options))
	for _, option := range options {
		byLanguage[option.Language] = option
	}
	ordered := domain.OrderStudyPriority(studyPriorityLanguages(options, statuses, positions))
	rows := make([]studyOverviewRow, 0, len(ordered))
	for _, entry := range ordered {
		option := byLanguage[entry.Language]
		row := studyOverviewRow{Language: option.Language, Label: entry.Name, Available: entry.Served, Position: entry.Position}
		if row.Available {
			row.Due, row.DueUnavailable = due[option.Language], dueErr != nil
			row.Status = entry.Status
			var batchesErr error
			if row.BatchesLeft, batchesErr = h.studyOverviewBatchesLeft(r, owner, option.Language, row.Status, now); batchesErr != nil {
				fail(w, batchesErr)
				return
			}
		}
		rows = append(rows, row)
	}
	studyOverviewPlaces(rows)
	query := r.URL.Query()
	render(w, r, StudyOverviewPage(user(r), h.csrf(w, r), rows, studyStatusNotice(query, rows), studyPriorityNotice(query, rows), studyPriorityPausedOpen(query, rows)))
}

// studyPriorityLanguages is every listed language as the ordering rule sees it.
func studyPriorityLanguages(options []activeStudyLanguageOption, statuses map[string]domain.StudyStatus, positions map[string]int) []domain.StudyPriorityLanguage {
	languages := make([]domain.StudyPriorityLanguage, 0, len(options))
	for _, option := range options {
		languages = append(languages, domain.StudyPriorityLanguage{
			Language: option.Language,
			Name:     studyOverviewLabel(option),
			Served:   study.Available(option.Language),
			Status:   domain.StudyStatusOf(statuses, option.Language),
			Position: positions[option.Language],
		})
	}
	return languages
}

// studyOverviewPlaces records each served row's place in its group and whether
// it can move, for rows already in the overview's order.
func studyOverviewPlaces(rows []studyOverviewRow) {
	sizes := map[domain.StudyPriorityGroup]int{}
	for i := range rows {
		if rows[i].Available {
			sizes[studyOverviewGroup(rows[i])]++
		}
	}
	seen := map[domain.StudyPriorityGroup]int{}
	for i := range rows {
		if !rows[i].Available {
			continue
		}
		group := studyOverviewGroup(rows[i])
		seen[group]++
		rows[i].Place, rows[i].GroupSize = seen[group], sizes[group]
		rows[i].CanMoveUp, rows[i].CanMoveDown = rows[i].Place > 1, rows[i].Place < rows[i].GroupSize
	}
}

// studyOverviewGroup is the group of the overview a row is shown in.
func studyOverviewGroup(row studyOverviewRow) domain.StudyPriorityGroup {
	switch {
	case !row.Available:
		return domain.StudyPriorityUnserved
	case row.Status == domain.StudyStatusPaused:
		return domain.StudyPriorityPaused
	default:
		return domain.StudyPriorityActive
	}
}

// studyOverviewGroups splits ordered rows into the groups the page shows.
func studyOverviewGroups(rows []studyOverviewRow) (active, paused, unserved []studyOverviewRow) {
	for _, row := range rows {
		switch studyOverviewGroup(row) {
		case domain.StudyPriorityActive:
			active = append(active, row)
		case domain.StudyPriorityPaused:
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
