package webapp

import (
	"cmp"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// The Study run is Start all (spec #2966): the learner's languages' Today pages
// in Study priority order. The run lives in the address, as the query parameter
// studyRunParam on /{language}/study, so it needs no stored state. Every Today
// form carries it as a hidden field and its redirect returns with it; a link
// that leaves Today does not.
const (
	studyRunParam = "run"
	studyRunOn    = "1"
	// studyRunSkipParam repeats once per language the learner passed over for
	// this run. Like the run itself, skips live only in the address: Start all
	// begins with none.
	studyRunSkipParam = "skip"
	// studyRunStartPath is where the overview's Start all form posts, and
	// studyRunDonePath is the page a run that has nothing left ends on.
	studyRunStartPath = "/study/run"
	studyRunDonePath  = "/study/run/done"
	// studyRunContinuePath is where the handoff's Continue goes. It takes the
	// language the learner is leaving as studyRunFromParam, and works out the
	// next language from the learner's state at that moment, not from the one
	// the handoff was rendered with.
	studyRunContinuePath = "/study/run/continue"
	studyRunFromParam    = "from"
)

// studyRun is where a request stands in a Study run: whether it is one, and
// the languages passed over. It owns the pair and its query encoding, so no
// caller repeats either.
type studyRun struct {
	On    bool
	Skips []string
}

// studyRunOf reads a request's run. Any run value but studyRunOn gives no run,
// so a malformed parameter gives the ordinary Today. A skip that is not a
// language the learner studies and Study serves is dropped, and so is a repeat
// and the language the request is about (the one being shown or left), so a
// stale or hand-made address cannot name a language the run could not otherwise
// reach. Skips are kept in address order.
func studyRunOf(values url.Values, shell *shellView, language string) studyRun {
	if values.Get(studyRunParam) != studyRunOn {
		return studyRun{}
	}
	run := studyRun{On: true}
	for _, value := range values[studyRunSkipParam] {
		skip := canonicalization.NormalizeLanguage(value)
		if skip == "" || skip == language || !shell.studyAvailable(skip) || !shell.hasLanguage(skip) || slices.Contains(run.Skips, skip) {
			continue
		}
		run.Skips = append(run.Skips, skip)
	}
	return run
}

// Query is the query that keeps the run and its skips, empty outside one.
func (r studyRun) Query() string {
	if !r.On {
		return ""
	}
	query := url.Values{studyRunParam: {studyRunOn}}
	if len(r.Skips) > 0 {
		query[studyRunSkipParam] = r.Skips
	}
	return query.Encode()
}

// Skipping is the run with one more language passed over.
func (r studyRun) Skipping(language string) studyRun {
	return studyRun{On: r.On, Skips: append(slices.Clone(r.Skips), language)}
}

// ContinueFrom is the address of Continue out of a language's turn.
func (r studyRun) ContinueFrom(language string) string {
	query := url.Values{studyRunFromParam: {language}}
	if len(r.Skips) > 0 {
		query[studyRunSkipParam] = r.Skips
	}
	return studyRunContinuePath + "?" + query.Encode()
}

// todayPath is the language's Today in this run.
func (r studyRun) todayPath(language string) string {
	return studyBackWith(studyLanguagePath(pageKindStudy, language), r.Query())
}

// donePath is where this run ends.
func (r studyRun) donePath() string {
	if len(r.Skips) == 0 {
		return studyRunDonePath
	}
	return studyBackWith(studyRunDonePath, url.Values{studyRunSkipParam: r.Skips}.Encode())
}

// studyBackWith adds a query to the page a Study form returns to.
func studyBackWith(back, query string) string {
	if query == "" {
		return back
	}
	if strings.Contains(back, "?") {
		return back + "&" + query
	}
	return back + "?" + query
}

// The Keep going marker is where a Study request stands in Keep going, in the
// address exactly as the Study run is: its forms carry it so each action returns
// the learner to the Keep going page instead of Today. Keep going is never part
// of a run.
const (
	studyKeepGoingParam = "keep-going"
	studyKeepGoingOn    = "1"
)

// studyKeepGoingOf reads a request's Keep going marker. Only its one value
// counts, so a malformed parameter returns the learner to Today.
func studyKeepGoingOf(values url.Values) bool {
	return values.Get(studyKeepGoingParam) == studyKeepGoingOn
}

// studyRunTurn is a language's turn the run can go to.
type studyRunTurn struct {
	Language, Label string
	// Due is the reviews due in it today.
	Due int
}

// studyRunPlan is the learner's languages in Study priority order with the work
// each has left. The Study overview, Today's handoff and the run's entry point
// all read it, so they cannot disagree. Building it is a pure read: it prepares
// nothing, records no batch offer and leaves the Last study language alone.
type studyRunPlan struct {
	// Ordered is domain.OrderStudyPriority's result.
	Ordered []domain.StudyPriorityLanguage
	// Due is the grouped due count and DueErr its failure: with it no language's
	// work left can be told, so none has any.
	Due    map[string]int
	DueErr error
	// WorkLeft is the languages whose turn is not over.
	WorkLeft map[string]bool
}

// label is the language's name as the Study overview spells it.
func (p studyRunPlan) label(language string) string {
	for _, l := range p.Ordered {
		if l.Language == language {
			return l.Name
		}
	}
	return ""
}

// next is the language the run goes to now, leaving the language the learner is
// in out: its turn is over, or it is where the run is reading from. Languages in
// skips are passed over.
func (p studyRunPlan) next(excluding string, skips []string) (studyRunTurn, bool) {
	workLeft := make(map[string]bool, len(p.WorkLeft))
	for language, left := range p.WorkLeft {
		workLeft[language] = left && language != excluding
	}
	language, ok := domain.NextStudyRunLanguage(p.Ordered, workLeft, skips)
	if !ok {
		return studyRunTurn{}, false
	}
	for _, l := range p.Ordered {
		if l.Language == language {
			return studyRunTurn{Language: language, Label: l.Name, Due: p.Due[language]}, true
		}
	}
	return studyRunTurn{}, false
}

// studyRunSkipped is a language the run passed over.
type studyRunSkipped struct {
	Language, Label string
}

// studyRunSkippedOf names the languages skips passes over, in the order they
// were skipped. It reads only the learner's language options, so a failure
// elsewhere cannot keep a run from ending.
func studyRunSkippedOf(shell *shellView, skips []string) []studyRunSkipped {
	var out []studyRunSkipped
	for _, language := range skips {
		label := language
		if shell != nil {
			for _, option := range shell.Options {
				if option.Language == language {
					label = studyOverviewLabel(option)
				}
			}
		}
		out = append(out, studyRunSkipped{Language: language, Label: label})
	}
	return out
}

// studyRunPlanFor reads the plan. A language has work left unless Today is done
// (domain.TodayDone), read here on the same grouped due count Today shows.
// Without that count no language's work left can be told, so the plan is
// degraded (DueErr) and has none.
func (h *Handler) studyRunPlanFor(r *http.Request, owner string, now time.Time) (studyRunPlan, error) {
	shell := shellViewFromContext(r.Context())
	if shell == nil {
		return studyRunPlan{}, nil
	}
	due, dueErr := shell.dueCounts(r.Context())
	statuses, err := shell.statuses(r.Context())
	if err != nil {
		return studyRunPlan{}, err
	}
	positions, err := h.services.Store.Study.StudyLanguagePriorities(r.Context(), owner)
	if err != nil {
		return studyRunPlan{}, err
	}
	plan := studyRunPlan{
		Ordered:  domain.OrderStudyPriority(studyPriorityLanguages(shell.Options, statuses, positions, shell.studyAvailable)),
		Due:      due,
		DueErr:   dueErr,
		WorkLeft: map[string]bool{},
	}
	if dueErr == nil {
		err = h.studyRunWorkLeftOf(r, owner, &plan, now)
	}
	return plan, err
}

// studyRunWorkLeftOf fills in which languages have work left: those in the
// Active group, whose turn is not over.
func (h *Handler) studyRunWorkLeftOf(r *http.Request, owner string, plan *studyRunPlan, now time.Time) error {
	for _, l := range plan.Ordered {
		if l.Group() != domain.StudyPriorityActive {
			continue
		}
		left, err := h.studyRunWorkLeft(r, owner, l, plan.Due[l.Language], now)
		if err != nil {
			return err
		}
		plan.WorkLeft[l.Language] = left
	}
	return nil
}

// studyRunWorkLeft is whether the language's turn is not over: reviews are due,
// or a New-word batch is on hand and undecided. The offer is read, never
// recorded; recording happens only when Today shows it.
func (h *Handler) studyRunWorkLeft(r *http.Request, owner string, l domain.StudyPriorityLanguage, due int, now time.Time) (bool, error) {
	progress, err := h.services.Store.Study.ListStudyProgress(r.Context(), owner, l.Language)
	if err != nil {
		return false, err
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), owner, l.Language, progress)
	if err != nil {
		return false, err
	}
	offer, err := h.studyBatchOffer(r, owner, l.Language, l.Status, progress, now)
	if err != nil {
		return false, err
	}
	today := domain.StudyToday{Remaining: due, Finished: due == 0}
	// Words taken earlier but not yet introduced are cards Today still shows,
	// while the offer is withheld, so the turn is not over until they are done.
	if len(domain.StudyUnintroduced(progress, now)) > 0 {
		return true, nil
	}
	return !domain.TodayDone(today, offer.Ledger, len(offer.Batch) > 0), nil
}

// startStudyRun is Start all: it goes to the Today of the first language with
// work left in run mode, or to "All done for today" when none is left. It
// records no Last study language itself; the Today it redirects to does. When
// the due counts cannot be read it goes back to the overview, which says so.
func (h *Handler) startStudyRun(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	plan, err := h.studyRunPlanFor(r, user(r).ID, h.now())
	if err != nil {
		fail(w, err)
		return
	}
	if plan.DueErr != nil {
		log.Printf("mouseion: count study reviews due: %v", plan.DueErr)
		redirect(w, r, "/study")
		return
	}
	// Start all begins with no skips, whatever the request carries.
	run := studyRun{On: true}
	next, ok := plan.next("", nil)
	if !ok {
		redirect(w, r, run.donePath())
		return
	}
	redirect(w, r, run.todayPath(next.Language))
}

// continueStudyRun is the handoff's Continue: it leaves the language the
// learner is in and goes to the next one with work left now, passing over the
// run's skips. Statuses, priority and due counts may have changed since the
// handoff rendered, so nothing it showed is trusted. Without a next language
// the run is done, and when the due counts cannot be read the learner returns
// to the handoff, which says so.
func (h *Handler) continueStudyRun(w http.ResponseWriter, r *http.Request) {
	shell := shellViewFromContext(r.Context())
	from := canonicalization.NormalizeLanguage(r.URL.Query().Get(studyRunFromParam))
	if from == "" || !h.services.StudyAvailable(from) || !shell.hasLanguage(from) {
		http.NotFound(w, r)
		return
	}
	query := r.URL.Query()
	query.Set(studyRunParam, studyRunOn)
	run := studyRunOf(query, shell, from)
	plan, err := h.studyRunPlanFor(r, user(r).ID, h.now())
	if err != nil {
		fail(w, err)
		return
	}
	switch next, ok := plan.next(from, run.Skips); {
	case plan.DueErr != nil:
		log.Printf("mouseion: count study reviews due: %v", plan.DueErr)
		redirect(w, r, run.todayPath(from))
	case ok:
		redirect(w, r, run.todayPath(next.Language))
	default:
		redirect(w, r, run.donePath())
	}
}

// studyRunDone serves "All done for today", where a run that has nothing left
// ends.
func (h *Handler) studyRunDone(w http.ResponseWriter, r *http.Request) {
	shell := shellViewFromContext(r.Context())
	query := r.URL.Query()
	query.Set(studyRunParam, studyRunOn)
	render(w, r, StudyRunDonePage(user(r), h.csrf(w, r), studyRunSkippedOf(shell, studyRunOf(query, shell, "").Skips)))
}

// loadStudyRun reads what run mode adds to Today: the language the run goes to
// next, which the indicator and the handoff both name.
func (h *Handler) loadStudyRun(r *http.Request, owner string, view *studyPageView) error {
	plan, err := h.studyRunPlanFor(r, owner, h.now())
	if err != nil {
		return err
	}
	if plan.DueErr != nil {
		log.Printf("mouseion: count study reviews due: %v", plan.DueErr)
		view.RunDegraded = true
	}
	view.RunSkipped = studyRunSkippedOf(shellViewFromContext(r.Context()), view.Run.Skips)
	view.RunLabel = cmp.Or(plan.label(view.Language), view.LanguageLabel, view.Language)
	if next, ok := plan.next(view.Language, view.Run.Skips); ok {
		view.RunNext = &next
	}
	return nil
}
