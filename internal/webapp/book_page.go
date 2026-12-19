package webapp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// BookReadingFeedStore tells whether the Reading feed serves a Book: whether it
// has a current Library file. A nil store leaves Book detail without the
// KOReader hint.
type BookReadingFeedStore interface {
	// GetCurrentLibraryFile returns the Book's current Library file, or
	// domain.ErrNotFound when the Reading feed does not list the Book.
	GetCurrentLibraryFile(ctx context.Context, owner, bookID string) (domain.ReadingFeedFile, error)
}

// bookFeedHint is what Book detail says about reading the Book in KOReader.
// It follows the Reading feed: only a Book with a Library file is offered to
// e-readers (doc/design/redesign/HANDOFF.md, Reading feed hint).
type bookFeedHint int

const (
	// bookFeedHintNone says nothing: the Book has no Library file, as for a
	// Classical work or a Catalog Book.
	bookFeedHintNone bookFeedHint = iota
	// bookFeedHintAvailable says the Book arrives through the Reading feed.
	bookFeedHintAvailable
	// bookFeedHintPending says the pushed file is still being acquired.
	bookFeedHintPending
)

// loadBookFeedHint reads whether the Reading feed serves the Book. A pushed
// file still being acquired is not served yet. A failed read is logged and
// shows no hint: the hint is a pointer, and the Book page still serves.
func (h *Handler) loadBookFeedHint(r *http.Request, owner string, book domain.MyBook) bookFeedHint {
	if h.services.Store.ReadingFeed == nil {
		return bookFeedHintNone
	}
	_, err := h.services.Store.ReadingFeed.GetCurrentLibraryFile(r.Context(), owner, book.Book.ID)
	switch {
	case err == nil:
		return bookFeedHintAvailable
	case !errors.Is(err, domain.ErrNotFound):
		log.Printf("mouseion: read the Library file of Book %s: %v", book.Book.ID, err)
		return bookFeedHintNone
	}
	return bookFeedHintFor(book)
}

// bookFeedHintFor is the hint of a Book the feed does not serve: not yet while
// its pushed Library file is being acquired, otherwise none. A failed
// acquisition says why in Analysis instead.
func bookFeedHintFor(book domain.MyBook) bookFeedHint {
	if !book.HasPendingLibraryFile {
		return bookFeedHintNone
	}
	acquisition, _ := book.PendingLibraryFileAcquisition()
	switch acquisition.State {
	case domain.AcquisitionNone, domain.AcquisitionInProgress:
		return bookFeedHintPending
	case domain.AcquisitionEntryMissing, domain.AcquisitionFetchFailed,
		domain.AcquisitionLibraryFileMissing, domain.AcquisitionSourceOversize,
		domain.AcquisitionSourceFormatUnknown, domain.AcquisitionSourceRefused,
		domain.AcquisitionImportFailed:
	}
	return bookFeedHintNone
}

// bookLanguageName is the Book language's English name ("German"), or the
// language tag when it has none.
func bookLanguageName(book domain.MyBook) string {
	return englishLanguageName(book.Book.LanguageTag)
}

// bookPositionSource says where a Reading position came from: "from <Device>"
// for a device report, "from <Device> statistics" for a statistics one.
func bookPositionSource(position *domain.ReadingPosition) string {
	if position.Source == domain.PositionSourceStatistics {
		return "from " + devicePositionName(position) + " statistics"
	}
	return "from " + devicePositionName(position)
}

// localDate is t's Europe/Berlin calendar date, written out.
func localDate(t time.Time) string {
	return t.In(domain.StudyLocation()).Format("January 2, 2006")
}

// localShortDate is t's Europe/Berlin date in the short form a list uses
// ("Dec 3, 2026").
func localShortDate(t time.Time) string {
	return t.In(domain.StudyLocation()).Format("Jan 2, 2006")
}

// localDateTime is t's Europe/Berlin date and time, for a tooltip.
func localDateTime(t time.Time) string {
	return t.In(domain.StudyLocation()).Format("January 2, 2006, 15:04")
}

// bookMatureOccurrencesText is the Mature occurrences out of the analyzable
// ones ("1,234 of 101,603 occurrences"). The caller has checked that coverage is
// ready.
func bookMatureOccurrencesText(book domain.MyBook) string {
	mature := min(max(book.CoverageMatureTokens, 0), book.CoverageTotalTokens)
	return readingCoverageCount(mature) + " of " + readingCoverageCount(book.CoverageTotalTokens) + " occurrences"
}

// bookReadingShareFill is the inline height of a cell's filled part.
func bookReadingShareFill(share int) string {
	return fmt.Sprintf("height:%d%%", min(max(share, 0), 100))
}

// bookReadingShareLabel names the progress row for assistive technology: each
// unit read at all with its share, then how many units are not read. It
// carries what the cells show, so colour is never the only carrier.
func bookReadingShareLabel(view bookReadingShareView) string {
	var read []string
	unread := 0
	for _, unit := range view.Units {
		if unit.Share > 0 {
			read = append(read, fmt.Sprintf("%s %d%%", unit.Title, unit.Share))
		} else {
			unread++
		}
	}
	label := "Reading progress by section: "
	switch {
	case len(read) == 0:
		return label + "no section read yet"
	case unread == 0:
		return label + strings.Join(read, ", ")
	case unread == 1:
		return label + strings.Join(read, ", ") + ", 1 other section not read"
	}
	return label + strings.Join(read, ", ") + fmt.Sprintf(", %d other sections not read", unread)
}

// bookReadingShareRecentLimit is how many of the most recently read units the
// progress card lists under the cells.
const bookReadingShareRecentLimit = 3

// bookReadingShareRecent is the units most recently read, newest first, at
// most limit. A unit never read is not among them.
func bookReadingShareRecent(view bookReadingShareView, limit int) []bookReadingShareUnit {
	var recent []bookReadingShareUnit
	for _, unit := range view.Units {
		if !unit.LastRead.IsZero() {
			recent = append(recent, unit)
		}
	}
	slices.SortStableFunc(recent, func(a, b bookReadingShareUnit) int {
		return b.LastRead.Compare(a.LastRead)
	})
	if len(recent) > limit {
		recent = recent[:limit]
	}
	return recent
}

// bookReadingShareEnds are the titles under the first and last cells, or
// empty when there is a single unit.
func bookReadingShareEnds(view bookReadingShareView) (first, last string) {
	if len(view.Units) < 2 {
		return "", ""
	}
	return view.Units[0].Title, view.Units[len(view.Units)-1].Title
}

// bookReadingDayLabel is a Reading day, YYYY-MM-DD, in a list's short form
// ("Dec 3, 2026").
func bookReadingDayLabel(day string) string {
	parsed, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return parsed.Format("Jan 2, 2006")
}

// bookReadingDayWidth is the inline width of a day's bar: its time against the
// longest day on the page.
func bookReadingDayWidth(days []domain.ReadingDayTime, day domain.ReadingDayTime) string {
	longest := time.Duration(0)
	for _, d := range days {
		longest = max(longest, d.Total)
	}
	if longest <= 0 {
		return percentWidth(0)
	}
	return percentWidth(float64(day.Total) * 100 / float64(longest))
}

// bookAnalysisDotTone is the colour of the Analysis state dot: red when the
// Book needs action, blue while a job is active or an update is offered, green
// once analysed with coverage, otherwise neutral. state is the Book's one
// classification for this render.
func bookAnalysisDotTone(book domain.MyBook, state domain.BookState, coverage comprehensionView) PillTone {
	if state.NeedsAction() {
		return PillRed
	}
	if state.Group == domain.BookStateUpdates {
		return PillBlue
	}
	classification := book.Classification()
	if classification.Job.Active() || book.PendingLibraryFileJob().Active() {
		return PillBlue
	}
	if coverage.Ready {
		return PillGreen
	}
	return PillNeutral
}

// bookAnalysisStateText is the Analysis card's state sentence at now: the
// evidence notes, "Analysed." for an analysed Book with ready coverage and
// nothing else to say, or the fallback when there is no evidence at all.
func bookAnalysisStateText(book domain.MyBook, coverage comprehensionView, now time.Time) string {
	switch evidence := myBookMarginEvidence(book, now); {
	case evidence != "":
		return evidence
	case coverage.Ready:
		return "Analysed."
	}
	return "No analysis evidence for this Book yet."
}

// bookTechnicalDetail is one term of the Analysis card's Technical details.
type bookTechnicalDetail struct {
	Term  string
	Value string
}

// bookAnalysisTechnicalDetails are the stable codes and UTC times behind the
// Analysis card's sentence: the evidence state, analysis phase, latest run,
// failure code, acquisition and preparation states, and the active job. Empty
// values are left out.
func bookAnalysisTechnicalDetails(book domain.MyBook) []bookTechnicalDetail {
	classification := book.Classification()
	details := []bookTechnicalDetail{
		{"Evidence", string(classification.Evidence)},
		{"Analysis phase", string(classification.Phase)},
		{"Latest run", string(classification.Run)},
		{"Failure code", string(classification.FailureCode)},
		{"Acquisition", string(classification.Acquisition.State)},
		{"Preparation", string(classification.Preparation.State)},
	}
	if book.Acquired != nil {
		details = append(details, bookTechnicalDetail{"Analysis run", book.Acquired.AnalysisRunID})
	}
	job := cmp.Or(book.PendingLibraryFileJob(), classification.Job)
	if job.Active() {
		details = append(details, bookTechnicalDetail{"Job", string(job.Kind) + " · " + string(job.State)})
		if !job.Since.IsZero() {
			details = append(details, bookTechnicalDetail{"Job since", job.Since.UTC().Format(time.RFC3339)})
		}
		if job.Orphaned {
			details = append(details, bookTechnicalDetail{"Job runner", "orphaned: no live River job"})
		}
	}
	if book.SnapshotConvention != nil && book.SnapshotConvention.SchemaVersion == domain.ExtractedUnitsSchemaVersionV2 {
		details = append(details, bookTechnicalDetail{"Markup convention", markupConventionDetailValue(book.SnapshotConvention.MatchedConvention)})
	}
	if layout := book.UnmatchedVerseLayout; layout != nil && layout.Judged && layout.Fired {
		details = append(details, bookTechnicalDetail{"Unmatched verse layout", unmatchedVerseLayoutDetailValue(*layout)})
	}
	return slices.DeleteFunc(details, func(detail bookTechnicalDetail) bool { return detail.Value == "" })
}

// unmatchedVerseLayoutDetailValue is the Unmatched verse layout row's value:
// the diagnostic result's S3, S2 and S1 as whole percentages and characters in
// that order (spec #4245, Technical details). Shares are rounded half up.
func unmatchedVerseLayoutDetailValue(result domain.UnmatchedVerseLayoutResult) string {
	return fmt.Sprintf("bare line numbers %d%%, median group %d characters, open endings %d%%",
		wholePercent(result.S3), result.S2, wholePercent(result.S1))
}

// wholePercent rounds a non-negative share to a whole percentage, half up. The
// epsilon covers binary floating-point error on exact halves such as
// 29.0/200.0*100 = 14.499999999999998, which would otherwise round down.
func wholePercent(share float64) int {
	return int(math.Round(share*100 + 1e-9))
}

// markupConventionDetailValue is the Markup convention row's value: Base for
// an empty matched convention, otherwise the identity title-cased with its
// version (ADR 0200 §4).
func markupConventionDetailValue(matched domain.MatchedConvention) string {
	if matched.Identity == "" {
		return "Base"
	}
	return fmt.Sprintf("%s, version %d", cases.Title(language.Und, cases.NoLower).String(matched.Identity), matched.Version)
}

// bookDocumentDigest shortens a Document digest to its first and last eight
// characters ("ec9ea0ac…8fd9fe8d"); a short digest stays whole.
func bookDocumentDigest(digest string) string {
	const keep = 8
	if len(digest) <= 2*keep+1 {
		return digest
	}
	return digest[:keep] + "…" + digest[len(digest)-keep:]
}
