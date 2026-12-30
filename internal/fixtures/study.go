package fixtures

// Contract status: contractual. Study candidate and Study material
// transitions must match internal/storecontract scenarios shared with
// PostgreSQL (ADR 0088).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyCandidates derives the Study stream's candidates from the analyzed
// Books' seeded occurrences in My Books, applying the learner's lemma
// corrections and exclusions. Known and Reserved vocabulary are not consulted.
func (s *Store) ListStudyCandidates(_ context.Context, owner, language string) ([]domain.StudyCandidate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listStudyCandidatesLocked(owner, language), nil
}

// listStudyCandidatesLocked is ListStudyCandidates for a caller holding s.mu.
func (s *Store) listStudyCandidatesLocked(owner, language string) []domain.StudyCandidate {
	tallies := map[domain.StudyItem]*domain.StudyCandidate{}
	for _, book := range s.books {
		if book.Source.OwnerID != owner || book.Source.Language != language || book.BookID == "" {
			continue // the Corpus is the analysed Books in My Books (ADR 0136 §2)
		}
		s.tallyStudyBookLocked(tallies, owner, language, book.BookID)
	}
	candidates := make([]domain.StudyCandidate, 0, len(tallies)+len(s.studyCandidates))
	for _, entry := range tallies {
		candidates = append(candidates, *entry)
	}
	return append(candidates, s.seededStudyCandidatesLocked(owner, language, tallies)...)
}

// tallyStudyBookLocked adds one Book's effective occurrences to the candidates'
// counts. Every Book in Reading contributes to the count: Study stays
// independent of the Book's reading-state bucket (ADR 0153 §7).
func (s *Store) tallyStudyBookLocked(tallies map[domain.StudyItem]*domain.StudyCandidate, owner, language, bookID string) {
	for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, bookID)] {
		identity, counts := s.effectiveStudyIdentityLocked(owner, bookID, language, occurrence)
		if !counts {
			continue
		}
		entry := tallies[identity]
		if entry == nil {
			entry = &domain.StudyCandidate{StudyItem: identity}
			tallies[identity] = entry
		}
		entry.Occurrences++
	}
}

// GetStudyStream is what orders the Study stream for the language: every
// candidate.
func (s *Store) GetStudyStream(ctx context.Context, owner, language string) (domain.StudyStream, error) {
	candidates, err := s.ListStudyCandidates(ctx, owner, language)
	return studyStream(candidates, err)
}

// GetStudyStreamAmong is GetStudyStream for the given identities only.
func (s *Store) GetStudyStreamAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) (domain.StudyStream, error) {
	candidates, err := s.ListStudyCandidatesAmong(ctx, owner, language, identities)
	if err != nil {
		return domain.StudyStream{}, err
	}
	return domain.StudyStream{Candidates: candidates}, nil
}

// StudyFrequencyTable returns the language's frequency table from the store's
// source: the committed, embedded tables unless a test supplied a small one
// (spec #3375 Testing Decisions).
func (s *Store) StudyFrequencyTable(language string) domain.StudyFrequencyTable {
	if s.studyFrequencies != nil {
		return s.studyFrequencies(language)
	}
	return domain.StudyFrequencyTableFor(language)
}

// WithStudyFrequencies supplies the source of the Study frequency tables,
// defaulting to the embedded ones. A test supplies a small table so its
// fixtures state their own numbers (spec #3375 Testing Decisions).
func (s *Store) WithStudyFrequencies(source domain.StudyFrequencySource) *Store {
	s.studyFrequencies = source
	return s
}

// ListStudyFrequencyForms returns the seeded surface forms of the given
// identities in the fixture's analyzed Books, applying the learner's lemma
// corrections and exclusions. It mirrors the PostgreSQL read behind the Study
// frequency floor (ADR 0088, ADR 0160).
func (s *Store) ListStudyFrequencyForms(_ context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.studyFrequencyFormsLocked(owner, language, identities), nil
}

// studyFrequencyFormsLocked is ListStudyFrequencyForms for a caller that already
// holds s.mu.
func (s *Store) studyFrequencyFormsLocked(owner, language string, identities []domain.StudyItem) map[domain.StudyItem][]string {
	wanted := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		if identity.IsIdiom() {
			continue
		}
		identity.Language = language
		wanted[identity] = true
	}
	forms := make(map[domain.StudyItem][]string)
	for _, book := range s.books {
		if book.Source.OwnerID != owner || book.Source.Language != language || book.BookID == "" {
			continue
		}
		for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, book.BookID)] {
			identity, counts := s.effectiveStudyIdentityLocked(owner, book.BookID, language, occurrence)
			if counts && wanted[identity] && occurrence.Surface != "" {
				forms[identity] = append(forms[identity], occurrence.Surface)
			}
		}
	}
	return forms
}

// studyStream pairs the candidates just read, the one place a stream's ordering
// input is assembled.
func studyStream(candidates []domain.StudyCandidate, err error) (domain.StudyStream, error) {
	if err != nil {
		return domain.StudyStream{}, err
	}
	return domain.StudyStream{Candidates: candidates}, nil
}

// StudyReadingSignals is empty in the fixture store: its canned Reading state
// carries no Device position, anchors or Lookups, so new words keep today's
// order.
func (s *Store) StudyReadingSignals(context.Context, string, string) (domain.StudyReadingSignals, error) {
	return domain.StudyReadingSignals{}, nil
}

// StudyPlacement places a word by the empty signals StudyReadingSignals gives:
// the fixture store records no Reading signals, so every word is tier 3.
func (s *Store) StudyPlacement(_ context.Context, _ string, item domain.StudyItem) (domain.StudyPlacement, error) {
	return domain.StudyPlacementOf(item, domain.StudyReadingSignals{}), nil
}

// StudyReadText is the whole of every Book the fixture store can quote: every
// Book its candidates and material name. The fixture records no Read span
// pieces, so it cannot derive Read text from them, and whole-Book Read text
// keeps its canned Study material working. A Book it does not list has no Read
// text, so this set must stay complete (spec #3349).
func (s *Store) StudyReadText(_ context.Context, owner, language string) ([]domain.StudyBookReadText, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.studyReadTextLocked(owner, language), nil
}

// studyReadTextLocked is StudyReadText for a caller holding s.mu.
func (s *Store) studyReadTextLocked(owner, language string) []domain.StudyBookReadText {
	var readText []domain.StudyBookReadText
	for _, book := range s.books {
		if book.Source.OwnerID != owner || book.Source.Language != language || book.BookID == "" {
			continue
		}
		readText = append(readText, domain.StudyBookReadText{
			BookID: book.BookID,
			Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}},
		})
	}
	return readText
}

// ListStudyCandidatesAmong is ListStudyCandidates for the given identities only.
func (s *Store) ListStudyCandidatesAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) ([]domain.StudyCandidate, error) {
	all, err := s.ListStudyCandidates(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	wanted := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		identity.Language = language
		wanted[identity] = true
	}
	var among []domain.StudyCandidate
	for _, candidate := range all {
		if wanted[candidate.StudyItem] {
			among = append(among, candidate)
		}
	}
	return among, nil
}

// seededStudyCandidatesLocked returns the seeded candidates the Books do not
// already contribute. The caller holds s.mu.
func (s *Store) seededStudyCandidatesLocked(owner, language string, tallies map[domain.StudyItem]*domain.StudyCandidate) []domain.StudyCandidate {
	var seeded []domain.StudyCandidate
	for _, item := range s.studyCandidates {
		if item.owner == owner && item.Language == language && tallies[item.StudyItem] == nil {
			seeded = append(seeded, item.StudyCandidate)
		}
	}
	return seeded
}

type seededStudyCandidate struct {
	owner string
	domain.StudyCandidate
}

// SeedStudyCandidate adds a word to the learner's Study stream without an
// analyzed Book behind it, so a browser fixture can offer a batch of several
// words. A word the Books already contribute is left to them.
func (s *Store) SeedStudyCandidate(owner string, candidate domain.StudyCandidate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.studyCandidates = append(s.studyCandidates, seededStudyCandidate{owner: owner, StudyCandidate: candidate})
}

// resolvedStudyIdentityLocked applies the learner's decision to one occurrence:
// an exclusion removes it and a correction replaces its lemma, which also
// clears the lexical discriminator. It is what a Study read that follows the
// learner's evidence resolves an occurrence to, whether or not Study counts it.
// The caller holds s.mu.
func (s *Store) resolvedStudyIdentityLocked(owner, bookID, language string, occurrence domain.LemmaReviewOccurrence) (domain.StudyItem, bool) {
	key := fixtureLemmaCorrectionKey(owner, bookID, occurrence.AnalysisRunID, occurrence.StartOffset, occurrence.EndOffset)
	if s.lemmaExclusions[key] {
		return domain.StudyItem{}, false
	}
	identity := domain.StudyItem{Language: language, CanonicalLemma: occurrence.CanonicalLemma, UPOS: domain.UPOS(strings.ToUpper(string(occurrence.UPOS))), LexicalDiscriminator: occurrence.LexicalDiscriminator}
	if corrected := s.lemmaCorrections[key]; corrected != "" {
		identity.CanonicalLemma, identity.LexicalDiscriminator = corrected, ""
	}
	return identity, true
}

// effectiveStudyIdentityLocked resolves one occurrence under the learner's
// decision and keeps it only when the domain eligibility rule counts it as
// vocabulary; a separable particle, a function word, and a part of speech
// outside vocabulary do not count. The caller holds s.mu.
func (s *Store) effectiveStudyIdentityLocked(owner, bookID, language string, occurrence domain.LemmaReviewOccurrence) (domain.StudyItem, bool) {
	identity, counts := s.resolvedStudyIdentityLocked(owner, bookID, language, occurrence)
	if !counts || !domain.OccurrenceEligible(language, identity.CanonicalLemma, occurrence.UPOS, occurrence.Dependency) {
		return domain.StudyItem{}, false
	}
	return identity, true
}

// Study is the fixture server's Study preparation seam. It stands in for the
// study job package: the fixture server binds no provider or River, so it
// prepares each word's material at once from the word itself.
type Study struct{ Store *Store }

// prepareReintroductions prepares again the material of a word in study whose
// material a correction replaced, in place of the occurrence that no longer
// resolves.
func (s Study) prepareReintroductions(ctx context.Context, owner string, progress []domain.StudyProgress) error {
	for _, item := range progress {
		if item.Withdrawn {
			continue
		}
		id, created, err := s.Store.ReserveStudyMaterial(ctx, owner, item.StudyItem)
		if err != nil {
			return err
		}
		if created {
			if err := s.Store.RecordStudyMaterialReady(ctx, owner, id, s.Store.fixtureStudyContent(owner, item.StudyItem)); err != nil {
				return err
			}
		}
	}
	return nil
}

// fixtureStudyDefaultSource is the occurrence of a word the browser fixtures
// seed without an analyzed Book behind it.
var fixtureStudyDefaultSource = domain.StudyOccurrenceRef{BookID: BookID, AnalysisRunID: ResultRunID, CorpusID: "fixture-corpus", SentenceOrdinal: 1, TokenOrdinal: 2}

// ListCurrentStudyMaterial returns every word's current Study material.
func (s *Store) ListCurrentStudyMaterial(_ context.Context, owner, language string) ([]domain.StudyMaterial, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	material := make([]domain.StudyMaterial, 0, len(s.studyMaterial))
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.Language == language && !s.studySuperseded[item.ID] && !item.IsRefresh() {
			material = append(material, cloneStudyMaterial(item))
		}
	}
	return material, nil
}

// ListStudyMaterialPositions returns each current material's Book at offset
// zero, for material in one of the language's Books. The fixture's Read text is
// the whole of every Book it lists, so no such material is ever outside it, and
// it stores no token offsets to derive another position. Canned material for a
// language without its own fixture Book borrows another language's Book; the
// fixture holds no sentence for it there, so it has no position, as the real
// store reports a sentence the current analysis no longer holds.
func (s *Store) ListStudyMaterialPositions(_ context.Context, owner, language string) (map[string]domain.StudyMaterialPosition, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	books := make(map[string]bool)
	for _, book := range s.books {
		if book.Source.OwnerID == owner && book.Source.Language == language && book.BookID != "" {
			books[book.BookID] = true
		}
	}
	positions := make(map[string]domain.StudyMaterialPosition, len(s.studyMaterial))
	for _, item := range s.studyMaterial {
		if item.OwnerID != owner || item.Language != language || s.studySuperseded[item.ID] || item.IsRefresh() || !books[item.BookID] {
			continue
		}
		positions[item.ID] = domain.StudyMaterialPosition{BookID: item.BookID}
	}
	return positions, nil
}

// GetStudyMaterial returns one Study material record.
func (s *Store) GetStudyMaterial(_ context.Context, owner, id string) (domain.StudyMaterial, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.ID == id {
			return cloneStudyMaterial(item), nil
		}
	}
	return domain.StudyMaterial{}, errNotFound
}

// CountStudyMaterial reports the ready, preparing and unpreparable words.
func (s *Store) CountStudyMaterial(_ context.Context, owner, language string) (domain.StudyMaterialCounts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var counts domain.StudyMaterialCounts
	for _, item := range s.studyMaterial {
		if item.OwnerID != owner || item.Language != language || s.studySuperseded[item.ID] || item.IsRefresh() {
			continue
		}
		switch item.State {
		case domain.StudyMaterialReady:
			counts.Ready++
		case domain.StudyMaterialPending:
			counts.Preparing++
		case domain.StudyMaterialUnpreparable:
			counts.Unpreparable++
		}
	}
	return counts, nil
}

// ReserveStudyMaterial starts a word's material as pending, reporting false
// when the word already has current material.
func (s *Store) ReserveStudyMaterial(_ context.Context, owner string, identity domain.StudyItem) (string, bool, error) {
	identity.CanonicalLemma = strings.TrimSpace(identity.CanonicalLemma)
	identity.UPOS = domain.UPOS(strings.ToUpper(strings.TrimSpace(string(identity.UPOS))))
	identity.LexicalDiscriminator = strings.TrimSpace(identity.LexicalDiscriminator)
	identity.Language = strings.ToLower(strings.TrimSpace(identity.Language))
	if identity.Language == "" || identity.CanonicalLemma == "" || (identity.UPOS == "") != identity.IsIdiom() || (identity.IsIdiom() && identity.LexicalDiscriminator != "") {
		return "", false, domain.ErrInvalidStudyMaterial
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.StudyItem == identity && !s.studySuperseded[item.ID] && !item.IsRefresh() {
			return "", false, nil
		}
	}
	id := fmt.Sprintf("fixture-study-material-%d", len(s.studyMaterial)+1)
	now := time.Now().UTC()
	s.studyMaterial = append(s.studyMaterial, domain.StudyMaterial{ID: id, OwnerID: owner, StudyItem: identity, State: domain.StudyMaterialPending, CreatedAt: now, UpdatedAt: now})
	return id, true, nil
}

// ReserveStudyRefresh starts a replacement for a word's current material,
// reporting false when one is already in flight or the word is held (ADR 0154,
// ADR 0146 §5).
func (s *Store) ReserveStudyRefresh(_ context.Context, owner string, identity domain.StudyItem, refreshOf string, ref domain.StudyOccurrenceRef) (string, bool, error) {
	identity.CanonicalLemma = strings.TrimSpace(identity.CanonicalLemma)
	identity.UPOS = domain.UPOS(strings.ToUpper(strings.TrimSpace(string(identity.UPOS))))
	identity.LexicalDiscriminator = strings.TrimSpace(identity.LexicalDiscriminator)
	identity.Language = strings.ToLower(strings.TrimSpace(identity.Language))
	if identity.Language == "" || identity.CanonicalLemma == "" || (identity.UPOS == "") != identity.IsIdiom() || (identity.IsIdiom() && identity.LexicalDiscriminator != "") {
		return "", false, domain.ErrInvalidStudyMaterial
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for _, item := range s.studyMaterial {
		if item.OwnerID != owner || item.ID != refreshOf || s.studySuperseded[item.ID] || item.IsRefresh() {
			continue
		}
		found = true
	}
	if !found {
		return "", false, errNotFound
	}
	if s.studyHeldLocked(owner, identity) {
		return "", false, nil
	}
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.RefreshOfID == refreshOf && !s.studySuperseded[item.ID] {
			return "", false, nil
		}
	}
	id := fmt.Sprintf("fixture-study-material-%d", len(s.studyMaterial)+1)
	now := time.Now().UTC()
	s.studyMaterial = append(s.studyMaterial, domain.StudyMaterial{
		ID: id, OwnerID: owner, StudyItem: identity, State: domain.StudyMaterialPending,
		RefreshOfID: refreshOf, BookID: ref.BookID, AnalysisRunID: ref.AnalysisRunID, CorpusID: ref.CorpusID,
		SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal, CreatedAt: now, UpdatedAt: now,
	})
	return id, true, nil
}

// ListStudyRefreshes returns the in-flight replacements of the learner's Study
// material in the language.
func (s *Store) ListStudyRefreshes(_ context.Context, owner, language string) ([]domain.StudyRefresh, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var refreshes []domain.StudyRefresh
	for _, item := range s.studyMaterial {
		if item.OwnerID != owner || item.Language != language || s.studySuperseded[item.ID] || !item.IsRefresh() {
			continue
		}
		refreshes = append(refreshes, domain.StudyRefresh{
			ID: item.ID, MaterialID: item.RefreshOfID, State: item.State, EvidenceFingerprint: item.EvidenceFingerprint,
			OmissionReason: item.OmissionReason, OmissionDictionaryPin: item.OmissionDictionaryPin,
		})
	}
	return refreshes, nil
}

// DeleteStudyRefresh discards an in-flight replacement that can never be used.
func (s *Store) DeleteStudyRefresh(_ context.Context, owner, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.ID == id && item.IsRefresh() && !s.studySuperseded[item.ID] {
			if s.studySuperseded == nil {
				s.studySuperseded = map[string]bool{}
			}
			s.studySuperseded[item.ID] = true
			return nil
		}
	}
	return errNotFound
}

// CompleteStudyRefreshes moves each word whose refreshed material is ready onto
// it: the earlier material is superseded, the refresh becomes ordinary current
// material, and the Learned meaning takes the new Gloss and citations. A Gloss
// that differs from the earlier Learned meaning records when it changed. The
// FSRS state, introduction and correction time are untouched (ADR 0154).
func (s *Store) CompleteStudyRefreshes(_ context.Context, owner, language string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyProgress {
		word := &s.studyProgress[i]
		if word.OwnerID != owner || word.Language != language || word.Withdrawn || s.studyHeldLocked(owner, word.StudyItem) {
			continue
		}
		for j := range s.studyMaterial {
			refresh := &s.studyMaterial[j]
			if refresh.OwnerID != owner || refresh.RefreshOfID != word.MaterialID || refresh.State != domain.StudyMaterialReady || s.studySuperseded[refresh.ID] {
				continue
			}
			if s.studySuperseded == nil {
				s.studySuperseded = map[string]bool{}
			}
			s.studySuperseded[refresh.RefreshOfID] = true
			noteMeaningRefresh(word, refresh.Gloss, now)
			word.MaterialID, word.LearnedMeaning, word.LearnedCitations = refresh.ID, refresh.Gloss, refresh.Cited.Clone()
			word.UpdatedAt = now.UTC()
			refresh.RefreshOfID = ""
		}
	}
	return nil
}

// noteMeaningRefresh records when a refresh changed a word's Learned meaning.
func noteMeaningRefresh(word *domain.StudyProgress, gloss string, now time.Time) {
	if word.LearnedMeaning != gloss {
		word.MeaningRefreshedAt = now.UTC()
	}
}

// RecordStudyMaterialReady stores a pending word's prepared material.
func (s *Store) RecordStudyMaterialReady(_ context.Context, owner, id string, content domain.StudyMaterialReadyContent) error {
	if !content.Complete() {
		return domain.ErrInvalidStudyMaterial
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyMaterial {
		item := &s.studyMaterial[i]
		if item.OwnerID != owner || item.ID != id || item.State != domain.StudyMaterialPending {
			continue
		}
		item.State = domain.StudyMaterialReady
		item.BookID, item.AnalysisRunID, item.CorpusID = content.BookID, content.AnalysisRunID, content.CorpusID
		item.SentenceOrdinal, item.TokenOrdinal = content.SentenceOrdinal, content.TokenOrdinal
		item.Sentence, item.TargetWord, item.Gloss = content.Sentence, content.TargetWord, content.Gloss
		item.SentenceTranslation = content.SentenceTranslation
		item.SentenceTranslationTargets = append([]string{}, content.SentenceTranslationTargets...)
		item.Cited, item.Passage = content.Cited.Clone(), content.Passage
		item.MatchedTokenOrdinals = append([]int{}, content.MatchedTokenOrdinals...)
		item.UpdatedAt = time.Now().UTC()
		return nil
	}
	return errNotFound
}

// RecordStudyMaterialUnpreparable marks a pending word unpreparable.
func (s *Store) RecordStudyMaterialUnpreparable(_ context.Context, owner, id, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return domain.ErrInvalidStudyMaterial
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyMaterial {
		item := &s.studyMaterial[i]
		if item.OwnerID != owner || item.ID != id || item.State != domain.StudyMaterialPending {
			continue
		}
		item.State, item.OmissionReason, item.UpdatedAt = domain.StudyMaterialUnpreparable, strings.TrimSpace(reason), time.Now().UTC()
		return nil
	}
	return errNotFound
}

// RecordStudyMaterialNoDictionaryEntry marks a pending word unpreparable for
// having no dictionary entry, with the pin of the dictionary that was asked.
func (s *Store) RecordStudyMaterialNoDictionaryEntry(_ context.Context, owner, id, pin string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyMaterial {
		item := &s.studyMaterial[i]
		if item.OwnerID != owner || item.ID != id || item.State != domain.StudyMaterialPending {
			continue
		}
		item.State, item.OmissionReason, item.OmissionDictionaryPin = domain.StudyMaterialUnpreparable, domain.StudyOmissionNoDictionaryEntry, strings.TrimSpace(pin)
		item.UpdatedAt = time.Now().UTC()
		return nil
	}
	return errNotFound
}

// ReopenStudyMaterialNoDictionaryEntry makes a no-dictionary-entry omission
// pending again when pin is not the pin it was recorded against.
func (s *Store) ReopenStudyMaterialNoDictionaryEntry(_ context.Context, owner, id, pin string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyMaterial {
		item := &s.studyMaterial[i]
		if item.OwnerID != owner || item.ID != id || s.studySuperseded[item.ID] || !item.RetriesAgainstDictionary(pin) {
			continue
		}
		item.State, item.OmissionReason, item.OmissionDictionaryPin, item.EvidenceFingerprint = domain.StudyMaterialPending, "", "", ""
		item.UpdatedAt = time.Now().UTC()
		return nil
	}
	return errNotFound
}

func cloneStudyMaterial(item domain.StudyMaterial) domain.StudyMaterial {
	item.SentenceTranslationTargets = append([]string{}, item.SentenceTranslationTargets...)
	item.Cited = item.Cited.Clone()
	item.MatchedTokenOrdinals = append([]int{}, item.MatchedTokenOrdinals...)
	return item
}

// EnqueueStudyPreparation prepares material for the next words in stream order
// that are not yet in study.
func (s Study) EnqueueStudyPreparation(ctx context.Context, owner, language string) error {
	stream, err := s.Store.GetStudyStream(ctx, owner, language)
	if err != nil {
		return err
	}
	progress, err := s.Store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	material, err := s.currentStudyMaterial(ctx, owner, language, progress)
	if err != nil {
		return err
	}
	states := make(map[domain.StudyItem]domain.StudyMaterialState, len(material))
	for _, item := range material {
		states[item.StudyItem] = item.State
	}
	reports, err := s.Store.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return err
	}
	discards, err := s.Store.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return err
	}
	ordered := domain.WithoutStudyProgress(stream.Ordered(nil), progress, domain.StudyUnofferedIdentities(reports, discards))
	for _, target := range domain.StudyPreparationTargets(ordered, states, domain.StudyPreparationPlaces{}) {
		id, created, err := s.Store.ReserveStudyMaterial(ctx, owner, target.StudyItem)
		if err != nil {
			return err
		}
		if created {
			if err := s.Store.RecordStudyMaterialReady(ctx, owner, id, s.Store.fixtureStudyContent(owner, target.StudyItem)); err != nil {
				return err
			}
		}
	}
	return s.prepareReintroductions(ctx, owner, progress)
}

// currentStudyMaterial applies ready refreshes and starts the ones an Analysis
// update calls for, then returns the material still current.
func (s Study) currentStudyMaterial(ctx context.Context, owner, language string, progress []domain.StudyProgress) ([]domain.StudyMaterial, error) {
	if err := s.Store.CompleteStudyRefreshes(ctx, owner, language, time.Now().UTC()); err != nil {
		return nil, err
	}
	material, err := s.Store.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	if material, err = s.refreshNotIntroducedMaterial(ctx, owner, progress, material); err != nil {
		return nil, err
	}
	if err := s.refreshStudyMaterial(ctx, owner, language, progress); err != nil {
		return nil, err
	}
	return material, nil
}

// refreshNotIntroducedMaterial supersedes the current material of a word not
// yet in study whose sentence an Analysis update changed or whose current
// occurrence is not an Eligible occurrence, so it is prepared again like a new
// word. A word in study keeps its material here (ADR 0154 §3).
func (s Study) refreshNotIntroducedMaterial(ctx context.Context, owner string, progress []domain.StudyProgress, material []domain.StudyMaterial) ([]domain.StudyMaterial, error) {
	inStudy := make(map[domain.StudyItem]struct{}, len(progress))
	for _, item := range progress {
		inStudy[item.StudyItem] = struct{}{}
	}
	kept := make([]domain.StudyMaterial, 0, len(material))
	for _, item := range material {
		if _, studied := inStudy[item.StudyItem]; studied || item.IsIdiom() {
			kept = append(kept, item)
			continue
		}
		replaced, err := s.refreshMaterialIfSentenceChanged(ctx, owner, item)
		if err != nil {
			return nil, err
		}
		if !replaced {
			kept = append(kept, item)
		}
	}
	return kept, nil
}

// refreshMaterialIfSentenceChanged supersedes one word's material when the
// sentence holding its token changed or its current occurrence is no longer an
// Eligible occurrence (ADR 0180 §1), reporting whether it did.
func (s Study) refreshMaterialIfSentenceChanged(ctx context.Context, owner string, item domain.StudyMaterial) (bool, error) {
	if item.State != domain.StudyMaterialReady || item.BookID == "" {
		return false, nil
	}
	located, err := s.Store.StudyOccurrenceLocator(ctx, owner, item.Source())
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	current, err := s.Store.StudyOccurrenceSentence(ctx, owner, located)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if replaced, err := s.supersedeIneligibleMaterial(ctx, owner, item, current); err != nil || replaced {
		return replaced, err
	}
	ref, action := domain.ReviewStudySentence(domain.StudySentenceEvidence{
		Source: located, Current: current.Occurrence,
		Sentence: item.Sentence, CurrentSentence: current.Text,
	})
	switch action {
	case domain.StudyRefreshNone:
		return false, nil
	case domain.StudyRefreshRelocate:
		if err := s.Store.RelocateStudyMaterial(ctx, owner, item.ID, ref); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return false, err
		}
		return false, nil
	case domain.StudyRefreshRefresh:
	}
	if err := s.Store.SupersedeStudyMaterial(ctx, owner, item.ID); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return false, err
	}
	return true, nil
}

// supersedeIneligibleMaterial supersedes one word's material when its current
// occurrence is not an Eligible occurrence, reporting whether it did.
func (s Study) supersedeIneligibleMaterial(ctx context.Context, owner string, item domain.StudyMaterial, current domain.StudySentence) (bool, error) {
	if s.Store.fixtureOccurrenceEligible(owner, item.Language, current.Occurrence) {
		return false, nil
	}
	if err := s.Store.SupersedeStudyMaterial(ctx, owner, item.ID); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return false, err
	}
	return true, nil
}

// refreshStudyMaterial replaces the material of a word in study whose sentence
// an Analysis update changed, from the same occurrence in its new sentence
// (ADR 0154). The fixture server binds no provider or River, so it prepares the
// replacement at once and completes it; the earlier card is current throughout
// in the real job flow.
func (s Study) refreshStudyMaterial(ctx context.Context, owner, language string, progress []domain.StudyProgress) error {
	if len(progress) == 0 {
		return nil
	}
	material, err := s.Store.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return err
	}
	current := make(map[domain.StudyItem]domain.StudyMaterial, len(material))
	for _, item := range material {
		current[item.StudyItem] = item
	}
	refreshes, err := s.Store.ListStudyRefreshes(ctx, owner, language)
	if err != nil {
		return err
	}
	inFlight := make(map[string]bool, len(refreshes))
	for _, refresh := range refreshes {
		inFlight[refresh.MaterialID] = true
	}
	for _, word := range progress {
		if err := s.refreshOneWord(ctx, owner, language, word, current, inFlight); err != nil {
			return err
		}
	}
	return nil
}

// refreshOneWord starts a fixture refresh for one word in study if its sentence
// changed and none is in flight.
func (s Study) refreshOneWord(ctx context.Context, owner, language string, word domain.StudyProgress, current map[domain.StudyItem]domain.StudyMaterial, inFlight map[string]bool) error {
	if word.Withdrawn || word.IsIdiom() {
		return nil
	}
	existing, ok := current[word.StudyItem]
	if !ok || existing.State != domain.StudyMaterialReady || existing.BookID == "" || inFlight[existing.ID] {
		return nil
	}
	changed, refresh, err := s.fixtureRefreshTarget(ctx, owner, word.StudyItem, existing)
	if err != nil || !refresh {
		return err
	}
	return s.applyFixtureRefresh(ctx, owner, language, word.StudyItem, existing, changed)
}

// fixtureRefreshTarget reports the changed sentence a word's material needs a
// refresh from, unless its sentence is unchanged, the learner retired it, or
// the occurrence no longer resolves to the word's identity or is not an
// Eligible occurrence (ADR 0180 §1). An unchanged sentence moves the material
// onto the new analysis (ADR 0154).
func (s Study) fixtureRefreshTarget(ctx context.Context, owner string, identity domain.StudyItem, existing domain.StudyMaterial) (domain.StudySentence, bool, error) {
	located, err := s.Store.StudyOccurrenceLocator(ctx, owner, existing.Source())
	if errors.Is(err, domain.ErrNotFound) {
		return domain.StudySentence{}, false, nil
	}
	if err != nil {
		return domain.StudySentence{}, false, err
	}
	changed, err := s.Store.StudyOccurrenceSentence(ctx, owner, located)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.StudySentence{}, false, nil
	}
	if err != nil {
		return domain.StudySentence{}, false, err
	}
	// The correction check owns an occurrence that no longer resolves to the
	// word or is not an Eligible occurrence: no refresh is started from it.
	if !s.Store.fixtureOccurrenceHolds(owner, identity, changed.Occurrence) {
		return domain.StudySentence{}, false, nil
	}
	ref, action := domain.ReviewStudySentence(domain.StudySentenceEvidence{
		Source: located, Current: changed.Occurrence, Sentence: existing.Sentence, CurrentSentence: changed.Text,
	})
	switch action {
	case domain.StudyRefreshNone:
		return domain.StudySentence{}, false, nil
	case domain.StudyRefreshRelocate:
		if err := s.Store.RelocateStudyMaterial(ctx, owner, existing.ID, ref); err != nil {
			return domain.StudySentence{}, false, err
		}
		return domain.StudySentence{}, false, nil
	case domain.StudyRefreshRefresh:
	}
	retired, err := s.Store.ListRetiredStudyOccurrencesOfWord(ctx, owner, identity)
	if err != nil {
		return domain.StudySentence{}, false, err
	}
	if domain.RetiredStudyOccurrence(retired, changed.Occurrence) {
		return domain.StudySentence{}, false, nil
	}
	return changed, true, nil
}

// fixtureOccurrenceEligible reports whether the occurrence at ref is an
// Eligible occurrence for language under the learner's decisions (ADR 0180
// §1). The occurrence is found by its target token ordinal or span rank, not
// the first token of a shared span. The caller holds no lock; the helper takes
// it.
func (s *Store) fixtureOccurrenceEligible(owner, language string, ref domain.StudyOccurrenceRef) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	occurrence, ok := s.studyOccurrenceAtLocatorLocked(owner, ref)
	if !ok {
		return false
	}
	effective, resolves := s.resolvedStudyIdentityLocked(owner, occurrence.BookID, language, occurrence)
	if !resolves {
		return false
	}
	return domain.OccurrenceEligible(language, effective.CanonicalLemma, occurrence.UPOS, occurrence.Dependency)
}

// fixtureMaterialEligibleLocked reports whether a ready material may serve a
// new word: an Idiom is unaffected, and a Book occurrence the fixture holds must
// be an Eligible occurrence under the learner's decisions (ADR 0180 §1). A
// canned material whose occurrence the fixture holds no token data for stays as
// it is. The caller holds s.mu.
func (s *Store) fixtureMaterialEligibleLocked(owner string, item domain.StudyMaterial) bool {
	if item.IsIdiom() {
		return true
	}
	located, err := s.studyLocatorLocked(owner, item.Source())
	if err != nil {
		return true
	}
	occurrence, ok := s.studyOccurrenceAtLocatorLocked(owner, located)
	if !ok {
		return true
	}
	effectiveLemma := occurrence.CanonicalLemma
	if corrected := s.lemmaCorrections[fixtureLemmaCorrectionKey(owner, occurrence.BookID, occurrence.AnalysisRunID, occurrence.StartOffset, occurrence.EndOffset)]; corrected != "" {
		effectiveLemma = corrected
	}
	return domain.OccurrenceEligible(item.Language, effectiveLemma, occurrence.UPOS, occurrence.Dependency)
}

// fixtureOccurrenceHolds reports whether the occurrence at ref still resolves
// to identity and is an Eligible occurrence under the learner's decisions. The
// occurrence is found by its target token ordinal or span rank, not the first
// token of a shared span. The caller holds no lock; the helper takes it.
func (s *Store) fixtureOccurrenceHolds(owner string, identity domain.StudyItem, ref domain.StudyOccurrenceRef) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	occurrence, ok := s.studyOccurrenceAtLocatorLocked(owner, ref)
	if !ok {
		return false
	}
	effective, resolves := s.resolvedStudyIdentityLocked(owner, occurrence.BookID, identity.Language, occurrence)
	if !resolves || effective != identity {
		return false
	}
	return domain.OccurrenceEligible(identity.Language, effective.CanonicalLemma, occurrence.UPOS, occurrence.Dependency)
}

// applyFixtureRefresh reserves, prepares at once and completes one refresh.
func (s Study) applyFixtureRefresh(ctx context.Context, owner, language string, identity domain.StudyItem, existing domain.StudyMaterial, changed domain.StudySentence) error {
	id, created, err := s.Store.ReserveStudyRefresh(ctx, owner, identity, existing.ID, changed.Occurrence)
	if err != nil || !created {
		return err
	}
	if err := s.Store.RecordStudyMaterialReady(ctx, owner, id, s.Store.fixtureRefreshContent(owner, identity, changed)); err != nil {
		return err
	}
	return s.Store.CompleteStudyRefreshes(ctx, owner, language, time.Now().UTC())
}

// fixtureRefreshContent is the material a refreshed word shows: its whole new
// sentence around the same occurrence.
func (s *Store) fixtureRefreshContent(owner string, identity domain.StudyItem, changed domain.StudySentence) domain.StudyMaterialReadyContent {
	target := identity.CanonicalLemma
	s.mu.Lock()
	for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, changed.Occurrence.BookID)] {
		if occurrence.AnalysisRunID == changed.Occurrence.AnalysisRunID && occurrence.CorpusID == changed.Occurrence.CorpusID &&
			occurrence.SentenceOrdinal == changed.Occurrence.SentenceOrdinal && occurrence.TokenOrdinal == changed.Occurrence.TokenOrdinal {
			target = occurrence.Surface
		}
	}
	s.mu.Unlock()
	return domain.StudyMaterialReadyContent{
		BookID: changed.Occurrence.BookID, AnalysisRunID: changed.Occurrence.AnalysisRunID, CorpusID: changed.Occurrence.CorpusID,
		SentenceOrdinal: changed.Occurrence.SentenceOrdinal, TokenOrdinal: changed.Occurrence.TokenOrdinal,
		Sentence: strings.TrimSpace(changed.Text), TargetWord: target,
		Gloss: "the meaning of " + identity.CanonicalLemma, SentenceTranslation: "Here " + identity.CanonicalLemma + " stands in the whole sentence.",
		SentenceTranslationTargets: []string{identity.CanonicalLemma},
	}
}

// EnsureStudyDayPlan makes or reads the learner's daily plan for the language
// and Study day, through the fixture store's own idempotent operation.
func (s Study) EnsureStudyDayPlan(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	return s.Store.EnsureStudyDayPlan(ctx, owner, language, now)
}

// PresentStudyDayPlanNewWord serves a planned new-word entry through the
// fixture store.
func (s Study) PresentStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyCard, error) {
	return s.Store.PresentStudyDayPlanNewWord(ctx, owner, planID, itemID, now)
}

// SwapStaleStudyDayPlanNewWord swaps an unshown stale planned new-word entry
// through the fixture store.
func (s Study) SwapStaleStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyDayPlanItem, bool, error) {
	return s.Store.SwapStaleStudyDayPlanNewWord(ctx, owner, planID, itemID, now)
}

// SetStudyNewWordsPerDay records the setting and amends today's plan through
// the fixture store.
func (s Study) SetStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	_, err := s.Store.ChangeStudyNewWordsPerDay(ctx, owner, language, value, now)
	return err
}

// ChangeStudyNewWordsPerDay records the setting, amends today's plan for a
// strict decrease and returns the effective previous value through the fixture
// store.
func (s Study) ChangeStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) (domain.StudyNewWordsPerDay, error) {
	return s.Store.ChangeStudyNewWordsPerDay(ctx, owner, language, value, now)
}

// SetStudyStatus records the Study status and re-plans today's plan through
// the fixture store, ensuring it exists under the new status as the Study
// service does.
func (s Study) SetStudyStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
	_, err := s.Store.ChangeStudyStatus(ctx, owner, language, status, now)
	return err
}

// ChangeStudyStatus records the Study status, amends today's plan for the
// transition and returns the previous status through the fixture store.
func (s Study) ChangeStudyStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) (domain.StudyStatus, error) {
	return s.Store.ChangeStudyStatus(ctx, owner, language, status, now)
}

// StudyReviewForecast returns tomorrow's recognition and Production review
// forecast through the fixture store.
func (s Study) StudyReviewForecast(ctx context.Context, owner, language string, now time.Time) (int, error) {
	return s.Store.StudyReviewForecast(ctx, owner, language, now)
}

// EnqueueReviewContextPreparation prepares nothing: the fixture server seeds a
// mature word's Review contexts up front, since it binds no provider or River.
func (s Study) EnqueueReviewContextPreparation(context.Context, string, string) error { return nil }

// IdiomsActive is false: the fixture server has no idiom switch.
func (s Study) IdiomsActive(string) bool { return false }

// IdiomCandidates offers no Idiom: the fixture server has no idiom switch.
func (s Study) IdiomCandidates(context.Context, string, string) ([]domain.StudyCandidate, error) {
	return nil, nil
}

// KeepIdiomReviewable changes nothing: the fixture server has no Idioms in study.
func (s Study) KeepIdiomReviewable(context.Context, string, domain.StudyProgress) (bool, error) {
	return false, nil
}

// ReviewIdiom changes nothing: the fixture server has no Idioms in study.
func (s Study) ReviewIdiom(context.Context, string, domain.StudyProgress, time.Time) (bool, error) {
	return false, nil
}

// fixtureStudyContent is the Study material the fixture server shows for a
// word: a short sentence around its lemma, taken from the first occurrence
// that resolves to the word under current evidence.
func (s *Store) fixtureStudyContent(owner string, identity domain.StudyItem) domain.StudyMaterialReadyContent {
	source := s.fixtureStudySourceForLanguage(owner, identity.Language)
	if refs, err := s.ListStudyOccurrences(context.Background(), owner, identity); err == nil && len(refs) > 0 {
		source = refs[0]
	}
	// The target word is the form the occurrence has, so Lemma review finds it.
	target := identity.CanonicalLemma
	s.mu.Lock()
	for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, source.BookID)] {
		if occurrence.AnalysisRunID == source.AnalysisRunID && occurrence.SentenceOrdinal == source.SentenceOrdinal && occurrence.TokenOrdinal == source.TokenOrdinal {
			target = occurrence.Surface
		}
	}
	s.mu.Unlock()
	return domain.StudyMaterialReadyContent{
		BookID: source.BookID, AnalysisRunID: source.AnalysisRunID, CorpusID: source.CorpusID,
		SentenceOrdinal: source.SentenceOrdinal, TokenOrdinal: source.TokenOrdinal,
		Sentence:                   "Hier steht " + target + " im Satz.",
		TargetWord:                 target,
		Gloss:                      "the meaning of " + identity.CanonicalLemma,
		SentenceTranslation:        "Here " + identity.CanonicalLemma + " stands in the sentence.",
		SentenceTranslationTargets: []string{identity.CanonicalLemma},
	}
}

// fixtureStudySourceForLanguage is an occurrence in a Book of the language,
// so canned material lies in that language's Read text; with no Book it falls
// back to the default German occurrence.
func (s *Store) fixtureStudySourceForLanguage(owner, language string) domain.StudyOccurrenceRef {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fixtureStudySourceForLanguageLocked(owner, language)
}

// fixtureStudySourceForLanguageLocked is fixtureStudySourceForLanguage for a
// caller holding s.mu.
func (s *Store) fixtureStudySourceForLanguageLocked(owner, language string) domain.StudyOccurrenceRef {
	for _, book := range s.books {
		if book.Source.OwnerID != owner || book.Source.Language != language || book.BookID == "" {
			continue
		}
		return domain.StudyOccurrenceRef{
			BookID: book.BookID, AnalysisRunID: book.AnalysisRunID, CorpusID: book.CorpusID,
			SentenceOrdinal: fixtureStudyDefaultSource.SentenceOrdinal, TokenOrdinal: fixtureStudyDefaultSource.TokenOrdinal,
		}
	}
	return fixtureStudyDefaultSource
}

// SeedStudyLanguageBook gives a language a fixture Book with Read text when it
// has none, so a browser fixture's seeded Study candidates have material
// located in Read text.
func (s *Store) SeedStudyLanguageBook(owner, language string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, book := range s.books {
		if book.Source.OwnerID == owner && book.Source.Language == language && book.BookID != "" {
			return
		}
	}
	id := "fixture-study-book-" + language
	s.books = append(s.books, domain.SourceMaterialSummary{
		Source: domain.SourceMaterial{
			ID: id + "-source", OwnerID: owner, Language: language, Title: "Study " + language,
			MediaType: "text/plain",
		},
		BookID: id, BookTitle: "Study " + language, Signals: analyzedSignals,
		AnalysisRunID: id + "-run", CorpusID: id + "-corpus",
	})
}

// ListCorpusSentences reads no sentence but the separable-verb card's, which
// stands at the default source: the fixture server has no Idiom card whose
// matched words need its tokens.
func (s *Store) ListCorpusSentences(_ context.Context, _, corpusID string, ordinals []int64) (map[int64]analyzer.Sentence, error) {
	sentences := map[int64]analyzer.Sentence{}
	if corpusID != fixtureStudyDefaultSource.CorpusID {
		return sentences, nil
	}
	for _, ordinal := range ordinals {
		if ordinal != fixtureStudyDefaultSource.SentenceOrdinal {
			continue
		}
		sentences[ordinal] = analyzer.Sentence{Text: fixtureSeparableSentence, Tokens: []analyzer.Token{
			{Surface: "Morgen"}, {Surface: "früh"}, {Surface: "stehe"}, {Surface: "ich"}, {Surface: "auf"}, {Surface: "."},
		}}
	}
	return sentences, nil
}
