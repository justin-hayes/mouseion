//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readingMark returns one row mark's text ("looked up N×" or "met N×"), or ""
// when the row carries none.
func readingMark(row, attr string) string {
	_, after, found := strings.Cut(row, "<small "+attr+">")
	if !found {
		return ""
	}
	mark, _, _ := strings.Cut(after, "</small>")
	return mark
}

// readingMarkCount parses one row mark's N, returning 0 when the mark is absent.
func readingMarkCount(t *testing.T, row, attr string) int64 {
	t.Helper()
	mark := readingMark(row, attr)
	if mark == "" {
		return 0
	}
	var count int64
	_, err := fmt.Sscanf(mark[strings.LastIndex(mark, " ")+1:], "%d×", &count)
	require.NoError(t, err, "mark %q", mark)
	return count
}

// rowFor returns the row HTML for lemma, or "" when the page has no such row.
func rowFor(page, lemma string) string {
	escaped := url.QueryEscape(lemma)
	for _, row := range strings.Split(page, "<tr ")[1:] {
		row, _, _ = strings.Cut(row, "</tr>")
		if strings.Contains(row, "term="+escaped+"&amp;upos=") || strings.Contains(row, "term="+escaped+"\"") {
			return row
		}
	}
	return ""
}

// TestVocabularyReadingMarks checks that the Vocabulary view totals "looked up
// N×" and "met N×" over the selected Books, or every analyzed Book with no
// selection, matching the sum of what each Book's own word list shows
// (ADR 0208 §§2, 6; spec #4342).
func TestVocabularyReadingMarks(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	// Leave Alice with only the two Books this test seeds.
	_, err := s.store.Pool().Exec(t.Context(), `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id<>$2`, s.alice.ID, s.book.ID)
	require.NoError(t, err)

	const (
		secondDigest = "fedcba9876543210fedcba9876543210"
		secondText   = lookupResolutionText + " Der Regen fällt."
	)
	secondBook, _, secondRun := seedTextBook(t, t.Context(), s.store, s.alice.ID, "second", secondText, "Berlin")
	_, err = s.store.Pool().Exec(t.Context(), `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1,$2,$3,'confirmed')`,
		s.alice.ID, secondDigest, secondBook.ID)
	require.NoError(t, err)
	buildBrowseProjection(t, t.Context(), s.store, s.book.ID)
	buildBrowseProjection(t, t.Context(), s.store, secondBook.ID)

	// The first Book's reading covers its whole text; the second's covers only
	// its last "Haus am See" sentence, leaving Regen unread.
	placeEncounterSpan(t, s.store, s.alice.ID, s.aliceDevice, lookupsDigest, s.runID, s.corpusID, s.unitID,
		0, int64(len([]rune(lookupResolutionText))))
	secondCorpus, secondUnit := analysisUnit(t, s.store, s.alice.ID, secondBook.ID)
	const secondReadSentence = "Das Haus am See gefällt mir."
	byteStart := strings.LastIndex(secondText, secondReadSentence)
	require.GreaterOrEqual(t, byteStart, 0)
	runeStart := int64(len([]rune(secondText[:byteStart])))
	placeEncounterSpan(t, s.store, s.alice.ID, s.aliceDevice, secondDigest, secondRun, secondCorpus, secondUnit,
		runeStart, runeStart+int64(len([]rune(secondReadSentence))))

	status, body := s.postAsAlice(t, lookupBatchJSON(t,
		// The first Book: two resolved Lookups of its two Haus occurrences and one Brücke.
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "ging er nicht darauf ein. Das", ContextAfter: "am See ist alt. Berlin liegt", LookedUpAt: 1790000001},
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "Berlin liegt weit entfernt. Das", ContextAfter: "am See gefällt mir.", LookedUpAt: 1790000002},
		lookupJSON{Digest: lookupsDigest, Word: "Brücke", Selection: "Brücke", ContextBefore: "Über die", ContextAfter: "ging er nicht", LookedUpAt: 1790000003},
		// The second Book: one resolved Lookup of its first Haus occurrence.
		lookupJSON{Digest: secondDigest, Word: "Haus", Selection: "Haus", ContextBefore: "ging er nicht darauf ein. Das", ContextAfter: "am See ist alt. Berlin liegt", LookedUpAt: 1790000004},
	))
	require.Equal(t, http.StatusOK, status, body)
	s.resolve(t)
	require.NoError(t, s.store.ResolveBookLookups(t.Context(), s.alice.ID, secondBook.ID))

	type marks struct{ lookedUp, met int64 }
	wantBook1 := map[string]marks{
		"haus":   {2, 2},
		"see":    {0, 2},
		"brücke": {1, 1},
		"regen":  {0, 0},
	}
	detail := func(bookID string) string {
		response := getAs(t, s.h, bookDetailURL(bookID), s.aliceCookies)
		require.Equal(t, http.StatusOK, response.Code)
		return response.Body.String()
	}
	book1Detail, book2Detail := detail(s.book.ID), detail(secondBook.ID)
	rowMarks := func(page, lemma string) marks {
		row := rowFor(page, lemma)
		return marks{
			lookedUp: readingMarkCount(t, row, "data-looked-up"),
			met:      readingMarkCount(t, row, "data-met"),
		}
	}
	for lemma, want := range wantBook1 {
		got := rowMarks(book1Detail, lemma)
		if lemma == "regen" {
			assert.Empty(t, rowFor(book1Detail, lemma))
			continue
		}
		assert.Equal(t, want, got, "Book 1's word list for %s", lemma)
	}
	wantBook2 := map[string]marks{
		"haus":   {1, 1},
		"see":    {0, 1},
		"brücke": {0, 0},
		"regen":  {0, 0},
	}
	for lemma, want := range wantBook2 {
		assert.Equal(t, want, rowMarks(book2Detail, lemma), "Book 2's word list for %s", lemma)
	}

	vocabulary := func(query url.Values) string {
		path := "/de/corpus/vocabulary"
		if encoded := query.Encode(); encoded != "" {
			path += "?" + encoded
		}
		response := getAs(t, s.h, path, s.aliceCookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		return response.Body.String()
	}
	for _, selection := range []struct {
		name   string
		books  []string
		lemmas map[string]marks
	}{
		{
			name:  "no selection",
			books: nil,
			lemmas: map[string]marks{
				"haus": {3, 3}, "see": {0, 3}, "brücke": {1, 1}, "regen": {0, 0},
			},
		},
		{
			name:  "two selected Books",
			books: []string{s.book.ID, secondBook.ID},
			lemmas: map[string]marks{
				"haus": {3, 3}, "see": {0, 3}, "brücke": {1, 1}, "regen": {0, 0},
			},
		},
		{
			name:  "one selected Book",
			books: []string{secondBook.ID},
			lemmas: map[string]marks{
				"haus": {1, 1}, "see": {0, 1}, "brücke": {0, 0}, "regen": {0, 0},
			},
		},
	} {
		t.Run(selection.name, func(t *testing.T) {
			query := url.Values{}
			for _, book := range selection.books {
				query.Add("book", book)
			}
			page := vocabulary(query)
			for lemma, want := range selection.lemmas {
				row := rowFor(page, lemma)
				require.NotEmpty(t, row, "row for %s", lemma)
				assert.Equal(t, want, rowMarks(page, lemma), "Vocabulary marks for %s", lemma)
				var sum marks
				if rowFor(book1Detail, lemma) != "" {
					sum.lookedUp += rowMarks(book1Detail, lemma).lookedUp
					sum.met += rowMarks(book1Detail, lemma).met
				}
				if rowFor(book2Detail, lemma) != "" {
					sum.lookedUp += rowMarks(book2Detail, lemma).lookedUp
					sum.met += rowMarks(book2Detail, lemma).met
				}
				if selection.name != "one selected Book" {
					assert.Equal(t, want, sum, "%s totals the per-Book word lists for %s", selection.name, lemma)
				}
				if want.lookedUp == 0 {
					assert.Empty(t, readingMark(row, "data-looked-up"), "zero shows no looked up mark for %s", lemma)
				}
				if want.met == 0 {
					assert.Empty(t, readingMark(row, "data-met"), "zero shows no met mark for %s", lemma)
				}
			}
		})
	}
}
