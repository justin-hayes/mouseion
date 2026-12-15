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
// beyond its status plan (ADR 0131, ADR 0145): each language's Discarded items.
// Helpers take only the seam they call, and the Study store embeds the
// aggregate, so wiring still passes one value (ADR 0088).
type studyOverviewStore interface {
	ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error)
}

// studyOverviewHeroView is the compact-width focus card at the top of the Study
// overview (StudyMobile): the first language in Study priority order with work
// left, and the line into that language's Today. The page renders it at every
// width and study.css shows it only at compact widths.
type studyOverviewHeroView struct {
	Language, Label string
	// Due is the incomplete entries of today's plan; zero means they are done.
	Due int
	// NewWordsLeft is the active incomplete new words left in today's plan.
	NewWordsLeft int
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
	// NewWordsLeft is how many active incomplete new-word entries today's plan
	// holds, in any Study status (ADR 0193 §5, §9).
	NewWordsLeft int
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
	plans, err := h.ensureOverviewPlans(r, shell, owner, options, now)
	if err != nil {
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
			row.NewWordsLeft = plans[option.Language].RemainingNewWords()
			h.studyChecklistLinkForOverview(r.Context(), owner, option.Language, &row)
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
func (h *Handler) ensureOverviewPlans(r *http.Request, shell *shellView, owner string, options []activeStudyLanguageOption, now time.Time) (map[string]domain.StudyDayPlan, error) {
	plans := make(map[string]domain.StudyDayPlan, len(options))
	for _, option := range options {
		if !shell.studyAvailable(option.Language) {
			continue
		}
		plan, err := h.ensureStudyDayPlan(r.Context(), owner, option.Language, now)
		if err != nil {
			return nil, err
		}
		plans[option.Language] = plan
	}
	return plans, nil
}

// studyOverviewHero picks the focus card's language and figures: the first
// language with work left in Study priority order. That leaves out Paused
// languages and languages Study does not serve. Nil means no language has work
// left.
func studyOverviewHero(rows []studyOverviewRow, plan studyPlan) *studyOverviewHeroView {
	// The rows already hold every language's new words left, so the summary
	// reads no more.
	summary, ok, err := plan.nextSummary(func(language string) (int, error) {
		for _, row := range rows {
			if row.Language == language {
				return row.NewWordsLeft, nil
			}
		}
		return 0, errStudyRowMissing
	})
	if err != nil || !ok {
		return nil
	}
	return &studyOverviewHeroView{
		Language: summary.Language, Label: summary.Label,
		Due: summary.Due, NewWordsLeft: summary.NewWordsLeft,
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

// studyOverviewHeroCount is the hero figure's number: its incomplete cards, or
// the new words left in today's plan when no cards remain.
func studyOverviewHeroCount(hero *studyOverviewHeroView) string {
	if hero.Due > 0 {
		return strconv.Itoa(hero.Due)
	}
	return strconv.Itoa(hero.NewWordsLeft)
}

// studyOverviewHeroFigure names the hero's count.
func studyOverviewHeroFigure(hero *studyOverviewHeroView) string {
	if hero.Due > 0 {
		if hero.Due == 1 {
			return "card left"
		}
		return "cards left"
	}
	switch hero.NewWordsLeft {
	case 0:
		return ""
	case 1:
		return "new word left in today's plan"
	default:
		return "new words left in today's plan"
	}
}

// studyOverviewHeroAction is the hero's action: Continue into Today.
func studyOverviewHeroAction(_ *studyOverviewHeroView) string {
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
func (h *Handler) studyOverviewDiscarded(ctx context.Context, store studyOverviewStore, owner string, row *studyOverviewRow) {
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

// studyOverviewNewWordsLeftText is the row's count of new words left in today's
// plan, in any Study status.
func studyOverviewNewWordsLeftText(count int) string {
	switch count {
	case 0:
		return "none"
	case 1:
		return "1 word"
	default:
		return strconv.Itoa(count) + " words"
	}
}

// studyOverviewDue is a served language's total incomplete plan entries: its
// count, Done, or that the count is unavailable.
func studyOverviewDue(row studyOverviewRow) string {
	if row.DueUnavailable {
		return "Cards unavailable"
	}
	switch due := row.Due; due {
	case 0:
		return "Done"
	case 1:
		return "1 card left"
	default:
		return strconv.Itoa(due) + " cards left"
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
	return "Today plans new words up to New words a day, blended into the reviews."
}

// studyOverviewAllDone is whether nothing is left to study in any language
// Study serves: no incomplete plan entry (a Paused language's entries still
// count), none unreadable, and no new word left in today's plan. A page with no
// served language is not done, it has nothing to study.
func studyOverviewAllDone(rows []studyOverviewRow) bool {
	served := false
	for _, row := range rows {
		if !row.Available {
			continue
		}
		served = true
		if row.Due > 0 || row.DueUnavailable || row.NewWordsLeft > 0 {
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
