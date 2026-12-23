//go:build integration

package persistence

import (
	"context"
	"fmt"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeFrequentScaleWordEligible makes the scale library's frequent "der"
// tokens adverbs in the test's own cloned database. The library stores them as
// DET, which domain.OccurrenceEligible never counts as vocabulary, so a Study
// read for "der" would drop every occurrence. A test that needs a frequent
// Study word calls this first and uses "der" with UPOS ADV.
func makeFrequentScaleWordEligible(t *testing.T, ctx context.Context, store *PostgresStore, owner string) {
	t.Helper()
	tag, err := store.Pool().Exec(ctx, `UPDATE corpus_tokens SET upos='ADV' WHERE owner_id=$1 AND language='de' AND canonical_lemma='der'`, owner)
	require.NoError(t, err)
	require.NotZero(t, tag.RowsAffected(), "the scale library holds frequent der tokens")
}

// TestStudyCorrectionCheckDecidesAsTheFullListingDoes holds that the check
// reads what the full listing of a word's occurrences would decide from, across
// decisions towards and away from the word, an exclusion, another part of
// speech and another word.
func TestStudyCorrectionCheckDecidesAsTheFullListingDoes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-correction-equivalence")
	require.NoError(t, err)
	library := scaleLibrary{books: 3, units: 2, sentencesPerUnit: 100}
	books := seedScaleLibrary(t, ctx, store, owner.ID, library)
	makeFrequentScaleWordEligible(t, ctx, store, owner.ID)
	bookIndex := 1
	corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner.ID, books[bookIndex])
	der := domain.StudyItem{Language: "de", CanonicalLemma: "der", UPOS: "ADV"}
	aufstehen := domain.StudyItem{Language: "de", CanonicalLemma: "aufstehen", UPOS: "VERB"}
	occurrenceAt := func(sentence, token int64) domain.StudyOccurrenceRef {
		unitIndex, within := sentence/int64(library.sentencesPerUnit), sentence%int64(library.sentencesPerUnit)
		start := within*60 + token*6
		return domain.StudyOccurrenceRef{
			BookID: books[bookIndex], AnalysisRunID: run, CorpusID: corpus, SentenceOrdinal: sentence, TokenOrdinal: token,
			UnitID: fmt.Sprintf("epub-unit-v1:%d:scale-%d-%d", unitIndex, bookIndex, unitIndex), StartOffset: start, EndOffset: start + 5,
		}
	}
	insertDecision := func(sentence, token int64, lemma string, excluded bool) {
		ref := occurrenceAt(sentence, token)
		insertOccurrenceDecision(t, ctx, store, owner.ID, ref.BookID, corpus, run, ref.UnitID, ref.StartOffset, ref.EndOffset, lemma, excluded)
	}
	insertDecision(10, 0, "", true)           // a "der" excluded
	insertDecision(11, 0, "aufstehen", false) // a "der" attributed to "aufstehen"
	insertDecision(53, 4, "gehen", false)     // an "aufstehen" attributed to "gehen"
	insertDecision(103, 4, "", true)          // an "aufstehen" excluded
	moved := occurrenceAt(2, 0)
	moved.AnalysisRunID, moved.CorpusID = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	unlocated := occurrenceAt(2, 0)
	unlocated.UnitID, unlocated.StartOffset, unlocated.EndOffset = "", 0, 0

	for _, tc := range []struct {
		name     string
		identity domain.StudyItem
		source   domain.StudyOccurrenceRef
	}{
		{"source resolves", der, occurrenceAt(2, 0)},
		{"source excluded", der, occurrenceAt(10, 0)},
		{"source corrected away", aufstehen, occurrenceAt(53, 4)},
		{"source of a word excluded", aufstehen, occurrenceAt(103, 4)},
		{"source corrected in", aufstehen, occurrenceAt(11, 0)},
		{"source in a replaced run, found by its locator", der, moved},
		{"source in a replaced run with no locator", der, unlocated},
		{"source of another part of speech", domain.StudyItem{Language: "de", CanonicalLemma: "der", UPOS: "VERB"}, occurrenceAt(12, 0)},
		{"source of another word", aufstehen, occurrenceAt(12, 0)},
		{"unknown identity", domain.StudyItem{Language: "de", CanonicalLemma: "nirgendwo", UPOS: "NOUN"}, occurrenceAt(12, 0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			full, err := store.ListStudyOccurrences(ctx, owner.ID, tc.identity)
			require.NoError(t, err)
			found, err := store.FindStudyOccurrences(ctx, owner.ID, tc.identity, tc.source)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyEvidenceWitnesses(full, tc.source), found)
			evidence := func(valid []domain.StudyOccurrenceRef) domain.StudyEvidence {
				return domain.StudyEvidence{Source: tc.source, Valid: valid}
			}
			assert.Equal(t, domain.ReviewStudyEvidence(evidence(full)), domain.ReviewStudyEvidence(evidence(found)))
		})
	}
}
