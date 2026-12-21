package webapp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyDiscardRow is one Discarded item on the Corpus page: its headword and
// part of speech, and the label of its Restore control, which names the item.
type studyDiscardRow struct {
	ID, Headword, PartOfSpeech, RestoreLabel string
}

// studyDiscardsView is the Corpus page's Discarded list. LoadFailed means the
// read failed, so the list is unknown and must not read as empty.
type studyDiscardsView struct {
	Rows       []studyDiscardRow
	LoadFailed bool
}

// studyDiscardRows lists the language's Discarded items, oldest first, for the
// Corpus page. A failed read is returned to the
// caller, which shows the list as not loaded: Concordance never fails because
// of it.
func (h *Handler) studyDiscardRows(ctx context.Context, owner, language string) ([]studyDiscardRow, error) {
	discards, err := h.services.Store.Study.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	discards = domain.StudyDiscardsOnly(discards)
	rows := make([]studyDiscardRow, 0, len(discards))
	for _, discard := range discards {
		headword, partOfSpeech := studyDiscardName(language, discard.StudyItem)
		rows = append(rows, studyDiscardRow{ID: discard.ID, Headword: headword, PartOfSpeech: partOfSpeech, RestoreLabel: "Restore " + headword + " (" + partOfSpeech + ")"})
	}
	return rows, nil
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
	// the learner lands back on it; any other form lands on the Corpus page.
	back := studyLanguagePath(pageKindCorpus, language)
	if returnTo := r.FormValue("return_to"); len(returnTo) > len("/books/") && strings.HasPrefix(returnTo, "/books/") && !strings.ContainsAny(returnTo[len("/books/"):], "/?#\\") {
		back = returnTo
	}
	redirect(w, r, back)
}
