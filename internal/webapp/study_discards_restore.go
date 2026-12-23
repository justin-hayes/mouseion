package webapp

import (
	"errors"
	"net/http"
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
	returnTo := strings.TrimSpace(r.FormValue("return_to"))
	// A Vocabulary Restore binds to the submitted list the same way a Mark or
	// Unmark does: an invalid, unavailable or stale Vocabulary address restores
	// nothing. A Book detail, absent or other return address keeps the
	// held-page fallback (ADR 0208 §4; components, Word table).
	if _, isVocabulary := safeVocabularyBack(returnTo, language); isVocabulary {
		if _, _, refusal := h.vocabularyBackCheck(r, language, returnTo); refusal != nil {
			renderStatus(w, r, refusal.status, KnownMarkRefusedPage(user(r), h.csrf(w, r), *refusal))
			return
		}
	}
	if err := h.services.Store.Study.RestoreStudyDiscard(r.Context(), owner, id, h.now()); err != nil && !errors.Is(err, domain.ErrNotFound) {
		fail(w, err)
		return
	}
	// The Vocabulary page names itself in return_to so the learner lands back
	// on it; an old Book detail form and any other form land on the held page's
	// Discarded section (ADR 0208 §4, §5).
	back := safeStudyDiscardReturnTo(returnTo, language)
	redirect(w, r, back)
}

// safeStudyDiscardReturnTo is where Restore returns: the language's Vocabulary
// page when return_to names one, otherwise the held page's Discarded section,
// so an old Book detail address gets the same fallback. Another language's or
// another page's address is refused so return_to is never an open redirect.
func safeStudyDiscardReturnTo(raw, language string) string {
	if back, ok := safeVocabularyBack(raw, language); ok {
		return back
	}
	return studyLanguagePath(pageKindCorpusHeld, language) + "#" + studyDiscardsFragment
}
