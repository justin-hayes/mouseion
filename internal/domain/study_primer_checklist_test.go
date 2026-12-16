package domain

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNextStudyPrimerChecklistPageAndCardStepReady(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	card := func(id string, position int, checked bool) StudyPrimerCard {
		item := WordItem("de", id, "NOUN", "")
		c := StudyPrimerCard{ID: id, StudyItem: item, Position: position}
		if checked {
			c.CheckedAt = now
		}
		return c
	}
	eligible := func(cards ...StudyPrimerCard) map[StudyItem]bool {
		set := map[StudyItem]bool{}
		for _, c := range cards {
			set[c.StudyItem] = true
		}
		return set
	}
	all := []StudyPrimerCard{card("eins", 0, false), card("zwei", 1, false), card("drei", 2, false)}
	for name, tc := range map[string]struct {
		cards    []StudyPrimerCard
		eligible map[StudyItem]bool
		want     []string
		ready    bool
	}{
		"all eligible in position order": {
			cards: all, eligible: eligible(all...), want: []string{"eins", "zwei", "drei"}, ready: false,
		},
		"checked cards are not served": {
			cards: []StudyPrimerCard{card("eins", 0, true), card("zwei", 1, false)}, eligible: eligible(all[:2]...), want: []string{"zwei"}, ready: false,
		},
		"ineligible unchecked cards stay out and do not block the step": {
			cards: []StudyPrimerCard{card("eins", 0, false), card("zwei", 1, false)}, eligible: map[StudyItem]bool{all[1].StudyItem: true}, want: []string{"zwei"}, ready: false,
		},
		"only stale unchecked cards leave the step ready": {
			cards: []StudyPrimerCard{card("eins", 0, false)}, eligible: map[StudyItem]bool{}, want: []string{}, ready: true,
		},
		"all checked is ready": {
			cards: []StudyPrimerCard{card("eins", 0, true), card("zwei", 1, true)}, eligible: eligible(all[:2]...), want: []string{}, ready: true,
		},
		"zero cards is ready": {
			cards: nil, eligible: map[StudyItem]bool{}, want: []string{}, ready: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page := NextStudyPrimerChecklistPage(tc.cards, tc.eligible)
			got := make([]string, 0, len(page))
			for _, c := range page {
				got = append(got, c.ID)
			}
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.ready, StudyPrimerCardStepReady(tc.cards, tc.eligible))
		})
	}

	t.Run("the page is capped at ScreeningPageSize", func(t *testing.T) {
		t.Parallel()
		cards := make([]StudyPrimerCard, 0, ScreeningPageSize+5)
		ok := map[StudyItem]bool{}
		for i := range ScreeningPageSize + 5 {
			c := card(fmt.Sprintf("wort%02d", i), i, false)
			cards = append(cards, c)
			ok[c.StudyItem] = true
		}
		page := NextStudyPrimerChecklistPage(cards, ok)
		require.Len(t, page, ScreeningPageSize)
		assert.Equal(t, "wort00", page[0].ID)
		assert.Equal(t, fmt.Sprintf("wort%02d", ScreeningPageSize-1), page[ScreeningPageSize-1].ID)
		assert.False(t, StudyPrimerCardStepReady(cards, ok))
	})
}

func TestStudyPrimerCardStepCards(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	makeCard := func(id string, position int, checked bool, answer StudyPrimerAnswer, gotIt bool) StudyPrimerCard {
		card := StudyPrimerCard{ID: id, StudyItem: WordItem("de", id, "NOUN", ""), Position: position, FirstAnswer: answer}
		if checked {
			card.CheckedAt = now
		}
		if gotIt {
			card.GotItAt = now
		}
		return card
	}
	cards := []StudyPrimerCard{
		makeCard("unchecked", 0, false, "", false),
		makeCard("not-yet", 1, true, "", false),
		makeCard("already-known", 2, true, StudyPrimerAnswerAlreadyKnown, false),
		makeCard("discarded", 3, true, "", false),
		makeCard("got-it", 4, true, StudyPrimerAnswerGotIt, true),
		makeCard("again", 5, true, StudyPrimerAnswerAgain, false),
	}
	reported := makeCard("reported", 6, true, "", false)
	reported.MaterialID = "material-retired"
	cards = append(cards, reported)
	cards[1].MaterialID = "material-kept"
	cards[4].MaterialID = "material-kept"
	cards[5].MaterialID = "material-again"
	unoffered := []StudyItem{cards[3].StudyItem}
	retired := map[string]bool{"material-retired": true, "material-not-on-a-card": true}

	cohort := StudyPrimerCardStepCards(cards, unoffered, retired)
	ids := make([]string, 0, len(cohort))
	for _, card := range cohort {
		ids = append(ids, card.ID)
	}
	assert.Equal(t, []string{"not-yet", "got-it", "again"}, ids,
		"only checked, not pre-screened, not unoffered cards whose stored material is not retired; Got it stays in the cohort")

	next, ok := NextStudyPrimerCard(cohort)
	require.True(t, ok)
	assert.Equal(t, "not-yet", next.ID, "a Got-it card is excluded from serving")
	total, answered, current := StudyPrimerBatchProgress(cohort, next.ID)
	assert.Equal(t, 3, total, "Got it stays in the progress denominator")
	assert.Equal(t, 1, answered, "Got it stays in the progress numerator")
	assert.True(t, current)

	t.Run("a kept card survives an ordinary material replacement", func(t *testing.T) {
		t.Parallel()
		kept := makeCard("kept", 0, true, "", false)
		kept.MaterialID = "material-old"
		waiting := makeCard("waiting", 1, true, "", false)
		assert.Equal(t, []StudyPrimerCard{kept, waiting}, StudyPrimerCardStepCards([]StudyPrimerCard{kept, waiting}, nil, map[string]bool{"material-replacement": true}),
			"only the reported material leaves; a replaced current material does not")
	})
	t.Run("an undone report returns the retired card", func(t *testing.T) {
		t.Parallel()
		card := makeCard("reported", 0, true, "", false)
		card.MaterialID = "material-reported"
		assert.Empty(t, StudyPrimerCardStepCards([]StudyPrimerCard{card}, nil, map[string]bool{"material-reported": true}))
		assert.Equal(t, []StudyPrimerCard{card}, StudyPrimerCardStepCards([]StudyPrimerCard{card}, nil, nil))
	})
	t.Run("a held or discarded identity leaves the cohort", func(t *testing.T) {
		t.Parallel()
		held := makeCard("held", 0, true, "", false)
		assert.Empty(t, StudyPrimerCardStepCards([]StudyPrimerCard{held}, []StudyItem{held.StudyItem}, nil))
	})
}

// TestStudyPrimerCardStepQueueOrdersReadyBeforeWaitingAndDropsStoppedWords
// holds the card step's serving rules (ADR 0191 §6): a card that already holds
// material or whose word has current ready material is ready and comes before
// every waiting card; a waiting card whose preparation found no passing
// upcoming sentence (or that cannot be prepared) leaves the prospect and the
// progress count.
func TestStudyPrimerCardStepQueueOrdersReadyBeforeWaitingAndDropsStoppedWords(t *testing.T) {
	t.Parallel()
	source := StudyPrimerSource{BookID: "book-1", StartOffset: 10}
	other := StudyPrimerSource{BookID: "book-1", StartOffset: 20}
	hasMaterial := WordItem("de", "gehalten", "NOUN", "")
	readyNow := WordItem("de", "bereit", "NOUN", "")
	waiting := WordItem("de", "wartend", "NOUN", "")
	stopped := WordItem("de", "aufgegeben", "NOUN", "")
	unpreparable := WordItem("de", "kaputt", "NOUN", "")
	none := WordItem("de", "unbekannt", "NOUN", "")
	cards := []StudyPrimerCard{
		{ID: "kept", StudyItem: hasMaterial, Position: 0, MaterialID: "material-kept"},
		{ID: "waiting", StudyItem: waiting, Position: 1},
		{ID: "stopped", StudyItem: stopped, Position: 2},
		{ID: "ready", StudyItem: readyNow, Position: 3},
		{ID: "unpreparable", StudyItem: unpreparable, Position: 4},
		{ID: "none", StudyItem: none, Position: 5},
		{ID: "kept-again", StudyItem: hasMaterial, Position: 6, MaterialID: "material-kept"},
	}
	material := []StudyMaterial{
		{ID: "material-other", StudyItem: hasMaterial, State: StudyMaterialPending},
		{ID: "material-ready", StudyItem: readyNow, State: StudyMaterialReady},
		{ID: "material-waiting", StudyItem: waiting, State: StudyMaterialPending, ReadingEvidenceFingerprint: StudyPrimerSourceFingerprint(other)},
		{ID: "material-stopped", StudyItem: stopped, State: StudyMaterialPending, ReadingEvidenceFingerprint: StudyPrimerSourceFingerprint(source)},
		{ID: "material-unpreparable", StudyItem: unpreparable, State: StudyMaterialUnpreparable},
	}

	queue := StudyPrimerCardStepQueue(cards, material, source)

	cids := func(cards []StudyPrimerCard) []string {
		ids := make([]string, 0, len(cards))
		for _, card := range cards {
			ids = append(ids, card.ID)
		}
		return ids
	}
	assert.Equal(t, []string{"kept", "waiting", "ready", "none", "kept-again"}, cids(queue.Cohort),
		"dropped waiting cards leave the cohort and its N of M count")
	assert.Equal(t, []string{"kept", "ready", "kept-again"}, cids(queue.Ready),
		"cards with taken material and cards whose current material is ready are ready, in order")
	assert.Equal(t, []string{"waiting", "none"}, cids(queue.Waiting),
		"cards still being prepared wait, in order")
}

func TestStudyPrimerQualifyingWordsDropsWordsTriedWithoutSentence(t *testing.T) {
	t.Parallel()
	source := StudyPrimerSource{BookID: "book-1", StartOffset: 10}
	other := StudyPrimerSource{BookID: "book-1", StartOffset: 20}
	ready := WordItem("de", "bereit", "NOUN", "")
	pending := WordItem("de", "wartend", "NOUN", "")
	stopped := WordItem("de", "aufgegeben", "NOUN", "")
	words := []StudyPrimerWord{
		{StudyItem: ready, Ready: true},
		{StudyItem: pending, Ready: false},
		{StudyItem: stopped, Ready: false},
	}
	material := []StudyMaterial{
		{StudyItem: ready, State: StudyMaterialReady},
		{StudyItem: pending, State: StudyMaterialPending, ReadingEvidenceFingerprint: StudyPrimerSourceFingerprint(other)},
		{StudyItem: stopped, State: StudyMaterialPending, ReadingEvidenceFingerprint: StudyPrimerSourceFingerprint(source)},
	}

	qualifying := StudyPrimerQualifyingWords(words, material, source)
	require.Len(t, qualifying, 2)
	assert.Equal(t, ready, qualifying[0].StudyItem)
	assert.Equal(t, pending, qualifying[1].StudyItem, "a pending word tried against another source stays")
}
