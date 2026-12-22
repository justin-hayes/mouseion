package webapp

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyDiscardsFragment is the anchor of the held page's Discarded section.
const studyDiscardsFragment = "study-discards-heading"

// studyDiscardRow is one Discarded item on the held page: its headword and
// part of speech, and the label of its Restore control, which names the item.
type studyDiscardRow struct {
	ID, Headword, PartOfSpeech, RestoreLabel string
}

// studyDiscardsView is the held page's Discarded list. LoadFailed means the
// read failed, so the list is unknown and must not read as empty.
type studyDiscardsView struct {
	Rows       []studyDiscardRow
	LoadFailed bool
}

// studyDiscardRows lists the language's Discarded items, oldest first, for the
// held page, from the language's held rows: Marked known rows are left out
// (ADR 0206 §11).
func studyDiscardRows(language string, held []domain.StudyDiscard) []studyDiscardRow {
	discards := domain.StudyDiscardsOnly(held)
	rows := make([]studyDiscardRow, 0, len(discards))
	for _, discard := range discards {
		headword, partOfSpeech := studyDiscardName(language, discard.StudyItem)
		rows = append(rows, studyDiscardRow{ID: discard.ID, Headword: headword, PartOfSpeech: partOfSpeech, RestoreLabel: "Restore " + headword + " (" + partOfSpeech + ")"})
	}
	return rows
}

// restoreStudyDiscard deletes a Discarded item's discard so Study may offer it
// again (ADR 0146 §8): an item never in study is a new-word candidate again, and
// an item that kept its Study progress resumes with its due time moved later by
// the time it was discarded. A discard that is missing, of another learner or of
// another language is not found; a second tap lands back on the current list.
func (h *Handler) restoreStudyDiscard(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	owner, id := user(r).ID, r.PathValue("id")
	discards, err := h.services.Store.Study.ListStudyDiscards(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	found := false
	for _, discard := range domain.StudyDiscardsOnly(discards) {
		found = found || discard.ID == id
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	if err := h.services.Store.Study.RestoreStudyDiscard(r.Context(), owner, id, h.now()); err != nil && !errors.Is(err, domain.ErrNotFound) {
		fail(w, err)
		return
	}
	// Book detail posts the same form and names its own page in return_to, so
	// the learner lands back on it; the Vocabulary page does the same. Any
	// other form lands on the held page's Discarded section (ADR 0208 §4).
	back := safeStudyDiscardReturnTo(r.FormValue("return_to"), language)
	redirect(w, r, back)
}

// safeStudyDiscardReturnTo is where Restore returns: the Book detail page or
// the language's Vocabulary page when return_to names one, otherwise the held
// page's Discarded section. Another language's or another page's address is
// refused so return_to is never an open redirect.
func safeStudyDiscardReturnTo(raw, language string) string {
	if len(raw) > len("/books/") && strings.HasPrefix(raw, "/books/") && !strings.ContainsAny(raw[len("/books/"):], "/?#\\") {
		return raw
	}
	parsed, err := url.Parse(raw)
	if err == nil && !parsed.IsAbs() && parsed.Host == "" && parsed.User == nil && parsed.RawPath == "" &&
		parsed.Fragment == "" && parsed.Path == "/"+language+"/corpus/vocabulary" {
		return parsed.String()
	}
	return studyLanguagePath(pageKindCorpusHeld, language) + "#" + studyDiscardsFragment
}
