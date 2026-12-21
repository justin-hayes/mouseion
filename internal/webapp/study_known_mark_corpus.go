package webapp

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyKnownMarksFragment is the anchor of the Corpus page's Marked known words
// section (ADR 0206 §9).
const studyKnownMarksFragment = "study-known-marks-heading"

// studyKnownMarkBulkFormID is the id of the Corpus page's bulk Unmark form.
// Each row checkbox names it with its form attribute, so the list keeps each
// row's own Unmark form without nesting forms.
const studyKnownMarkBulkFormID = "study-known-mark-bulk"

// studyKnownMarkRow is one Marked known word on the Corpus page: its headword
// and part of speech, the row key its Unmark form posts, and the labels of its
// Unmark and checkbox controls.
type studyKnownMarkRow struct {
	ID, Headword, PartOfSpeech, Word string
	UnmarkLabel, SelectLabel         string
}

// studyKnownMarksView is the Corpus page's Marked known words list and its
// one-time result notice and Undo offer. LoadFailed means the read failed, so
// the list is unknown and must not read as empty.
type studyKnownMarksView struct {
	Rows       []studyKnownMarkRow
	LoadFailed bool
	Notice     string
	Offer      *bookKnownMarkOffer
}

// studyKnownMarkRows lists the language's Marked known words, newest first by
// disposition time, for the Corpus page. ListStudyDiscards returns both
// Discarded and Marked known rows oldest first; this filters to Marked known
// and sorts by disposition time, breaking a tie on the row id so the order is
// deterministic. A failed read is returned to the caller, which shows the list
// as not loaded: Concordance never fails because of it.
func (h *Handler) studyKnownMarkRows(ctx context.Context, owner, language string) ([]studyKnownMarkRow, error) {
	discards, err := h.services.Store.Study.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	marked := domain.StudyKnownMarksOnly(discards)
	slices.SortFunc(marked, func(a, b domain.StudyDiscard) int {
		if order := b.DispositionAt.Compare(a.DispositionAt); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	rows := make([]studyKnownMarkRow, 0, len(marked))
	for _, mark := range marked {
		headword, partOfSpeech := studyDiscardName(language, mark.StudyItem)
		rows = append(rows, studyKnownMarkRow{
			ID: mark.ID, Headword: headword, PartOfSpeech: partOfSpeech,
			Word:        browseRowKey(mark.UPOS, mark.CanonicalLemma, mark.LexicalDiscriminator),
			UnmarkLabel: "Unmark " + headword + " (" + partOfSpeech + ")",
			SelectLabel: "Select " + headword + " (" + partOfSpeech + ")",
		})
	}
	return rows, nil
}

// corpusKnownMarks reads the language's Marked known words for the Corpus page.
// A failed read is logged and marks the list as not loaded, so the page says so
// instead of showing it empty: it is never a reason to fail the page.
func (h *Handler) corpusKnownMarks(ctx context.Context, owner, language string) *studyKnownMarksView {
	if language == "" {
		return nil
	}
	rows, err := h.studyKnownMarkRows(ctx, owner, language)
	if err != nil {
		log.Printf("mouseion: read Marked known items for the Corpus page: %v", err)
		return &studyKnownMarksView{LoadFailed: true}
	}
	return &studyKnownMarksView{Rows: rows}
}

// studyKnownMarksBack is the Corpus page address the Marked known words
// section's forms return to, with its section anchor.
func studyKnownMarksBack(language string) string {
	return studyLanguagePath(pageKindCorpus, language) + "#" + studyKnownMarksFragment
}

// corpusKnownMarkBack is the Corpus page's current address at the Marked known
// words section, without the one-time notice and batch parameters, so Undo
// returns to the section. The query stays before the fragment.
func corpusKnownMarkBack(r *http.Request, language string) string {
	query := r.URL.Query()
	query.Del(knownBatchParam)
	query.Del("message")
	back := r.URL.Path
	if _, ok := safeCorpusKnownMarkBack(back); !ok {
		back = studyLanguagePath(pageKindCorpus, language)
	}
	if encoded := query.Encode(); encoded != "" {
		back += "?" + encoded
	}
	return back + "#" + studyKnownMarksFragment
}

// safeCorpusKnownMarkBack reads a Corpus page address: a local /{language}/corpus
// or /{language}/corpus/concordance path with an optional query and at most the
// Marked known words fragment, so a back field is never an open redirect or a
// link to another page.
func safeCorpusKnownMarkBack(raw string) (string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.User != nil || parsed.RawPath != "" {
		return "", false
	}
	if parsed.Fragment != "" && parsed.Fragment != studyKnownMarksFragment {
		return "", false
	}
	parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	language := parts[0]
	validPath := len(parts) == 2 || (len(parts) == 3 && parts[2] == "concordance")
	if !validPath || parts[1] != "corpus" || language == "" || language == "." || language == ".." ||
		strings.ContainsAny(language, "?#\\") || !strings.HasPrefix(parsed.Path, "/") {
		return "", false
	}
	return parsed.String(), true
}

// corpusKnownMarksPage is the Corpus page's Marked known list with the one-time
// notice and Undo offer the redirect named. An unknown, foreign or no-longer
// undoable batch offers no Undo and no error. A failed offer read is logged and
// offers no Undo, as a failed list read marks the list not loaded: it is never
// a reason to fail the Corpus page.
func (h *Handler) corpusKnownMarksPage(r *http.Request, ctx context.Context, owner, language string) *studyKnownMarksView {
	view := h.corpusKnownMarks(ctx, owner, language)
	if view == nil {
		return nil
	}
	query := r.URL.Query()
	view.Notice = query.Get("message")
	offer, offered, err := h.loadKnownMarkOffer(r.Context(), owner, query.Get(knownBatchParam), language)
	if err != nil {
		log.Printf("mouseion: read Marked known Undo offer for the Corpus page: %v", err)
		return view
	}
	if offered {
		offer.Back = corpusKnownMarkBack(r, language)
		view.Offer = &offer
		if view.Notice == "" {
			view.Notice = offer.Notice
		}
	}
	return view
}
