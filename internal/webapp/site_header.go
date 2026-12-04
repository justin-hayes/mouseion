package webapp

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// activityIndicatorPath is the fragment the header's activity pill refreshes
// itself from while Books are in preparation.
const activityIndicatorPath = "/shell/activity"

// headerActivity is what the header's activity pill reports: the learner's
// Books in preparation, and their Books that need action in every language.
// A poll also reports the Books that finished preparing since the poll
// before it.
type headerActivity struct {
	// PreparingBooks are the ids of the Books in preparation, in id order.
	PreparingBooks []string
	NeedsAttention int
	// Ready are the Books that became ready to read since the last poll.
	Ready []readyBook
}

// Preparing is how many Books are in preparation.
func (a headerActivity) Preparing() int { return len(a.PreparingBooks) }

// readyBook is a Book the ready notice names and links.
type readyBook struct {
	ID, Title string
}

// activityRead is the header's activity, read at most once per render on
// first use. A page that has already classified every Book primes the
// attention count, so the header does not read the Books again. A failed read
// is logged and hides that part of the pill: the shell degrades, the page
// keeps serving.
type activityRead struct {
	preparing func(ctx context.Context) ([]string, error)
	attention func(ctx context.Context) (int, error)
	primed    *int
	done      bool
	activity  headerActivity
}

// headerActivity reads the pill's counts, zero for a view without a reader.
func (v *shellView) headerActivity(ctx context.Context) headerActivity {
	if v == nil || v.activity.preparing == nil {
		return headerActivity{}
	}
	if !v.activity.done {
		read := v.activity
		read.done = true
		read.activity = readHeaderActivity(ctx, read.preparing, read.attention, read.primed)
		v.activity = read
	}
	return v.activity.activity
}

// primeNeedsAttention counts the Books that need action from Books the page
// already read at now, so the header reuses them.
func (v *shellView) primeNeedsAttention(books []domain.MyBook, now time.Time) {
	if v == nil {
		return
	}
	count := domain.CountBookStates(books, now).NeedsAction
	v.activity.primed = &count
}

// readHeaderActivity runs the pill's two reads; a primed attention count
// replaces the second.
func readHeaderActivity(ctx context.Context, preparing func(context.Context) ([]string, error), attention func(context.Context) (int, error), primed *int) headerActivity {
	var activity headerActivity
	ids, err := preparing(ctx)
	if err != nil {
		log.Printf("mouseion: list Books in preparation: %v", err)
	} else {
		activity.PreparingBooks = ids
	}
	switch {
	case primed != nil:
		activity.NeedsAttention = *primed
	case attention != nil:
		count, err := attention(ctx)
		if err != nil {
			log.Printf("mouseion: count Books that need attention: %v", err)
		} else {
			activity.NeedsAttention = count
		}
	}
	return activity
}

// booksInPreparationLoader reads the ids of one learner's Books in
// preparation for the activity pill.
func (h *Handler) booksInPreparationLoader(owner string) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		return h.services.Store.Jobs.BooksInPreparation(ctx, owner)
	}
}

// booksNeedingAttentionLoader counts one learner's Books in every language
// whose state needs action at the time of the read: the same Book states
// Reading groups, so the pill and the attention block agree.
func (h *Handler) booksNeedingAttentionLoader(owner string) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) {
		if h.services.Store.Reading == nil {
			return 0, nil
		}
		books, err := h.services.Store.Reading.ListMyBooksWithEvidence(ctx, owner)
		if err != nil {
			return 0, err
		}
		return domain.CountBookStates(books, h.now()).NeedsAction, nil
	}
}

// activityIndicator serves the activity pill fragment the header polls while
// Books are in preparation. It reads only the pill's counts, not the shell:
// the Books in preparation, and the learner's Books with their evidence, which
// give the attention count. The poll names the Books that were in preparation
// when it was rendered; a Book that has left that set since and is now ready
// to read gets the ready notice, appended to the page's notices out of band,
// from the same evidence read. A failed preparation read answers 500, which
// the pill ignores, so it keeps its last state and polls again.
func (h *Handler) activityIndicator(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	ids, err := h.services.Store.Jobs.BooksInPreparation(r.Context(), owner)
	if err != nil {
		log.Printf("mouseion: list Books in preparation: %v", err)
		http.Error(w, "background activity unavailable", http.StatusInternalServerError)
		return
	}
	now := h.now()
	var books []domain.MyBook
	var booksErr error
	if h.services.Store.Reading != nil {
		books, booksErr = h.services.Store.Reading.ListMyBooksWithEvidence(r.Context(), owner)
	}
	attention := func(context.Context) (int, error) {
		return domain.CountBookStates(books, now).NeedsAction, booksErr
	}
	activity := readHeaderActivity(r.Context(), func(context.Context) ([]string, error) { return ids, nil }, attention, nil)
	if booksErr == nil {
		activity.Ready = readyBooks(books, finishedPreparing(r.URL.Query()[activityPollParam], ids), now)
	}
	w.Header().Set("Cache-Control", "no-store")
	render(w, r, ActivityIndicatorPoll(activity))
}

// activityPollParam names, on the pill's poll, each Book that was in
// preparation when the pill was rendered.
const activityPollParam = "preparing"

// activityPollLimit caps how many Books one poll compares, so a forged poll
// cannot make the server read many Books.
const activityPollLimit = 50

// finishedPreparing is the previously preparing Books that are no longer in
// preparation, at most activityPollLimit of them.
func finishedPreparing(previous, current []string) []string {
	var finished []string
	for _, id := range previous[:min(len(previous), activityPollLimit)] {
		if id != "" && !slices.Contains(current, id) && !slices.Contains(finished, id) {
			finished = append(finished, id)
		}
	}
	return finished
}

// readyBooks are the finished Books that are now ready to read at now: still
// in Reading, neither preparing again nor needing action, and with a completed
// latest analysis run, so a cancelled re-analysis beside a published analysis
// is not announced.
func readyBooks(books []domain.MyBook, finished []string, now time.Time) []readyBook {
	if len(finished) == 0 {
		return nil
	}
	var ready []readyBook
	for _, book := range books {
		if !slices.Contains(finished, book.Book.ID) {
			continue
		}
		state := domain.ClassifyBookState(book, now)
		if state.NeedsAction() || state.Group.Preparing() || book.Classification().Run != domain.RunCompleted {
			continue
		}
		ready = append(ready, readyBook{ID: book.Book.ID, Title: myBookDisplayTitle(book)})
	}
	return ready
}

// activityPollAttributes make the pill refresh itself every five seconds
// while Books are in preparation, naming those Books so the next poll can
// tell which finished; an error pill with nothing in preparation stays still.
func activityPollAttributes(activity headerActivity) templ.Attributes {
	if activity.Preparing() == 0 {
		return nil
	}
	return templ.Attributes{
		"hx-get":        activityIndicatorPath + "?" + url.Values{activityPollParam: activity.PreparingBooks}.Encode(),
		"hx-trigger":    "every 5s",
		"hx-swap":       "outerHTML",
		"hx-status:4xx": "swap:none",
		"hx-status:5xx": "swap:none",
	}
}

// readyNoticeLabel is the View link's accessible name.
func readyNoticeLabel(book readyBook) string { return "View " + book.Title }

// activityBooks is "1 book" or "N books".
func activityBooks(count int) string {
	if count == 1 {
		return "1 book"
	}
	return strconv.Itoa(count) + " books"
}

// activityPillText is the running pill's visible text.
func activityPillText(count int) string { return "Preparing " + activityBooks(count) }

// activityPillLabel is the running pill's accessible name.
func activityPillLabel(count int) string {
	return "Background activity: preparing " + activityBooks(count)
}

// attentionPillText is the error pill's visible text: "1 book needs
// attention", "2 books need attention".
func attentionPillText(count int) string {
	if count == 1 {
		return "1 book needs attention"
	}
	return activityBooks(count) + " need attention"
}

// attentionPillLabel is the error pill's accessible name.
func attentionPillLabel(count int) string {
	return "Background activity: " + attentionPillText(count)
}

// accountInitial is the avatar letter: the username's first letter, upper-cased.
func accountInitial(username string) string {
	first, _ := utf8.DecodeRuneInString(strings.TrimSpace(username))
	if first == utf8.RuneError {
		return "?"
	}
	return string(unicode.ToUpper(first))
}

// accountStudyLanguage is the study language the account menu names and links
// Reported words for: the page's language, else the Last study language. Both
// are empty when the learner studies no language yet.
func accountStudyLanguage(view *shellView) (language, name string) {
	language = view.pageLanguageOrEmpty()
	if language == "" {
		return "", ""
	}
	for _, option := range view.Options {
		if option.Language == language {
			return language, englishLanguageName(option.Language)
		}
	}
	return language, language
}
