package study

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
)

// serviceStore is everything Service reads and writes: planning, refresh,
// Primer and Review-context preparation, the day rollover and the Idiom
// restore. It composes the narrower seams the package already has and adds
// Begin, so a reservation and its River job still commit in one transaction
// without Service reaching for the pool. The Postgres store satisfies it.
type serviceStore interface { //nolint:interfacebloat // one seam over everything the planner reads and reserves
	ReportStore
	readingEvidenceReader
	unreadMaterialStore
	idiomReviewStore
	plannerTriggerStore

	// Begin opens the transaction in which a reservation and the River job that
	// prepares it are committed together.
	Begin(ctx context.Context) (pgx.Tx, error)

	ListStudyIdiomCandidates(ctx context.Context, owner, language, indexVersion string) ([]domain.StudyCandidate, int64, error)
	GetStudyStream(ctx context.Context, owner, language string) (domain.StudyStream, error)
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
	StudyLanguageStatuses(ctx context.Context, owner string) (map[string]domain.StudyStatus, error)
	StudyFrequencyTable(language string) domain.StudyFrequencyTable
	ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error)
	CompleteStudyRefreshes(ctx context.Context, owner, language string, now time.Time) error
	ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error)
	ListStudyMaterialSentences(ctx context.Context, owner, language string) (map[string]persistence.StudyMaterialSentence, error)
	ListStudyRefreshes(ctx context.Context, owner, language string) ([]domain.StudyRefresh, error)
	ListRetiredStudyOccurrencesOfWord(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
	DeleteStudyRefresh(ctx context.Context, owner, id string) error
	DeleteStudyRefreshTx(ctx context.Context, tx pgx.Tx, owner, id string) error
	ReserveStudyRefreshTx(ctx context.Context, tx pgx.Tx, owner string, identity domain.StudyItem, refreshOf string, ref domain.StudyOccurrenceRef) (string, bool, error)
	ReserveStudyMaterialTx(ctx context.Context, tx pgx.Tx, owner string, identity domain.StudyItem) (string, bool, error)
	ClearStudyMaterialReadingEvidenceTx(ctx context.Context, tx pgx.Tx, owner, materialID string) error
	ReopenStudyMaterialNoDictionaryEntry(ctx context.Context, owner, id, pin string) error
	StudyPrimerSignals(ctx context.Context, owner, language string) (domain.StudyPrimerSignals, error)
	IdentityLookupCounts(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]int64, error)
	ListStudyPrimerCardRecords(ctx context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error)
	ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error)
	ListStudyReviewContextScans(ctx context.Context, owner, language string) ([]domain.ReviewContextScan, error)
	StudyCorpusChangedAt(ctx context.Context, owner, language string) (time.Time, error)
	ListStudyPlanningTargets(ctx context.Context) ([]persistence.StudyPlanningTarget, error)
}

// plannerTriggerStore is the persistence that coalesces a Study trigger with a
// job that has not started: the learner-and-language advisory lock and the
// River job existence check, both on the caller's transaction (ADR 0010,
// ADR 0185 §1).
type plannerTriggerStore interface {
	LockStudyPlannerTriggerTx(ctx context.Context, tx pgx.Tx, kind, lockKey string) error
	WaitingStudyJobTx(ctx context.Context, tx pgx.Tx, kind string, waitingStates []string, owner, language string) (bool, error)
}
