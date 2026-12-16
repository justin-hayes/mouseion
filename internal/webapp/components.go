package webapp

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/domain"
)

type shellStyle uint8

const (
	shellStyleDefault shellStyle = iota
	shellStyleLogin
	shellStyleReadingList
	shellStyleReading
	shellStyleCorpus
	shellStyleCatalogs
	shellStyleActivity
	// shellStyleFocus is a focus page such as the Study session: no site header
	// or main navigation, and the page renders its own header and main.
	shellStyleFocus
)

// shellOption configures ShellLayout: a shellStyle, a shellParent, or both.
type shellOption interface {
	isShellOption()
}

func (shellStyle) isShellOption() {}

// shellParent marks a sub-page (Book, Activity, Devices & sync): on compact
// screens the site header leads with a back link to the parent page in place
// of the wordmark. Label is the parent page's visible name.
type shellParent struct {
	Href  string
	Label string
}

func (shellParent) isShellOption() {}

// shellParentReading is the parent of a sub-page whose logical parent is the
// one Reading page.
func shellParentReading(context.Context) shellParent {
	return shellParent{Href: readingPath(), Label: "Reading"}
}

// selectedShellStyle is the first shellStyle among the options.
func selectedShellStyle(options []shellOption) shellStyle {
	for _, option := range options {
		if style, ok := option.(shellStyle); ok {
			return style
		}
	}
	return shellStyleDefault
}

// selectedShellParent is the first shellParent among the options, if any.
func selectedShellParent(options []shellOption) (shellParent, bool) {
	for _, option := range options {
		if parent, ok := option.(shellParent); ok && parent.Href != "" {
			return parent, true
		}
	}
	return shellParent{}, false
}

func shellBodyClass(options []shellOption) string {
	switch selectedShellStyle(options) {
	case shellStyleReadingList:
		return "reading-list-shell"
	case shellStyleReading:
		return "reading-shell"
	case shellStyleCorpus:
		return "corpus-shell"
	case shellStyleCatalogs:
		return "catalogs-shell"
	case shellStyleActivity:
		return "activity-shell"
	case shellStyleFocus:
		return "focus-shell"
	case shellStyleLogin:
		return "login-shell"
	case shellStyleDefault:
		return ""
	}
	return ""
}

func studyLanguagePresent(languages []domain.StudyLanguage, language string) bool {
	for _, candidate := range languages {
		if candidate.Language == language {
			return true
		}
	}
	return false
}

func learnerLanguagePresent(studyLanguages, progressLanguages []domain.StudyLanguage, language string) bool {
	return studyLanguagePresent(studyLanguages, language) || studyLanguagePresent(progressLanguages, language)
}

func myBookRowID(bookID string) string { return "book-row-" + url.PathEscape(bookID) }

func bookCoverURL(bookID string) string { return "/books/" + url.PathEscape(bookID) + "/cover" }

func bookCoverLabel(cover domain.BookCover) string {
	switch cover.State {
	case domain.BookCoverPending:
		return "Cover pending"
	case domain.BookCoverUnavailable:
		return "Cover unavailable"
	case domain.BookCoverNone, domain.BookCoverAvailable:
		return "No cover available"
	}
	return "No cover available"
}

// titlePlate is the text a Title plate composes when a text has no cover
// image (ADR 0130). It is presentation only: never stored, never fetched.
type titlePlate struct {
	Title, OriginalTitle, Author string
	// OriginalLang is the language tag of OriginalTitle: the language of the
	// Reading unit's Definition.
	OriginalLang string
}

// newTitlePlate builds a plate. An original title that only repeats the English
// title (ignoring case and spacing) is dropped (ADR 0132), so every surface
// shows it once or not at all.
func newTitlePlate(title, originalTitle, originalLang, author string) titlePlate {
	return titlePlate{
		Title:         strings.TrimSpace(title),
		OriginalTitle: distinctOriginalTitle(title, originalTitle),
		OriginalLang:  strings.TrimSpace(originalLang),
		Author:        strings.TrimSpace(author),
	}
}

// generatedCover is the cover the Catalog draws for a text that has no cover
// image: the language, the text's original title and its author on a tinted
// surface. It is decoration beside the real title text, never stored.
type generatedCover struct {
	// Tone is "greek" or "latin" and selects the cover colour token.
	Tone string
	// LanguageLabel is the short language name printed at the top.
	LanguageLabel string
	// Title is the title the cover shows: the original title when the text has
	// a distinct one, otherwise the English title.
	Title string
	// TitleLang is the language tag of Title.
	TitleLang string
	Author    string
	// Size is "", "long" or "longer"; a longer title is set smaller so it fits.
	Size string
}

// generatedCoverLongTitle and generatedCoverLongerTitle are the rune counts
// from which a title is set smaller.
const (
	generatedCoverLongTitle   = 22
	generatedCoverLongerTitle = 44
)

// newGeneratedCover builds the cover for a text in a language (a Definition
// language tag such as "grc" or "la"). An original title that only repeats the
// English title is dropped (ADR 0132), so the cover shows one title.
func newGeneratedCover(language, title, originalTitle, author string) generatedCover {
	cover := generatedCover{
		Tone:          "greek",
		LanguageLabel: generatedCoverLanguageLabel(language),
		Title:         strings.TrimSpace(title),
		TitleLang:     "en",
		Author:        strings.TrimSpace(author),
	}
	if language == "la" {
		cover.Tone = "latin"
	}
	if original := distinctOriginalTitle(title, originalTitle); original != "" {
		cover.Title = original
		cover.TitleLang = strings.TrimSpace(language)
	}
	switch length := utf8.RuneCountInString(cover.Title); {
	case length > generatedCoverLongerTitle:
		cover.Size = "longer"
	case length > generatedCoverLongTitle:
		cover.Size = "long"
	}
	return cover
}

func generatedCoverLanguageLabel(language string) string {
	switch language {
	case "grc":
		return "Greek"
	case "la":
		return "Latin"
	}
	return strings.ToUpper(strings.TrimSpace(language))
}

// readingUnitOriginalTitle is the trimmed original title of a Book's Reading unit, or
// "" when the Book has none.
func readingUnitOriginalTitle(unit *domain.BookReadingUnit) string {
	if unit == nil {
		return ""
	}
	return strings.TrimSpace(unit.OriginalTitle)
}

type StatusTone string

const (
	StatusNeutral StatusTone = "neutral"
	StatusInfo    StatusTone = "info"
	StatusSuccess StatusTone = "success"
	StatusWarning StatusTone = "warning"
	StatusDanger  StatusTone = "danger"
)

type FeedbackKind string

const (
	FeedbackInfo    FeedbackKind = "info"
	FeedbackSuccess FeedbackKind = "success"
	FeedbackWarning FeedbackKind = "warning"
	FeedbackError   FeedbackKind = "error"
)

// NavigationContext identifies the authenticated shell context.
type NavigationContext string

const (
	NavigationNone     NavigationContext = ""
	NavigationReading  NavigationContext = "reading"
	NavigationStudy    NavigationContext = "study"
	NavigationCorpus   NavigationContext = "corpus"
	NavigationCatalogs NavigationContext = "catalogs"
)

func navigationContextForTitle(title string) NavigationContext {
	switch title {
	case "Reading", "My Books", "My Library", "Learning":
		return NavigationReading
	case "Study":
		return NavigationStudy
	case "Corpus":
		return NavigationCorpus
	case "Catalog", "Catalogs":
		return NavigationCatalogs
	default:
		return NavigationNone
	}
}

func destinationAttributes(current, destination NavigationContext) templ.Attributes {
	attributes := templ.Attributes{"class": "site-nav__link"}
	if current == destination {
		attributes["aria-current"] = "page"
		attributes["class"] = "site-nav__link site-nav__link--current"
	}
	return attributes
}

// studyDestinationAttributes is the Study tab's link: the destination, plus an
// accessible name that carries the due count while today's plan has entries
// left.
func studyDestinationAttributes(ctx context.Context, current NavigationContext, view *shellView) templ.Attributes {
	attributes := destinationAttributes(current, NavigationStudy)
	if due := view.studyDue(ctx); due > 0 {
		noun := " reviews due"
		if due == 1 {
			noun = " review due"
		}
		attributes["aria-label"] = "Study, " + strconv.Itoa(due) + noun
	}
	return attributes
}

func statusBadgeClass(tone StatusTone) string {
	switch tone {
	case StatusInfo, StatusSuccess, StatusWarning, StatusDanger:
		return "status-badge status-badge--" + string(tone)
	case StatusNeutral:
		return "status-badge status-badge--neutral"
	default:
		// Unknown tones use the neutral presentation.
		return "status-badge status-badge--neutral"
	}
}

func statusBadgeShapeClass(label string, tone StatusTone) string {
	switch {
	case tone == StatusDanger:
		return "status-badge__shape status-badge__shape--diamond"
	case strings.Contains(strings.ToLower(label), "current") || strings.Contains(strings.ToLower(label), "ready"):
		return "status-badge__shape status-badge__shape--dot"
	default:
		return "status-badge__shape status-badge__shape--ring"
	}
}

func confirmationClass(tone StatusTone) string {
	if tone == StatusDanger {
		return "confirmation confirmation--danger"
	}
	return "confirmation"
}

func feedbackClass(kind FeedbackKind) string {
	switch kind {
	case FeedbackSuccess, FeedbackWarning, FeedbackError:
		return "feedback feedback--" + string(kind)
	case FeedbackInfo:
		return "feedback feedback--info"
	default:
		// Unknown feedback kinds use the informational presentation.
		return "feedback feedback--info"
	}
}

func feedbackRole(kind FeedbackKind) string {
	if kind == FeedbackError {
		return "alert"
	}
	if kind == FeedbackWarning {
		return "note"
	}
	return "status"
}

func feedbackLive(kind FeedbackKind) string {
	if kind == FeedbackError {
		return "assertive"
	}
	return "polite"
}

func feedbackAttributes(kind FeedbackKind) templ.Attributes {
	if kind == FeedbackError {
		return templ.Attributes{"tabindex": "-1"}
	}
	return nil
}

func completedAtLabel(value *time.Time) string {
	if value == nil || value.IsZero() {
		return "Unavailable"
	}
	return value.UTC().Format("2006-01-02 15:04:05 UTC")
}

// EmptyIcon is the SVG path data of an Empty state's line icon, drawn on a
// 24-unit grid.
type EmptyIcon string

// The icons of the Empty states pattern (doc/design/redesign/designs/EmptyStates.dc.html).
const (
	EmptyIconBook   EmptyIcon = "M2 5h7a3 3 0 0 1 3 3v12a2 2 0 0 0-2-2H2zM22 5h-7a3 3 0 0 0-3 3v12a2 2 0 0 1 2-2h8z"
	EmptyIconCheck  EmptyIcon = "m5 12.5 4.5 4.5L19 7.5"
	EmptyIconSearch EmptyIcon = "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM20 20l-3.5-3.5"
	EmptyIconList   EmptyIcon = "M4 6h16M7 12h10M10 18h4"
	EmptyIconDevice EmptyIcon = "M7 2.5h10a2 2 0 0 1 2 2v15a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2v-15a2 2 0 0 1 2-2zM10 18h4"
	EmptyIconPulse  EmptyIcon = "M3 12h4l3-7 4 14 3-7h4"
)
