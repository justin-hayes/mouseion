package webapp

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// activityIndicatorPath is the fragment the header's activity pill refreshes
// itself from while Books are in preparation.
const activityIndicatorPath = "/shell/activity"

// activityRead is the header's count of Books in preparation, read at most once
// per render on first use. A failed read is logged and hides the pill: the
// shell degrades, the page keeps serving.
type activityRead struct {
	load  func(ctx context.Context) (int, error)
	done  bool
	count int
}

// booksInPreparation is the number of the learner's Books with a queued or
// running preparation job, zero for a view without a reader.
func (v *shellView) booksInPreparation(ctx context.Context) int {
	if v == nil || v.activity.load == nil {
		return 0
	}
	if !v.activity.done {
		count, err := v.activity.load(ctx)
		if err != nil {
			log.Printf("mouseion: count Books in preparation: %v", err)
			count = 0
		}
		v.activity = activityRead{load: v.activity.load, done: true, count: count}
	}
	return v.activity.count
}

// booksInPreparationLoader reads the activity pill's count for one learner.
func (h *Handler) booksInPreparationLoader(owner string) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) {
		return h.services.Store.Jobs.CountBooksInPreparation(ctx, owner)
	}
}

// activityIndicator serves the activity pill fragment the header polls while
// Books are in preparation. It reads only the count, not the shell, so a poll
// costs one query. A failed read answers 500, which the pill ignores, so it
// keeps its last state and polls again.
func (h *Handler) activityIndicator(w http.ResponseWriter, r *http.Request) {
	count, err := h.services.Store.Jobs.CountBooksInPreparation(r.Context(), user(r).ID)
	if err != nil {
		log.Printf("mouseion: count Books in preparation: %v", err)
		http.Error(w, "background activity unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	render(w, r, ActivityIndicator(count))
}

// activityBooks is "1 book" or "N books".
func activityBooks(count int) string {
	if count == 1 {
		return "1 book"
	}
	return strconv.Itoa(count) + " books"
}

// activityPillText is the pill's visible text.
func activityPillText(count int) string { return "Preparing " + activityBooks(count) }

// activityPillLabel is the pill's accessible name.
func activityPillLabel(count int) string {
	return "Background activity: preparing " + activityBooks(count)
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
