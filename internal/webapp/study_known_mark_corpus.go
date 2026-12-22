package webapp

import (
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyKnownMarksFragment is the anchor of the held page's Marked known words
// section (ADR 0206 §9).
const studyKnownMarksFragment = "study-known-marks-heading"

// studyKnownMarkBulkFormID is the id of the held page's bulk Unmark form.
// Each row checkbox names it with its form attribute, so the list keeps each
// row's own Unmark form without nesting forms.
const studyKnownMarkBulkFormID = "study-known-mark-bulk"

// studyKnownMarkRow is one Marked known word on the held page: its headword
// and part of speech, the row key its Unmark form posts, and the labels of its
// Unmark and checkbox controls.
type studyKnownMarkRow struct {
	ID, Headword, PartOfSpeech, Word string
	UnmarkLabel, SelectLabel         string
}

// studyKnownMarksView is the held page's Marked known words list and its
// one-time result notice and Undo offer. LoadFailed means the read failed, so
// the list is unknown and must not read as empty.
type studyKnownMarksView struct {
	Rows       []studyKnownMarkRow
	LoadFailed bool
	Notice     string
	Offer      *bookKnownMarkOffer
}

// studyKnownMarkRows lists the language's Marked known words, newest first by
// disposition time, for the held page, from the language's held rows: this
// filters to Marked known and sorts by disposition time, breaking a tie on the
// row id so the order is deterministic.
func studyKnownMarkRows(language string, held []domain.StudyDiscard) []studyKnownMarkRow {
	marked := domain.StudyKnownMarksOnly(held)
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
	return rows
}

// studyKnownMarksBack is the held page address the Marked known words
// section's forms return to, with its section anchor.
func studyKnownMarksBack(language string) string {
	return studyLanguagePath(pageKindCorpusHeld, language) + "#" + studyKnownMarksFragment
}

// corpusKnownMarkBack is the held page's current address at the Marked known
// words section, without the one-time notice and batch parameters, so Undo
// returns to the section. The query stays before the fragment.
func corpusKnownMarkBack(r *http.Request, language string) string {
	query := r.URL.Query()
	query.Del(knownBatchParam)
	query.Del("message")
	back := studyLanguagePath(pageKindCorpusHeld, language)
	if encoded := query.Encode(); encoded != "" {
		back += "?" + encoded
	}
	return back + "#" + studyKnownMarksFragment
}

// safeCorpusKnownMarkBack reads a held page address: a local
// /{language}/corpus/held path in the submitted language with a readable
// optional query and at most the Marked known words fragment, so a back field
// is never an open redirect, a wrong-language list or a malformed query. The
// former Corpus and Concordance addresses are refused.
func safeCorpusKnownMarkBack(raw, language string) (string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.User != nil || parsed.RawPath != "" {
		return "", false
	}
	if parsed.Fragment != "" && parsed.Fragment != studyKnownMarksFragment {
		return "", false
	}
	if _, err := url.ParseQuery(parsed.RawQuery); err != nil {
		return "", false
	}
	parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	pathLanguage := parts[0]
	validPath := len(parts) == 3 && parts[1] == "corpus" && parts[2] == "held"
	if !validPath || pathLanguage == "" || pathLanguage != language || pathLanguage == "." || pathLanguage == ".." ||
		strings.ContainsAny(pathLanguage, "?#\\") || !strings.HasPrefix(parsed.Path, "/") {
		return "", false
	}
	return parsed.String(), true
}

// loadCorpusKnownMarkReceipt adds the one-time notice and Undo offer the
// redirect named to the held page's Marked known list. A notice that came
// with a batch is shown only while the batch's receipt is valid; an unknown,
// foreign or no-longer undoable batch shows no notice, no Undo and no error. A
// failed offer read is logged and offers no Undo: it is never a reason to fail
// the held page.
func (h *Handler) loadCorpusKnownMarkReceipt(r *http.Request, owner, language string, view *studyKnownMarksView) {
	query := r.URL.Query()
	offer, offered, err := h.loadKnownMarkOffer(r.Context(), owner, query.Get(knownBatchParam), language)
	if err != nil {
		log.Printf("mouseion: read Marked known Undo offer for the held page: %v", err)
	}
	view.Notice = knownMarkReceiptNotice(query, offered)
	if offered {
		offer.Back = corpusKnownMarkBack(r, language)
		view.Offer = &offer
		if view.Notice == "" {
			view.Notice = offer.Notice
		}
	}
}
