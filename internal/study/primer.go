package study

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
)

// plannerPrimerStore is the Primer-specific evidence planning reads: the
// language's Primer span, the Lookup counts selection ranks by, the card
// records that name the words already retired or taken today (ADR 0178 §4–5),
// and the Pre-screened words that enter study once met in Read text (ADR 0190
// §5). The stream, status and frequency reads come from plannerStreamStore; the
// Encounter read comes from plannerMaterialReadStore.
type plannerPrimerStore interface {
	StudyPrimerSignals(ctx context.Context, owner, language string, span int) (domain.StudyPrimerSignals, error)
	IdentityLookupCounts(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]int64, error)
	ListStudyPrimerCardRecords(ctx context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error)
	ListStudyPreScreenedWords(ctx context.Context, owner, language string) ([]domain.StudyPreScreenedWord, error)
	RecordStudyPreScreenedEntrances(ctx context.Context, owner, language string, identities []domain.StudyItem, now time.Time) ([]domain.StudyPreScreenedEntrance, error)
}

// primerLaneEligible reports whether a language gets Primer preparation: it
// offers Priming under ADR 0190 §4, so an Acquiring or Maintaining language
// whose card policy is the modern-language provider route (ADR 0133, ADR 0178
// §3). A Paused language takes on no new vocabulary work, and a source-evidence
// language's Primer cards are deferred.
func primerLaneEligible(status domain.StudyStatus, language string) bool {
	return domain.StudyPrimingOffered(status, cardpolicy.For(language).SourceEvidence)
}

// planPrimerLane enters the Pre-screened words the learner has now met, then
// keeps every qualifying word within the default Primer span prepared ahead.
// Entry returns the progress the Primer lane must consult, so a word that just
// entered is not prepared as a Primer word.
func (s *Service) planPrimerLane(ctx context.Context, owner, language string, stream domain.StudyStream, progress []domain.StudyProgress, held, discarded []domain.StudyItem, states map[domain.StudyItem]domain.StudyMaterialState, current map[domain.StudyItem]domain.StudyMaterial) ([]domain.StudyProgress, error) {
	entered, err := s.enterPreScreenedWords(ctx, owner, language, progress, current, states)
	if err != nil {
		return progress, err
	}
	return entered, s.planPrimerWords(ctx, owner, language, stream, entered, held, discarded, states, current)
}

// planPrimerWords keeps every qualifying word within the default Primer span
// prepared ahead, in its own lane (ADR 0190 §8). It reads the span and the facts
// selection needs, ranks the Primer words, and enqueues one Primer preparation
// job for each of the span's words whose material is not ready. Neither the
// span's words nor the jobs touch the new-word window. A word whose pending
// material was already tried against this Primer source and found no passing
// sentence takes no place: it is scanned again only once the reading moves.
func (s *Service) planPrimerWords(ctx context.Context, owner, language string, stream domain.StudyStream, progress []domain.StudyProgress, held, discarded []domain.StudyItem, states map[domain.StudyItem]domain.StudyMaterialState, current map[domain.StudyItem]domain.StudyMaterial) error {
	if !s.primer {
		return nil
	}
	offered, err := s.primerLaneOffered(ctx, owner, language)
	if err != nil || !offered {
		return err
	}
	return s.enqueuePrimerSpan(ctx, owner, language, domain.PrimerSpanDefault, stream, progress, held, discarded, states, current)
}

// EnqueuePrimerPreparation asks for Study material for every unready qualifying
// word within span, once per word: the queueing a session start with a longer
// span does (ADR 0190 §8). A word the default-span lane already queued coalesces
// on its live River job, so the two requests prepare it once. A language not
// offered Primer preparation queues nothing. The lane's normal triggers cover a
// missed call.
func (s *Service) EnqueuePrimerPreparation(ctx context.Context, owner, language string, span int) error {
	if !s.primer {
		return nil
	}
	offered, err := s.primerLaneOffered(ctx, owner, language)
	if err != nil || !offered {
		return err
	}
	stream, err := s.planning.GetStudyStream(ctx, owner, language)
	if err != nil {
		return err
	}
	progress, err := s.planning.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	material, err := s.materialRead.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return err
	}
	current := make(map[domain.StudyItem]domain.StudyMaterial, len(material))
	states := make(map[domain.StudyItem]domain.StudyMaterialState, len(material))
	for _, item := range material {
		current[item.StudyItem] = item
		states[item.StudyItem] = item.State
	}
	held, discarded, err := s.studyHolds(ctx, owner, language)
	if err != nil {
		return err
	}
	return s.enqueuePrimerSpan(ctx, owner, language, span, stream, progress, held, discarded, states, current)
}

// primerLaneOffered reports whether the language gets Primer preparation at all:
// its status allows the lane and its card policy is the modern-language route.
func (s *Service) primerLaneOffered(ctx context.Context, owner, language string) (bool, error) {
	statuses, err := s.planning.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return false, err
	}
	return primerLaneEligible(domain.StudyStatusOf(statuses, language), language), nil
}

// enterPreScreenedWords enters study the Pre-screened words the learner has now
// met in Read text (ADR 0190 §5). It reads the language's Pre-screened words
// once, keeps those the domain says enter, and stores them in one transaction
// that rechecks live state. The entry takes Screening's write path and shares
// its first-review spread. The returned progress includes the entered words, so
// neither lane prepares them as new or Primer words; a word whose material the
// entry kept stays current, and one whose material was superseded leaves
// current and states so the 48-hour first-material lane prepares it from Read
// text in this plan.
func (s *Service) enterPreScreenedWords(ctx context.Context, owner, language string, progress []domain.StudyProgress, current map[domain.StudyItem]domain.StudyMaterial, states map[domain.StudyItem]domain.StudyMaterialState) ([]domain.StudyProgress, error) {
	if !s.primer {
		return progress, nil
	}
	candidates, err := s.primerRead.ListStudyPreScreenedWords(ctx, owner, language)
	if err != nil {
		return progress, err
	}
	met := make([]domain.StudyItem, 0, len(candidates))
	for _, candidate := range candidates {
		if domain.StudyPreScreenedEnters(candidate) {
			met = append(met, candidate.StudyItem)
		}
	}
	if len(met) == 0 {
		return progress, nil
	}
	entered, err := s.primerRead.RecordStudyPreScreenedEntrances(ctx, owner, language, met, s.now())
	if err != nil || len(entered) == 0 {
		return progress, err
	}
	// The entry's recheck may have skipped some words; read the stored progress
	// rather than assume which entered, so both lanes and the first-material
	// lane see exactly what study holds.
	fresh, err := s.planning.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return progress, err
	}
	for _, entrance := range entered {
		if entrance.MaterialKept {
			continue
		}
		delete(current, entrance.StudyItem)
		delete(states, entrance.StudyItem)
	}
	return fresh, nil
}

// enqueuePrimerSpan enqueues a Primer preparation job for every ranked word in
// span whose material is not ready and whose pending material was not already
// tried against this Primer source without a passing sentence.
func (s *Service) enqueuePrimerSpan(ctx context.Context, owner, language string, span int, stream domain.StudyStream, progress []domain.StudyProgress, held, discarded []domain.StudyItem, states map[domain.StudyItem]domain.StudyMaterialState, current map[domain.StudyItem]domain.StudyMaterial) error {
	signals, err := s.primerRead.StudyPrimerSignals(ctx, owner, language, span)
	if err != nil || signals.Source.BookID == "" || len(signals.Words) == 0 {
		return err
	}
	identities := make([]domain.StudyItem, 0, len(signals.Words))
	for item := range signals.Words {
		identities = append(identities, item)
	}
	encounters, err := s.materialRead.IdentityEncounters(ctx, owner, lookupIdentities(identities))
	if err != nil {
		return err
	}
	lookups, err := s.primerRead.IdentityLookupCounts(ctx, owner, language, identities)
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
	records, err := s.primerRead.ListStudyPrimerCardRecords(ctx, owner, language)
	if err != nil {
		return err
	}
	facts := domain.StudyPrimerFactsOf(domain.StudyPrimerEvidence{
		Signals:    signals,
		Stream:     stream,
		Encounters: encounters,
		Lookups:    lookups,
		TooRare:    tooRare,
		Progress:   progress,
		Held:       held,
		Discarded:  discarded,
		Cards:      records,
		States:     states,
	})
	words := primerPreparableWords(domain.StudyPrimerWords(facts), current, signals.Source)
	for _, word := range words {
		existing := current[word.StudyItem]
		if existing.State == domain.StudyMaterialReady {
			continue
		}
		if err := s.enqueuePrimerWord(ctx, owner, word.StudyItem, existing.ID); err != nil {
			return err
		}
	}
	return nil
}

// primerPreparableWords drops the words whose pending material was already tried
// against this Primer source and found no passing upcoming sentence: they are not
// enqueued, and they are not scanned again until the reading moves
// (ADR 0178 §6).
func primerPreparableWords(words []domain.StudyPrimerWord, current map[domain.StudyItem]domain.StudyMaterial, source domain.StudyPrimerSource) []domain.StudyPrimerWord {
	preparable := make([]domain.StudyPrimerWord, 0, len(words))
	for _, word := range words {
		if domain.StudyPrimerTriedWithoutSentence(current[word.StudyItem], source) {
			continue
		}
		preparable = append(preparable, word)
	}
	return preparable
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

// primerTooRare names the words below the Study frequency floor, reading their
// forms in batches. A language with no frequency data makes no word too rare
// (StudyFrequencyBelowFloor has no floor then).
func (s *Service) primerTooRare(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	table := s.planning.StudyFrequencyTable(language)
	forms := make(map[domain.StudyItem][]string, len(identities))
	for start := 0; start < len(identities); start += studyFrequencyReadBatch {
		end := min(start+studyFrequencyReadBatch, len(identities))
		read, err := s.planning.ListStudyFrequencyForms(ctx, owner, language, identities[start:end])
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
	tx, err := s.material.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	id := existingID
	if id == "" {
		reserved, created, err := s.material.ReserveStudyMaterialTx(ctx, tx, owner, identity)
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
