//go:build integration

package webapp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// signalsSpyStudyStore counts reads of the language-wide reading signals.
type signalsSpyStudyStore struct {
	StudyStore
	signalsReads int
}

func (s *signalsSpyStudyStore) StudyReadingSignals(ctx context.Context, owner, language string) (domain.StudyReadingSignals, error) {
	s.signalsReads++
	return s.StudyStore.StudyReadingSignals(ctx, owner, language)
}

// seedCurrentReadingPosition makes the Book the one Current reading and
// gives it a progress_sync Reading position anchored at the sentence.
func (s *studyHarness) seedCurrentReadingPosition(t *testing.T, book domain.Book, sentence int64) {
	t.Helper()
	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, book.ID)
	s.anchorReadingPosition(t, book, sentence)
}

// anchorReadingPosition gives the Book a progress_sync Reading position
// anchored at the sentence, without making it the Current reading. It replaces
// the Book's Read text with the sentences before the position, as the old rule
// did, so tests that used the position to bound Read text keep their meaning.
func (s *studyHarness) anchorReadingPosition(t *testing.T, book domain.Book, sentence int64) {
	t.Helper()
	var runID, corpusID, unitID string
	var sentenceStart int64
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT cai.analysis_run_id::text, cai.corpus_id::text, cs.unit_id, cs.start_offset
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id=cai.owner_id AND cs.analysis_run_id=cai.analysis_run_id
   AND cs.corpus_id=cai.corpus_id
 WHERE cai.owner_id=$1 AND cai.book_id=$2 AND cs.sentence_ordinal=$3`,
		s.owner.ID, book.ID, sentence).Scan(&runID, &corpusID, &unitID, &sentenceStart))
	s.clearBookReadText(t, book)
	if sentence > 0 && sentenceStart > 0 {
		s.seedBookReadSpan(t, book.ID, runID, corpusID, unitID, 0, sentenceStart)
	}
	device, err := s.store.CreateDevice(s.ctx, s.owner.ID, "Palma", "reading-position-"+uuid.NewString(), "keyhash")
	require.NoError(t, err)
	digest := fmt.Sprintf("readingposition%032x", time.Now().UnixNano())
	var report int64
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO reading_position_reports(owner_id,book_id,source,fraction,recorded_at,device_id,document_digest,progress)
VALUES($1,$2,'progress_sync',0.4,now(),$3,$4,'/body/DocFragment[2]/body/p[1]/text()[1].0')
RETURNING id`, s.owner.ID, book.ID, device.ID, digest).Scan(&report))
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO reading_position_anchors(report_id,owner_id,analysis_run_id,corpus_id,unit_id,unit_offset,sentence_ordinal,precision,resolved_at)
VALUES($1,$2,$3,$4,$5,$6,$7,'exact',now())`, report, s.owner.ID, runID, corpusID, unitID, sentenceStart, sentence)
	require.NoError(t, err)
}

// markStarted records the Reading Book status that makes an analysed Book
// Started without a qualifying Reading day, so it is another Started Book
// rather than the Current reading.
func (s *studyHarness) markStarted(t *testing.T, book domain.Book) {
	t.Helper()
	digest := fmt.Sprintf("started%032x", time.Now().UnixNano())
	device, err := s.store.CreateDevice(s.ctx, s.owner.ID, "Palma", "started-"+digest, "keyhash")
	require.NoError(t, err)
	observed := time.Now().UTC()
	receipt, err := s.store.RecordBookStatuses(s.ctx, s.owner.ID, device.ID, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: digest, Title: book.Title, Authors: "Study"}},
		Statuses: []domain.BookStatusReport{{
			Digest: digest, Status: domain.BookStatusReading,
			StatusDate: observed.Format(time.DateOnly), ObservedAt: observed,
		}},
	}, observed)
	require.NoError(t, err)
	require.Equal(t, 1, receipt.Accepted)
	require.NoError(t, s.store.LinkUnlinkedDocument(s.ctx, s.owner.ID, digest, book.ID))
}

// nextBatch is the New-word batch Today would offer now, in stream order.
func (s *studyHarness) nextBatch(t *testing.T) []string {
	t.Helper()
	ctx := context.Background()
	progress, err := s.h.unintroducedAboveStudyFrequencyFloor(ctx, s.owner.ID, "de", s.progress())
	require.NoError(t, err)
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, "/de/study", nil)
	batch, err := s.h.nextStudyBatch(request, s.owner.ID, "de", progress, s.clock.Now())
	require.NoError(t, err)
	lemmas := make([]string, len(batch))
	for i, item := range batch {
		lemmas[i] = item.CanonicalLemma
	}
	return lemmas
}

func TestAFrequencyOrderIntroductionShowsNoReason(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.clock.Set(berlinTime(t, 25, 9, 0))

	s.page()
	s.take()
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, page, "New word")
	assert.NotContains(t, page, "data-study-reason", "a frequency-order word has no reading reason")
}
