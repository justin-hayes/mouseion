package webapp

import (
	"context"
	"log"

	"github.com/a-h/templ"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// Onboarding is the new-user checklist on Reading. Its rule: it stays visible
// until all three steps are done, or until the learner has started a Book,
// whichever comes first. A Book that is Started, On hold or Read (ADR 0153)
// counts as started; a To Read Book, prepared or not, does not. While it shows
// it replaces the page's masthead and empty state and sits above the Book list,
// which appears as soon as there is a Book. Every step is derived from state
// the learner already has; nothing is stored, and there is no way to skip it:
//
//   - Add a book: a Book in Reading in any language.
//   - Connect an e-reader: a Device or a Calibre library.
//   - Learn first words: Study progress in any language.

// onboardingView is the checklist as the page renders it.
type onboardingView struct {
	// Username greets the learner.
	Username string
	// HasBook, HasConnection and HasWords are the three steps' facts.
	HasBook       bool
	HasConnection bool
	HasWords      bool
}

// onboardingVisible is the rule above: startedBook is whether any Book is
// Started, On hold or Read.
func onboardingVisible(startedBook bool, view onboardingView) bool {
	allDone := view.HasBook && view.HasConnection && view.HasWords
	return !startedBook && !allDone
}

// onboardingStepView is one row of the checklist.
type onboardingStepView struct {
	Number    int
	ID        string
	Title     string
	Body      string
	Tag       string
	Done      bool
	Locked    bool
	Primary   onboardingLink
	Secondary onboardingLink
}

// onboardingLink is a step's action.
type onboardingLink struct {
	Label string
	URL   string
}

func (l onboardingLink) present() bool { return l.Label != "" }

// steps lists the three steps in order. A done step keeps its title and shows
// a check but no action; Learn first words is locked until there is a Book.
func (v onboardingView) steps() []onboardingStepView {
	book := onboardingStepView{
		Number: 1, ID: "onboarding-book", Title: "Add your first book",
		Body: "Pick a classic from the Catalog, or push your own books from Calibre.",
		Done: v.HasBook,
	}
	device := onboardingStepView{
		Number: 2, ID: "onboarding-device", Title: "Connect your e-reader", Tag: "Optional",
		Body: "With the KOReader plugin, your reading position, reading time and the words you look up appear here automatically.",
		Done: v.HasConnection,
	}
	words := onboardingStepView{
		Number: 3, ID: "onboarding-words", Title: "Learn your first words",
		Body: "Once your book is ready, Mouseion picks the words that unlock it, and you learn them in its own sentences.",
		Done: v.HasWords,
	}
	if v.HasBook {
		book.Body = "Your book is in Reading."
	} else {
		book.Primary = onboardingLink{Label: "Browse the Catalog", URL: "/catalogs"}
		book.Secondary = onboardingLink{Label: "Connect Calibre", URL: "/devices#connect-calibre"}
	}
	if v.HasConnection {
		device.Body = "Your reading position, reading time and the words you look up appear here automatically."
		device.Tag = "Connected"
	} else {
		device.Primary = onboardingLink{Label: "Connect e-reader", URL: "/devices#connect-ereader"}
	}
	switch {
	case v.HasWords:
		words.Body = "You are studying words from your books."
		words.Tag = "Started"
	case v.HasBook:
		words.Body = "Mouseion picks the words that unlock your book, and you learn them in its own sentences."
		words.Primary = onboardingLink{Label: "Open Study", URL: "/study"}
	default:
		words.Locked = true
		words.Tag = "After step 1"
	}
	return []onboardingStepView{book, device, words}
}

// current is the number of the first step still to do, which the page marks as
// the one to take next; 0 when every step is done.
func (v onboardingView) current() int {
	for _, step := range v.steps() {
		if !step.Done && !step.Locked {
			return step.Number
		}
	}
	return 0
}

// onboardingFor builds the checklist for the Reading page, or nil when the
// rule hides it. books is every Book in Reading in any language, with its
// reading state. A failed read of Devices or Study leaves that step undone and
// is logged, so the page still serves.
func (h *Handler) onboardingFor(ctx context.Context, owner domain.User, books []domain.MyBook) *onboardingView {
	if onboardingStartedBook(books) {
		return nil
	}
	view := &onboardingView{Username: owner.Username, HasBook: len(books) > 0}
	if h.services.Store.Devices != nil {
		devices, err := h.services.Store.Devices.ListDevices(ctx, owner.ID)
		if err != nil {
			log.Printf("mouseion: onboarding: list Devices: %v", err)
		}
		view.HasConnection = len(devices) > 0
	}
	if !view.HasConnection && h.services.Store.CalibreLibraries != nil {
		libraries, err := h.services.Store.CalibreLibraries.ListCalibreLibraries(ctx, owner.ID)
		if err != nil {
			log.Printf("mouseion: onboarding: list Calibre libraries: %v", err)
		}
		view.HasConnection = len(libraries) > 0
	}
	if h.services.Store.Shell != nil {
		languages, err := h.services.Store.Shell.ListStudyProgressLanguages(ctx, owner.ID)
		if err != nil {
			log.Printf("mouseion: onboarding: list Study languages: %v", err)
		}
		view.HasWords = len(languages) > 0
	}
	if !onboardingVisible(false, *view) {
		return nil
	}
	return view
}

// onboardingStartedBook reports whether any Book is Started, On hold or Read.
func onboardingStartedBook(books []domain.MyBook) bool {
	for _, book := range books {
		switch book.WorkflowBucket() {
		case domain.MyBookBucketStarted, domain.MyBookBucketOnHold, domain.MyBookBucketRead:
			return true
		case domain.MyBookBucketToRead, domain.MyBookBucketNone:
		}
	}
	return false
}

func onboardingStepState(step onboardingStepView) string {
	switch {
	case step.Done:
		return "done"
	case step.Locked:
		return "locked"
	default:
		return "todo"
	}
}

func onboardingStepClass(step onboardingStepView, current bool) string {
	class := "onboarding-step onboarding-step--" + onboardingStepState(step)
	if current {
		class += " onboarding-step--current"
	}
	return class
}

// onboardingActionClass makes the action of the step to take next the
// primary button; later steps' actions are outlined.
func onboardingActionClass(current bool) string {
	if current {
		return "button"
	}
	return "button button--outline"
}

// onboardingStepAttributes marks the step to take next for assistive
// technology.
func onboardingStepAttributes(current bool) templ.Attributes {
	if !current {
		return nil
	}
	return templ.Attributes{"aria-current": "step"}
}
