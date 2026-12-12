package webapp

import (
	"fmt"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// myBooksFilter is the Reading page's segmented filter: every Book, only the
// Books that need action, or only the Books being prepared. It lives in the
// address, so each segment is a plain link.
type myBooksFilter string

const (
	myBooksFilterAll         myBooksFilter = ""
	myBooksFilterNeedsAction myBooksFilter = "needs-action"
	myBooksFilterPreparing   myBooksFilter = "preparing"

	// myBooksFilterParam is the query parameter that carries the filter.
	myBooksFilterParam = "filter"
)

// parseMyBooksFilter reads the filter parameter; ok=false refuses an unknown
// value.
func parseMyBooksFilter(raw string) (myBooksFilter, bool) {
	switch filter := myBooksFilter(raw); filter {
	case myBooksFilterAll, myBooksFilterNeedsAction, myBooksFilterPreparing:
		return filter, true
	default:
		return myBooksFilterAll, false
	}
}

// myBooksStatedBook is a Book with its state at the page's now.
type myBooksStatedBook struct {
	Book  domain.MyBook
	State domain.BookState
}

// myBooksStates groups the page's Books by state: the counts behind the
// filter and the attention summary, the Books that need action, the optional
// updates, the Unavailable Books the calm notice names, and the Started Books
// the masthead summarises.
type myBooksStates struct {
	Counts      domain.BookStateCounts
	Attention   []myBooksStatedBook
	Updates     []myBooksStatedBook
	Unavailable []myBooksStatedBook
	// Started is how many Books in Reading are Started, and
	// StartedLanguages is how many study languages they span.
	Started          int
	StartedLanguages int
}

// newMyBooksStates classifies every Book at now, keeping the store's order.
// StartedLanguages is left for the caller to read once from the domain feature
// set, so language diversity is derived in one place.
func newMyBooksStates(books []domain.MyBook, now time.Time, ready domain.ReadyLanguages) myBooksStates {
	states := myBooksStates{Counts: domain.CountBookStates(books, now, ready)}
	for _, book := range books {
		state := domain.ClassifyBookState(book, now, ready)
		switch {
		case state.NeedsAction():
			states.Attention = append(states.Attention, myBooksStatedBook{Book: book, State: state})
		case state.Group == domain.BookStateUnavailable:
			states.Unavailable = append(states.Unavailable, myBooksStatedBook{Book: book, State: state})
		case state.Group == domain.BookStateUpdates:
			states.Updates = append(states.Updates, myBooksStatedBook{Book: book, State: state})
		}
		if book.WorkflowBucket() == domain.MyBookBucketStarted {
			states.Started++
		}
	}
	return states
}

// bookStatePill is the Status pill a Book shows for its state: one or two
// words in the group's colour.
type bookStatePill struct {
	Label string
	Tone  PillTone
}

// waitStatePill is a Preparing row's pill: queued work says so, running work
// and a result being published read as the text being analysed, and a Book
// with no job yet waits to start.
func waitStatePill(condition domain.BookCondition) bookStatePill {
	switch condition {
	case domain.ConditionQueued:
		return bookStatePill{"Queued", PillBlue}
	case domain.ConditionNotStarted:
		return bookStatePill{"Waiting to start", PillBlue}
	case domain.ConditionReadable, domain.ConditionCoverMissing, domain.ConditionCoverageUnavailable,
		domain.ConditionRunning, domain.ConditionPublishing, domain.ConditionReanalysing,
		domain.ConditionTakingLong, domain.ConditionOrphaned, domain.ConditionInterrupted,
		domain.ConditionPublicationFailed, domain.ConditionDownloadFailed,
		domain.ConditionAnalysisFailed, domain.ConditionReanalysisFailed,
		domain.ConditionContentUnavailable, domain.ConditionUnusableFile,
		domain.ConditionOversizeFile, domain.ConditionPushedFileMissing,
		domain.ConditionNotOnServer, domain.ConditionLanguageUnsupported,
		domain.ConditionAwaitingCatalogUpdate, domain.ConditionCatalogUnavailable,
		domain.ConditionCancelled, domain.ConditionReanalysisCancelled,
		domain.ConditionAnalysisUpdate, domain.ConditionMainTextUpdate,
		domain.ConditionOutOfDate, domain.ConditionWithdrawn:
	}
	return bookStatePill{"Analysing text", PillBlue}
}

// attentionStatePill is the short group pill an attention row leads with.
func attentionStatePill(state domain.BookState) bookStatePill {
	switch state.Group {
	case domain.BookStateMaybeStuck:
		if state.Condition == domain.ConditionTakingLong {
			return bookStatePill{"Taking long", PillAmber}
		}
		return bookStatePill{"Failed", PillRed}
	case domain.BookStateRetry:
		if state.Condition == domain.ConditionReanalysisFailed {
			// The previous analysis is still in use: a warning, not an error.
			return bookStatePill{"Failed", PillAmber}
		}
		return bookStatePill{"Failed", PillRed}
	case domain.BookStateDeadEnd:
		if bookStateNeedsNewFile(state.Condition) {
			return bookStatePill{"New file", PillNeutral}
		}
		return bookStatePill{"Blocked", PillNeutral}
	case domain.BookStateStopped:
		return bookStatePill{"Stopped", PillNeutral}
	case domain.BookStateFine, domain.BookStateWait, domain.BookStateUnavailable, domain.BookStateUpdates, domain.BookStateDegraded:
	}
	return bookStatePill{}
}

// bookStateNeedsNewFile reports a dead end only a new push from Calibre fixes.
func bookStateNeedsNewFile(condition domain.BookCondition) bool {
	switch condition {
	case domain.ConditionUnusableFile, domain.ConditionOversizeFile,
		domain.ConditionPushedFileMissing, domain.ConditionNotOnServer:
		return true
	case domain.ConditionReadable, domain.ConditionCoverMissing, domain.ConditionCoverageUnavailable,
		domain.ConditionQueued, domain.ConditionRunning, domain.ConditionPublishing,
		domain.ConditionReanalysing, domain.ConditionNotStarted, domain.ConditionTakingLong,
		domain.ConditionOrphaned, domain.ConditionInterrupted, domain.ConditionPublicationFailed,
		domain.ConditionDownloadFailed, domain.ConditionAnalysisFailed,
		domain.ConditionReanalysisFailed, domain.ConditionContentUnavailable,
		domain.ConditionLanguageUnsupported, domain.ConditionAwaitingCatalogUpdate,
		domain.ConditionCatalogUnavailable, domain.ConditionCancelled,
		domain.ConditionReanalysisCancelled, domain.ConditionAnalysisUpdate,
		domain.ConditionMainTextUpdate, domain.ConditionOutOfDate, domain.ConditionWithdrawn:
	}
	return false
}

// bookStatePhrase names an attention row's state after its title, in lower
// case: "couldn't save analysis", "not a usable EPUB".
func bookStatePhrase(condition domain.BookCondition) string {
	switch condition {
	case domain.ConditionTakingLong:
		return "taking longer than usual"
	case domain.ConditionOrphaned, domain.ConditionInterrupted:
		return "stopped unexpectedly"
	case domain.ConditionPublicationFailed:
		return "couldn't save analysis"
	case domain.ConditionDownloadFailed:
		return "download failed"
	case domain.ConditionAnalysisFailed:
		return "analysis failed"
	case domain.ConditionReanalysisFailed:
		return "update failed"
	case domain.ConditionContentUnavailable:
		return "couldn't prepare"
	case domain.ConditionUnusableFile:
		return "not a usable EPUB"
	case domain.ConditionOversizeFile:
		return "file too large"
	case domain.ConditionPushedFileMissing:
		return "pushed file missing"
	case domain.ConditionLanguageUnsupported:
		return "language not supported"
	case domain.ConditionAwaitingCatalogUpdate:
		return "waiting for a catalog update"
	case domain.ConditionNotOnServer:
		return "not on the server"
	case domain.ConditionCatalogUnavailable:
		return "Classical catalog unavailable"
	case domain.ConditionCancelled, domain.ConditionReanalysisCancelled:
		return "analysis cancelled"
	case domain.ConditionReadable, domain.ConditionCoverMissing, domain.ConditionCoverageUnavailable,
		domain.ConditionQueued, domain.ConditionRunning, domain.ConditionPublishing,
		domain.ConditionReanalysing, domain.ConditionNotStarted, domain.ConditionAnalysisUpdate,
		domain.ConditionMainTextUpdate, domain.ConditionOutOfDate, domain.ConditionWithdrawn:
	}
	return ""
}

// bookStateStatusLine is the Book detail status line for a state that needs
// action or offers an update: one short sentence per condition.
func bookStateStatusLine(condition domain.BookCondition) string {
	switch condition {
	case domain.ConditionTakingLong:
		return bookJobTakingLongLabel + "."
	case domain.ConditionOrphaned, domain.ConditionInterrupted:
		return bookJobStoppedUnexpectedlyLabel + "."
	case domain.ConditionPublicationFailed:
		return analysisPublicationFailedLabel + "."
	case domain.ConditionDownloadFailed:
		return "Acquisition failed."
	case domain.ConditionAnalysisFailed:
		return "Analysis failed."
	case domain.ConditionReanalysisFailed:
		return "Re-analysis failed."
	case domain.ConditionContentUnavailable:
		return "Content unavailable."
	case domain.ConditionLanguageUnsupported:
		return bookLanguageUnsupportedMessage
	case domain.ConditionCancelled, domain.ConditionReanalysisCancelled:
		return analysisStoppedLabel + "."
	case domain.ConditionAnalysisUpdate:
		return "Analysis update available."
	case domain.ConditionMainTextUpdate:
		return "Main-text selection update available."
	case domain.ConditionOutOfDate:
		return "Analysis out of date."
	case domain.ConditionWithdrawn:
		return classicalWithdrawnLabel + "."
	case domain.ConditionReadable, domain.ConditionCoverMissing, domain.ConditionCoverageUnavailable,
		domain.ConditionQueued, domain.ConditionRunning, domain.ConditionPublishing,
		domain.ConditionReanalysing, domain.ConditionNotStarted, domain.ConditionUnusableFile,
		domain.ConditionOversizeFile, domain.ConditionPushedFileMissing,
		domain.ConditionNotOnServer, domain.ConditionAwaitingCatalogUpdate,
		domain.ConditionCatalogUnavailable:
	}
	// Dead ends name what blocks the Book, as the Reading row does.
	phrase := bookStatePhrase(condition)
	if phrase == "" {
		return ""
	}
	return strings.ToUpper(phrase[:1]) + phrase[1:] + "."
}

// bookLanguageUnsupportedMessage replaces the dependency-parsing failure with
// words a learner can act on; the code stays on the Activity page.
const bookLanguageUnsupportedMessage = "This server can't analyse this Book's language. You can still read it without word counts."

// bookStateMessage is an attention row's sentence: the Book's evidence note
// whatever its Reading status.
func bookStateMessage(stated myBooksStatedBook, now time.Time) string {
	switch stated.State.Condition {
	case domain.ConditionLanguageUnsupported:
		return bookLanguageUnsupportedMessage
	case domain.ConditionReadable, domain.ConditionCoverMissing, domain.ConditionCoverageUnavailable,
		domain.ConditionQueued, domain.ConditionRunning, domain.ConditionPublishing,
		domain.ConditionReanalysing, domain.ConditionNotStarted, domain.ConditionTakingLong,
		domain.ConditionOrphaned, domain.ConditionInterrupted, domain.ConditionPublicationFailed,
		domain.ConditionDownloadFailed, domain.ConditionAnalysisFailed,
		domain.ConditionReanalysisFailed, domain.ConditionContentUnavailable,
		domain.ConditionUnusableFile, domain.ConditionOversizeFile,
		domain.ConditionPushedFileMissing, domain.ConditionNotOnServer,
		domain.ConditionAwaitingCatalogUpdate, domain.ConditionCatalogUnavailable,
		domain.ConditionCancelled, domain.ConditionReanalysisCancelled,
		domain.ConditionAnalysisUpdate, domain.ConditionMainTextUpdate,
		domain.ConditionOutOfDate, domain.ConditionWithdrawn:
	}
	return myBookEvidenceMargin(stated.Book, now).Evidence
}

// bookStateOffersRecovery reports an attention row whose main action is the
// Book's recovery (Retry, Restart, Start again). A job taking longer than
// usual offers none: the job timeout ends a hung job, which then retries.
// Dead ends never offer Retry.
func bookStateOffersRecovery(state domain.BookState) bool {
	switch state.Group {
	case domain.BookStateRetry, domain.BookStateStopped:
		return true
	case domain.BookStateMaybeStuck:
		return state.Condition != domain.ConditionTakingLong
	case domain.BookStateFine, domain.BookStateWait, domain.BookStateDeadEnd, domain.BookStateUnavailable, domain.BookStateUpdates, domain.BookStateDegraded:
	}
	return false
}

// bookStateOffersPushAgain reports a dead end whose main action is how to push
// the file again from Calibre.
func bookStateOffersPushAgain(state domain.BookState) bool {
	return state.Group == domain.BookStateDeadEnd && bookStateNeedsNewFile(state.Condition)
}

// bookStateOffersDetails reports an attention row that also offers Details
// beside its main action. Retry and Maybe stuck do; a dead end only a new file
// fixes and a stopped analysis with Start again carry that action alone.
func bookStateOffersDetails(state domain.BookState) bool {
	return state.Group == domain.BookStateRetry || state.Group == domain.BookStateMaybeStuck
}

// bookPushAgainURL is where the Calibre plugin is explained.
const bookPushAgainURL = "/devices#calibre-plugin"

// attentionSummary is the line under "Needs your attention": how many Books
// are in each group that needs action, such as "1 to retry · 1 needs a new
// file · 1 stopped".
func attentionSummary(attention []myBooksStatedBook) string {
	var retry, stuck, newFile, blocked, stopped int
	for _, stated := range attention {
		switch stated.State.Group {
		case domain.BookStateRetry:
			retry++
		case domain.BookStateMaybeStuck:
			stuck++
		case domain.BookStateDeadEnd:
			if bookStateNeedsNewFile(stated.State.Condition) {
				newFile++
			} else {
				blocked++
			}
		case domain.BookStateStopped:
			stopped++
		case domain.BookStateFine, domain.BookStateWait, domain.BookStateUnavailable, domain.BookStateUpdates, domain.BookStateDegraded:
		}
	}
	var parts []string
	if retry > 0 {
		parts = append(parts, fmt.Sprintf("%d to retry", retry))
	}
	if stuck > 0 {
		parts = append(parts, fmt.Sprintf("%d may be stuck", stuck))
	}
	if newFile > 0 {
		parts = append(parts, countNoun(newFile, "needs a new file", "need a new file"))
	}
	if blocked > 0 {
		parts = append(parts, fmt.Sprintf("%d blocked", blocked))
	}
	if stopped > 0 {
		parts = append(parts, fmt.Sprintf("%d stopped", stopped))
	}
	return strings.Join(parts, " · ")
}

// updateMention names one Book's update in the updates notice.
func updateMention(stated myBooksStatedBook) string {
	title := myBookDisplayTitle(stated.Book)
	switch stated.State.Condition {
	case domain.ConditionAnalysisUpdate:
		return "a better analysis for " + title
	case domain.ConditionMainTextUpdate:
		return "a new main-text choice for " + title
	case domain.ConditionOutOfDate:
		return "a new analysis for " + title
	case domain.ConditionWithdrawn:
		return title + " withdrawn from the Classical catalog"
	case domain.ConditionReadable, domain.ConditionCoverMissing, domain.ConditionCoverageUnavailable,
		domain.ConditionQueued, domain.ConditionRunning, domain.ConditionPublishing,
		domain.ConditionReanalysing, domain.ConditionNotStarted, domain.ConditionTakingLong,
		domain.ConditionOrphaned, domain.ConditionInterrupted, domain.ConditionPublicationFailed,
		domain.ConditionDownloadFailed, domain.ConditionAnalysisFailed,
		domain.ConditionReanalysisFailed, domain.ConditionContentUnavailable,
		domain.ConditionUnusableFile, domain.ConditionOversizeFile,
		domain.ConditionPushedFileMissing, domain.ConditionNotOnServer,
		domain.ConditionLanguageUnsupported, domain.ConditionAwaitingCatalogUpdate,
		domain.ConditionCatalogUnavailable, domain.ConditionCancelled,
		domain.ConditionReanalysisCancelled:
	}
	return title
}

// updatesNoticeLead is the notice's bold lead: "1 update available:".
func updatesNoticeLead(count int) string {
	return countNoun(count, "update available:", "updates available:")
}

// updatesNoticeText lists every update after the lead, then reassures.
func updatesNoticeText(updates []myBooksStatedBook) string {
	mentions := make([]string, 0, len(updates))
	for _, stated := range updates {
		mentions = append(mentions, updateMention(stated))
	}
	return strings.Join(mentions, ", ") + ". Your progress is kept."
}

// updatesReviewURL is the first updated Book's row on the unfiltered page.
func updatesReviewURL(browse MyBooksBrowseState) string {
	if len(browse.States.Updates) == 0 {
		return readingPath()
	}
	return readingPath() + "#" + myBookRowID(browse.States.Updates[0].Book.Book.ID)
}

// unavailableMention names one Book's reason in the Unavailable notice.
func unavailableMention(stated myBooksStatedBook) string {
	title := myBookDisplayTitle(stated.Book)
	switch stated.State.Condition {
	case domain.ConditionLanguageUnsupported:
		return title + " can't be analysed on this server"
	case domain.ConditionAwaitingCatalogUpdate:
		return title + " is waiting for a catalog update"
	case domain.ConditionCatalogUnavailable:
		return title + " is blocked by the Classical catalog"
	case domain.ConditionReadable, domain.ConditionCoverMissing, domain.ConditionCoverageUnavailable,
		domain.ConditionQueued, domain.ConditionRunning, domain.ConditionPublishing,
		domain.ConditionReanalysing, domain.ConditionNotStarted, domain.ConditionTakingLong,
		domain.ConditionOrphaned, domain.ConditionInterrupted, domain.ConditionPublicationFailed,
		domain.ConditionDownloadFailed, domain.ConditionAnalysisFailed,
		domain.ConditionReanalysisFailed, domain.ConditionContentUnavailable,
		domain.ConditionUnusableFile, domain.ConditionOversizeFile,
		domain.ConditionPushedFileMissing, domain.ConditionNotOnServer,
		domain.ConditionCancelled, domain.ConditionReanalysisCancelled,
		domain.ConditionAnalysisUpdate, domain.ConditionMainTextUpdate,
		domain.ConditionOutOfDate, domain.ConditionWithdrawn:
	}
	return title
}

// unavailableNoticeLead is the notice's bold lead: "1 book can't be prepared:".
func unavailableNoticeLead(count int) string {
	return countNoun(count, "book can't be prepared:", "books can't be prepared:")
}

// unavailableNoticeText lists every Unavailable Book's reason after the lead.
func unavailableNoticeText(books []myBooksStatedBook) string {
	mentions := make([]string, 0, len(books))
	for _, stated := range books {
		mentions = append(mentions, unavailableMention(stated))
	}
	return strings.Join(mentions, ", ") + "."
}

// unavailableNoticeBooks are the Unavailable Books in the active language. The
// notice follows the language filter, unlike the cross-language Updates notice.
func unavailableNoticeBooks(browse MyBooksBrowseState) []myBooksStatedBook {
	var books []myBooksStatedBook
	for _, stated := range browse.States.Unavailable {
		if myBooksBookInLanguage(browse, stated.Book) {
			books = append(books, stated)
		}
	}
	return books
}

// unavailableReviewURL is the first Unavailable Book's row.
func unavailableReviewURL(books []myBooksStatedBook) string {
	if len(books) == 0 {
		return readingPath()
	}
	return readingPath() + "#" + myBookRowID(books[0].Book.Book.ID)
}

// myBooksFilterSegment is one link of the segmented filter.
type myBooksFilterSegment struct {
	Filter myBooksFilter
	Label  string
}

// myBooksFilterSegments are All, then Needs action and Preparing with their
// counts.
func myBooksFilterSegments(browse MyBooksBrowseState) []myBooksFilterSegment {
	return []myBooksFilterSegment{
		{myBooksFilterAll, "All"},
		{myBooksFilterNeedsAction, fmt.Sprintf("Needs action · %d", browse.States.Counts.NeedsAction)},
		{myBooksFilterPreparing, fmt.Sprintf("Preparing · %d", browse.States.Counts.Preparing)},
	}
}

// myBooksNeedsActionPlaceholder is the list heading while the Needs action
// filter is on: the Books themselves are listed in the attention block.
func myBooksNeedsActionPlaceholder(browse MyBooksBrowseState) string {
	return fmt.Sprintf("Needs action · %d (listed above)", browse.States.Counts.NeedsAction)
}

// attentionPrimaryClass styles a recovery as the row's primary button: filled
// for a failure, outlined for a stopped analysis and a failed update, which
// leave the Book calmer.
func attentionPrimaryClass(state domain.BookState) string {
	if state.Group == domain.BookStateStopped || state.Condition == domain.ConditionReanalysisFailed {
		return "button--outline"
	}
	return ""
}

// myBooksFilterName names a filter segment for tests and styling; All has
// no parameter value of its own.
func myBooksFilterName(filter myBooksFilter) string {
	if filter == myBooksFilterAll {
		return "all"
	}
	return string(filter)
}

// myBookRowMargin is a list row's margin: a Preparing row says how its
// preparation is going whatever its Reading status; every other row keeps the
// Reading margin.
func myBookRowMargin(book domain.MyBook, state domain.BookState, now time.Time) myBookMargin {
	if state.Group.Preparing() {
		return myBookEvidenceMargin(book, now)
	}
	return myBookMarginFor(book, now)
}

// myBookOffersStartNow reports a Book waiting with no job and no recovery of
// its own: Start now prepares it through the Retry route.
func myBookOffersStartNow(book domain.MyBook, state domain.BookState) bool {
	return state.Condition == domain.ConditionNotStarted && myBookEvidenceRecovery(book) == ""
}
