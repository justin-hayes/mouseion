//go:build integration

package persistence

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// readingSignalsScaleLibrary is the shape of the reading-signals scale library,
// taken from a deployed library: five Started Books of 8 long units of 1,500
// sentences of ten tokens each, 600,000 tokens in all, about the size of a
// learner's open novels. Each Book's Reading position is a unit anchor partway
// through the Book, so the upcoming read starts well after the Book's beginning
// (#3677).
var readingSignalsScaleLibrary = scaleLibrary{books: 5, units: 8, sentencesPerUnit: 1500}

// readingSignalsScaleAnchorUnit is the unit each Started Book's Reading position
// anchors at, by unit precision.
const readingSignalsScaleAnchorUnit = 4

// seedReadingSignalsScale seeds the Started Books, anchors each Reading position
// partway through its Book, makes the first the Current
// reading with one qualifying page visit, builds the Browse projection the
// stream's candidates come from, and adds person entities at a novel's density.
// It collects statistics over the participating tables so block counts follow a
// fresh plan, as a deployed database's would, and returns the Book IDs in
// creation order.
//
// The person entities matter: joined set-based, they once made the upcoming
// read compare every page token with every person token of the Book, so they
// are what makes that regression detectable.
func seedReadingSignalsScale(t *testing.T, ctx context.Context, store *PostgresStore, owner string) []string {
	t.Helper()
	library := readingSignalsScaleLibrary
	books := seedScaleLibrary(t, ctx, store, owner, library)
	device, err := store.CreateDevice(ctx, owner, "Palma", "reading-signals-"+uuid.NewString(), "keyhash")
	require.NoError(t, err)
	now := time.Now().UTC()
	for i, book := range books {
		corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner, book)
		_, err = store.Pool().Exec(ctx, `INSERT INTO vocabulary_browse_count_readiness(owner_id,book_id,language,analysis_run_id,corpus_id,builder_version)
			VALUES($1,$2,'de',$3,$4,5)`, owner, book, run, corpus)
		require.NoError(t, err)
		digest := fmt.Sprintf("%032x", i)
		_, err = store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1,$2,$3,'confirmed')`, owner, digest, book)
		require.NoError(t, err)
		receipt, err := store.RecordBookStatuses(ctx, owner, device.ID, domain.BookStatusBatch{
			Documents: []domain.BookStatusDocument{{Digest: digest, Title: "Scale", Authors: "Scale"}},
			Statuses:  []domain.BookStatusReport{{Digest: digest, Status: domain.BookStatusReading, StatusDate: now.Format(time.DateOnly), ObservedAt: now}},
		}, now)
		require.NoError(t, err)
		require.Equal(t, 1, receipt.Accepted)
		var report int64
		require.NoError(t, store.Pool().QueryRow(ctx, `
			INSERT INTO reading_position_reports(owner_id,book_id,source,fraction,recorded_at,device_id,document_digest,progress)
			VALUES($1,$2,'progress_sync',0.5,now(),$3,$4,'/body/DocFragment[2]/body/p[1]/text()[1].0')
			RETURNING id`, owner, book, device.ID, digest).Scan(&report))
		_, err = store.Pool().Exec(ctx, `
			INSERT INTO reading_position_anchors(report_id,owner_id,analysis_run_id,corpus_id,unit_id,precision,resolved_at)
			VALUES($1,$2,$3,$4,$5,'unit',now())`,
			report, owner, run, corpus, fmt.Sprintf("epub-unit-v1:%d:scale-%d-%d", readingSignalsScaleAnchorUnit, i, readingSignalsScaleAnchorUnit))
		require.NoError(t, err)
	}
	// One qualifying visit makes the first Book the Current reading, so both the
	// Current-reading counts and the other Books' counts are measured.
	digest := strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1,$2,$3,'confirmed')`, owner, digest, books[0])
	require.NoError(t, err)
	_, err = store.RecordPageVisits(ctx, owner, device.ID, domain.PageVisitBatch{
		Documents: []domain.PageVisitDocument{{Digest: digest, Title: "Scale", Authors: "Scale"}},
		Visits:    []domain.PageVisit{{Digest: digest, Page: 1, TotalPages: 100, Start: now.Add(-time.Hour), Duration: 600}},
	}, now)
	require.NoError(t, err)
	// Build the Browse projection the stream's candidates come from, and let
	// the planner see the freshly loaded corpus as a deployed database does.
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO vocabulary_browse_counts(owner_id,book_id,language,analysis_run_id,corpus_id,canonical_lemma,upos,occurrence_count,lexical_discriminator)
		SELECT t.owner_id, cai.book_id, t.language, t.analysis_run_id, t.corpus_id, t.canonical_lemma, t.upos,
		       count(*), COALESCE(t.lexical_discriminator, '')
		  FROM corpus_tokens t
		  JOIN current_analysis_identity cai ON cai.owner_id = t.owner_id AND cai.analysis_run_id = t.analysis_run_id
		   AND cai.corpus_id = t.corpus_id
		 WHERE t.owner_id = $1
		 GROUP BY t.owner_id, cai.book_id, t.language, t.analysis_run_id, t.corpus_id, t.canonical_lemma, t.upos, t.lexical_discriminator`, owner)
	require.NoError(t, err)
	// Person entities at a novel's density: one in every other sentence,
	// spanning two words.
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO corpus_named_entities(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,type)
		SELECT s.owner_id, s.analysis_run_id, s.corpus_id, s.sentence_ordinal, 1, 2, 'person'
		  FROM corpus_sentences s
		 WHERE s.owner_id = $1 AND s.sentence_ordinal % 2 = 0`, owner)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `ANALYZE corpus_tokens, corpus_sentences, current_analysis_identity, corpus_named_entities, occurrence_lemma_corrections, vocabulary_browse_counts`)
	require.NoError(t, err)
	// The anchors must place, or every Book would start at its beginning and
	// the scale shape would be a Book's start only.
	for _, book := range books {
		starts, err := store.studyReadingStarts(ctx, owner, "de", []studyStartedBook{{BookID: book}})
		require.NoError(t, err)
		require.Positive(t, starts[book].Offset, "a Reading position partway through the Book")
	}
	return books
}
