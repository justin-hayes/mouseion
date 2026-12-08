package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// validReviewContextRecord is a record the store would accept far enough to
// read its word; these tests stop at the input checks before any query.
func validReviewContextRecord() domain.ReviewContextRecord {
	return domain.ReviewContextRecord{
		ProgressID: uuid.NewString(), BookID: uuid.NewString(), AnalysisRunID: uuid.NewString(), CorpusID: uuid.NewString(),
		RankingStep: 1, Reason: domain.LearnedMeaningReasonSameMeaning, Agreement: domain.LearnedMeaningAgrees,
		Sentence: "Das Haus steht am See.", TargetWord: "Haus", Gloss: "a building", SentenceTranslation: "The house is at the lake.",
	}
}

func TestRecordStudyReviewContextRefusesAnUnplaceableOccurrence(t *testing.T) {
	t.Parallel()
	store := &PostgresStore{}
	t.Run("an unparseable identifier is not found", func(t *testing.T) {
		t.Parallel()
		record := validReviewContextRecord()
		record.ProgressID = "not-a-uuid"
		require.ErrorIs(t, store.RecordStudyReviewContext(context.Background(), uuid.NewString(), record), ErrNotFound)
	})
	t.Run("a ranking step outside one to four is refused", func(t *testing.T) {
		t.Parallel()
		record := validReviewContextRecord()
		record.RankingStep = 5
		require.Error(t, store.RecordStudyReviewContext(context.Background(), uuid.NewString(), record))
	})
	t.Run("a reason that does not give its agreement is refused", func(t *testing.T) {
		t.Parallel()
		record := validReviewContextRecord()
		record.Reason = domain.LearnedMeaningReasonDifferentMeaning
		require.Error(t, store.RecordStudyReviewContext(context.Background(), uuid.NewString(), record))
	})
}

func TestRelocateStudyReviewContextRefusesAnUnplaceableTarget(t *testing.T) {
	t.Parallel()
	store := &PostgresStore{}
	require.ErrorIs(t, store.RelocateStudyReviewContext(context.Background(), uuid.NewString(), "not-a-uuid", domain.StudyOccurrenceRef{}), ErrNotFound)
	require.ErrorIs(t, store.RelocateStudyReviewContext(context.Background(), uuid.NewString(), uuid.NewString(), domain.StudyOccurrenceRef{AnalysisRunID: "not-a-uuid"}), ErrNotFound)
}

func TestRecordStudyReviewContextExhaustedRefusesAnUnparseableWord(t *testing.T) {
	t.Parallel()
	store := &PostgresStore{}
	require.ErrorIs(t, store.RecordStudyReviewContextExhausted(context.Background(), uuid.NewString(), "not-a-uuid", time.Now()), ErrNotFound)
}

func TestDatabaseNowReturnsTheQueryFailure(t *testing.T) {
	t.Parallel()
	// An unreachable address: the pool connects lazily, so the query fails.
	pool, err := pgxpool.New(context.Background(), "postgres://postgres@127.0.0.1:1/none?connect_timeout=1")
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	_, err = (&PostgresStore{pool: pool}).DatabaseNow(context.Background())
	require.Error(t, err)
}
