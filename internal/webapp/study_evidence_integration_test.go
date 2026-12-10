//go:build integration

package webapp

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedEvidenceLookup stores a resolved Lookup of one word of the Book at the
// given time, as the plugin route would once the resolution job has run.
func (s *studyHarness) seedEvidenceLookup(device, digest string, book domain.Book, lemma, surface string, at time.Time) {
	s.t.Helper()
	var runID, corpusID, unitID string
	var sentence, token, start, end int64
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT cai.analysis_run_id::text, cai.corpus_id::text, cs.unit_id::text,
       t.sentence_ordinal, t.token_ordinal, t.start_offset, t.end_offset
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id = cai.owner_id AND cs.analysis_run_id = cai.analysis_run_id
   AND cs.corpus_id = cai.corpus_id
  JOIN corpus_tokens t ON t.owner_id = cs.owner_id AND t.analysis_run_id = cs.analysis_run_id
   AND t.corpus_id = cs.corpus_id AND t.sentence_ordinal = cs.sentence_ordinal
 WHERE cai.owner_id=$1 AND cai.book_id=$2 AND t.canonical_lemma=$3
 ORDER BY t.sentence_ordinal, t.token_ordinal
 LIMIT 1`, s.owner.ID, book.ID, lemma).Scan(&runID, &corpusID, &unitID, &sentence, &token, &start, &end))
	var lookupID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO lookups (owner_id, document_digest, device_id, word, selection, looked_up_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id::text`, s.owner.ID, digest, device, surface, surface, at).Scan(&lookupID))
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
VALUES ($1, $2, $3, $4, $5, $6, $7)`, lookupID, runID, unitID, start, end, sentence, token)
	require.NoError(s.t, err)
}

// seedEvidenceReview stores one graded review row directly, so the two tables
// read the exact scheduling and context facts the test chose.
func (s *studyHarness) seedEvidenceReview(word domain.StudyProgress, at time.Time, grade domain.StudyGrade, before, after domain.StudyMemory, kind domain.ReviewContextKind, contextID string) {
	s.t.Helper()
	beforeJSON, err := json.Marshal(before)
	require.NoError(s.t, err)
	afterJSON, err := json.Marshal(after)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind, review_context_id)
VALUES ($1, $2, $3, $4, $5, $6::date, $7::jsonb, $8::jsonb, NULLIF($9::text, ''), NULLIF($10::text, '')::uuid)`,
		s.owner.ID, word.ID, word.MaterialID, string(grade), at, domain.StudyDay(at), beforeJSON, afterJSON, string(kind), contextID)
	require.NoError(s.t, err)
}

func evidenceContextRow(t *testing.T, body, label string) string {
	t.Helper()
	return evidenceTableRow(t, body, `data-study-context="`+label+`"`, label)
}

func evidenceRow(t *testing.T, body, label string) string {
	t.Helper()
	return evidenceTableRow(t, body, `data-study-state="`+label+`"`, label)
}

// evidenceTableRow cuts one rendered row out of the page by its data attribute,
// ending at the row's close so no other table's cells leak in.
func evidenceTableRow(t *testing.T, body, marker, label string) string {
	t.Helper()
	index := strings.Index(body, marker)
	require.GreaterOrEqual(t, index, 0, "the page lists %q", label)
	row := body[index:]
	if end := strings.Index(row, "</tr>"); end >= 0 {
		row = row[:end]
	}
	return row
}

// evidenceNumbers returns a rendered evidence row's number cells, in column
// order.
func evidenceNumbers(t *testing.T, row string) []string {
	t.Helper()
	const cell = `<td class="study-evidence__number">`
	var numbers []string
	for {
		start := strings.Index(row, cell)
		if start < 0 {
			return numbers
		}
		row = row[start+len(cell):]
		end := strings.Index(row, "</td>")
		require.GreaterOrEqual(t, end, 0, "a number cell is closed")
		numbers = append(numbers, row[:end])
		row = row[end:]
	}
}

func TestStudyEvidencePageClassifiesEventsByTheirMomentAcrossTheLanguage(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	matureBook := s.seedBook("evidence-mature", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	learningBook := s.seedBook("evidence-learning", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	formBook := s.seedBook("evidence-form", testutil.CorpusWord{Lemma: "wind", UPOS: "NOUN", Occurrences: 1})
	distinctBook := s.seedBook("evidence-distinct", testutil.CorpusWord{Lemma: "sehen", UPOS: "VERB", Occurrences: 1})
	// The same Mature word's second occurrence, looked up after it became
	// Mature, with no Encounters of its own: one occurrence is one Lookup event.
	matureAfter := s.seedBook("evidence-mature-after", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.prepareStudyBooks()
	s.clearBookReadText(t, matureBook)
	s.clearBookReadText(t, learningBook)
	s.clearBookReadText(t, matureAfter)
	device := s.encounterDevice()
	start := s.clock.Now()

	// Both words are met before they are in study.
	s.placeBookReadSpan(device, "evid_haus_before", matureBook, start.Add(-2*time.Hour))
	s.placeBookReadSpan(device, "evid_buch_before", learningBook, start.Add(-time.Hour))
	s.seedEvidenceLookup(device, "evid_haus_before", matureBook, "haus", "Haus", start.Add(-2*time.Hour+time.Minute))

	s.take()
	progress := map[string]domain.StudyProgress{}
	for _, word := range s.progress() {
		progress[word.CanonicalLemma] = word
	}
	require.Contains(t, progress, "haus")
	require.Contains(t, progress, "buch")
	require.Contains(t, progress, "wind")
	require.Contains(t, progress, "sehen")
	s.clearBookReadText(t, formBook)
	s.clearBookReadText(t, distinctBook)

	// Study has shown wind's form "Winde", which no reading event meets, so
	// both of the word's Encounters are in "another form Study has not shown".
	_, err := s.store.Pool().Exec(s.ctx, `
UPDATE study_material SET target_word='Winde'
 WHERE owner_id=$1 AND canonical_lemma='wind' AND superseded_at IS NULL`, s.owner.ID)
	require.NoError(t, err)
	// Study has shown sehen's form "sehen"; the word is met later in "sah",
	// which is Distinct from it.
	_, err = s.store.Pool().Exec(s.ctx, `
UPDATE study_material SET target_word='sehen'
 WHERE owner_id=$1 AND canonical_lemma='sehen' AND superseded_at IS NULL`, s.owner.ID)
	require.NoError(t, err)

	// One word becomes Mature at once, another stays in study below 21 days,
	// and the third and fourth are Mature with no matching material form.
	for _, lemma := range []string{"haus", "wind", "sehen"} {
		require.Equal(t, http.StatusSeeOther, s.post("/study/already-known", url.Values{
			"language": {"de"}, "progress": {progress[lemma].ID}, "reps": {"0"},
		}).Code)
	}
	s.grade(progress["buch"], "got-it")

	// The Already-known answer's material is superseded; its form still counts
	// because the review history keeps what was displayed.
	require.NoError(t, s.store.SupersedeStudyMaterial(s.ctx, s.owner.ID, progress["haus"].MaterialID))

	// A word outside Study has its own Book, analysed but never introduced.
	outside := s.seedBook("evidence-outside", testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 1})
	s.clearBookReadText(t, outside)
	after := start.Add(3 * time.Hour)
	s.placeBookReadSpan(device, "evid_haus_after", matureBook, after)
	s.placeBookReadSpan(device, "evid_buch_after", learningBook, after.Add(time.Hour))
	s.placeBookReadSpan(device, "evid_buch_after_again", learningBook, after.Add(2*time.Hour))
	s.placeBookReadSpan(device, "evid_tisch_after", outside, after.Add(3*time.Hour))
	_, err = s.store.Pool().Exec(s.ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`,
		s.owner.ID, "evid_haus_after_lookup", matureAfter.ID)
	require.NoError(t, err)
	s.seedEvidenceLookup(device, "evid_haus_after_lookup", matureAfter, "haus", "Haus", after.Add(time.Minute))
	s.seedEvidenceLookup(device, "evid_buch_after", learningBook, "buch", "Buch", after.Add(time.Hour+time.Minute))
	s.seedEvidenceLookup(device, "evid_tisch_after", outside, "tisch", "Tisch", after.Add(3*time.Hour+time.Minute))
	// wind is met twice after it became Mature, each time in "wind".
	s.placeBookReadSpan(device, "evid_wind_before", formBook, start.Add(30*time.Second))
	s.placeBookReadSpan(device, "evid_wind_after", formBook, start.Add(2*time.Minute))
	// sehen is met once after it became Mature, in the Distinct form "sah",
	// and looked up in it.
	_, err = s.store.Pool().Exec(s.ctx, `
UPDATE corpus_tokens SET surface='sah'
 WHERE owner_id=$1 AND canonical_lemma='sehen'`, s.owner.ID)
	require.NoError(t, err)
	s.placeBookReadSpan(device, "evid_sehen_after", distinctBook, after.Add(4*time.Hour))
	s.seedEvidenceLookup(device, "evid_sehen_after", distinctBook, "sehen", "sah", after.Add(4*time.Hour+time.Minute))

	facts, err := s.store.StudyEvidence(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	shownForms := map[string]bool{}
	for _, forms := range facts.Forms {
		for surface := range forms {
			shownForms[surface] = true
		}
	}
	assert.True(t, shownForms["haus"], "the superseded material's form is still in the shown set")
	assert.True(t, shownForms["winde"], "the material's displayed form is in the shown set")
	assert.False(t, shownForms["wind"], "a retired context's form is not a shown form")
	assert.True(t, shownForms["sehen"], "sehen's material form is in the shown set")

	page := getAs(t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Study evidence")
	assert.Contains(t, body, `<th scope="col">Study state</th>`)

	notPrimed := evidenceRow(t, body, "Not in study, not primed")
	assert.Contains(t, notPrimed, `<th scope="row">Not in study, not primed</th>`)
	assert.Equal(t, []string{"3", "2", "66.7"}, evidenceNumbers(t, notPrimed),
		"the two Encounters before study and the outside word's one; the two Lookups")
	primed := evidenceRow(t, body, "Not in study, primed")
	assert.Contains(t, primed, `<th scope="row">Not in study, primed</th>`)
	assert.Equal(t, []string{"0", "0", "—"}, evidenceNumbers(t, primed),
		"no Primer card was answered, so no word not in study was primed")

	inStudy := evidenceRow(t, body, "In study, not Mature")
	assert.Contains(t, inStudy, `<th scope="row">In study, not Mature</th>`)
	assert.Equal(t, []string{"2", "1", "50.0"}, evidenceNumbers(t, inStudy),
		"the two Encounters and the one Lookup after the review")

	t.Run("a Mature word in a form Study has shown counts its Encounter and Lookup", func(t *testing.T) {
		shown := evidenceRow(t, body, "Mature, in a form Study has shown")
		require.Contains(t, shown, `<th scope="row">Mature, in a form Study has shown</th>`)
		require.Equal(t, []string{"1", "1", "100.0"}, evidenceNumbers(t, shown),
			"the haus Event and Lookup after the Already-known answer")
	})

	t.Run("a Mature word in a Distinct form counts its Encounter and Lookup", func(t *testing.T) {
		distinct := evidenceRow(t, body, "Mature, in a Distinct form Study has not shown")
		require.Contains(t, distinct, `<th scope="row">Mature, in a Distinct form Study has not shown</th>`)
		require.Equal(t, []string{"1", "1", "100.0"}, evidenceNumbers(t, distinct),
			"the sehen Encounter and Lookup in \"sah\", Distinct from the shown \"sehen\"")
	})

	t.Run("a Mature word in another form counts only its Encounters", func(t *testing.T) {
		otherForm := evidenceRow(t, body, "Mature, in another form Study has not shown")
		require.Contains(t, otherForm, `<th scope="row">Mature, in another form Study has not shown</th>`)
		require.Equal(t, []string{"2", "0", "0.0"}, evidenceNumbers(t, otherForm),
			"both of the wind Events, in a form Study never showed")
	})

	t.Run("the three Mature rows count every Mature Encounter", func(t *testing.T) {
		var total int64
		for _, label := range []string{
			"Mature, in a form Study has shown",
			"Mature, in a Distinct form Study has not shown",
			"Mature, in another form Study has not shown",
		} {
			encounters, err := strconv.ParseInt(evidenceNumbers(t, evidenceRow(t, body, label))[0], 10, 64)
			require.NoError(t, err)
			total += encounters
		}
		require.Equal(t, int64(4), total)
	})

	unprefixed := getAs(t, s.h, "/study/evidence", s.cookies)
	assert.Equal(t, http.StatusSeeOther, unprefixed.Code, "the unprefixed route redirects to the language's page")
	assert.Equal(t, "/de/study/evidence", unprefixed.Header().Get("Location"))

	other := createAccount(t, s.ctx, s.store, "study-evidence-other", "other-password")
	otherCookies, _ := loginCookies(t, s.h, other.Username, "other-password")
	otherPage := getAs(t, s.h, "/de/study/evidence", otherCookies)
	assert.NotContains(t, otherPage.Body.String(), "66.7", "evidence belongs to its learner")
	assert.NotContains(t, otherPage.Body.String(), "In study, not Mature")
}

// TestStudyEvidencePageCountsWordsWaitingForAReadSentence holds the line the
// page shows: a new word whose only passing sentences lie outside Read text is
// counted, hidden once it is in study (spec #3349). A waiting word below the
// Study frequency floor is not counted, since Study would not offer it
// (ADR 0160).
func TestStudyEvidencePageCountsWordsWaitingForAReadSentence(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	// The test's own table, so its numbers are stated here rather than read from
	// the real wordfreq data (spec #3375 Testing Decisions).
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{
		"de": {"wartet": 5.0},
	}))
	book := s.seedBook("evidence-waiting",
		testutil.CorpusWord{Lemma: "wartet", UPOS: "NOUN", Occurrences: 1},
		// Absent from the test table, so it is below the floor.
		testutil.CorpusWord{Lemma: "zzyzx", UPOS: "NOUN", Occurrences: 1})
	// The Book has no Read text, so the words' only sentences lie outside it.
	s.clearBookReadText(t, book)

	readText, err := s.store.StudyReadText(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	analyses, err := s.store.StudyCurrentAnalyses(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	evidence := domain.StudyReadingEvidenceFingerprint(readText, analyses)
	reserve := func(lemma string) string {
		id, created, err := s.store.ReserveStudyMaterial(s.ctx, s.owner.ID, domain.WordItem("de", lemma, "NOUN", ""))
		require.NoError(t, err)
		require.True(t, created)
		require.NoError(t, s.store.SetStudyMaterialReadingEvidence(s.ctx, s.owner.ID, id, evidence))
		return id
	}
	materialID := reserve("wartet")
	reserve("zzyzx")

	page := getAs(t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "1 new word is waiting for a sentence you've read.",
		"the common word counts and the word below the floor does not")

	// The word's progress takes it out of the count.
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
	material_id, introduced_at, learned_meaning, state, due, scheduled_days, reps)
VALUES ($1, 'word', 'de', 'wartet', 'NOUN', '', $2, now(), 'the waiting', 'learning', now(), 0, 0)`,
		s.owner.ID, materialID)
	require.NoError(t, err)
	page = getAs(t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.NotContains(t, page.Body.String(), `data-study-evidence-waiting`)
}

func TestStudyEvidencePageCountsUsedReviewContextFormsAsShown(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("evidence-review-context", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	s.prepareStudyBooks()
	device := s.encounterDevice()
	start := s.clock.Now()

	s.take()
	var word domain.StudyProgress
	for _, item := range s.progress() {
		if item.CanonicalLemma == "haus" {
			word = item
		}
	}
	require.NotEmpty(t, word.ID)
	s.clearBookReadText(t, book)
	// The word becomes Mature at once through an Already-known answer.
	require.Equal(t, http.StatusSeeOther, s.post("/study/already-known", url.Values{
		"language": {"de"}, "progress": {word.ID}, "reps": {"0"},
	}).Code)
	// The word is read in a different form than its material showed.
	_, err := s.store.Pool().Exec(s.ctx, `
UPDATE corpus_tokens SET surface='Häuser'
 WHERE owner_id=$1 AND canonical_lemma='haus'`, s.owner.ID)
	require.NoError(t, err)

	// The form is read and looked up before the Review context shows it...
	s.placeBookReadSpan(device, "evid_review_context_before", book, start.Add(time.Hour))
	s.seedEvidenceLookup(device, "evid_review_context_before", book, "haus", "Häuser", start.Add(time.Hour+time.Minute))
	// ...then a Mature review uses a context whose form is that surface...
	s.makeReviewDue(word.ID)
	s.clock.Set(start.Add(2 * time.Hour))
	context := s.reviewContextAt(word, s.clock.Now())
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	require.Equal(t, context.ID, card.Context.ID)
	s.gradeShown(card, "got-it")
	// The used Review context's form is in the shared shown set.
	facts, err := s.store.StudyEvidence(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.True(t, facts.Forms.Shown(word.StudyItem, context.Form.Surface, s.clock.Now()),
		"a used Review context's form is in the shown set")
	// ...and it is read again after.
	s.clock.Set(start.Add(3 * time.Hour))
	s.placeBookReadSpan(device, "evid_review_context_after", book, s.clock.Now())

	page := getAs(t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	shown := evidenceRow(t, body, "Mature, in a form Study has shown")
	assert.Equal(t, []string{"2", "0", "0.0"}, evidenceNumbers(t, shown),
		"the two Encounters after the Review context showed the form")
	distinct := evidenceRow(t, body, "Mature, in a Distinct form Study has not shown")
	assert.Equal(t, []string{"2", "1", "50.0"}, evidenceNumbers(t, distinct),
		"the two Encounters and the Lookup before the Review context showed the form, in \"Häuser\"")
}

func TestStudyEvidencePageShowsAgainRateOnMatureReviews(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("evidence-again",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.prepareStudyBooks()
	s.take()
	progress := map[string]domain.StudyProgress{}
	for _, word := range s.progress() {
		progress[word.CanonicalLemma] = word
	}
	require.Contains(t, progress, "haus")
	require.Contains(t, progress, "buch")
	// One Read span gives the page Device data, so both tables show.
	device := s.encounterDevice()
	start := s.clock.Now()
	s.placeBookReadSpan(device, "evid_again", book, start.Add(-2*time.Hour))

	// The contexts belong to the word, and the review log points at each.
	contexts := s.seedReviewContexts(progress["haus"], 2)
	firstContext, secondContext := contexts[0], contexts[1]
	mature := domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: domain.MatureDays}
	relearned := domain.StudyMemory{State: domain.StudyStateRelearning, ScheduledDays: 1}
	reviewedAt := start.Add(-24 * time.Hour)

	// Two Mature reviews with a Review context, one answered Again.
	s.seedEvidenceReview(progress["haus"], reviewedAt, domain.StudyGradeGotIt, mature, mature, domain.ReviewContextReview, firstContext.ID)
	s.seedEvidenceReview(progress["haus"], reviewedAt.Add(time.Minute), domain.StudyGradeAgain, mature, relearned, domain.ReviewContextReview, secondContext.ID)
	// Three Mature reviews with the introducing sentence, one answered Again.
	s.seedEvidenceReview(progress["buch"], reviewedAt, domain.StudyGradeGotIt, mature, mature, domain.ReviewContextIntroducing, "")
	s.seedEvidenceReview(progress["buch"], reviewedAt.Add(time.Minute), domain.StudyGradeGotIt, mature, mature, domain.ReviewContextIntroducing, "")
	s.seedEvidenceReview(progress["buch"], reviewedAt.Add(2*time.Minute), domain.StudyGradeAgain, mature, relearned, domain.ReviewContextIntroducing, "")
	// A pre-D1 review (NULL context kind) and a non-Mature review do not count.
	s.seedEvidenceReview(progress["buch"], reviewedAt, domain.StudyGradeAgain, mature, relearned, "", "")
	s.seedEvidenceReview(progress["buch"], reviewedAt.Add(time.Minute), domain.StudyGradeAgain,
		domain.StudyMemory{State: domain.StudyStateLearning, ScheduledDays: 5}, relearned, domain.ReviewContextIntroducing, "")

	page := getAs(t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()

	reviewContext := evidenceContextRow(t, body, "With a Review context")
	assert.Contains(t, reviewContext, `<th scope="row">With a Review context</th>`)
	assert.Equal(t, []string{"2", "1", "50.0"}, evidenceNumbers(t, reviewContext))

	introducing := evidenceContextRow(t, body, "With the introducing sentence")
	assert.Contains(t, introducing, `<th scope="row">With the introducing sentence</th>`)
	assert.Equal(t, []string{"3", "1", "33.3"}, evidenceNumbers(t, introducing))

	assert.Contains(t, body, "Readiness: 40.0% (2 of 5 Mature reviews used a Review context)")
}

func TestStudyEvidencePageShowsAgainRateWithoutDeviceData(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("evidence-reviews", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.prepareStudyBooks()
	s.take()
	// The review evidence is what this page tests; a Read span is Device data.
	s.clearBookReadText(t, book)
	var word domain.StudyProgress
	for _, item := range s.progress() {
		if item.CanonicalLemma == "haus" {
			word = item
		}
	}
	require.NotEmpty(t, word.ID)
	// The review log is the Again-rate table's own evidence; no Read span or
	// Lookup exists.
	mature := domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: domain.MatureDays}
	s.seedEvidenceReview(word, s.clock.Now().Add(-24*time.Hour), domain.StudyGradeGotIt,
		mature, mature, domain.ReviewContextIntroducing, "")

	page := getAs(t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "data-study-evidence-events", "the Lookups table names its missing evidence")
	assert.NotContains(t, body, `data-study-state="`, "the Lookups table has no rows without Device reading")
	assert.Contains(t, body, `data-study-context="With the introducing sentence"`, "the Again table renders from the review log")
	assert.NotContains(t, body, "data-study-evidence-reviews", "the review evidence is available")
	assert.Contains(t, body, "Readiness: 0.0% (0 of 1 Mature reviews used a Review context)")
}

func TestStudyEvidencePageShowsItsEmptyStateWithoutDeviceData(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	// A German Book makes German a study language; the Book's seed Read text is
	// cleared and no Lookup is seeded, so the page still has no Device data.
	book := s.seedBook("evidence-empty", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.clearBookReadText(t, book)
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	page := getAs(t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "No Device reading yet")
	assert.Contains(t, page.Body.String(), `href="/devices"`)
	assert.NotContains(t, page.Body.String(), "<table>")
}
