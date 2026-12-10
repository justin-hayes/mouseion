package study

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
)

// primerLaneEligible reports whether a language gets Primer preparation: only
// an Acquiring language whose card policy is the modern-language provider route
// (ADR 0133, ADR 0178 §3). A Maintaining or Paused language takes on no new
// vocabulary work, and a source-evidence language's Primer cards are deferred.
func primerLaneEligible(status domain.StudyStatus, language string) bool {
	return status == domain.StudyStatusAcquiring && !cardpolicy.For(language).SourceEvidence
}

// planPrimerWords prepares Study material for the top Primer words in its own
// lane, about one Study day's Primer offer ahead (ADR 0178 §6). It reads the
// language's Primer horizon and the facts selection needs, ranks the Primer
// words, and enqueues one Primer preparation job for each of the top
// PrimerPreparationTarget words whose material is not ready. Neither the target
// count nor the jobs touch the new-word window.
func (s *Service) planPrimerWords(ctx context.Context, owner, language string, stream domain.StudyStream, progress []domain.StudyProgress, held, discarded []domain.StudyItem, states map[domain.StudyItem]domain.StudyMaterialState, current map[domain.StudyItem]domain.StudyMaterial) error {
	if !s.primer {
		return nil
	}
	statuses, err := s.store.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return err
	}
	if !primerLaneEligible(domain.StudyStatusOf(statuses, language), language) {
		return nil
	}
	signals, err := s.store.StudyPrimerSignals(ctx, owner, language)
	if err != nil || signals.BookID == "" || len(signals.Words) == 0 {
		return err
	}
	identities := make([]domain.StudyItem, 0, len(signals.Words))
	for item := range signals.Words {
		identities = append(identities, item)
	}
	encounters, err := s.store.IdentityEncounters(ctx, owner, lookupIdentities(identities))
	if err != nil {
		return err
	}
	lookups, err := s.store.IdentityLookupCounts(ctx, owner, language, identities)
	if err != nil {
		return err
	}
	tooRare, err := s.primerTooRare(ctx, owner, language, identities)
	if err != nil {
		return err
	}
	// The Primer card rows supply the two facts selection cannot read from
	// elsewhere (ADR 0178 §5): the words a first-showing Got it retired, and the
	// words today's taken batches already hold. One read serves the whole plan.
	records, err := s.store.ListStudyPrimerCardRecords(ctx, owner, language)
	if err != nil {
		return err
	}
	retired, inBatchToday := domain.StudyPrimerCardFacts(records, domain.StudyDay(s.now()))
	facts := domain.StudyPrimerFacts{
		Signals:      signals,
		Occurrences:  studyOccurrences(stream),
		Met:          studyMet(encounters),
		LookedUp:     studyLookedUp(lookups),
		TooRare:      tooRare,
		InStudy:      studyProgressSet(progress),
		Held:         studyItemSet(held),
		Discarded:    studyItemSet(discarded),
		Retired:      retired,
		InBatchToday: inBatchToday,
		States:       states,
	}
	words := domain.StudyPrimerWords(facts)
	for _, target := range domain.StudyPrimerTargets(words) {
		existing := current[target.StudyItem]
		if existing.State == domain.StudyMaterialReady {
			continue
		}
		if err := s.enqueuePrimerWord(ctx, owner, target.StudyItem, existing.ID); err != nil {
			return err
		}
	}
	return nil
}

// lookupIdentities is the Encounter and Lookup key of each word. Primer signals
// name words only, so none is an Idiom.
func lookupIdentities(items []domain.StudyItem) []domain.LookupIdentity {
	identities := make([]domain.LookupIdentity, 0, len(items))
	for _, item := range items {
		identities = append(identities, encounterIdentityOf(item))
	}
	return identities
}

// studyOccurrences is each candidate's count across the language's Books, the
// first key of ADR 0156's tier-5 order.
func studyOccurrences(stream domain.StudyStream) map[domain.StudyItem]int64 {
	occurrences := make(map[domain.StudyItem]int64, len(stream.Candidates))
	for _, candidate := range stream.Candidates {
		occurrences[candidate.StudyItem] = candidate.Occurrences
	}
	return occurrences
}

// studyMet names the words the learner's reading met at least once.
func studyMet(encounters map[domain.LookupIdentity]domain.EncounterStats) map[domain.StudyItem]bool {
	met := make(map[domain.StudyItem]bool, len(encounters))
	for identity, stats := range encounters {
		if stats.Count > 0 {
			met[domain.WordItem(identity.Language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)] = true
		}
	}
	return met
}

// studyLookedUp names the words with at least one resolved Lookup.
func studyLookedUp(lookups map[domain.StudyItem]int64) map[domain.StudyItem]bool {
	lookedUp := make(map[domain.StudyItem]bool, len(lookups))
	for item, count := range lookups {
		if count > 0 {
			lookedUp[item] = true
		}
	}
	return lookedUp
}

// studyItemSet is the set of the given items.
func studyItemSet(items []domain.StudyItem) map[domain.StudyItem]bool {
	set := make(map[domain.StudyItem]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}

// studyProgressSet is the set of the words in study.
func studyProgressSet(progress []domain.StudyProgress) map[domain.StudyItem]bool {
	set := make(map[domain.StudyItem]bool, len(progress))
	for _, item := range progress {
		set[item.StudyItem] = true
	}
	return set
}

// primerTooRare names the words below the Study frequency floor, reading their
// forms in batches. A language with no frequency data makes no word too rare
// (StudyFrequencyBelowFloor has no floor then).
func (s *Service) primerTooRare(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	table := s.store.StudyFrequencyTable(language)
	forms := make(map[domain.StudyItem][]string, len(identities))
	for start := 0; start < len(identities); start += studyFrequencyReadBatch {
		end := min(start+studyFrequencyReadBatch, len(identities))
		read, err := s.store.ListStudyFrequencyForms(ctx, owner, language, identities[start:end])
		if err != nil {
			return nil, err
		}
		maps.Copy(forms, read)
	}
	tooRare := make(map[domain.StudyItem]bool, len(identities))
	for _, item := range identities {
		if domain.StudyFrequencyBelowFloor(item, forms[item], table) {
			tooRare[item] = true
		}
	}
	return tooRare, nil
}

// enqueuePrimerWord reserves the word's pending record, unless existingID names
// one, and inserts its Primer preparation job in the same transaction. A live
// job coalesces, so a plan never queues the same word twice.
func (s *Service) enqueuePrimerWord(ctx context.Context, owner string, identity domain.StudyItem, existingID string) (err error) {
	tx, err := s.store.Pool().Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	id := existingID
	if id == "" {
		reserved, created, err := s.store.ReserveStudyMaterialTx(ctx, tx, owner, identity)
		if err != nil {
			return err
		}
		if !created {
			return nil
		}
		id = reserved
	}
	if _, err := s.client.InsertTx(ctx, tx, PreparePrimerMaterialArgs{OwnerID: owner, MaterialID: id}, &river.InsertOpts{
		Queue: Queue, MaxAttempts: maxPreparationAttempts,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveUniqueStates},
	}); err != nil {
		return fmt.Errorf("enqueue Primer material preparation: %w", err)
	}
	return tx.Commit(ctx)
}
