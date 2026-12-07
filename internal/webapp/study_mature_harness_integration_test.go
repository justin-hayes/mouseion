//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// fluencyForm is one other occurrence of "haus": a gate-passing sentence whose
// subject is name and whose target token has the surface and morphology given.
type fluencyForm struct {
	name, surface string
	morphology    map[string]string
}

// addFluencySentence adds one more sentence of "haus" to the Book's corpus.
func (s *studyHarness) addFluencySentence(key string, form fluencyForm) {
	s.t.Helper()
	sentence := testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"})
	// A name of the same length keeps every offset; the target is the last
	// token, so its surface can change length.
	sentence.Text = strings.Replace(sentence.Text, "Anna", form.name, 1)
	sentence.Tokens[0].Surface, sentence.Tokens[0].RawLemma, sentence.Tokens[0].CanonicalLemma = form.name, form.name, form.name
	target := len(sentence.Tokens) - 1
	start := sentence.Tokens[target].Location.StartOffset
	sentence.Text = sentence.Text[:start] + form.surface + "."
	if s.weakerFluencyForms[form.surface] {
		weakenSentence(&sentence)
	}
	sentence.Tokens[target].Surface = form.surface
	sentence.Tokens[target].Location = analyzer.SourceLocation{StartOffset: start, EndOffset: start + uint64(len(form.surface))}
	sentence.Tokens[target].Morphology = form.morphology
	var runID, corpusID string
	var ordinal, offset int64
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT analysis_run_id::text, corpus_id::text, max(sentence_ordinal)+1, max(end_offset)+1 FROM corpus_sentences WHERE owner_id=$1 GROUP BY analysis_run_id, corpus_id ORDER BY max(sentence_ordinal) DESC LIMIT 1`, s.owner.ID).Scan(&runID, &corpusID, &ordinal, &offset))
	testutil.SeedCorpusSentence(s.t, s.ctx, s.store.Pool(), s.owner.ID, corpusID, "de", runID, domain.EPUBUnitID(0, key), ordinal, offset, sentence)
	// The added sentence joins the Book's Read text, so a Review context may
	// use it as a whole-Book no-spoiler rule did before Read text came from
	// spans.
	var bookID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT id::text FROM books WHERE owner_id=$1 AND title=$2`, s.owner.ID, "Study "+key).Scan(&bookID))
	s.seedBookReadSpanAt(s.t, bookID, runID, corpusID, domain.EPUBUnitID(0, key), offset, offset+int64(utf8.RuneCountInString(sentence.Text)), s.clock.Now().Add(-time.Hour))
}

var fluencyForms = []fluencyForm{
	{"Emma", "haus", map[string]string{"Case": "Nom", "Number": "Sing"}}, // the introduced form
	{"Lena", "haeuser", map[string]string{"Case": "Nom", "Number": "Plur"}},
	{"Mara", "hauses", map[string]string{"Case": "Gen", "Number": "Sing"}},
	{"Nina", "haeusern", map[string]string{"Case": "Dat", "Number": "Plur"}},
	{"Olga", "hause", map[string]string{"Case": "Dat", "Number": "Sing"}},
	{"Rosa", "haeuserns", map[string]string{"Case": "Gen", "Number": "Plur"}},
	// The same features as Lena's: ranked after every different form.
	{"Tina", "haeuschen", map[string]string{"Case": "Nom", "Number": "Plur"}},
}

// matureHaus introduces "haus" from a Book with several other sentences of it,
// answers it Got it, and makes it mature: a 30-day interval, as weeks of
// reviews would leave it.
func (s *studyHarness) matureHaus() domain.StudyProgress {
	s.t.Helper()
	s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	for _, form := range fluencyForms {
		s.addFluencySentence("reading", form)
	}
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	require.NoError(s.t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(s.t, "study River client", s.client.Stop)
	testutil.Eventually(s.t, 60*time.Second, "material to settle", func() (bool, string) {
		return s.settled()
	})
	s.clock.Set(berlinTime(s.t, 25, 9, 0))
	require.Equal(s.t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	s.grade(s.currentCard(), "got-it")
	return s.makeMature("haus")
}

// makeMature puts a German word on a 30-day schedule.
func (s *studyHarness) makeMature(lemma string) domain.StudyProgress {
	s.t.Helper()
	return s.makeMatureIn("de", lemma, 30)
}

// makeMatureIn puts a word of any Study language on a day-scale schedule of the
// given interval.
func (s *studyHarness) makeMatureIn(language, lemma string, days int) domain.StudyProgress {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET state='review', scheduled_days=$3, stability=$5, due=$4 WHERE owner_id=$1 AND language=$6 AND canonical_lemma=$2`,
		s.owner.ID, lemma, days, s.clock.Now().AddDate(0, 0, days), float64(days), language)
	require.NoError(s.t, err)
	progress, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, language)
	require.NoError(s.t, err)
	for _, item := range progress {
		if item.CanonicalLemma == lemma {
			return item
		}
	}
	s.t.Fatalf("no study progress for %s", lemma)
	return domain.StudyProgress{}
}

func (s *studyHarness) fluencyContexts() []domain.FluencyContext {
	s.t.Helper()
	contexts, err := s.store.ListStudyFluencyContexts(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	return contexts
}

// openFluency asks for the word's Fluency contexts and waits until the job has
// stored them. The page itself no longer asks for preparation.
func (s *studyHarness) openFluency() {
	s.t.Helper()
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	require.NoError(s.t, s.planner.EnqueueFluencyPreparation(s.ctx, s.owner.ID, "de"))
	testutil.Eventually(s.t, 60*time.Second, "Fluency contexts", func() (bool, string) {
		count := 0
		for _, item := range s.fluencyContexts() {
			if item.Agreement == domain.FluencyAgrees {
				count++
			}
		}
		return count >= domain.FluencyContextsPerWord, "contexts are still being prepared"
	})
}
