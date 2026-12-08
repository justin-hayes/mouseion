package webapp

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyBatchParam and studyBatchDone mark the Today a grade or an Already-known
// answer returns to when that answer completed the current New-word batch, so
// Today shows the batch summary once.
const (
	studyBatchParam = "batch"
	studyBatchDone  = "done"
)

// studyBatchProgressView is where the card shown stands in the current
// New-word batch: one segment per word of the batch, the answered ones first.
// Current is true when the card is a word of the batch not yet answered, so
// its segment is the one in progress; a repeat of an answered word has none.
type studyBatchProgressView struct {
	Total, Answered int
	Current         bool
}

// studyBatchProgressOf is the batch progress of the card whose word is
// progressID, or nil when the card is not a word of the current batch: a
// review of an earlier day has no batch.
func studyBatchProgressOf(progress []domain.StudyProgress, progressID string, now time.Time) *studyBatchProgressView {
	view := studyBatchProgressView{}
	found := false
	for _, item := range domain.StudyCurrentBatch(progress, now) {
		view.Total++
		if item.Graded() {
			view.Answered++
		}
		if item.ID == progressID {
			found, view.Current = true, !item.Graded()
		}
	}
	if !found {
		return nil
	}
	return &view
}

// studyBatchSegment is one word's segment of the batch progress.
type studyBatchSegment struct {
	Answered, Current bool
}

// Segments are the batch's segments in order: the answered words, then the
// word in progress, then the rest.
func (p studyBatchProgressView) Segments() []studyBatchSegment {
	segments := make([]studyBatchSegment, p.Total)
	for i := range segments {
		segments[i] = studyBatchSegment{Answered: i < p.Answered, Current: p.Current && i == p.Answered}
	}
	return segments
}

// Label is the progress in words, "Word 4 of 10" on a new card and "3 of 10
// answered" on a repeat; Short is its compact form, "4 / 10" or "3 / 10".
func (p studyBatchProgressView) Label() string {
	if p.Current {
		return fmt.Sprintf("Word %d of %d", p.Answered+1, p.Total)
	}
	return fmt.Sprintf("%d of %d answered", p.Answered, p.Total)
}

func (p studyBatchProgressView) Short() string {
	if p.Current {
		return fmt.Sprintf("%d / %d", p.Answered+1, p.Total)
	}
	return fmt.Sprintf("%d / %d", p.Answered, p.Total)
}

// studyBatchSummaryView is the end of a New-word batch: how many words and
// Idioms it added to study, and how each was first answered.
type studyBatchSummaryView struct {
	Words, Idioms              int
	Again, GotIt, AlreadyKnown int
}

// Heading is "10 words added to your study", naming words and Idioms each.
func (s studyBatchSummaryView) Heading() string {
	return studyKindsText(s.Words, s.Idioms, "", "", "added to your study", "added to your study")
}

// loadStudyBatchSummary shows the summary of the current batch on the Today an
// answer that completed it returns to (studyBatchDone), once every word of the
// batch is answered. A word's first answer is the first grade of its review
// log; a word answered with no grade logged was answered Already known, which
// is never a grade.
func (h *Handler) loadStudyBatchSummary(r *http.Request, owner string, progress []domain.StudyProgress, now time.Time, view *studyPageView) error {
	if r.URL.Query().Get(studyBatchParam) != studyBatchDone {
		return nil
	}
	batch := domain.StudyCurrentBatch(progress, now)
	summary := studyBatchSummaryView{}
	for _, item := range batch {
		if !item.Graded() {
			return nil
		}
		if item.IsIdiom() {
			summary.Idioms++
		} else {
			summary.Words++
		}
		logs, err := h.services.Store.Study.ListStudyReviewLog(r.Context(), owner, item.ID)
		if err != nil {
			return err
		}
		switch {
		case len(logs) == 0:
			summary.AlreadyKnown++
		case logs[0].Grade == domain.StudyGradeAgain:
			summary.Again++
		default:
			summary.GotIt++
		}
	}
	if len(batch) > 0 {
		view.Summary = &summary
	}
	return nil
}

// studyAnswerBack is the Today an answer to the word returns to: with the batch
// summary when the answer completes the current batch.
func studyAnswerBack(back string, progress []domain.StudyProgress, progressID string, now time.Time) string {
	if domain.StudyBatchCompletedBy(progress, progressID, now) {
		return studyBackWith(back, studyBatchParam+"="+studyBatchDone)
	}
	return back
}

// studyFocused reports whether Today is the Study session: a card, the card
// just reported, the batch summary, or a New-word batch offer still awaiting an
// answer, in the focus layout without the main navigation. Today with no card
// to answer keeps the ordinary page, and a declined batch lands there under the
// finished line so it stays takeable.
func studyFocused(view studyPageView) bool {
	return view.Available && (view.Summary != nil || view.Reported != nil || view.Card != nil || studyOfferOnly(view))
}

// studyOfferOnly reports Today's New-word batch offer with no card to answer:
// the reviews are done and an undecided batch is offered. It takes the focus
// layout like the batch it leads into. A batch the learner declined is not one:
// it stays offered on the ordinary finished page. So does a run whose turn is
// over by a declined batch, which shows its handoff.
func studyOfferOnly(view studyPageView) bool {
	return view.Available && view.Summary == nil && view.Reported == nil && view.Card == nil &&
		view.Finished && view.Offer > 0 && !view.OfferDeclined && (!view.Run.On || !view.TodayDone)
}

// studySessionLabel is the label of the header's segmented progress: "Done"
// on the summary, the batch progress on a card of the batch.
func studySessionLabel(view studyPageView) string {
	if view.Summary != nil {
		return "Done"
	}
	if view.Batch != nil {
		return view.Batch.Label()
	}
	return ""
}

// studyKeepGoingLink reports whether Today's finished view offers Keep going:
// Today is Done, the language still takes reviews, and this is not a Study
// run's turn (ADR 0164 decision 1 and decision 7).
func studyKeepGoingLink(view studyPageView) bool {
	if !view.Available || !view.TodayDone || view.Run.On {
		return false
	}
	return view.Status == domain.StudyStatusAcquiring || view.Status == domain.StudyStatusMaintaining
}

// capitalized is text with its first letter upper-cased: "Noun" from "noun".
func capitalized(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if first == utf8.RuneError {
		return text
	}
	return string(unicode.ToUpper(first)) + text[size:]
}

// studyDiscardParts are the headword and part of speech the Never study
// control names; both are empty where it is not offered.
func studyDiscardParts(language string, progress domain.StudyProgress) (headword, partOfSpeech string) {
	if studyDiscardLabel(language, progress) == "" {
		return "", ""
	}
	return studyDiscardName(language, progress.StudyItem)
}

// studyReportWordLabel is the Wrong-word choice's question, naming the word the
// card marks.
func studyReportWordLabel(headword string) string {
	if strings.TrimSpace(headword) == "" {
		return "The highlighted word is a different word here"
	}
	return "The highlighted word isn't " + headword
}
