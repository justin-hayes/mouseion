package webapp

import (
	"context"
	"log"
	"net/http"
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
type headerActivity struct {
	Preparing      int
	NeedsAttention int
}

// activityRead is the header's activity, read at most once per render on
// first use. A page that has already classified every Book primes the
// attention count, so the header does not read the Books again. A failed read
// is logged and hides that part of the pill: the shell degrades, the page
// keeps serving.
type activityRead struct {
	preparing func(ctx context.Context) (int, error)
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
func readHeaderActivity(ctx context.Context, preparing, attention func(context.Context) (int, error), primed *int) headerActivity {
	var activity headerActivity
	count, err := preparing(ctx)
	if err != nil {
		log.Printf("mouseion: count Books in preparation: %v", err)
	} else {
		activity.Preparing = count
	}
	switch {
	case primed != nil:
		activity.NeedsAttention = *primed
	case attention != nil:
		count, err = attention(ctx)
		if err != nil {
			log.Printf("mouseion: count Books that need attention: %v", err)
		} else {
			activity.NeedsAttention = count
		}
	}
	return activity
}

// booksInPreparationLoader reads the activity pill's preparation count for
// one learner.
func (h *Handler) booksInPreparationLoader(owner string) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) {
		return h.services.Store.Jobs.CountBooksInPreparation(ctx, owner)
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
// Books are in preparation. It reads only the pill's counts, not the shell.
// A failed preparation read answers 500, which the pill ignores, so it keeps
// its last state and polls again.
func (h *Handler) activityIndicator(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	preparing, err := h.services.Store.Jobs.CountBooksInPreparation(r.Context(), owner)
	if err != nil {
		log.Printf("mouseion: count Books in preparation: %v", err)
		http.Error(w, "background activity unavailable", http.StatusInternalServerError)
		return
	}
	activity := readHeaderActivity(r.Context(), func(context.Context) (int, error) { return preparing, nil }, h.booksNeedingAttentionLoader(owner), nil)
	w.Header().Set("Cache-Control", "no-store")
	render(w, r, ActivityIndicator(activity))
}

// activityPollAttributes make the pill refresh itself every five seconds
// while Books are in preparation; an error pill with nothing in preparation
// stays still.
func activityPollAttributes(activity headerActivity) templ.Attributes {
	if activity.Preparing == 0 {
		return nil
	}
	return templ.Attributes{
		"hx-get":        activityIndicatorPath,
		"hx-trigger":    "every 5s",
		"hx-swap":       "outerHTML",
		"hx-status:4xx": "swap:none",
		"hx-status:5xx": "swap:none",
	}
}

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
			return language, studyLanguageName(option)
		}
	}
	return language, language
}
