package study

import (
	"fmt"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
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

// newPrimerPlanner is newPlanner with the Primer lane wired and on.
func newPrimerPlanner(t *testing.T, store *planStore) (*Service, *recordingRiver) {
	t.Helper()
	service, client := newPlanner(t, store)
	service.primerRead = store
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
