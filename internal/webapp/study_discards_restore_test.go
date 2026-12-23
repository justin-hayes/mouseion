package webapp

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Restore returns to the language's Vocabulary page when return_to names it,
// and otherwise to the held page's Discarded section, including for an old
// Book detail address (ADR 0208 §4, §5).
func TestSafeStudyDiscardReturnTo(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		raw, language, want string
	}{
		"an old Book detail page":       {"/books/book-1", "de", "/de/corpus/held#study-discards-heading"},
		"an empty Book id":              {"/books/", "de", "/de/corpus/held#study-discards-heading"},
		"the language's Vocabulary":     {"/de/corpus/vocabulary", "de", "/de/corpus/vocabulary"},
		"Vocabulary with filters":       {"/de/corpus/vocabulary?book=book-1&page=2", "de", "/de/corpus/vocabulary?book=book-1&page=2"},
		"another language's Vocabulary": {"/it/corpus/vocabulary", "de", "/de/corpus/held#study-discards-heading"},
		"a malformed Book address":      {"/books/book-1/extra", "de", "/de/corpus/held#study-discards-heading"},
		"a Book address with a query":   {"/books/book-1?x=1", "de", "/de/corpus/held#study-discards-heading"},
		"another page":                  {"/de/corpus", "de", "/de/corpus/held#study-discards-heading"},
		"an absolute address":           {"https://evil.test/de/corpus/vocabulary", "de", "/de/corpus/held#study-discards-heading"},
		"a scheme-only address":         {"foo:/de/corpus/vocabulary", "de", "/de/corpus/held#study-discards-heading"},
		"a host without a scheme":       {"//evil.test/de/corpus/vocabulary", "de", "/de/corpus/held#study-discards-heading"},
		"a user without a host":         {"//user@/de/corpus/vocabulary", "de", "/de/corpus/held#study-discards-heading"},
		"a percent-encoded path":        {"/de/corpus/%76ocabulary", "de", "/de/corpus/held#study-discards-heading"},
		"a fragment":                    {"/de/corpus/vocabulary#x", "de", "/de/corpus/held#study-discards-heading"},
		"empty":                         {"", "de", "/de/corpus/held#study-discards-heading"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, safeStudyDiscardReturnTo(tc.raw, tc.language))
		})
	}
}
