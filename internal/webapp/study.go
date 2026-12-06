package webapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/justin-hayes/mouseion/internal/study"
)

// studyPageView is what the Study page renders for one study language.
type studyPageView struct {
	Language, LanguageLabel string
	// Available is whether Study serves the language.
	Available bool
	// SourceNotices are the imported-source notices the page shows, each with
	// its pin and licence (ADR 0138 §3), followed by the Wiktionary notice when
	// the language shows Wiktionary-derived data.
	SourceNotices []string
	Counts        domain.StudyMaterialCounts
	// IdiomsInStudy is true when the learner still holds an Idiom item in the
	// language that Study can offer: an Idiom already in study keeps being
	// reviewed after an operator turns the switch off, and its card still shows
	// a Wiktionary headword. A discarded Idiom is held and left out.
	IdiomsInStudy bool
	// IdiomCounts is the part of Counts that is Idioms, so the page can count
	// words and Idioms each by name.
	IdiomCounts domain.StudyMaterialCounts
	// Card is the word to show now, if one is due.
	Card *studyCardView
	// Offer is how many words the day's New-word batch holds; zero means no
	// batch is on offer. ShortBatch is true when the batch holds fewer words
	// than a full batch because more are still being prepared.
	Offer      int
	ShortBatch bool
	// OfferIdioms is how many of the Offer are Idioms.
	OfferIdioms int
	// OfferNumber is the ordinal of the batch on offer among the day's
	// batches. Declining presents it back, so a stale tap on a batch that is no
	// longer the one offered is ignored.
	OfferNumber int
	// Status is the language's Study status (ADR 0145). Under Maintaining or
	// Paused Today offers no New-word batch and says so; TakeRefused is true on
	// the page a refused take returns to.
	Status      domain.StudyStatus
	TakeRefused bool
	// Repeating is how many words are in learning and come back later today.
	Repeating int
	// RepeatingIdioms is how many of the Repeating are Idioms.
	RepeatingIdioms int
	// Remaining is how many of Today's due reviews are still unanswered, the
	// same-day repeats included. Finished is true once none is left, and stays
	// true until the next Study day.
	Remaining int
	Finished  bool
	// Reintroducing is how many due reviews wait for new Study material after a
	// correction; Withdrawn names the words a correction left with no valid
	// occurrence. Their progress is kept.
	Reintroducing int
	// FirstMaterial is how many due reviews of words migrated from Known
	// vocabulary wait for their first Study material.
	FirstMaterial int
	// Held is how many words are held by an open Wrong-word report.
	Held      int
	Withdrawn []string
	// NoSuitableContext names the words withdrawn because every context was
	// reported as unsuitable or fails the sentence-quality gate (ADR 0135 §3).
	// Their progress is kept, and they return when a new Book provides a context.
	NoSuitableContext []string
	// Reported is the card the learner has just reported as an unsuitable
	// context, shown once more in place of the next card.
	Reported *studyReportedView
	// Discarded is the Undo offer of the discard the learner has just made,
	// shown above the next card.
	Discarded *studyDiscardedView
	// WaitingForSentence names the words a correction left with valid
	// occurrences but no usable sentence yet, so their replacement material
	// could not be prepared. They stay out of Today, and return when the
	// evidence changes.
	WaitingForSentence []string
	// FluencyUnlocked is true once the finish line is reached and no offered
	// batch awaits an answer (domain.FluencyUnlocked). Fluency is the card
	// shown then, if any context is ready, and a batch the learner declined
	// stays takeable beside it.
	FluencyUnlocked bool
	Fluency         *fluencyCardView
	// NothingMature is true when Fluency is unlocked and no word is mature yet.
	NothingMature bool
	// FluencyPreparing is true when words are mature but none of their contexts
	// is ready.
	FluencyPreparing bool
	// Run is true when Today is a turn of a Study run (Start all, spec #2966):
	// its forms keep the run, and the end of the turn is the handoff in place of
	// Fluency. RunNext is the language the run goes to next, nil when none is
	// left.
	Run studyRun
	// RunSkipped names the run's skips, from the address, for "All done for
	// today".
	RunSkipped []studyRunSkipped
	// RunDegraded is true when the due counts could not be read, so the next
	// language cannot be told.
	RunDegraded bool
	// RunLabel is the language's name as the Study overview spells it.
	RunLabel string
	RunNext  *studyRunTurn
	// Batch is where the card shown stands in the current New-word batch, nil
	// when the card is not a word of it.
	Batch *studyBatchProgressView
	// Summary is the end of the batch an answer has just completed, shown once
	// in place of the next card.
	Summary *studyBatchSummaryView
}

// cardFace is what a graded card and a Fluency card present alike: the
// sentence with the target word marked, and the answer revealed by Show answer.
type cardFace struct {
	// Before, Target and After are the sentence split around the marked word.
	Before, Target, After string
	Marked                bool
	// Idiom marks an Idiom's card: Segments are the sentence with every matched
	// word marked, and TranslationHTML is the translation with its aligned
	// excerpts highlighted (owned, escaped markup).
	Idiom           bool
	Segments        []sentenceSegment
	TranslationHTML string
	ShowAnswer      bool
	Headword        string
	Gloss           string
	Translation     string
	// PartOfSpeech names a word's part of speech under its headword; it is
	// empty for an Idiom.
	PartOfSpeech string
	// EncounterLine is the answer-side "Met N× in your reading · last <age>"
	// line, empty when the word was never met or the card is an Idiom.
	EncounterLine string
	// FromTitle and FromLanguage name the Book the card's sentence comes from,
	// shown answer-side beside the encounter line. They are empty when the
	// Book cannot be named.
	FromTitle, FromLanguage string
	// Source is a source-evidence word's dictionary outline and passage; it is
	// zero for every other card.
	Source sourceCardView
}

// newCardFace builds the face of a card from its sentence and the word's
// learned meaning.
func newCardFace(language string, progress domain.StudyProgress, sentence, targetWord, translation string, showAnswer bool) cardFace {
	face := cardFace{
		ShowAnswer:  showAnswer,
		Headword:    lemmadisplay.Format(language, progress.CanonicalLemma, progress.UPOS),
		Gloss:       progress.LearnedMeaning,
		Translation: translation,
	}
	if !progress.IsIdiom() && progress.UPOS != "" {
		face.PartOfSpeech = capitalized(concordancePartOfSpeechName(progress.UPOS))
	}
	face.Before, face.Target, face.After, face.Marked = markTarget(sentence, targetWord)
	return face
}

// cardSourceSegments is a card's sentence split around its target for the
// shared source-line view. An unmarked card is its whole sentence.
func cardSourceSegments(face cardFace) []sourceTextSegment {
	if !face.Marked {
		return []sourceTextSegment{{Text: face.Before}}
	}
	return []sourceTextSegment{
		{Text: face.Before},
		{Text: face.Target, Target: true},
		{Text: face.After},
	}
}

// fluencyCardView is one Fluency card: another sentence for a mature word.
type fluencyCardView struct {
	cardFace
	ContextID string
}

// studyCardView is one card of Today.
type studyCardView struct {
	cardFace
	ProgressID, MaterialID string
	// Reps is the number of grades recorded when the card was shown. Grading
	// presents it back, so a double tap grades the card once.
	Reps         int64
	Introduction bool
	// AlreadyKnown offers the Already known answer: only on the review that
	// introduces a word, never on a later one.
	AlreadyKnown bool
	// DiscardLabel is the Discard control's label, "Discard <word> (<part of
	// speech>) everywhere" (an Idiom's: "<headword> (idiom)"), and is empty
	// where Discard is not offered: on the card of an item already held.
	DiscardLabel string
	// DiscardName and DiscardPartOfSpeech name the item on the Never study
	// control; both are empty where Discard is not offered.
	DiscardName, DiscardPartOfSpeech string
	// Corrected marks the re-introduction of a word after a correction.
	Corrected bool
	// MeaningChanged marks a refreshed word whose Learned meaning changed and
	// that the learner has not answered since. It is never shown together with
	// the Corrected mark: a correction takes precedence.
	MeaningChanged bool
	// Idiom marks the card of an Idiom, whose Report offers Unsuitable context
	// only.
	Idiom bool
	// NoReport withholds the Report control. An Idiom's Report replaces its
	// material, which cannot be prepared while the language's idiom switch is
	// off, so it is not offered then.
	NoReport bool
	// Reason is the New-word reason shown on an introduction for a reading
	// tier (spec #3261); nil on a review and a frequency-order word.
	Reason *newWordReason
	// ContextKind and ContextID say which sentence the card showed: the
	// introducing material, or a prepared Review context.
	ContextKind string
	ContextID   string
}

// newWordReason is why Study offered a new word before the answer: the word is
// coming up repeatedly in a Book's upcoming text, was looked up repeatedly in
// the language, or both in the Current reading.
type newWordReason struct {
	// Count is the upcoming count that placed the word in tier 1, tier 2 or
	// tier 3; LookupCount is the resolved Lookup count that placed it in tier 1
	// or tier 4. At least one is set, and a tier-1 reason sets both.
	Count       int
	LookupCount int
	BookTitle   string
	// Language is the Book's language, for pronunciation of the title.
	Language string
}

// study serves /{language}/study. Opening it asks for Study material to be
// prepared ahead of the new words Today will offer. It then shows the card
// that is due, or the day's New-word batch, and reports how many words are
// ready and being prepared. It never calls a provider.
func (h *Handler) study(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	view := studyPageView{Language: language, LanguageLabel: label, Available: h.services.StudyAvailable(language)}
	// A run on a language Study does not serve ends there, on the plain page.
	if view.Available {
		view.Run = studyRunOf(r.URL.Query(), shellViewFromContext(r.Context()), language)
	}
	if view.Available {
		if err := h.prepareStudyView(r, owner, &view); err != nil {
			fail(w, err)
			return
		}
		if view.Run.On {
			if err := h.loadStudyRun(r, owner, &view); err != nil {
				fail(w, err)
				return
			}
		}
		view.SourceNotices = h.pageSourceNotices(r.Context(), owner, view)
	}
	render(w, r, StudyPage(user(r), h.csrf(w, r), view))
}

// pageSourceNotices are the notices of a source-evidence language's Study page,
// each with its pin and licence (ADR 0138 §3), and the Wiktionary notice when
// the language shows Wiktionary-derived data. The dictionary's pin is the
// loaded index's own, and the translation pins are those of the passages the
// learner's Study material carries and the card shows, so an idle page credits
// what a card would, with no card to read them from.
func (h *Handler) pageSourceNotices(ctx context.Context, owner string, view studyPageView) []string {
	policy := cardpolicy.For(view.Language)
	pin := study.DictionaryPin(h.services.Dictionary, policy)
	var passagePins []string
	if view.Card != nil {
		if pin == "" {
			pin = view.Card.Source.dictionaryPin
		}
		passagePins = append(passagePins, view.Card.Source.passagePin)
	}
	if material, err := h.services.Store.Study.ListCurrentStudyMaterial(ctx, owner, view.Language); err == nil {
		for _, item := range material {
			passagePins = append(passagePins, item.Passage.TranslationPin)
		}
	} else {
		log.Printf("mouseion: list study material for source notices: %v", err)
	}
	slices.Sort(passagePins)
	notices := sourceNotices(policy, pin, passagePins...)
	if h.studyShowsWiktionary(view) {
		notices = append(notices, dictionary.AttributionNotice)
	}
	return notices
}

// studyShowsWiktionary reports whether a Study page may show Wiktionary-derived
// data: the language's Idiom switch is on, or the learner still holds an Idiom
// item, whose card still shows its Wiktionary headword. It follows the language,
// never the current card, so a page credits Wiktionary even when the card is a
// word.
func (h *Handler) studyShowsWiktionary(view studyPageView) bool {
	return view.IdiomsInStudy || (h.services.Study != nil && h.services.Study.IdiomsActive(view.Language))
}

// prepareStudyView reconciles the learner's Study reports and corrections,
// asks for material and Fluency contexts to be prepared ahead, and loads what
// the page shows.
func (h *Handler) prepareStudyView(r *http.Request, owner string, view *studyPageView) error {
	language := view.Language
	// Corrections are applied first, so a word whose sentence no longer
	// belongs to it is prepared again in the same request.
	if err := study.ReconcileReports(r.Context(), h.services.Store.Study, owner, language, h.now()); err != nil {
		return err
	}
	if err := h.reconcileStudyCorrections(r.Context(), owner, language, h.now()); err != nil {
		return err
	}
	if h.services.Study != nil {
		// Preparation is best effort: the page still reports what is ready.
		if err := h.services.Study.EnqueueStudyPreparation(r.Context(), owner, language); err != nil {
			log.Printf("mouseion: enqueue study preparation: %v", err)
		}
		// Fluency contexts are prepared for mature words by a durable job
		// too, never by this request.
		if err := h.services.Study.EnqueueFluencyPreparation(r.Context(), owner, language); err != nil {
			log.Printf("mouseion: enqueue fluency preparation: %v", err)
		}
		// Review contexts are prepared one ahead for mature reviews, in every
		// Study status, by a durable job too (ADR 0157 §7).
		if err := h.services.Study.EnqueueReviewContextPreparation(r.Context(), owner, language); err != nil {
			log.Printf("mouseion: enqueue review context preparation: %v", err)
		}
	}
	// The Undo offer of a report the learner has acted past is over: the report
	// ends as retired (ADR 0135 §3).
	if err := h.services.Store.Study.RetireClosedStudyReports(r.Context(), owner, language, h.now()); err != nil {
		return err
	}
	// The reported card is read first: while its Undo offer is shown, the page
	// offers no new batch behind it.
	if err := h.loadReportedCard(r, owner, view); err != nil {
		return err
	}
	if err := h.loadDiscardedOffer(r, owner, view); err != nil {
		return err
	}
	return h.loadStudyView(r, owner, view)
}

// noteCorrections records the words a correction left waiting for new
// material, waiting for a usable sentence, or withdrawn. A word the study job
// could not prepare new material for is withdrawn from Today either way; it is
// reported as withdrawn only when no valid occurrence of it is left.
func (h *Handler) noteCorrections(ctx context.Context, owner string, view *studyPageView, progress []domain.StudyProgress, now time.Time) error {
	for _, item := range progress {
		switch {
		case item.Withdrawn && item.WithdrawnReason == domain.StudyWithdrawnNoSuitableContext:
			view.NoSuitableContext = append(view.NoSuitableContext, lemmadisplay.Format(view.Language, item.CanonicalLemma, item.UPOS))
		case item.Withdrawn:
			occurrences, err := h.services.Store.Study.FindStudyOccurrences(ctx, owner, item.StudyItem, domain.StudyOccurrenceRef{})
			if err != nil {
				return err
			}
			word := lemmadisplay.Format(view.Language, item.CanonicalLemma, item.UPOS)
			if len(occurrences) == 0 {
				view.Withdrawn = append(view.Withdrawn, word)
			} else {
				view.WaitingForSentence = append(view.WaitingForSentence, word)
			}
		case domain.StudyAwaitsMaterial(item, now) && item.AwaitingFirstMaterial:
			view.FirstMaterial++
		case domain.StudyAwaitsMaterial(item, now):
			view.Reintroducing++
		}
	}
	return nil
}

// studyHeldCount is how many words an open Wrong-word report holds, read
// from the open reports rather than Study progress: a new word reported on its
// introduction card has no Study progress left (ADR 0135 §2). The open reports
// are few, so the read stays bounded.
func (h *Handler) studyHeldCount(ctx context.Context, owner, language string) (int, error) {
	reports, err := h.services.Store.Study.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return 0, err
	}
	held := map[domain.StudyItem]struct{}{}
	for _, identity := range domain.StudyHeldIdentities(reports) {
		held[identity] = struct{}{}
	}
	return len(held), nil
}

// studyRepeatingCount is how many words are still in learning or relearning
// once no card is due: they come back later today.
func studyRepeatingCount(progress []domain.StudyProgress) (repeating, idioms int) {
	for _, item := range progress {
		if !item.Withdrawn && !item.Held && (item.Memory.State == domain.StudyStateLearning || item.Memory.State == domain.StudyStateRelearning) {
			repeating++
			if item.IsIdiom() {
				idioms++
			}
		}
	}
	return repeating, idioms
}

// studyIdiomsOf counts the Idioms among a batch.
func studyIdiomsOf(batch []domain.StudyBatchItem) int {
	idioms := 0
	for _, item := range batch {
		if item.IsIdiom() {
			idioms++
		}
	}
	return idioms
}

// studyFinishLine is where the learner stands on Today's finish line. One count
// is Today's remaining reviews and the Study tab's chip, read after
// reconciliation, so they cannot disagree; the chip takes this value for the
// language instead of the grouped count's figure.
func (h *Handler) studyFinishLine(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) (domain.StudyToday, error) {
	shell := shellViewFromContext(ctx)
	due, err := h.studyDueIn(ctx, shell, owner, language, now)
	if err != nil {
		return domain.StudyToday{}, err
	}
	today := domain.StudyFinishLine(progress, now)
	today.Remaining, today.Finished = due, due == 0
	if shell != nil {
		shell.setStudyDue(language, due)
	}
	return today, nil
}

// studyDueIn is the language's count from the render's one grouped read, so the
// chip and Today share it. Without a shell, or when the grouped read failed, it
// reads the language's own count: Today still has its count and the chip decides
// what a failed grouped read hides.
func (h *Handler) studyDueIn(ctx context.Context, shell *shellView, owner, language string, now time.Time) (int, error) {
	if shell != nil {
		if due, err := shell.dueCounts(ctx); err == nil && shell.due.load != nil {
			return due[canonicalization.NormalizeLanguage(language)], nil
		}
	}
	return h.services.Store.Study.CountStudyReviewsDue(ctx, owner, language, now)
}

// loadStudyCounts reads the learner's Study progress, the material counts the
// page shows, Idioms included, and the language's Study status.
func (h *Handler) loadStudyCounts(r *http.Request, owner string, view *studyPageView) ([]domain.StudyProgress, domain.StudyMaterialCounts, error) {
	ctx, store := r.Context(), h.services.Store.Study
	counts, err := store.CountStudyMaterial(ctx, owner, view.Language)
	if err != nil {
		return nil, counts, err
	}
	progress, err := store.ListStudyProgress(ctx, owner, view.Language)
	if err != nil {
		return nil, counts, err
	}
	view.IdiomsInStudy = studyHoldsIdioms(progress)
	if counts, view.IdiomCounts, err = h.idiomMaterialCounts(r, owner, view.Language, counts, progress); err != nil {
		return nil, counts, err
	}
	view.Counts = counts
	if err := h.loadStudyStatus(r, owner, view); err != nil {
		return nil, counts, err
	}
	return progress, counts, nil
}

func (h *Handler) loadStudyView(r *http.Request, owner string, view *studyPageView) error {
	ctx, store, now := r.Context(), h.services.Store.Study, h.now()
	progress, counts, err := h.loadStudyCounts(r, owner, view)
	if err != nil {
		return err
	}
	// A taken-but-not-introduced word below the floor is dropped from Today
	// before it can be introduced as a card, lead a batch or hold one back
	// (ADR 0160 decision 2). It keeps its progress and material.
	progress, err = h.unintroducedAboveStudyFrequencyFloor(ctx, owner, view.Language, progress)
	if err != nil {
		return err
	}
	today, err := h.studyFinishLine(ctx, owner, view.Language, progress, now)
	if err != nil {
		return err
	}
	view.Remaining, view.Finished = today.Remaining, today.Finished
	if view.Held, err = h.studyHeldCount(ctx, owner, view.Language); err != nil {
		return err
	}
	if err := h.noteCorrections(ctx, owner, view, progress, now); err != nil {
		return err
	}
	if view.Reported != nil {
		// The reported card is shown with Undo; it is not a new card or offer.
		return nil
	}
	if err := h.loadStudyBatchSummary(r, owner, progress, now, view); err != nil {
		return err
	}
	card, err := store.NextStudyCardAmong(ctx, owner, view.Language, progress, now)
	switch {
	case err == nil:
		return h.loadStudyCard(r, owner, card, progress, now, view)
	case !errors.Is(err, domain.ErrNotFound):
		return err
	}
	view.Repeating, view.RepeatingIdioms = studyRepeatingCount(progress)
	if !today.Finished {
		// New words come only after the due reviews are answered.
		return nil
	}
	offer, err := h.studyBatchOffer(r, owner, view.Language, view.Status, progress, now)
	if err != nil {
		return err
	}
	view.Offer, view.OfferIdioms = len(offer.Batch), studyIdiomsOf(offer.Batch)
	if view.Offer > 0 {
		view.ShortBatch = domain.StudyBatchIsShort(offer.Batch, counts.Preparing)
		view.OfferNumber = offer.Ledger.OfferNumber()
		// The ledger counts a batch as offered the first time Today shows it.
		if err := store.RecordStudyBatchOffer(ctx, owner, view.Language, domain.StudyDay(now), view.OfferNumber); err != nil {
			return err
		}
	}
	view.FluencyUnlocked = domain.FluencyUnlocked(today, offer.Ledger, view.Offer > 0)
	if !view.FluencyUnlocked {
		return nil
	}
	return h.loadFluencyView(r, owner, view, progress, now)
}

// loadStudyCard shows the card that is due, with where it stands in the
// current batch.
func (h *Handler) loadStudyCard(r *http.Request, owner string, card domain.StudyCard, progress []domain.StudyProgress, now time.Time, view *studyPageView) error {
	ctx := r.Context()
	view.Card = newStudyCardView(view.Language, card, r.URL.Query().Get("answer") == "1")
	view.Batch = studyBatchProgressOf(progress, card.Progress.ID, now)
	view.Card.NoReport = card.Progress.IsIdiom() && (h.services.Study == nil || !h.services.Study.IdiomsActive(view.Language))
	h.loadCardEncounters(ctx, owner, view.Language, card.Progress, &view.Card.cardFace)
	// A Review context's sentence comes from its own Book; every other card's
	// comes from the material's source occurrence. The line shows only on the
	// answer side, so the question page pays no read for it.
	if view.Card.ShowAnswer {
		bookID := card.Material.BookID
		if card.Context != nil {
			bookID = card.Context.BookID
		}
		h.loadCardSource(ctx, owner, view.Language, bookID, &view.Card.cardFace)
	}
	attachSourceEvidence(ctx, h.services.Dictionary, view.Language, card, view.Card)
	if view.Card.Introduction {
		if err := h.loadNewWordReason(ctx, owner, view.Language, card.Progress, view.Card); err != nil {
			return err
		}
	}
	return h.markCardSentence(ctx, owner, card, view.Card)
}

// loadCardSource names the Book a card's sentence comes from, so the answer can
// say "From Title" in the Book's language. A card with no source Book, one that
// has left the library, or a failed read also leaves the line off: the title is
// display only and never blocks the card.
func (h *Handler) loadCardSource(ctx context.Context, owner, language, bookID string, face *cardFace) {
	if strings.TrimSpace(bookID) == "" || h.services.Store.MyBooks == nil {
		return
	}
	detail, err := h.services.Store.MyBooks.GetBookDetail(ctx, owner, bookID)
	if errors.Is(err, domain.ErrNotFound) {
		return
	}
	if err != nil {
		log.Printf("mouseion: load Study card source Book: %v", err)
		return
	}
	bookLanguage := detail.Book.LanguageTag
	if bookLanguage == "" {
		bookLanguage = language
	}
	face.FromTitle = myBookDisplayTitle(detail)
	face.FromLanguage = bookLanguage
}

// loadNewWordReason says why Study offered a new word, from current evidence and
// stored nowhere (spec #3261). It is shown on an introduction for a reading tier
// only: today's frequency-order word shows none. Tier 1 combines the Current
// reading's upcoming count with the language-wide Lookup count.
func (h *Handler) loadNewWordReason(ctx context.Context, owner, language string, progress domain.StudyProgress, card *studyCardView) error {
	if progress.IsIdiom() {
		return nil
	}
	signals, err := h.services.Store.Study.StudyReadingSignals(ctx, owner, language)
	if err != nil {
		return err
	}
	placement := domain.StudyPlacementOf(progress.StudyItem, signals)
	switch placement.Tier {
	case domain.StudyTierUpcomingLookedUp, domain.StudyTierUpcomingCurrent, domain.StudyTierUpcomingOther, domain.StudyTierLookedUp:
	default:
		return nil
	}
	if placement.Tier == domain.StudyTierLookedUp {
		card.Reason = &newWordReason{LookupCount: placement.LookupCount}
		return nil
	}
	detail, err := h.services.Store.MyBooks.GetBookDetail(ctx, owner, placement.BookID)
	if errors.Is(err, domain.ErrNotFound) {
		// The Book has left the library, so its title cannot be named; the
		// card still shows, without a reason.
		return nil
	}
	if err != nil {
		return err
	}
	bookLanguage := detail.Book.LanguageTag
	if bookLanguage == "" {
		bookLanguage = language
	}
	card.Reason = &newWordReason{
		Count:       placement.UpcomingCount,
		LookupCount: placement.LookupCount,
		BookTitle:   myBookDisplayTitle(detail),
		Language:    bookLanguage,
	}
	return nil
}

// loadFluencyView picks the Fluency card to show with the weighted rotation over
// the mature words' contexts (domain.NextFluencyCard). Fluency only reads Study
// progress.
func (h *Handler) loadFluencyView(r *http.Request, owner string, view *studyPageView, progress []domain.StudyProgress, now time.Time) error {
	if view.Run.On {
		// In a run the handoff takes Fluency's place.
		return nil
	}
	mature := false
	for _, item := range progress {
		mature = mature || (domain.IsStudyMature(item) && !item.Held)
	}
	if !mature {
		view.NothingMature = true
		return nil
	}
	contexts, err := h.services.Store.Study.ListStudyFluencyContexts(r.Context(), owner, view.Language)
	if err != nil {
		return err
	}
	// Show answer sends back the card it revealed, so the card cannot change
	// between its question and its answer.
	card, ok := domain.FluencyCardByID(contexts, progress, r.URL.Query().Get("context"))
	if !ok || r.URL.Query().Get("answer") != "1" {
		card, ok = domain.NextFluencyCard(domain.FluencyRotation{Contexts: contexts, Progress: progress, Recall: h.fluencyRecall(progress, now), Now: now})
	}
	if !ok {
		view.FluencyPreparing = true
		return nil
	}
	view.Fluency = newFluencyCardView(view.Language, card, r.URL.Query().Get("answer") == "1")
	h.loadCardEncounters(r.Context(), owner, view.Language, card.Progress, &view.Fluency.cardFace)
	if view.Fluency.ShowAnswer {
		h.loadCardSource(r.Context(), owner, view.Language, card.Context.BookID, &view.Fluency.cardFace)
	}
	return h.markMultiwordCard(r.Context(), owner, card.Progress, card.Context.CorpusID, card.Context.SentenceOrdinal, card.Context.TokenOrdinal, &view.Fluency.cardFace)
}

// fluencyRecall is each mature word's recall now, for the rotation's weights. A
// word whose recall cannot be computed has no entry and so no recall term.
func (h *Handler) fluencyRecall(progress []domain.StudyProgress, now time.Time) map[string]float64 {
	recaller, ok := h.services.StudyScheduler.(domain.StudyRecaller)
	if !ok {
		return nil
	}
	recall := map[string]float64{}
	for _, item := range progress {
		if !domain.IsStudyMature(item) || item.Held {
			continue
		}
		if value, err := recaller.Recall(item.Memory, now); err == nil {
			recall[item.ID] = value
		}
	}
	return recall
}

// markCardSentence marks a card's sentence from the positions its material
// stored: an Idiom's matched words, or the written form of the Multiword token
// holding a word's target. A Review-context card marks its own sentence instead.
func (h *Handler) markCardSentence(ctx context.Context, owner string, card domain.StudyCard, view *studyCardView) error {
	if card.Context != nil && !card.Progress.IsIdiom() {
		return h.markMultiwordCard(ctx, owner, card.Progress, card.Context.CorpusID, card.Context.SentenceOrdinal, card.Context.TokenOrdinal, &view.cardFace)
	}
	if err := h.markIdiomCard(ctx, owner, card, view); err != nil {
		return err
	}
	return h.markMultiwordCard(ctx, owner, card.Progress, card.Material.CorpusID, card.Material.SentenceOrdinal, card.Material.TokenOrdinal, &view.cardFace)
}

// markIdiomCard marks an Idiom card's matched words from the positions its
// material stored: the surface of each matched token of the sentence. An Idiom
// whose sentence can no longer be read keeps the marking taken from its target
// word.
func (h *Handler) markIdiomCard(ctx context.Context, owner string, card domain.StudyCard, view *studyCardView) error {
	if !card.Progress.IsIdiom() || len(card.Material.MatchedTokenOrdinals) == 0 {
		return nil
	}
	material := card.Material
	sentences, err := h.services.Store.Study.ListCorpusSentences(ctx, owner, material.CorpusID, []int64{material.SentenceOrdinal})
	if err != nil {
		return err
	}
	forms := matchedSurfaces(sentences[material.SentenceOrdinal].Tokens, material.MatchedTokenOrdinals)
	if len(forms) > 0 {
		view.markIdiom(material.Sentence, forms, material.SentenceTranslation, material.SentenceTranslationTargets)
	}
	return nil
}

// markMultiwordCard marks the written form of the Multiword token that holds a
// card's target word: the card's target stays the word (dire), and the sentence
// shows dirglielo in bold. A card whose sentence has no such token, or can no
// longer be read, keeps the marking taken from its target word.
func (h *Handler) markMultiwordCard(ctx context.Context, owner string, progress domain.StudyProgress, corpusID string, sentenceOrdinal, tokenOrdinal int64, face *cardFace) error {
	if progress.IsIdiom() {
		return nil
	}
	sentences, err := h.services.Store.Study.ListCorpusSentences(ctx, owner, corpusID, []int64{sentenceOrdinal})
	if err != nil {
		return err
	}
	face.markWrittenForm(sentences[sentenceOrdinal].MultiwordTokens, tokenOrdinal)
	return nil
}

// markWrittenForm bolds the written form of the Multiword token that holds the
// word at tokenOrdinal, when the sentence reads it as written.
func (f *cardFace) markWrittenForm(multiwords []analyzer.MultiwordToken, tokenOrdinal int64) {
	written := sentencequality.WrittenFormOf(multiwords, tokenOrdinal)
	if written == "" {
		return
	}
	sentence := f.Before + f.Target + f.After
	if before, marked, after, found := markTarget(sentence, written); found {
		f.Before, f.Target, f.After, f.Marked = before, marked, after, found
	}
}

// matchedSurfaces are the surfaces of the tokens at the matched ordinals, in
// sentence order.
func matchedSurfaces(tokens []analyzer.Token, ordinals []int) []string {
	forms := make([]string, 0, len(ordinals))
	for _, ordinal := range ordinals {
		if ordinal >= 0 && ordinal < len(tokens) {
			forms = append(forms, tokens[ordinal].Surface)
		}
	}
	return forms
}

func newFluencyCardView(language string, card domain.FluencyCard, showAnswer bool) *fluencyCardView {
	face := newCardFace(language, card.Progress, card.Context.Sentence, card.Context.TargetWord, card.Context.SentenceTranslation, showAnswer)
	if card.Progress.IsIdiom() {
		face.markIdiom(card.Context.Sentence, idiomForms(card.Context.TargetWord), card.Context.SentenceTranslation, card.Context.SentenceTranslationTargets)
	}
	return &fluencyCardView{ContextID: card.Context.ID, cardFace: face}
}

// studyTakeRefused is the query value a refused take-batch POST returns with,
// so Today can say why no batch was taken.
const studyTakeRefused = "refused"

// loadStudyStatus reads the language's Study status into the view, with whether
// the page follows a refused take.
func (h *Handler) loadStudyStatus(r *http.Request, owner string, view *studyPageView) error {
	status, err := h.studyStatus(r.Context(), owner, view.Language)
	view.Status = status
	view.TakeRefused = r.URL.Query().Get("take") == studyTakeRefused
	return err
}

// studyStatus is the language's Study status: Acquiring when none was chosen.
// It is read once per request and passed to the batch rules, which never read
// it themselves.
func (h *Handler) studyStatus(ctx context.Context, owner, language string) (domain.StudyStatus, error) {
	statuses, err := h.services.Store.Study.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return domain.StudyStatusAcquiring, err
	}
	return domain.StudyStatusOf(statuses, language), nil
}

// studyBatchOffer is what Today offers now: the batch, and the day's ledger
// and batch limit it was decided under. The batch is empty when none is on
// offer: the due reviews are not all answered, words taken earlier are not yet
// introduced, the day's cap or the backlog brake is reached, or no word is
// ready. Declining does not empty it: Today stops offering, but the batch stays
// takeable from inside Fluency. Open tells the first four apart from the last.
type studyBatchOffer struct {
	// Open is true when a batch may be offered, whether or not a word is ready.
	Open   bool
	Batch  []domain.StudyBatchItem
	Ledger domain.StudyBatchLedger
	Limit  int
}

func (h *Handler) studyBatchOffer(r *http.Request, owner, language string, status domain.StudyStatus, progress []domain.StudyProgress, now time.Time) (studyBatchOffer, error) {
	ledger, err := h.services.Store.Study.StudyBatchLedger(r.Context(), owner, language, domain.StudyDay(now))
	if err != nil {
		return studyBatchOffer{}, err
	}
	forecast := domain.StudyForecast(progress, now)
	offer := studyBatchOffer{Ledger: ledger, Limit: domain.StudyBatchesAllowed(status, forecast)}
	// New words come only after the due reviews are answered, and the words
	// already taken lead them.
	if !domain.StudyFinishLine(progress, now).Finished || len(domain.StudyUnintroduced(progress, now)) > 0 || !domain.StudyBatchOfferable(ledger, status, forecast) {
		return offer, nil
	}
	offer.Open = true
	offer.Batch, err = h.nextStudyBatch(r, owner, language, progress, now)
	return offer, err
}

// liveStudyMaterial drops current ready material whose introducing sentence now
// lies outside Read text. Material prepared while its Book was To Read can be in
// text the learner has not reached since: it must not be offered, and planning
// is asked to replace it from Read text (spec #3261, #3349). It is one set-based
// read, never one per word.
func (h *Handler) liveStudyMaterial(ctx context.Context, owner, language string, material []domain.StudyMaterial) ([]domain.StudyMaterial, error) {
	if len(material) == 0 {
		return material, nil
	}
	store := h.services.Store.Study
	read, err := store.StudyReadText(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	if !materialBookRestrictsReadText(read, material) {
		// No Book holding material leaves text outside Read text, so no
		// material can be outside it. A Book with no material may still be
		// restricted; it needs no position read.
		return material, nil
	}
	positions, err := store.ListStudyMaterialPositions(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	kept := make([]domain.StudyMaterial, 0, len(material))
	stale := false
	for _, item := range material {
		position, ok := positions[item.ID]
		if ok && !domain.InStudyReadText(read, position.BookID, position.BookStartOffset) {
			stale = true
			continue
		}
		kept = append(kept, item)
	}
	if stale && h.services.Study != nil {
		// The page never prepares material; the plan replaces the stale record.
		if err := h.services.Study.EnqueueStudyPreparation(ctx, owner, language); err != nil {
			log.Printf("mouseion: enqueue study preparation for unread material: %v", err)
		}
	}
	return kept, nil
}

// materialBookRestrictsReadText reports whether a Book holding material leaves
// text outside its Read text. Material without a Book has no occurrence to test,
// so it never asks for the positions read.
func materialBookRestrictsReadText(read []domain.StudyBookReadText, material []domain.StudyMaterial) bool {
	for _, item := range material {
		if item.BookID != "" && domain.StudyReadTextRestrictsBook(read, item.BookID) {
			return true
		}
	}
	return false
}

// nextStudyBatch is the batch Today would offer now: the words carried over
// from earlier Study days, then the first ready words in stream order that are
// not in study, not held by a Wrong-word report and not discarded.
func (h *Handler) nextStudyBatch(r *http.Request, owner, language string, progress []domain.StudyProgress, now time.Time) ([]domain.StudyBatchItem, error) {
	store := h.services.Store.Study
	material, err := store.ListCurrentStudyMaterial(r.Context(), owner, language)
	if err != nil {
		return nil, err
	}
	material, err = h.liveStudyMaterial(r.Context(), owner, language, material)
	if err != nil {
		return nil, err
	}
	// A word held by a report that left it no Study progress is passed over too,
	// as is a discarded one; both are few, and their identities are all that is
	// read.
	reports, err := store.ListOpenStudyReports(r.Context(), owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, err
	}
	discards, err := store.ListStudyDiscards(r.Context(), owner, language)
	if err != nil {
		return nil, err
	}
	held := domain.StudyUnofferedIdentities(reports, discards)
	// Only a word whose material is ready can be offered, so only those words
	// need their place in the stream: the rest of the library's candidates are
	// never read.
	lookup := domain.StudyBatchLookup(material, progress, held)
	lookup, err = h.aboveStudyFrequencyFloorItems(r.Context(), owner, language, lookup)
	if err != nil {
		return nil, err
	}
	// progress is already the words Today may show: a taken-but-not-introduced
	// word below the floor is dropped before it can lead or fill the batch
	// (ADR 0160 decision 2). A word already introduced keeps its progress and
	// reviews.
	if !domain.StudyBatchNeedsStream(lookup, progress, now) {
		// No ready word to order, or the carried-over words fill the batch:
		// the stream would change nothing, and its reading signals are the
		// costliest read on the page.
		return domain.NextStudyBatch(nil, material, progress, held, now), nil
	}
	stream, err := store.GetStudyStreamAmong(r.Context(), owner, language, lookup)
	if err != nil {
		return nil, err
	}
	idioms, err := h.readyIdiomCandidates(r, owner, language, lookup)
	if err != nil {
		return nil, err
	}
	return domain.NextStudyBatch(stream.Ordered(idioms), material, progress, held, now), nil
}

// aboveStudyFrequencyFloorItems drops the identities too rare to study
// (ADR 0160), reading only their Corpus forms. A language without frequency
// data keeps every identity, and an Idiom has no floor.
func (h *Handler) aboveStudyFrequencyFloorItems(ctx context.Context, owner, language string, identities []domain.StudyItem) ([]domain.StudyItem, error) {
	table := h.studyFrequencyTable(language)
	if table == nil || len(identities) == 0 {
		return identities, nil
	}
	forms, err := h.services.Store.Study.ListStudyFrequencyForms(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	kept := make([]domain.StudyItem, 0, len(identities))
	for _, identity := range identities {
		if domain.StudyFrequencyBelowFloor(identity, forms[identity], table) {
			continue
		}
		kept = append(kept, identity)
	}
	return kept, nil
}

// studyFrequencyTable is the language's frequency table from the store's
// source, which the server reads from the embedded tables and a test from its
// own small one (ADR 0160, spec #3375 Testing Decisions).
func (h *Handler) studyFrequencyTable(language string) domain.StudyFrequencyTable {
	if h.services.Store.Study == nil {
		return nil
	}
	return h.services.Store.Study.StudyFrequencyTable(language)
}

// unintroducedAboveStudyFrequencyFloor drops every taken-but-not-introduced word
// below the Study frequency floor, whichever Study day's batch it came from, so
// Today neither leads with, fills from, introduces nor counts it (ADR 0160
// decision 2). The dropped word keeps its progress and prepared material: it
// returns to Today if current evidence ever lifts it over the floor. It reads
// only those words' forms, and a language without frequency data keeps them all.
func (h *Handler) unintroducedAboveStudyFrequencyFloor(ctx context.Context, owner, language string, progress []domain.StudyProgress) ([]domain.StudyProgress, error) {
	table := h.studyFrequencyTable(language)
	if table == nil || len(progress) == 0 {
		return progress, nil
	}
	identities := make([]domain.StudyItem, 0, len(progress))
	for _, item := range progress {
		if domain.StudyNotYetIntroduced(item) {
			identities = append(identities, item.StudyItem)
		}
	}
	if len(identities) == 0 {
		return progress, nil
	}
	forms, err := h.services.Store.Study.ListStudyFrequencyForms(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	dropped := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		if domain.StudyFrequencyBelowFloor(identity, forms[identity], table) {
			dropped[identity] = true
		}
	}
	if len(dropped) == 0 {
		return progress, nil
	}
	kept := make([]domain.StudyProgress, 0, len(progress)-len(dropped))
	for _, item := range progress {
		if dropped[item.StudyItem] {
			continue
		}
		kept = append(kept, item)
	}
	return kept, nil
}

// studyHoldsIdioms reports whether the learner's Study progress holds an Idiom
// item Study can still offer. A discarded Idiom is held: it keeps the progress
// row of a graded item but stops being reviewed, so its page shows no
// Wiktionary headword.
func studyHoldsIdioms(progress []domain.StudyProgress) bool {
	for _, item := range progress {
		if item.IsIdiom() && !item.Held {
			return true
		}
	}
	return false
}

// idiomMaterialCounts splits the Idioms out of the counts, so the page can
// count each kind by name, and returns the counts to show. While the language's
// idiom switch is off no Idiom is prepared or offered, so an Idiom that is not
// in study is taken out of the counts: a pending one must not hold the "still
// being prepared" note up. An Idiom already in study stays counted like a word
// in study, since it keeps being reviewed.
func (h *Handler) idiomMaterialCounts(r *http.Request, owner, language string, counts domain.StudyMaterialCounts, progress []domain.StudyProgress) (domain.StudyMaterialCounts, domain.StudyMaterialCounts, error) {
	var idioms domain.StudyMaterialCounts
	material, err := h.services.Store.Study.ListCurrentStudyMaterial(r.Context(), owner, language)
	if err != nil {
		return counts, idioms, err
	}
	active := h.services.Study != nil && h.services.Study.IdiomsActive(language)
	inStudy := map[domain.StudyItem]bool{}
	for _, item := range progress {
		inStudy[item.StudyItem] = true
	}
	for _, item := range material {
		if !item.IsIdiom() {
			continue
		}
		if !active && !inStudy[item.StudyItem] {
			switch item.State {
			case domain.StudyMaterialReady:
				counts.Ready--
			case domain.StudyMaterialPending:
				counts.Preparing--
			case domain.StudyMaterialUnpreparable:
				counts.Unpreparable--
			}
			continue
		}
		switch item.State {
		case domain.StudyMaterialReady:
			idioms.Ready++
		case domain.StudyMaterialPending:
			idioms.Preparing++
		case domain.StudyMaterialUnpreparable:
			idioms.Unpreparable++
		}
	}
	return counts, idioms, nil
}

// readyIdiomCandidates are the Idioms among the lookup that are still Study
// candidates: Idioms rank in the stream with words (ADR 0137 §4). None are
// while the language's idiom switch is off, so no new Idiom is offered then.
func (h *Handler) readyIdiomCandidates(r *http.Request, owner, language string, lookup []domain.StudyItem) ([]domain.StudyCandidate, error) {
	wanted := map[domain.StudyItem]bool{}
	for _, item := range lookup {
		if item.IsIdiom() {
			wanted[item] = true
		}
	}
	if len(wanted) == 0 || h.services.Study == nil {
		return nil, nil
	}
	all, err := h.services.Study.IdiomCandidates(r.Context(), owner, language)
	if err != nil {
		return nil, err
	}
	var candidates []domain.StudyCandidate
	for _, candidate := range all {
		if wanted[candidate.StudyItem] {
			candidates = append(candidates, candidate)
		}
	}
	return candidates, nil
}

func newStudyCardView(language string, card domain.StudyCard, showAnswer bool) *studyCardView {
	memory := card.Progress.Memory
	discardName, discardPartOfSpeech := studyDiscardParts(language, card.Progress)
	sentence, target, translation := card.Material.Sentence, card.Material.TargetWord, card.Material.SentenceTranslation
	face := newCardFace(language, card.Progress, sentence, target, translation, showAnswer)
	contextKind, contextID := domain.ReviewContextIntroducing, ""
	if card.Context != nil {
		context := card.Context
		face = newCardFace(language, card.Progress, context.Sentence, context.TargetWord, context.SentenceTranslation, showAnswer)
		face.Gloss = context.Gloss
		contextKind, contextID = domain.ReviewContextReview, context.ID
	}
	if card.Progress.IsIdiom() {
		face.markIdiom(card.Material.Sentence, idiomForms(card.Material.TargetWord), card.Material.SentenceTranslation, card.Material.SentenceTranslationTargets)
	}
	corrected := card.Progress.Corrected()
	return &studyCardView{
		cardFace:   face,
		ProgressID: card.Progress.ID, MaterialID: card.Progress.MaterialID,
		Reps:         memory.Reps,
		Introduction: memory.State == domain.StudyStateNew || memory.State == domain.StudyStateLearning,
		AlreadyKnown: domain.StudyAlreadyKnownOffered(card.Progress),
		Corrected:    corrected,
		// A correction outranks the note of a refresh; the two are never shown
		// together.
		MeaningChanged: !corrected && card.Progress.MeaningChanged(),
		Idiom:          card.Progress.IsIdiom(),
		DiscardLabel:   studyDiscardLabel(language, card.Progress),
		DiscardName:    discardName, DiscardPartOfSpeech: discardPartOfSpeech,
		ContextKind: string(contextKind), ContextID: contextID,
	}
}

// markTarget splits a sentence around the first whole-word occurrence of the
// target word, so the template can mark it.
func markTarget(sentence, target string) (before, marked, after string, found bool) {
	target = strings.TrimSpace(target)
	if target == "" {
		return sentence, "", "", false
	}
	for from := 0; from <= len(sentence); {
		index := strings.Index(sentence[from:], target)
		if index < 0 {
			break
		}
		start, end := from+index, from+index+len(target)
		if wordBoundary(sentence, start, end) {
			return sentence[:start], sentence[start:end], sentence[end:], true
		}
		from = start + 1
	}
	return sentence, "", "", false
}

// wordBoundary reports whether sentence[start:end] is not part of a longer
// word.
func wordBoundary(sentence string, start, end int) bool {
	if previous, _ := utf8.DecodeLastRuneInString(sentence[:start]); unicode.IsLetter(previous) || unicode.IsDigit(previous) {
		return false
	}
	if next, _ := utf8.DecodeRuneInString(sentence[end:]); unicode.IsLetter(next) || unicode.IsDigit(next) {
		return false
	}
	return true
}

// studyForm reads the language of a Study action and answers the request when
// it is missing or the language has no Study. It returns the language and the
// page to return to.
func (h *Handler) studyForm(w http.ResponseWriter, r *http.Request) (language, back string, ok bool) {
	if !h.checkCSRF(w, r) {
		return "", "", false
	}
	language = canonicalization.NormalizeLanguage(r.FormValue("language"))
	if language == "" || !h.services.StudyAvailable(language) {
		http.NotFound(w, r)
		return "", "", false
	}
	// The run, if the form carries one, comes back with the redirect.
	return language, studyBackWith(studyLanguagePath(pageKindStudy, language), studyRunOf(r.Form, shellViewFromContext(r.Context()), language).Query()), true
}

// takeStudyBatch introduces the words of today's New-word batch.
func (h *Handler) takeStudyBatch(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	status, err := h.studyStatus(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	if status != domain.StudyStatusAcquiring {
		// Under Maintaining or Paused no batch is taken, from Today or from
		// Fluency; say so rather than redirecting silently.
		redirect(w, r, studyBackWith(back, "take="+studyTakeRefused))
		return
	}
	offer, err := h.studyBatchOffer(r, owner, language, status, progress, now)
	if err != nil {
		fail(w, err)
		return
	}
	if len(offer.Batch) == 0 {
		// Nothing is on offer: a repeated tap, or the day's limit is reached.
		redirect(w, r, back)
		return
	}
	_, err = store.TakeStudyBatch(r.Context(), owner, language, domain.StudyDay(now), now, offer.Limit, offer.Batch)
	switch {
	case errors.Is(err, domain.ErrStudyBatchLimit), errors.Is(err, domain.ErrNotFound):
		// A repeated tap, or a batch that is no longer there: show Today again.
		redirect(w, r, back)
		return
	case err != nil:
		fail(w, err)
		return
	}
	if h.services.Study != nil {
		// Taking a batch is one of the moments preparation runs ahead.
		if err := h.services.Study.EnqueueStudyPreparation(r.Context(), owner, language); err != nil {
			log.Printf("mouseion: enqueue study preparation: %v", err)
		}
	}
	redirect(w, r, back)
}

// declineStudyBatch declines today's New-word batch. It introduces no word.
func (h *Handler) declineStudyBatch(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	owner, now := user(r).ID, h.now()
	progress, err := h.services.Store.Study.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	status, err := h.studyStatus(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	offer, err := h.studyBatchOffer(r, owner, language, status, progress, now)
	if err != nil {
		fail(w, err)
		return
	}
	if number, numberErr := strconv.Atoi(r.FormValue("offer")); !offer.Open || len(offer.Batch) == 0 || offer.Ledger.Declined > 0 || numberErr != nil || number != offer.Ledger.OfferNumber() {
		// A stale tap: the batch it answers is not the one on offer now, or
		// Today has already stopped offering.
		redirect(w, r, back)
		return
	}
	err = h.services.Store.Study.DeclineStudyBatch(r.Context(), owner, language, domain.StudyDay(now), offer.Limit)
	if err != nil && !errors.Is(err, domain.ErrStudyBatchLimit) {
		fail(w, err)
		return
	}
	redirect(w, r, back)
}

// gradeStudyCard records the learner's grade for the card they were shown.
func (h *Handler) gradeStudyCard(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	grade, ok := domain.ParseStudyGrade(r.FormValue("grade"))
	reps, repsErr := strconv.ParseInt(r.FormValue("reps"), 10, 64)
	progressID := strings.TrimSpace(r.FormValue("progress"))
	if !ok || repsErr != nil || reps < 0 || progressID == "" {
		http.Error(w, "invalid grade", http.StatusBadRequest)
		return
	}
	// A page that predates Review contexts sends no kind; it showed the
	// introducing sentence.
	contextKind, kindOK := domain.ParseReviewContextKind(strings.TrimSpace(r.FormValue("context_kind")))
	if !kindOK {
		contextKind = domain.ReviewContextIntroducing
	}
	contextID := strings.TrimSpace(r.FormValue("context_id"))
	if (contextKind == domain.ReviewContextReview) != (contextID != "") {
		http.Error(w, "invalid context", http.StatusBadRequest)
		return
	}
	if h.services.StudyScheduler == nil {
		fail(w, errors.New("study scheduler is not configured"))
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	current := findStudyProgress(progress, progressID)
	if current == nil {
		http.NotFound(w, r)
		return
	}
	if current.Memory.Reps != reps || !domain.StudyCardIsDue(*current, now) {
		redirect(w, r, back)
		return
	}
	after, err := h.services.StudyScheduler.Schedule(current.Memory, grade, now)
	if err != nil {
		fail(w, err)
		return
	}
	err = store.RecordStudyGrade(r.Context(), owner, domain.StudyGradeRecord{
		ProgressID: progressID, ExpectedReps: reps, Grade: grade, ReviewedAt: now, StudyDay: domain.StudyDay(now), After: after,
		ContextKind: contextKind, ReviewContextID: contextID,
	})
	switch {
	case err == nil:
		h.prepareAfterReviewContext(r, owner, language, current, contextKind)
		redirect(w, r, studyAnswerBack(back, progress, progressID, now))
	case errors.Is(err, domain.ErrStudyStale):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// prepareAfterReviewContext queues the next preparation when a Mature review
// used a Review context: the review has used up its one-ahead slot, so the next
// one is prepared as taking a batch does (ADR 0157 §7). It is best effort; the
// review is already stored.
func (h *Handler) prepareAfterReviewContext(r *http.Request, owner, language string, current *domain.StudyProgress, kind domain.ReviewContextKind) {
	if kind != domain.ReviewContextReview || !domain.IsStudyMature(*current) || h.services.Study == nil {
		return
	}
	if err := h.services.Study.EnqueueStudyPreparation(r.Context(), owner, language); err != nil {
		log.Printf("mouseion: enqueue study preparation after a Review context: %v", err)
	}
}

func findStudyProgress(progress []domain.StudyProgress, id string) *domain.StudyProgress {
	for i := range progress {
		if progress[i].ID == id {
			return &progress[i]
		}
	}
	return nil
}

// alreadyKnownStudyCard records the learner's Already known answer to the card
// that introduces a word (ADR 0136 §1). It is an answer, never a grade: an
// Already-known event is stored and the word enters study Mature, with the
// introduction's place in the taken batch complete. It is refused for any
// review after the introduction.
func (h *Handler) alreadyKnownStudyCard(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	reps, repsErr := strconv.ParseInt(r.FormValue("reps"), 10, 64)
	progressID := strings.TrimSpace(r.FormValue("progress"))
	if repsErr != nil || reps < 0 || progressID == "" {
		http.Error(w, "invalid answer", http.StatusBadRequest)
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	current := findStudyProgress(progress, progressID)
	if current == nil {
		http.NotFound(w, r)
		return
	}
	if current.Memory.Reps != reps || !domain.StudyCardIsDue(*current, now) || !domain.StudyAlreadyKnownOffered(*current) {
		redirect(w, r, back)
		return
	}
	err = store.RecordStudyAlreadyKnown(r.Context(), owner, domain.StudyAlreadyKnownRecord{
		ProgressID: progressID, ExpectedReps: reps, AnsweredAt: now, StudyDay: domain.StudyDay(now),
		After: domain.StudyAlreadyKnownMemory(current.Memory, now),
	})
	switch {
	case err == nil:
		redirect(w, r, studyAnswerBack(back, progress, progressID, now))
	case errors.Is(err, domain.ErrStudyStale):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// recordFluencyResponse records the learner's answer to a Fluency card. Fluency
// is ungraded: the answer is kept as evidence and never changes Study progress
// or the schedule.
func (h *Handler) recordFluencyResponse(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	response, ok := domain.ParseFluencyResponse(r.FormValue("response"))
	contextID := strings.TrimSpace(r.FormValue("context"))
	if !ok || contextID == "" {
		http.Error(w, "invalid response", http.StatusBadRequest)
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	// A response is accepted only where the page shows Fluency; one sent before
	// is a stale tap on a card that is no longer there.
	unlocked, err := h.fluencyUnlocked(r, owner, language, progress, now)
	if err != nil {
		fail(w, err)
		return
	}
	if !unlocked {
		redirect(w, r, back)
		return
	}
	err = store.RecordStudyFluencyResponse(r.Context(), owner, domain.FluencyResponseRecord{ContextID: contextID, Response: response, RespondedAt: now})
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		fail(w, err)
		return
	}
	redirect(w, r, back)
}

// fluencyUnlocked applies the page's unlock rule (domain.FluencyUnlocked) to
// the learner's current state.
func (h *Handler) fluencyUnlocked(r *http.Request, owner, language string, progress []domain.StudyProgress, now time.Time) (bool, error) {
	today := domain.StudyFinishLine(progress, now)
	if !today.Finished {
		return false, nil
	}
	status, err := h.studyStatus(r.Context(), owner, language)
	if err != nil {
		return false, err
	}
	offer, err := h.studyBatchOffer(r, owner, language, status, progress, now)
	if err != nil {
		return false, err
	}
	return domain.FluencyUnlocked(today, offer.Ledger, len(offer.Batch) > 0), nil
}
