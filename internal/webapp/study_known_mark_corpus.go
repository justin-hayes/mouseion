package webapp

import (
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
// disposition time, for the Corpus page, from the language's held rows: this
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
	back := studyLanguagePath(pageKindCorpus, language)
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

// loadCorpusKnownMarkReceipt adds the one-time notice and Undo offer the
// redirect named to the Corpus page's Marked known list. A notice that came
// with a batch is shown only while the batch's receipt is valid; an unknown,
// foreign or no-longer undoable batch shows no notice, no Undo and no error. A
// failed offer read is logged and offers no Undo: it is never a reason to fail
// the Corpus page.
func (h *Handler) loadCorpusKnownMarkReceipt(r *http.Request, owner, language string, view *studyKnownMarksView) {
	query := r.URL.Query()
	offer, offered, err := h.loadKnownMarkOffer(r.Context(), owner, query.Get(knownBatchParam), language)
	if err != nil {
		log.Printf("mouseion: read Marked known Undo offer for the Corpus page: %v", err)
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
