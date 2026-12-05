//go:build integration

package persistence

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// placeReadSpan stores one Read span of the Book's digest over the unit's
// half-open offsets with the given duration.
func (f *upcomingBook) placeReadSpan(t *testing.T, unitID string, start, end int64, duration int, startedAt time.Time) {
	t.Helper()
	var spanID string
	require.NoError(t, f.store.Pool().QueryRow(f.ctx, `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, $4, $4, $5, $6)
RETURNING id::text`, f.owner, f.digest, f.device, fmt.Sprintf("/body/DocFragment[1]/body/p[%d]/text().0", start), startedAt, duration).Scan(&spanID))
	_, err := f.store.Pool().Exec(f.ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, $5, $6, 'exact', 'exact')`, spanID, f.runID, f.corpus, unitID, start, end)
	require.NoError(t, err)
}

// sentenceBounds is one sentence's half-open offsets in its unit.
func (f *upcomingBook) sentenceBounds(t *testing.T, sentence int64) (unitID string, start, end int64) {
	t.Helper()
	require.NoError(t, f.store.Pool().QueryRow(f.ctx, `
SELECT unit_id, start_offset, end_offset FROM corpus_sentences
 WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND sentence_ordinal=$4`,
		f.owner, f.runID, f.corpus, sentence).Scan(&unitID, &start, &end))
	return unitID, start, end
}

// A Book's Read text is the sentences its placed counting spans cover entirely,
// whatever its bucket; a Book with no counting span has none (spec #3349).
func TestStudyReadTextIsTheSentencesCountingSpansCoverInEveryBucket(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "read-text-buckets")
	require.NoError(t, err)
	unit := concordanceUnit(0, "chapter", "alt eins alt zwei neu drei neu vier", 0, 35)
	sentences := []concordanceSentence{
		upcomingSentence("epub-unit-v1:0:chapter", 0, 0, "alt eins", noun("alt", 0, 3), noun("eins", 4, 8)),
		upcomingSentence("epub-unit-v1:0:chapter", 1, 9, "alt zwei", noun("alt", 9, 12), noun("zwei", 13, 17)),
		upcomingSentence("epub-unit-v1:0:chapter", 2, 18, "neu drei", noun("neu", 18, 21), noun("drei", 22, 26)),
		upcomingSentence("epub-unit-v1:0:chapter", 3, 27, "neu vier", noun("neu", 27, 30), noun("vier", 31, 35)),
	}
	reading := newUpcomingBook(t, ctx, store, owner.ID, "reading", "reading", []domain.ExtractedUnit{unit}, sentences)
	onHold := newUpcomingBook(t, ctx, store, owner.ID, "onhold", "abandoned", []domain.ExtractedUnit{unit}, sentences)
	read := newUpcomingBook(t, ctx, store, owner.ID, "read", "complete", []domain.ExtractedUnit{unit}, sentences)
	toRead := newUpcomingBook(t, ctx, store, owner.ID, "toread", "", []domain.ExtractedUnit{unit}, sentences)

	// A Book with no counting span has no Read text in any bucket.
	readText, err := store.StudyReadText(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, readText, 4)
	for _, book := range readText {
		assert.Empty(t, book.Ranges, "no counting span gives no Read text, whatever the bucket")
	}

	// Sentence 0 is read in full; sentence 1 too briefly; sentence 2 only
	// partly; sentence 3 across two spans.
	unitID, s0Start, s0End := reading.sentenceBounds(t, 0)
	_, s1Start, s1End := reading.sentenceBounds(t, 1)
	_, s2Start, s2End := reading.sentenceBounds(t, 2)
	_, s3Start, s3End := reading.sentenceBounds(t, 3)
	now := time.Now().UTC().Add(-time.Hour)
	reading.placeReadSpan(t, unitID, s0Start, s0End, 30, now)
	reading.placeReadSpan(t, unitID, s1Start, s1End, int(domain.MinEncounterSpanDuration/time.Second)-1, now)
	reading.placeReadSpan(t, unitID, s2Start, (s2Start+s2End)/2, 30, now)
	reading.placeReadSpan(t, unitID, s3Start, (s3Start+s3End)/2, 30, now)
	reading.placeReadSpan(t, unitID, (s3Start+s3End)/2, s3End, 30, now)

	// A counting span in an On hold Book supplies its sentence too.
	onHoldUnit, onHoldStart, onHoldEnd := onHold.sentenceBounds(t, 0)
	onHold.placeReadSpan(t, onHoldUnit, onHoldStart, onHoldEnd, 30, now)

	readText, err = store.StudyReadText(ctx, owner.ID, "de")
	require.NoError(t, err)
	byBook := make(map[string][]domain.StudyReadRange, len(readText))
	for _, book := range readText {
		byBook[book.BookID] = book.Ranges
	}
	unitStart, _, _ := reading.offsetAt(0)
	assert.Equal(t, []domain.StudyReadRange{
		{Start: unitStart + s0Start, End: unitStart + s0End},
		{Start: unitStart + s3Start, End: unitStart + s3End},
	}, byBook[reading.book.ID], "a too-brief span and a partly covering span give nothing; two spans can cover one sentence")
	assert.Empty(t, byBook[read.book.ID], "a Read Book with no span has no Read text")
	assert.Empty(t, byBook[toRead.book.ID], "a To Read Book with no span has no Read text")
	onHoldUnitStart, _, _ := onHold.offsetAt(0)
	assert.Equal(t, []domain.StudyReadRange{
		{Start: onHoldUnitStart + onHoldStart, End: onHoldUnitStart + onHoldEnd},
	}, byBook[onHold.book.ID], "a counting span in an On hold Book supplies its sentence")
}
