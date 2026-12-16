package study

import (
	"errors"
	"fmt"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// primerSignals names the given words in the Primer source Book, each coming up
// twice in the span, in rank order.
func primerSignals(items ...domain.StudyItem) domain.StudyPrimerSignals {
	words := make(map[domain.StudyItem]domain.StudyPrimerSignal, len(items))
	for i, item := range items {
		words[item] = domain.StudyPrimerSignal{Count: 2, First: i}
	}
	return domain.StudyPrimerSignals{Source: domain.StudyPrimerSource{BookID: primerBook}, Words: words}
}

// newPrimerPlanner is newPlanner with the Primer seam wired and the lane on.
func newPrimerPlanner(t *testing.T, store *planStore) (*Service, *recordingRiver) {
	t.Helper()
	service, client := newPlannerWithStore(t, &primerPlanStore{planStore: store}, store)
	return service.WithPrimer(true), client
}

// primerJobs names the material IDs the planner queued on the Primer lane.
func primerJobs(client *recordingRiver) []string {
	var ids []string
	for _, args := range client.jobs {
		if primer, ok := args.(PreparePrimerMaterialArgs); ok {
			ids = append(ids, primer.MaterialID)
		}
	}
	return ids
}

// The Primer lane keeps every qualifying word in the default span prepared, not
// one Study day's twenty (ADR 0190 §8).
func TestPrimerLanePreparesEveryWordInTheDefaultSpan(t *testing.T) {
	t.Parallel()
	const count = 25
	words := make([]domain.StudyItem, 0, count)
	for i := range count {
		words = append(words, germanNoun(fmt.Sprintf("wort%02d", i)))
	}
	store := &planStore{
		statuses:     acquiring(),
		primerBySpan: map[int]domain.StudyPrimerSignals{domain.PrimerSpanDefault: primerSignals(words...)},
	}
	service, client := newPrimerPlanner(t, store)

	plan(t, service)

	assert.Equal(t, domain.PrimerSpanDefault, store.primerSpan, "the lane counts the default span")
	assert.Len(t, store.reservedWords, count, "every unready word in the span is prepared")
	assert.Len(t, primerJobs(client), count)
}

// A session with a longer span asks for the words that span holds, and only the
// ones whose material is not ready (ADR 0190 §8).
func TestEnqueuePrimerPreparationPreparesTheRequestedSpansUnreadyWords(t *testing.T) {
	t.Parallel()
	haus, tisch := germanNoun("haus"), germanNoun("tisch")

	t.Run("the longer span's words are prepared", func(t *testing.T) {
		t.Parallel()
		store := &planStore{
			statuses: acquiring(),
			primerBySpan: map[int]domain.StudyPrimerSignals{
				domain.PrimerSpanDefault: primerSignals(haus),
				domain.PrimerSpanLong:    primerSignals(haus, tisch),
			},
		}
		service, client := newPrimerPlanner(t, store)

		require.NoError(t, service.EnqueuePrimerPreparation(t.Context(), "owner", "de", domain.PrimerSpanLong))

		assert.Equal(t, domain.PrimerSpanLong, store.primerSpan)
		assert.ElementsMatch(t, []string{"haus", "tisch"}, store.lemmas())
		assert.Len(t, primerJobs(client), 2)
	})

	t.Run("a ready word is left alone", func(t *testing.T) {
		t.Parallel()
		store := &planStore{
			statuses: acquiring(),
			primerBySpan: map[int]domain.StudyPrimerSignals{
				domain.PrimerSpanLong: primerSignals(haus, tisch),
			},
			material: []domain.StudyMaterial{{ID: "m-haus", StudyItem: haus, State: domain.StudyMaterialReady}},
		}
		service, client := newPrimerPlanner(t, store)

		require.NoError(t, service.EnqueuePrimerPreparation(t.Context(), "owner", "de", domain.PrimerSpanLong))

		assert.Equal(t, []string{"tisch"}, store.lemmas(), "only the unready word is enqueued")
		assert.Len(t, primerJobs(client), 1)
	})

	t.Run("a word tried without a passing sentence is not scanned again", func(t *testing.T) {
		t.Parallel()
		source := primerSignals(haus, tisch).Source
		store := &planStore{
			statuses: acquiring(),
			primerBySpan: map[int]domain.StudyPrimerSignals{
				domain.PrimerSpanLong: primerSignals(haus, tisch),
			},
			material: []domain.StudyMaterial{{
				ID: "m-haus", StudyItem: haus, State: domain.StudyMaterialPending,
				ReadingEvidenceFingerprint: domain.StudyPrimerSourceFingerprint(source),
			}},
		}
		service, client := newPrimerPlanner(t, store)

		require.NoError(t, service.EnqueuePrimerPreparation(t.Context(), "owner", "de", domain.PrimerSpanLong))

		assert.Equal(t, []string{"tisch"}, store.lemmas())
		assert.Len(t, primerJobs(client), 1)
	})
}

// A language the Primer lane does not serve queues nothing, and the lane's own
// gates still hold.
func TestEnqueuePrimerPreparationQueuesNothingForAnIneligibleLanguage(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	t.Run("a source-evidence language", func(t *testing.T) {
		t.Parallel()
		store := &planStore{
			statuses:     map[string]domain.StudyStatus{"la": domain.StudyStatusAcquiring},
			primerBySpan: map[int]domain.StudyPrimerSignals{domain.PrimerSpanLong: primerSignals(haus)},
		}
		service, client := newPrimerPlanner(t, store)

		require.NoError(t, service.EnqueuePrimerPreparation(t.Context(), "owner", "la", domain.PrimerSpanLong))

		assert.Empty(t, store.reservedWords)
		assert.Empty(t, client.jobs)
	})
	t.Run("the lane switched off", func(t *testing.T) {
		t.Parallel()
		store := &planStore{statuses: acquiring()}
		service, client := newPlanner(t, store)

		require.NoError(t, service.WithPrimer(false).EnqueuePrimerPreparation(t.Context(), "owner", "de", domain.PrimerSpanLong))

		assert.Empty(t, store.reservedWords)
		assert.Empty(t, client.jobs)
	})
	t.Run("the status read fails", func(t *testing.T) {
		t.Parallel()
		errStatuses := errors.New("statuses unavailable")
		store := &planStore{statusesErr: errStatuses}
		service, _ := newPrimerPlanner(t, store)

		require.ErrorIs(t, service.EnqueuePrimerPreparation(t.Context(), "owner", "de", domain.PrimerSpanLong), errStatuses)
	})
	t.Run("the span read fails", func(t *testing.T) {
		t.Parallel()
		errSignals := errors.New("signals unavailable")
		store := &planStore{statuses: acquiring(), primerSignalsErr: errSignals}
		service, _ := newPrimerPlanner(t, store)

		require.ErrorIs(t, service.EnqueuePrimerPreparation(t.Context(), "owner", "de", domain.PrimerSpanLong), errSignals)
	})
}
