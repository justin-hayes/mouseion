package webapp

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// bookLookupsPageSize is how many Lookups one page of Book detail lists.
const bookLookupsPageSize = 20

// BookLookupsStore lists the Lookups the KOReader plugin sent for a Book's
// linked digests. A nil store leaves Book detail without the Lookups section.
type BookLookupsStore interface {
	// BookLookups lists the owner's Book's Lookups, newest first: limit of them
	// after skipping offset, and whether more follow.
	BookLookups(ctx context.Context, owner, bookID string, offset, limit int) (domain.BookLookupsPage, error)
}

// bookLookupsView is one page of a Book's Lookups.
type bookLookupsView struct {
	Page domain.BookLookupsPage
	// Number is the 1-based page number.
	Number int
	// BookID builds the previous and next links.
	BookID string
	// Language is the Book's language, which the frequency floor reads.
	Language string
	// TooRare lists the resolved identities on the page that are below the Study
	// frequency floor and not in study (ADR 0160).
	TooRare map[domain.StudyItem]bool
	// Failed is set when the Lookups could not be read, so the section says so
	// instead of the whole Book page failing.
	Failed bool
}

// tooRare reports whether the resolved identity is below the Study frequency
// floor and not in study, so the Lookups list marks it (ADR 0160).
func (v bookLookupsView) tooRare(identity *domain.LookupIdentity) bool {
	if identity == nil {
		return false
	}
	return v.TooRare[domain.WordItem(v.Language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)]
}

// bookLookupTooRareTitle is the badge's title, naming the Book's language: the
// floor is a language-wide frequency (ADR 0160).
func bookLookupTooRareTitle(language string) string {
	return "Used less than about once per million words of " + englishLanguageName(language)
}

// maxBookLookupsPage bounds the page number so its offset cannot overflow.
const maxBookLookupsPage = 1_000_000

// bookLookupsPageNumber is the 1-based page the lookups query parameter names:
// 1 for a missing, malformed or non-positive value, and no more than
// maxBookLookupsPage.
func bookLookupsPageNumber(value string) int {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return 1
	}
	return min(n, maxBookLookupsPage)
}

// loadBookLookups reads the page of the Book's Lookups the request names with
// the lookups query parameter. It is empty when the store is absent or the Book
// has no Lookups, so the section shows nothing. A failed read is logged and
// marks the view Failed: the Lookups are a signal, and the Book page still
// serves.
func (h *Handler) loadBookLookups(r *http.Request, owner, bookID, language string) bookLookupsView {
	if h.services.Store.Lookups == nil {
		return bookLookupsView{}
	}
	number := bookLookupsPageNumber(r.URL.Query().Get("lookups"))
	page, err := h.services.Store.Lookups.BookLookups(r.Context(), owner, bookID, (number-1)*bookLookupsPageSize, bookLookupsPageSize)
	if err != nil {
		log.Printf("mouseion: list Lookups of Book %s: %v", bookID, err)
		return bookLookupsView{BookID: bookID, Failed: true}
	}
	view := bookLookupsView{Page: page, Number: number, BookID: bookID, Language: language}
	h.markTooRareLookups(r.Context(), owner, language, &view)
	return view
}

// recentLookupsLimit is how many of the Current reading's Lookups Reading shows.
const recentLookupsLimit = 5

// loadRecentLookups reads the Book's newest Lookups for Reading's panel. It is
// empty when the store is absent or the Book has none. A failed read is logged
// and marks the view Failed, so Reading still serves.
func (h *Handler) loadRecentLookups(ctx context.Context, owner, bookID, language string) bookLookupsView {
	if h.services.Store.Lookups == nil || bookID == "" {
		return bookLookupsView{}
	}
	page, err := h.services.Store.Lookups.BookLookups(ctx, owner, bookID, 0, recentLookupsLimit)
	if err != nil {
		log.Printf("mouseion: list recent Lookups of Book %s: %v", bookID, err)
		return bookLookupsView{BookID: bookID, Failed: true}
	}
	return bookLookupsView{Page: page, Number: 1, BookID: bookID, Language: language}
}

// markTooRareLookups marks the resolved words below the Study frequency floor
// that are not in study (ADR 0160). It reads Corpus forms only for the page's
// identities, and the learner's progress only when some word is below the floor;
// a failed read leaves the section serving without the marks.
func (h *Handler) markTooRareLookups(ctx context.Context, owner, language string, view *bookLookupsView) {
	table := h.studyFrequencyTable(language)
	if table == nil || h.services.Store.Study == nil {
		return
	}
	identities := bookLookupIdentities(view.Page.Lookups, language)
	if len(identities) == 0 {
		return
	}
	forms, err := h.services.Store.Study.ListStudyFrequencyForms(ctx, owner, language, identities)
	if err != nil {
		log.Printf("mouseion: read the Study frequency forms of Book %s Lookups: %v", view.BookID, err)
		return
	}
	tooRare := make([]domain.StudyItem, 0, len(identities))
	for _, identity := range identities {
		if domain.StudyFrequencyBelowFloor(identity, forms[identity], table) {
			tooRare = append(tooRare, identity)
		}
	}
	if len(tooRare) == 0 {
		return
	}
	inStudy, err := h.services.Store.Study.StudyWordsInStudy(ctx, owner, language, tooRare)
	if err != nil {
		log.Printf("mouseion: read the Study progress of Book %s Lookups: %v", view.BookID, err)
		return
	}
	view.TooRare = make(map[domain.StudyItem]bool, len(tooRare))
	for _, identity := range tooRare {
		if !inStudy[identity] {
			view.TooRare[identity] = true
		}
	}
}

// bookLookupIdentities lists the resolved words of the page, once each, as the
// Book's language identity: every word of a multiword Lookup is its own.
func bookLookupIdentities(lookups []domain.BookLookup, language string) []domain.StudyItem {
	identities := make([]domain.StudyItem, 0, len(lookups))
	seen := make(map[domain.StudyItem]bool, len(lookups))
	add := func(identity *domain.LookupIdentity) {
		if identity == nil || identity.CanonicalLemma == "" {
			return
		}
		item := domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)
		if seen[item] {
			return
		}
		seen[item] = true
		identities = append(identities, item)
	}
	for _, lookup := range lookups {
		if !lookup.Resolution.Resolved {
			continue
		}
		if len(lookup.Resolution.Words) > 0 {
			for _, word := range lookup.Resolution.Words {
				add(word.Identity)
			}
			continue
		}
		add(lookup.Resolution.Identity)
	}
	return identities
}

// bookLookupsPageURL is the Book detail address that shows the Lookups page.
func bookLookupsPageURL(bookID string, number int) string {
	address := bookDetailURL(bookID)
	if number > 1 {
		address += "?" + url.Values{"lookups": {strconv.Itoa(number)}}.Encode()
	}
	return address + "#book-detail-lookups"
}

// lookupEmphasis is the text a Lookup emphasises in its context: the selection,
// or the word when the plugin sent no selection.
func lookupEmphasis(l domain.BookLookup) string {
	if l.Selection != "" {
		return l.Selection
	}
	return l.Word
}

// lookupHeadWord is the word a Lookup's card is headed by: the word KOReader
// looked up, or the text emphasised when it sent none.
func lookupHeadWord(l domain.BookLookup) string {
	if l.Word != "" {
		return l.Word
	}
	return lookupEmphasis(l)
}

// lookupUnresolvedText says why a tried Lookup could not be tied to a word in the
// Book's text. A Book with no text points to the way to get it.
func lookupUnresolvedText(reason domain.LookupUnresolvedReason) string {
	switch reason {
	case domain.LookupNoText:
		return "Needs the Book's text: add it to To Read"
	case domain.LookupNoAnalysis:
		return "Waiting for the Book's analysis"
	case domain.LookupNoLink:
		return "Not linked to a Book"
	case domain.LookupAmbiguous:
		return "Matches more than once in the Book's text"
	default:
		return "Not found in the Book's text"
	}
}

// lookupWordText is the resolved word as the word list shows it: an imported
// classical identity's citation headword, never its stored canonical key.
func lookupWordText(identity domain.LookupIdentity) string {
	return vocabularyBrowseRowLemma(identity.Language, domain.VocabularyBrowseRow{
		CanonicalLemma: identity.CanonicalLemma, UPOS: identity.UPOS, Headword: identity.Headword,
	})
}

// lookupWordURL is where the word list links the word: its Concordance.
func lookupWordURL(identity domain.LookupIdentity) string {
	return vocabularyConcordanceURL(identity.Language, identity.CanonicalLemma, identity.UPOS)
}
