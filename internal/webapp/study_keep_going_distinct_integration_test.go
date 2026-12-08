//go:build integration

package webapp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Mature Early review whose ready context shows a Distinct form that is also in
// a Started Book's upcoming text is offered as "Coming up: "form" N× in Book":
// the count is of the form, not of the word (ADR 0165 decision 4).
func TestStudyKeepGoingNamesTheDistinctFormComingUp(t *testing.T) {
	t.Parallel()
	s := newReviewContextHarness(t)
	word := s.matureHausBelowRecallFloor()
	context := s.seedReviewContexts(word, 2)[1]
	require.Equal(t, "haeuser", context.Form.Surface, "the context shows a Distinct form of haus")
	// The same form again, ahead of the reading position, in its sentence-initial
	// casing: it is the form, not the word's other forms, that counts as coming
	// up.
	s.addContextSentence("reading", contextForm{name: "Sara", surface: "Haeuser", morphology: map[string]string{}})
	material := s.material(word.MaterialID)
	detail, err := s.store.GetBookDetail(s.ctx, s.owner.ID, material.BookID)
	require.NoError(t, err)
	s.markStarted(t, detail.Book)
	s.anchorReadingPosition(t, detail.Book, context.SentenceOrdinal+1)
	require.NoError(t, s.client.Stop(s.ctx))

	page := s.keepGoingPage()
	assert.Contains(t, page, `Coming up: "haeuser" 1× in <em lang="de">Study reading</em>`)
	assert.NotContains(t, page, "New form:", "a form in upcoming text names the Book about to need it")
}

// A Mature Early review whose ready context shows a Distinct form no Started Book
// is about to need is offered as "New form: "form"" (ADR 0165 decision 4).
func TestStudyKeepGoingNamesANewDistinctForm(t *testing.T) {
	t.Parallel()
	s := newReviewContextHarness(t)
	word := s.matureHausBelowRecallFloor()
	context := s.seedReviewContexts(word, 2)[1]
	require.Equal(t, "haeuser", context.Form.Surface, "the context shows a Distinct form of haus")
	require.NoError(t, s.client.Stop(s.ctx))

	page := s.keepGoingPage()
	assert.Contains(t, page, `New form: "haeuser"`)
	assert.NotContains(t, page, "Coming up", "no Started Book is about to need the form")
}
