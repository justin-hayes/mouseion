//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestPageHeadingsNameACalibrePushedLanguageInEnglish covers a language whose
// stored display name is only its code, as a Calibre push leaves it: every page
// heading names it in English from the code itself.
func TestPageHeadingsNameACalibrePushedLanguageInEnglish(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBookIn("fr", "maison",
		testutil.CorpusWord{Lemma: "maison", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "jardin", UPOS: "NOUN", Occurrences: 1})
	// A started Book hides Reading's onboarding, which replaces its masthead.
	// Its Reading position sits at the second sentence, so "maison" is prepared
	// from text already read and "jardin" waits (spec #3261).
	s.seedCurrentReadingPosition(t, book, 1)

	languages, err := s.store.ListStudyLanguages(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.Contains(t, languages, domain.StudyLanguage{Language: "fr", DisplayName: "fr"}, "the pushed language has no name beyond its code")

	t.Run("Reading", func(t *testing.T) {
		reading := getAs(t, s.h, "/fr/reading", s.cookies)
		require.Equal(t, http.StatusOK, reading.Code)
		require.Contains(t, reading.Body.String(), "French collection")
		require.NotContains(t, reading.Body.String(), "fr collection")
	})
	t.Run("Study", func(t *testing.T) {
		require.Equal(t, http.StatusOK, getAs(t, s.h, "/fr/study", s.cookies).Code)
		require.NoError(t, s.client.Start(s.ctx))
		testutil.StopOnCleanup(t, "study River client", s.client.Stop)
		testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) {
			counts, err := s.store.CountStudyMaterial(s.ctx, s.owner.ID, "fr")
			return err == nil && counts.Ready == 1, "the word is still being prepared"
		})
		study := getAs(t, s.h, "/fr/study", s.cookies)
		require.Equal(t, http.StatusOK, study.Code)
		require.Contains(t, study.Body.String(), "Study · French")
		require.NotContains(t, study.Body.String(), "Study · fr")
	})
	t.Run("Corpus", func(t *testing.T) {
		corpus := getAs(t, s.h, "/fr/corpus/concordance", s.cookies)
		require.Equal(t, http.StatusOK, corpus.Code)
		require.Contains(t, corpus.Body.String(), "See every place a word appears in your French books.")
		require.NotContains(t, corpus.Body.String(), "in your fr books")
	})
	t.Run("Book detail", func(t *testing.T) {
		detail := getAs(t, s.h, "/books/"+book.ID, s.cookies)
		require.Equal(t, http.StatusOK, detail.Code)
		require.Contains(t, detail.Body.String(), `data-book-language="fr">French</span>`)
		require.NotContains(t, detail.Body.String(), `data-book-language="fr">fr</span>`)
	})
}
