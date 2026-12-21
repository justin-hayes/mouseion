package webapp

import (
	"cmp"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyEvidenceView is the Study evidence page of one study language.
type studyEvidenceView struct {
	Language string
	// HasEvents is whether any Encounter or Lookup exists. The first table is
	// unavailable without it, even when the review log has history.
	HasEvents bool
	// HasReviews is whether the review log holds any history. The Again-rate
	// table and readiness are unavailable without it, even when Device reading
	// exists.
	HasReviews bool
	Rows       []studyEvidenceRow
	// AgainRows is the second table's two rows: Mature reviews with a Review
	// context and with the introducing sentence.
	AgainRows []studyEvidenceAgainRow
	// Readiness is the share of Mature reviews since D1 that used a Review
	// context.
	Readiness studyEvidenceReadiness
	// WaitingWords is how many new words wait for a sentence in Read text.
	// The line is hidden at zero (spec #3349).
	WaitingWords int
	// KnownMarks are the language's remaining mark and unmark events, newest
	// first (ADR 0206 §11). The table is hidden without any.
	KnownMarks []studyEvidenceKnownMarkRow
}

// studyEvidenceKnownMarkRow is one mark or unmark event: the word, what
// happened and when.
type studyEvidenceKnownMarkRow struct {
	Headword, PartOfSpeech, Label string
	At                            time.Time
}

// studyEvidenceRow is one table row's slice of the evidence: how often the
// learner met words in it and how often they looked them up.
type studyEvidenceRow struct {
	Label      string
	Encounters int64
	Lookups    int64
	Rate       string
}

// studyEvidenceAgainRow is one Again-rate row: the reviews in it, how many were
// answered Again, and the rate.
type studyEvidenceAgainRow struct {
	Label   string
	Reviews int64
	Again   int64
	Rate    string
}

// studyEvidenceReadiness is the again-rate table's readiness line. Share is a
// dash when no Mature review qualifies.
type studyEvidenceReadiness struct {
	Used, Qualifying int64
	Share            string
}

// studyEvidence serves /{language}/study/evidence: Lookups per 100 Encounters
// by the word's Study state when it was met (spec #3261). It is a pure read
// worked out from current analyses, Read spans and Lookups, and the append-only
// Study history; it writes nothing. A failed read shows an understandable error
// with the next step, never the internal error text.
func (h *Handler) studyEvidence(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, _ := activeStudyLanguageForContext(r.Context())
	view := studyEvidenceView{Language: language}
	if h.services.StudyAvailable(language) {
		if _, err := h.ensureStudyDayPlan(r.Context(), owner, language, h.now()); err != nil {
			fail(w, err)
			return
		}
		facts, err := h.services.Store.Study.StudyEvidence(r.Context(), owner, language)
		if err != nil {
			log.Printf("mouseion: read Study evidence: %v", err)
			renderStatus(w, r, http.StatusInternalServerError, StudyEvidenceErrorPage(user(r), h.csrf(w, r), language))
			return
		}
		view.HasEvents = facts.HasData()
		view.HasReviews = facts.HasReviewData()
		view.WaitingWords = facts.WaitingWords
		view.KnownMarks = studyEvidenceKnownMarkRows(language, facts.Histories)
		tallies := facts.Tallies()
		for _, row := range domain.StudyEvidenceRows() {
			tally := tallies[row]
			view.Rows = append(view.Rows, studyEvidenceRow{
				Label: studyEvidenceLabel(row), Encounters: tally.Encounters, Lookups: tally.Lookups,
				Rate: studyEvidenceRate(tally),
			})
		}
		contextTallies, readiness := facts.ContextTallies()
		for _, row := range domain.StudyEvidenceContextRows() {
			tally := contextTallies[row]
			view.AgainRows = append(view.AgainRows, studyEvidenceAgainRow{
				Label: studyEvidenceContextLabel(row), Reviews: tally.Reviews, Again: tally.Again,
				Rate: studyEvidenceAgainRate(tally),
			})
		}
		view.Readiness = studyEvidenceReadiness{Used: readiness.Used, Qualifying: readiness.Qualifying, Share: "—"}
		if share, ok := readiness.Share(); ok {
			view.Readiness.Share = studyEvidencePercent(share)
		}
	}
	render(w, r, StudyEvidencePage(user(r), h.csrf(w, r), view))
}

// studyEvidenceKnownMarkRows lists every word's mark and unmark events, newest
// first; events at the same moment keep a stable order by word.
func studyEvidenceKnownMarkRows(language string, histories map[domain.StudyItem]domain.StudyEvidenceHistory) []studyEvidenceKnownMarkRow {
	type event struct {
		item domain.StudyItem
		mark domain.StudyEvidenceKnownMark
	}
	var events []event
	for item, history := range histories {
		for _, mark := range history.KnownMarks {
			events = append(events, event{item: item, mark: mark})
		}
	}
	slices.SortStableFunc(events, func(a, b event) int {
		return cmp.Or(
			b.mark.At.Compare(a.mark.At),
			cmp.Compare(a.item.CanonicalLemma, b.item.CanonicalLemma),
			cmp.Compare(a.item.UPOS, b.item.UPOS),
			cmp.Compare(a.item.LexicalDiscriminator, b.item.LexicalDiscriminator),
		)
	})
	rows := make([]studyEvidenceKnownMarkRow, 0, len(events))
	for _, event := range events {
		headword, partOfSpeech := studyDiscardName(language, event.item)
		rows = append(rows, studyEvidenceKnownMarkRow{
			Headword: headword, PartOfSpeech: partOfSpeech, Label: studyEvidenceKnownMarkLabel(event.mark), At: event.mark.At,
		})
	}
	return rows
}

// studyEvidenceKnownMarkLabel names one mark or unmark event (ADR 0206 §11).
func studyEvidenceKnownMarkLabel(mark domain.StudyEvidenceKnownMark) string {
	switch {
	case mark.Action == domain.StudyKnownMarkActionUnmark:
		return "Unmarked"
	case mark.ReplacedDiscard:
		return "Marked known (was Discarded)"
	default:
		return "Marked known"
	}
}

// studyEvidenceLabel names one row in the page's terms.
func studyEvidenceLabel(row domain.StudyEvidenceRow) string {
	switch row {
	case domain.StudyEvidenceRowNotInStudy:
		return "Not in study"
	case domain.StudyEvidenceRowInStudy:
		return "In study, not Mature"
	case domain.StudyEvidenceRowMatureShown:
		return "Mature, in a form Study has shown"
	case domain.StudyEvidenceRowMatureDistinctNotShown:
		return "Mature, in a Distinct form Study has not shown"
	case domain.StudyEvidenceRowMatureOtherNotShown:
		return "Mature, in another form Study has not shown"
	default:
		return "Not in study"
	}
}

// studyEvidenceRate is Lookups per 100 Encounters, or a dash when the state has
// no Encounters to divide by.
func studyEvidenceRate(tally domain.StudyEvidenceTally) string {
	if tally.Encounters == 0 {
		return "—"
	}
	return studyEvidencePercent(float64(tally.Lookups) / float64(tally.Encounters) * 100)
}

// studyEvidenceContextLabel names one Again-rate row in the page's terms.
func studyEvidenceContextLabel(row domain.StudyEvidenceContextRow) string {
	switch row {
	case domain.StudyEvidenceContextReview:
		return "With a Review context"
	case domain.StudyEvidenceContextIntroducing:
	}
	return "With the introducing sentence"
}

// studyEvidenceAgainRate is the row's Again share as a percentage, or a dash
// when it has no reviews.
func studyEvidenceAgainRate(tally domain.StudyEvidenceContextTally) string {
	rate, ok := tally.AgainRate()
	if !ok {
		return "—"
	}
	return studyEvidencePercent(rate)
}

// studyEvidencePercent formats a share with one decimal, as the page's rates
// show it.
func studyEvidencePercent(percent float64) string {
	return strconv.FormatFloat(percent, 'f', 1, 64)
}
