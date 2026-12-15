package webapp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyOverviewStore is the aggregate the Study overview handler group reads
// beyond its status plan (ADR 0131, ADR 0145): each language's Discarded items,
// the day's batch ledger and the learner's progress, and the ready items a
// future batch could still offer. Helpers take only the seam they call, and the
// Study store embeds the aggregate, so wiring still passes one value (ADR
// 0088).
type studyOverviewStore interface {
	studyOverviewDiscardsStore
	studyOverviewBatchesStore
	studyOverviewWaitingStore
}

// studyOverviewDiscardsStore is the overview's Discarded count read.
type studyOverviewDiscardsStore interface {
	ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error)
}

// studyOverviewBatchesStore is the overview's New-word figure reads: the day's
// batch ledger and the learner's progress.
type studyOverviewBatchesStore interface {
	StudyBatchLedger(ctx context.Context, owner, language, studyDay string) (domain.StudyBatchLedger, error)
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
}

// studyOverviewWaitingStore is the overview's waiting count: by kind, the
// language's ready new items a future batch could still offer, in one aggregate
// read.
type studyOverviewWaitingStore interface {
	CountOfferableStudyMaterial(ctx context.Context, owner, language string, idioms bool) (domain.StudyWaitingCounts, error)
}

// studyOverviewHeroView is the compact-width focus card at the top of the Study
// overview (StudyMobile): the first language in Study priority order with work
// left, and the line into that language's Today. The page renders it at every
// width and study.css shows it only at compact widths.
type studyOverviewHeroView struct {
	Language, Label string
	// Due is the incomplete entries of today's plan; zero means they are done.
	Due int
	// BatchesLeft is the New-word batches still on offer. Only an Acquiring
	// language's are shown; another status never has work left on new words.
	BatchesLeft int
	// Reading is the title of the language's Current reading, empty when the
	// learner's one Current reading is in another language or there is none.
	Reading string
}

// studyOverviewRow is one language on the Study overview.
type studyOverviewRow struct {
	Language string
	Label    string
	// Available is whether Study serves the language. An unserved language has
	// no count and does not link to Today.
	Available bool
	// Due is the incomplete entries of today's plan; zero is Done.
	Due int
	// DueUnavailable is true when the due count could not be read: the row
	// keeps its link and says so instead of a count.
	DueUnavailable bool
	// BatchesLeft is the New-word batches the cap and the backlog brake still
	// allow in the language today, less those taken or declined; zero is "None
	// today".
	BatchesLeft int
	// Waiting is the prepared new items beyond today's batches, an Acquiring
	// language's only; it is zero when none wait, for any other status, and when
	// the count could not be read (the card then drops the line).
	Waiting domain.StudyWaitingCounts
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
	// Checklist is the one Checklist entry shown on the card (ADR 0191 §1-§2,
	// §7): each offered source's figures, or nil when no source is offered or
	// every figure read failed. The card links to the Checklist when non-nil.
	Checklist *studyChecklistEntry
}

// studyOverview serves /study: every study language with its incomplete plan
// entries, in the learner's Study priority order, languages Study does not
// serve last. It makes missing plans and is otherwise a pure read: it prepares
// nothing, reconciles nothing, records no batch offer and leaves the Last study
// language alone (ADR 0131, ADR 0193 §2).
func (h *Handler) studyOverview(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	shell := shellViewFromContext(r.Context())
	options := shell.Options
	now := h.now()
	if err := h.ensureOverviewPlans(r, shell, owner, options, now); err != nil {
		fail(w, err)
		return
	}
	plan, err := h.studyPlanFor(r, h.services.Store.Study, owner, now)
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
			h.studyChecklistLinkForOverview(r.Context(), owner, option.Language, &row)
			var batchesErr error
			if row.BatchesLeft, batchesErr = h.studyOverviewBatchesLeft(r, h.services.Store.Study, owner, option.Language, row.Status, now); batchesErr != nil {
				fail(w, batchesErr)
				return
			}
			if row.Status == domain.StudyStatusAcquiring {
				row.Waiting = h.studyOverviewWaiting(r.Context(), h.services.Store.Study, owner, option.Language, row.BatchesLeft)
			}
		}
		// Every language card links to its Discarded items, including one Study
		// does not serve: a discard can outlive the language's Study availability,
		// and Restore lives on the Corpus page.
		h.studyOverviewDiscarded(r.Context(), h.services.Store.Study, owner, &row)
		rows = append(rows, row)
	}
	studyOverviewPlaces(rows)
	query := r.URL.Query()
	hero := studyOverviewHero(rows, plan)
	if hero != nil {
		h.studyOverviewHeroReading(r.Context(), owner, hero)
	}
	render(w, r, StudyOverviewPage(user(r), h.csrf(w, r), hero, rows, studyStatusNotice(query, rows), studyPriorityNotice(query, rows), studyPriorityPausedOpen(query, rows)))
}

// ensureOverviewPlans makes today's plan for every served language the
// overview lists, including a collapsed Paused row; it changes neither the
// Last study language nor preparation (ADR 0193 §2).
func (h *Handler) ensureOverviewPlans(r *http.Request, shell *shellView, owner string, options []activeStudyLanguageOption, now time.Time) error {
	for _, option := range options {
		if !shell.studyAvailable(option.Language) {
			continue
		}
		if _, err := h.ensureStudyDayPlan(r.Context(), owner, option.Language, now); err != nil {
			return err
		}
	}
	return nil
}

// studyOverviewHero picks the focus card's language and figures: the first
// language with work left in Study priority order. That leaves out Paused
// languages and languages Study does not serve, since only an Acquiring or
// Maintaining language's work is in the plan. Nil means no language has work
// left.
func studyOverviewHero(rows []studyOverviewRow, plan studyPlan) *studyOverviewHeroView {
	// The rows already hold every language's batches left, so the summary reads
	// no more.
	summary, ok, err := plan.nextSummary(func(language string) (int, error) {
		for _, row := range rows {
			if row.Language == language {
				return row.BatchesLeft, nil
			}
		}
		return 0, errStudyRowMissing
	})
	if err != nil || !ok {
		return nil
	}
	return &studyOverviewHeroView{
		Language: summary.Language, Label: summary.Label,
		Due: summary.Due, BatchesLeft: summary.BatchesLeft,
	}
}

// errStudyRowMissing is the hero's language having no row: the hero is left
// out, as it always was.
var errStudyRowMissing = errors.New("study overview row missing")

// studyOverviewHeroReading fills in the hero language's Current reading title.
// The learner has one Current reading across every language, so a reading in
// another language is not this language's and leaves the line out. A failed
// read is a degraded capability: the line is left out and the page keeps
// serving.
func (h *Handler) studyOverviewHeroReading(ctx context.Context, owner string, hero *studyOverviewHeroView) {
	current, err := h.services.Store.Reading.GetCurrentReadingAcrossLanguages(ctx, owner)
	if err != nil {
		log.Printf("mouseion: read the Current reading for the Study overview: %v", err)
		return
	}
	if !current.IsActive() || current.Language != hero.Language {
		return
	}
	book, err := h.services.Store.Reading.GetBookDetail(ctx, owner, current.BookID)
	if err != nil {
		log.Printf("mouseion: read the Current reading's Book for the Study overview: %v", err)
		return
	}
	hero.Reading = book.Book.Title
}

// studyOverviewHeroCount is the hero figure's number: its reviews due, or the
// New-word batches left.
func studyOverviewHeroCount(hero *studyOverviewHeroView) string {
	if hero.Due > 0 {
		return strconv.Itoa(hero.Due)
	}
	return strconv.Itoa(hero.BatchesLeft)
}

// studyOverviewHeroFigure names the hero's count. It is empty when the
// language's only work is a batch taken earlier and not yet introduced: no
// reviews are due and no batch is left to offer, so the card continues that
// batch instead of naming a figure.
func studyOverviewHeroFigure(hero *studyOverviewHeroView) string {
	if hero.Due > 0 {
		if hero.Due == 1 {
			return "review due"
		}
		return "reviews due"
	}
	switch hero.BatchesLeft {
	case 0:
		return ""
	case 1:
		return "new-word batch left"
	default:
		return "new-word batches left"
	}
}

// studyOverviewHeroAction is the hero's action: the due count, or "Learn new
// words" with no number because a batch is built only on Today. A batch taken
// earlier and not yet introduced has no figure, so the action continues it.
func studyOverviewHeroAction(hero *studyOverviewHeroView) string {
	if hero.Due > 0 {
		// A due count is a number of reviews, never "words": a due review can
		// be an Idiom (CONTEXT.md, Study item).
		return "Review " + strconv.Itoa(hero.Due)
	}
	if hero.BatchesLeft > 0 {
		return "Learn new words"
	}
	return "Continue"
}

// studyChecklistLinkForOverview fills the row's one Checklist entry with each
// offered source's figures, using the same loader as the Study page. The
// overview stays a pure read; a failed figure read is omitted rather than
// failing the page.
func (h *Handler) studyChecklistLinkForOverview(ctx context.Context, owner, language string, row *studyOverviewRow) {
	row.Checklist = h.studyChecklistLink(ctx, owner, language, row.Status)
}

// studyOverviewChecklistLabel names the Checklist link, language and figures
// included, as its accessible name.
func studyOverviewChecklistLabel(row studyOverviewRow) string {
	if row.Checklist == nil {
		return "Checklist for " + row.Label
	}
	if figures := studyChecklistEntryPlainText(*row.Checklist); figures != "" {
		return "Checklist for " + row.Label + ": " + figures
	}
	return "Checklist for " + row.Label
}

// studyOverviewDiscarded fills in how many items the learner discarded in the
// row's language. A failed read is a degraded capability, not a failed page: the
// row keeps its link and says the count is unavailable.
func (h *Handler) studyOverviewDiscarded(ctx context.Context, store studyOverviewDiscardsStore, owner string, row *studyOverviewRow) {
	discards, err := store.ListStudyDiscards(ctx, owner, row.Language)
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
		case domain.StudyPriorityUnserved:
			unserved = append(unserved, row)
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
// never recording an offer, and applies the rules Today's offer reads: the
// batch ledger, and the day's new-word allowance.
func (h *Handler) studyOverviewBatchesLeft(r *http.Request, store studyOverviewBatchesStore, owner, language string, status domain.StudyStatus, now time.Time) (int, error) {
	ledger, err := store.StudyBatchLedger(r.Context(), owner, language, domain.StudyDay(now))
	if err != nil {
		return 0, err
	}
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		return 0, err
	}
	forecast := domain.StudyForecast(progress, now)
	byLedger := domain.StudyBatchesLeft(ledger, status, forecast)
	byCount := domain.StudyNewWordBatchesLeft(domain.StudyNewWordCount(progress, now), domain.StudyNewWordAllowance(status, forecast))
	return min(byLedger, byCount), nil
}

// studyOverviewWaiting counts the ready new items a future batch could still
// offer beyond today's batches, with one aggregate read and no candidate stream
// or Read text. It leaves out the Study frequency floor (ADR 0160), which needs
// the Corpus surface forms of every candidate: the figure can run above what
// Today would offer. A failed read is a degraded capability, not a failed page:
// the line is left out and the error logged.
func (h *Handler) studyOverviewWaiting(ctx context.Context, store studyOverviewWaitingStore, owner, language string, batchesLeft int) domain.StudyWaitingCounts {
	idioms := h.services.Study != nil && h.services.Study.IdiomsActive(language)
	offerable, err := store.CountOfferableStudyMaterial(ctx, owner, language, idioms)
	if err != nil {
		log.Printf("mouseion: count the new words waiting for the Study overview: %v", err)
		return domain.StudyWaitingCounts{}
	}
	return domain.StudyWaitingBeyondToday(offerable, batchesLeft)
}

// studyOverviewWaitingText is the card's "N more new words are ready" line,
// naming Idioms when some wait. It is empty when nothing waits or the language
// is not Acquiring.
func studyOverviewWaitingText(row studyOverviewRow) string {
	if row.Status != domain.StudyStatusAcquiring || row.Waiting.Total() == 0 {
		return ""
	}
	return studyKindsText(row.Waiting.Words, row.Waiting.Idioms, "more new ", "more ", "is ready", "are ready")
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
		return "Today offers its reviews and finishes; no new words."
	case domain.StudyStatusPaused:
		return "No new words, and left out of the counts across languages. Its reviews still fall due."
	case domain.StudyStatusAcquiring:
	}
	return "Today offers New-word batches after the reviews."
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
