package webapp

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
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
// overview (StudyMobile): the first served language with cards left in the
// overview's automatic order, and the line into that language's Today. The page
// renders it at every width and study.css shows it only at compact widths.
type studyOverviewHeroView struct {
	Language, Label string
	// Due is the incomplete entries of today's plan; zero means they are done.
	Due int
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
	// Due is the incomplete entries of today's plan.
	Due int
	// DueUnavailable is true when the due count could not be read: the row
	// keeps its link and says so instead of a count.
	DueUnavailable bool
	// Held is whether today's plan has held an entry: at least one plan item
	// row, removed rows included (ADR 0193 A4). Zero incomplete entries are
	// Done only when Held, and Nothing yet when the plan has never held one.
	Held bool
	// HeldUnavailable is true when the held-entry state could not be read: a
	// zero count says it is unavailable rather than claiming Done or Nothing
	// yet.
	HeldUnavailable bool
	// Status is the language's Study status (ADR 0145); Acquiring when none was
	// chosen. A language Study does not serve has none and no control.
	Status domain.StudyStatus
	// Group is the part of the order the row is shown in.
	Group domain.StudyOverviewGroup
	// Discarded is how many items the learner discarded in the language.
	// DiscardsUnavailable is true when that count could not be read: the link
	// stays and says so instead of claiming none.
	Discarded           int
	DiscardsUnavailable bool
	// KnownMarked is how many words the learner marked known in the language.
	// KnownMarksUnavailable is true when that count could not be read: the
	// link stays and says so instead of claiming none.
	KnownMarked           int
	KnownMarksUnavailable bool
}

// studyOverview serves /study: every study language with its incomplete plan
// entries, in the automatic order, languages Study does not serve last. It
// makes missing plans and is otherwise a pure read: it prepares nothing,
// reconciles nothing, records no batch offer and leaves the Last study
// language alone (ADR 0131, ADR 0193 §2, ADR 0195 §4-§5).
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
	held, heldErr := h.studyOverviewHeldLanguages(r.Context(), owner, now)
	if heldErr != nil {
		// A degraded capability, not a failed page: the rows and links stay,
		// and a zero count says it cannot tell Done from Nothing yet.
		log.Printf("mouseion: read study day plan held languages: %v", heldErr)
	}
	byLanguage := make(map[string]activeStudyLanguageOption, len(options))
	for _, option := range options {
		byLanguage[option.Language] = option
	}
	ordered := plan.Ordered
	rows := make([]studyOverviewRow, 0, len(ordered))
	for _, entry := range ordered {
		option := byLanguage[entry.Language]
		row := studyOverviewRow{Language: option.Language, Label: entry.Name, Available: entry.Served, Group: entry.Group()}
		if row.Available {
			row.Due, row.DueUnavailable = plan.Due[option.Language], plan.DueErr != nil
			row.Held, row.HeldUnavailable = held[option.Language], heldErr != nil
			row.Status = entry.Status
		}
		// Every row links to its Marked known words (ADR 0206 §9), and an
		// unserved language keeps its Discarded words link too: a discard can
		// outlive the language's Study availability, and Restore lives on the
		// Corpus page.
		h.studyOverviewDiscarded(r.Context(), h.services.Store.Study, owner, &row)
		rows = append(rows, row)
	}
	hero := studyOverviewHero(plan)
	if hero != nil {
		h.studyOverviewHeroReading(r.Context(), owner, hero)
	}
	completion := studyCompletionMessage(r.URL.Query(), rows)
	render(w, r, StudyOverviewPage(user(r), h.csrf(w, r), hero, rows, completion))
}

// studyCompletionActivity is the activity whose completion the overview
// names. Only these activities carry a completion message (ADR 0195 §1).
type studyCompletionActivity string

const (
	studyCompletionToday   studyCompletionActivity = "today"
	studyCompletionReports studyCompletionActivity = "reports"
)

// studyCompletionURL builds the Study overview address for an activity's
// completion message. The overview resolves the language against its own
// served rows and never reflects this query's text (ADR 0195 §1).
func studyCompletionURL(activity studyCompletionActivity, language string) string {
	query := url.Values{}
	query.Set("finished", string(activity))
	query.Set("language", canonicalization.NormalizeLanguage(language))
	return "/study?" + query.Encode()
}

// studyCompletionMessage renders the completion message an activity's redirect
// asks for, resolved only against a served row of the overview's own
// languages, so raw query text is never reflected. An unknown activity, a
// missing or unknown language, or a language Study does not serve gives no
// message.
func studyCompletionMessage(query url.Values, rows []studyOverviewRow) string {
	activity := studyCompletionActivity(strings.TrimSpace(query.Get("finished")))
	language := canonicalization.NormalizeLanguage(query.Get("language"))
	if language == "" {
		return ""
	}
	for _, row := range rows {
		if !row.Available || row.Language != language {
			continue
		}
		switch activity {
		case studyCompletionToday:
			return row.Label + ": today's study is complete."
		case studyCompletionReports:
			return row.Label + ": no reported words left."
		}
	}
	return ""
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

// studyOverviewHeldLanguages reads which languages' today plans have held an
// entry (ADR 0193 A4). Without a Study store no plan has held one.
func (h *Handler) studyOverviewHeldLanguages(ctx context.Context, owner string, now time.Time) (map[string]bool, error) {
	if h.services.Store.Study == nil {
		return map[string]bool{}, nil
	}
	return h.services.Store.Study.StudyDayPlanHeldLanguages(ctx, owner, now)
}

// studyOverviewHero picks the focus card's language and figures: the first
// served language with cards left in the overview's order, including a Paused
// language when no non-Paused one has cards left. Languages Study does not
// serve are left out. Nil means no language has cards left.
func studyOverviewHero(plan studyPlan) *studyOverviewHeroView {
	summary, ok := plan.nextSummary()
	if !ok {
		return nil
	}
	return &studyOverviewHeroView{
		Language: summary.Language, Label: summary.Label,
		Due: summary.Due,
	}
}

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

// studyOverviewHeroCount is the hero figure's number: its incomplete cards.
func studyOverviewHeroCount(hero *studyOverviewHeroView) string {
	return strconv.Itoa(hero.Due)
}

// studyOverviewHeroFigure names the hero's count; zero means Cards done.
func studyOverviewHeroFigure(hero *studyOverviewHeroView) string {
	if hero.Due == 0 {
		return ""
	}
	if hero.Due == 1 {
		return "card left"
	}
	return "cards left"
}

// studyOverviewHeroAction is the hero's action: Continue into Today.
func studyOverviewHeroAction(_ *studyOverviewHeroView) string {
	return "Continue"
}

// studyOverviewDiscarded fills in how many items the learner discarded and how
// many words they marked known in the language, from one ListStudyDiscards
// read: both dispositions share the study_discard table (ADR 0206 §9, §11). A
// failed read is a degraded capability, not a failed page: both links stay and
// say their count is unavailable.
func (h *Handler) studyOverviewDiscarded(ctx context.Context, store studyOverviewStore, owner string, row *studyOverviewRow) {
	discards, err := store.ListStudyDiscards(ctx, owner, row.Language)
	if err != nil {
		log.Printf("mouseion: count Discarded and Marked known items for the Study overview: %v", err)
		row.DiscardsUnavailable = true
		row.KnownMarksUnavailable = true
		return
	}
	row.Discarded = len(domain.StudyDiscardsOnly(discards))
	row.KnownMarked = len(domain.StudyKnownMarksOnly(discards))
}

// studyOverviewGroups splits ordered rows into the groups the page shows.
func studyOverviewGroups(rows []studyOverviewRow) (active, paused, unserved []studyOverviewRow) {
	for _, row := range rows {
		switch row.Group {
		case domain.StudyOverviewActive:
			active = append(active, row)
		case domain.StudyOverviewPaused:
			paused = append(paused, row)
		case domain.StudyOverviewUnserved:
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

// studyOverviewRowDone reports whether a served language's plan has held an
// entry and has no incomplete entries left.
func studyOverviewRowDone(row studyOverviewRow) bool {
	return row.Held && !row.HeldUnavailable && !row.DueUnavailable && row.Due == 0
}

// studyOverviewDue is a served language's total incomplete plan entries: its
// count, Done when the plan has held an entry, Nothing yet when it never has,
// or that the state is unavailable.
func studyOverviewDue(row studyOverviewRow) string {
	if row.DueUnavailable || row.Due == 0 && row.HeldUnavailable {
		return "Cards unavailable"
	}
	switch due := row.Due; due {
	case 0:
		if !row.Held {
			return "Nothing yet"
		}
		return "Done"
	case 1:
		return "1 card left"
	default:
		return strconv.Itoa(due) + " cards left"
	}
}

// studyDiscardedLinkFigure is the Discarded words link's figure: "none" when
// nothing is discarded, how many Study items otherwise, or that the count could
// not be read. It says "items" because a discard may be an Idiom, not only a
// word (CONTEXT.md, Study item).
func studyDiscardedLinkFigure(discarded int, unavailable bool) string {
	if unavailable {
		return "unavailable"
	}
	switch discarded {
	case 0:
		return "none"
	case 1:
		return "1 item"
	default:
		return strconv.Itoa(discarded) + " items"
	}
}

// studyDiscardedLinkLabel names the Discarded words link, figure included, as
// its accessible name.
func studyDiscardedLinkLabel(label string, discarded int, unavailable bool) string {
	return "Discarded words in " + label + ", " + studyDiscardedLinkFigure(discarded, unavailable)
}

// studyKnownMarksLinkFigure is the Marked known words link's figure: "none"
// when no word is marked, the plain count otherwise, or that the count could
// not be read. Marked known is words only (ADR 0206 §2).
func studyKnownMarksLinkFigure(markedKnown int, unavailable bool) string {
	if unavailable {
		return "unavailable"
	}
	if markedKnown == 0 {
		return "none"
	}
	return strconv.Itoa(markedKnown)
}

// studyKnownMarksLinkLabel names the Marked known words link, figure included,
// as its accessible name.
func studyKnownMarksLinkLabel(label string, markedKnown int, unavailable bool) string {
	return "Marked known words in " + label + ", " + studyKnownMarksLinkFigure(markedKnown, unavailable)
}

// studyOverviewLabel is the language's name as the picker spells it, without
// the picker's "(no books)" and "(new)" notes: the overview lists every language
// the same way.
func studyOverviewLabel(option activeStudyLanguageOption) string {
	option.HasBooks, option.NewArrival = true, false
	return activeStudyLanguageLabel(option)
}

// studyOverviewRowID is the anchor of a language's row on the Study overview.
func studyOverviewRowID(language string) string {
	return "study-language-" + language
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
// language's Study details page, so the switch can point at the one that applies.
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

// studyOverviewAllDone is whether every language Study serves has finished its
// plan today: every served language's plan has held an entry and has no
// incomplete entry left (a Paused language's entries still count), and none is
// unreadable. A page with no served language, or with a served language whose
// plan has never held an entry, is not done.
func studyOverviewAllDone(rows []studyOverviewRow) bool {
	served := false
	for _, row := range rows {
		if !row.Available {
			continue
		}
		served = true
		if !studyOverviewRowDone(row) {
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
