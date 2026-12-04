package webapp

import (
	"log"
	"net/http"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyEvidenceView is the Study evidence page of one study language.
type studyEvidenceView struct {
	Language string
	// HasData is whether any Encounter or Lookup exists. A learner with Study
	// progress but no Device reading still sees the empty state.
	HasData bool
	Rows    []studyEvidenceRow
}

// studyEvidenceRow is one table row's slice of the evidence: how often the
// learner met words in it and how often they looked them up.
type studyEvidenceRow struct {
	Label      string
	Encounters int64
	Lookups    int64
	Rate       string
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
		facts, err := h.services.Store.Study.StudyEvidence(r.Context(), owner, language)
		if err != nil {
			log.Printf("mouseion: read Study evidence: %v", err)
			renderStatus(w, r, http.StatusInternalServerError, StudyEvidenceErrorPage(user(r), h.csrf(w, r), language))
			return
		}
		view.HasData = facts.HasData()
		tallies := facts.Tallies()
		for _, row := range domain.StudyEvidenceRows() {
			tally := tallies[row]
			view.Rows = append(view.Rows, studyEvidenceRow{
				Label: studyEvidenceLabel(row), Encounters: tally.Encounters, Lookups: tally.Lookups,
				Rate: studyEvidenceRate(tally),
			})
		}
	}
	render(w, r, StudyEvidencePage(user(r), h.csrf(w, r), view))
}

// studyEvidenceLabel names one row in the page's terms.
func studyEvidenceLabel(row domain.StudyEvidenceRow) string {
	switch row {
	case domain.StudyEvidenceRowInStudy:
		return "In study, not Mature"
	case domain.StudyEvidenceRowMatureShown:
		return "Mature, in a form Study has shown"
	case domain.StudyEvidenceRowMatureNotShown:
		return "Mature, in a form Study has not shown"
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
	return strconv.FormatFloat(float64(tally.Lookups)/float64(tally.Encounters)*100, 'f', 1, 64)
}
