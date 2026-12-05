package webapp

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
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
	// Group is the part of the order the row is shown in.
	Group domain.StudyPriorityGroup
	// Position is the learner's Study priority position; zero is not placed.
	Position int
	// Place is the row's place among the served languages of its group (the
	// Paused ones or the rest) and GroupSize that group's size; CanMoveUp and
	// CanMoveDown are whether a move applies. All are zero for a language Study
	// does not serve.
	Place, GroupSize       int
	CanMoveUp, CanMoveDown bool
	// Discarded is how many items the learner discarded in the language.
	// DiscardsUnavailable is true when that count could not be read: the link
	// stays and says so instead of claiming none.
	Discarded           int
	DiscardsUnavailable bool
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
	plan, err := h.studyRunPlanFor(r, owner, now)
	if err != nil {
		fail(w, err)
		return
	}
	if plan.DueErr != nil {
		// A degraded capability, not a failed page: the rows and links stay.
		log.Printf("mouseion: count study reviews due: %v", plan.DueErr)
	}
	byLanguage := make(map[string]activeStudyLanguageOption, len(options))
	for _, option := range options {
		byLanguage[option.Language] = option
	}
	ordered := plan.Ordered
	rows := make([]studyOverviewRow, 0, len(ordered))
	for _, entry := range ordered {
		option := byLanguage[entry.Language]
		row := studyOverviewRow{Language: option.Language, Label: entry.Name, Available: entry.Served, Group: entry.Group(), Position: entry.Position}
		if row.Available {
			row.Due, row.DueUnavailable = plan.Due[option.Language], plan.DueErr != nil
			row.Status = entry.Status
			var batchesErr error
			if row.BatchesLeft, batchesErr = h.studyOverviewBatchesLeft(r, owner, option.Language, row.Status, now); batchesErr != nil {
				fail(w, batchesErr)
				return
			}
		}
		// Every language card links to its Discarded items, including one Study
		// does not serve: a discard can outlive the language's Study availability,
		// and Restore lives on the Corpus page.
		h.studyOverviewDiscarded(r.Context(), owner, &row)
		rows = append(rows, row)
	}
	studyOverviewPlaces(rows)
	query := r.URL.Query()
	_, startAll := plan.next("", nil)
	render(w, r, StudyOverviewPage(user(r), h.csrf(w, r), startAll, plan.DueErr != nil && len(rows) > 0, rows, studyStatusNotice(query, rows), studyPriorityNotice(query, rows), studyPriorityPausedOpen(query, rows)))
}

// studyOverviewDiscarded fills in how many items the learner discarded in the
// row's language. A failed read is a degraded capability, not a failed page: the
// row keeps its link and says the count is unavailable.
func (h *Handler) studyOverviewDiscarded(ctx context.Context, owner string, row *studyOverviewRow) {
	discards, err := h.services.Store.Study.ListStudyDiscards(ctx, owner, row.Language)
	if err != nil {
		log.Printf("mouseion: count Discarded items for the Study overview: %v", err)
		row.DiscardsUnavailable = true
		return
	}
	row.Discarded = len(discards)
}

// studyPriorityLanguages is every listed language as the ordering rule sees it.
func studyPriorityLanguages(options []activeStudyLanguageOption, statuses map[string]domain.StudyStatus, positions map[string]int, available func(language string) bool) []domain.StudyPriorityLanguage {
	languages := make([]domain.StudyPriorityLanguage, 0, len(options))
	for _, option := range options {
		languages = append(languages, domain.StudyPriorityLanguage{
			Language: option.Language,
			Name:     studyOverviewLabel(option),
			Served:   available(option.Language),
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
			sizes[rows[i].Group]++
		}
	}
	seen := map[domain.StudyPriorityGroup]int{}
	for i := range rows {
		if !rows[i].Available {
			continue
		}
		group := rows[i].Group
		seen[group]++
		rows[i].Place, rows[i].GroupSize = seen[group], sizes[group]
		rows[i].CanMoveUp, rows[i].CanMoveDown = rows[i].Place > 1, rows[i].Place < rows[i].GroupSize
	}
}

// studyOverviewGroups splits ordered rows into the groups the page shows.
func studyOverviewGroups(rows []studyOverviewRow) (active, paused, unserved []studyOverviewRow) {
	for _, row := range rows {
		switch row.Group {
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

// studyOverviewDiscarded is the Discarded words link's figure: "none" when
// nothing is discarded, how many Study items otherwise, or that the count could
// not be read. It says "items" because a discard may be an Idiom, not only a
// word (CONTEXT.md, Study item).
func studyOverviewDiscarded(row studyOverviewRow) string {
	if row.DiscardsUnavailable {
		return "unavailable"
	}
	switch row.Discarded {
	case 0:
		return "none"
	case 1:
		return "1 item"
	default:
		return strconv.Itoa(row.Discarded) + " items"
	}
}

// studyOverviewDiscardedLabel names the Discarded words link, figure included,
// as its accessible name.
func studyOverviewDiscardedLabel(row studyOverviewRow) string {
	return "Discarded words in " + row.Label + ", " + studyOverviewDiscarded(row)
}

// studyOverviewLabel is the language's name as the picker spells it, without
// the picker's "(no books)" and "(new)" notes: the overview lists every language
// the same way.
func studyOverviewLabel(option activeStudyLanguageOption) string {
	option.HasBooks, option.NewArrival = true, false
	return activeStudyLanguageLabel(option)
}

// studyOverviewBadge is the language code as the card's badge spells it, at
// most two letters: "De" for "de", "Gr" for "grc".
func studyOverviewBadge(language string) string {
	if language == "" {
		return ""
	}
	if len(language) > 2 {
		language = language[:2]
	}
	return strings.ToUpper(language[:1]) + language[1:]
}

// studyOverviewStatusID is the element that says what a status means on a
// language's card, so the switch can point at the one that applies.
func studyOverviewStatusID(language string, status domain.StudyStatus) string {
	return studyOverviewRowID(language) + "-" + string(status)
}

// studyOverviewMeaning is what a Study status does, in the glossary's terms
// (CONTEXT.md, Study status).
func studyOverviewMeaning(status domain.StudyStatus) string {
	switch status {
	case domain.StudyStatusMaintaining:
		return "Reviews and Fluency, no new words."
	case domain.StudyStatusPaused:
		return "No new words, and left out of the counts across languages. Its reviews still fall due."
	default:
		return "Today offers New-word batches after the reviews."
	}
}

// studyOverviewAllDone is whether nothing is left to study in any language
// Study serves: no review due (a Paused language's reviews still count), none
// unreadable, and no New-word batch on offer. A page with no served language
// is not done, it has nothing to study.
func studyOverviewAllDone(rows []studyOverviewRow) bool {
	served := false
	for _, row := range rows {
		if !row.Available {
			continue
		}
		served = true
		if row.Due > 0 || row.DueUnavailable || (row.Status == domain.StudyStatusAcquiring && row.BatchesLeft > 0) {
			return false
		}
	}
	return served
}

// studyOverviewDoneMessage names when the next reviews start: the Study day's
// own start hour.
func studyOverviewDoneMessage() string {
	return fmt.Sprintf("No reviews are due. Your next ones start with the next Study day, at %d:00.", domain.StudyDayStartHour)
}
