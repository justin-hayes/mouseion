package webapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"sort"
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
	"github.com/justin-hayes/mouseion/internal/studycard"
)

// studySessionStore is the Today card's seam (study.go): the learner's progress
// and daily plan, the next card and grading or answering it, the batch
// summary's review logs, the sentence marking, the Study status the batch rules
// read, and the report and correction reads the page runs before choosing a
// card. It embeds StudyGradeStore, so the card, its Already-known answer and
// the summary's review logs each cost one entry.
type studySessionStore interface {
	StudyGradeStore
	studyDayPlanStore
	studyReasonStore
	studySentencesStore
	studyStatusReadStore
	studyProgressStore
	ListOpenStudyReports(ctx context.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error)
	RetireClosedStudyReports(ctx context.Context, owner, language string, now time.Time) error
}

// studyDayPlanStore is the Today page's seam on the daily plan: the start mark
// on the plan, the shown mark on the entry served as its card, reading the
// plan, and the minimal Production tombstone and restore (ADR 0193 §4, §6,
// §7, §11). The Study service makes the plan.
type studyDayPlanStore interface {
	StartStudyDayPlan(ctx context.Context, owner, planID string, now time.Time) error
	ShowStudyDayPlanItem(ctx context.Context, owner, planID, itemID string, now time.Time) error
	GetStudyDayPlan(ctx context.Context, owner, language, studyDay string) (domain.StudyDayPlan, error)
	RemoveStudyDayPlanItem(ctx context.Context, owner, planID, itemID string, reason domain.StudyDayPlanRemovalReason, now time.Time) error
	RestoreIneligibleStudyDayPlanProductionItem(ctx context.Context, owner, language string, item domain.StudyItem, now time.Time) error
}

// studyProductionContextReadStore is the Review contexts and Read text a
// Production card's sentence choice reads.
type studyProductionContextReadStore interface {
	ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error)
	StudyReadText(ctx context.Context, owner, language string) ([]domain.StudyBookReadText, error)
}

// studyDayPlanEnsurer is the store's idempotent plan make/read, used by a
// handler built without a Study service (the fixture tests).
type studyDayPlanEnsurer interface {
	EnsureStudyDayPlan(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error)
}

// studyBatchStore is the New-word batch's seam (study.go): the day's ledger and
// offer, taking or declining it, the material and stream the offer is chosen
// from, the holds and frequency floor it passes over, and the learner's
// progress. The offer reads are narrower seams of their own, because Keep going
// asks them without the writes.
type studyBatchStore interface {
	studyBatchOfferStore
	studyBatchWriteStore
	studyProgressStore
}

// studySessionBatchStore is the aggregate the Today handler group holds: the
// card's seam, the New-word batch's, the Primer surface's, and the report
// reconciliation the page runs before it loads. Today reads one store value
// through it (ADR 0088), and the Study store embeds it so wiring still passes
// one value to every family.
type studySessionBatchStore interface {
	studySessionStore
	studyBatchStore
	primerStore
	StudyReportStore
	studyProductionChoiceStore
	StudyMaterialPlacementStore
	studyFrequencyStore
	studyProductionContextReadStore
}

// studySentencesStore is the Corpus sentence read behind a card's marking,
// shared by Today's cards and Production.
type studySentencesStore interface {
	ListCorpusSentences(ctx context.Context, owner, corpusID string, ordinals []int64) (map[int64]analyzer.Sentence, error)
}

// studyOpenReportsStore is the open reports read, which names the words a
// Wrong-word report holds.
type studyOpenReportsStore interface {
	ListOpenStudyReports(ctx context.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error)
}

// studyCorrectedOccurrenceStore is the cheaper correction read that reports
// whether a withdrawn word still has a valid occurrence.
type studyCorrectedOccurrenceStore interface {
	FindStudyOccurrences(ctx context.Context, owner string, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error)
}

// studyReviewLogStore is a word's graded reviews, read for the batch summary.
type studyReviewLogStore interface {
	ListStudyReviewLog(ctx context.Context, owner, progressID string) ([]domain.StudyReviewLog, error)
}

// studyCurrentMaterialStore is the language's current Study material, which an
// idle page counts and a batch offer chooses from.
type studyCurrentMaterialStore interface {
	ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error)
}

// studyBatchWriteStore is the batch questions Today writes: the offered count,
// and taking or declining the day's batch.
type studyBatchWriteStore interface {
	RecordStudyBatchOffer(ctx context.Context, owner, language, studyDay string, offered int) error
	TakeStudyBatch(ctx context.Context, owner, language, studyDay string, now time.Time, batchLimit int, words []domain.StudyBatchItem) ([]domain.StudyProgress, error)
	DeclineStudyBatch(ctx context.Context, owner, language, studyDay string, batchLimit int) error
}

// studyBatchOfferStore is what choosing the day's New-word batch reads: the
// day's ledger and the candidate reads the batch is chosen from. Keep going
// and the Study plan ask it without the batch writes.
type studyBatchOfferStore interface {
	StudyBatchLedger(ctx context.Context, owner, language, studyDay string) (domain.StudyBatchLedger, error)
	studyBatchNextStore
}

// studyBatchNextStore is the batch's candidate reads: the language's ready
// material, the Read text that keeps it live, the items a batch passes over, the
// frequency floor, and the stream that orders the words.
type studyBatchNextStore interface {
	ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error)
	studyLiveMaterialStore
	studyHoldsStore
	studyPreScreenedStore
	studyFrequencyStore
	GetStudyStreamAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) (domain.StudyStream, error)
}

// studyPreScreenedStore reads the language's Pre-screened words, which a
// New-word batch never introduces and the new-word counts leave out (ADR 0190
// §5).
type studyPreScreenedStore interface {
	ListStudyPreScreenedWords(ctx context.Context, owner, language string) ([]domain.StudyPreScreenedWord, error)
}

// studyLiveMaterialStore keeps ready material to the text the learner has
// reached: every Book's Read text and each material's place in its Book.
type studyLiveMaterialStore interface {
	StudyReadText(ctx context.Context, owner, language string) ([]domain.StudyBookReadText, error)
	ListStudyMaterialPositions(ctx context.Context, owner, language string) (map[string]domain.StudyMaterialPosition, error)
}

// studyNewWordCountsStore is the new-word count's reads: the current material,
// the items a batch passes over, and the frequency floor.
type studyNewWordCountsStore interface {
	studyCurrentMaterialStore
	studyHoldsStore
	studyPreScreenedStore
	studyFrequencyStore
}

// studyCardStore is the store a rendered card reads: why the word was offered,
// the sentence its markings come from, and the Production choice control's
// choices and frequency.
type studyCardStore interface {
	studyReasonStore
	studySentencesStore
	studyProductionChoiceReadStore
	studyFrequencyStore
}

// studyBatchTakeStore is what taking the day's batch takes: the learner's
// progress above the floor, the status the rules read, the offer, and the write.
type studyBatchTakeStore interface {
	studyProgressStore
	studyFrequencyStore
	studyStatusReadStore
	studyBatchOfferStore
	TakeStudyBatch(ctx context.Context, owner, language, studyDay string, now time.Time, batchLimit int, words []domain.StudyBatchItem) ([]domain.StudyProgress, error)
}

// studyBatchDeclineStore is what declining the day's batch takes: the same reads
// as taking it, and the decline write.
type studyBatchDeclineStore interface {
	studyProgressStore
	studyFrequencyStore
	studyStatusReadStore
	studyBatchOfferStore
	DeclineStudyBatch(ctx context.Context, owner, language, studyDay string, batchLimit int) error
}

// studyCardGradeStore is what grading a card takes: the learner's progress
// above the floor, the Review-context readiness a Mature card needs, and the
// grade write.
type studyCardGradeStore interface {
	studyProgressStore
	studyFrequencyStore
	keepGoingReviewStore
	RecordStudyGrade(ctx context.Context, owner string, record domain.StudyGradeRecord) error
}

// studyAlreadyKnownStore is what the Already-known answer takes: the learner's
// progress above the floor and the answer write.
type studyAlreadyKnownStore interface {
	studyProgressStore
	studyFrequencyStore
	RecordStudyAlreadyKnown(ctx context.Context, owner string, record domain.StudyAlreadyKnownRecord) error
}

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
	// PrimerCard is the Priming session's card to answer and PrimerBatch its
	// place in the session. PrimerSession is the ID of the session the card
	// belongs to, which every form then carries (ADR 0190 §3).
	PrimerCard      *studyPrimerCardView
	PrimerBatch     *studyBatchProgressView
	PrimerSessionID string
	// PrimerSessionSpan is the session's span in word tokens and
	// PrimerSessionTotal its cards after discards, zero when none was ready.
	// PrimerSessionPreparing is how many more qualifying words in that span are
	// still being prepared (ADR 0190 §3, story 12).
	PrimerSessionSpan      int
	PrimerSessionTotal     int
	PrimerSessionPreparing int
	// Production is the Production card to show now, if one is chosen: a Keep
	// going card for a Mature word (ADR 0166). At most one of Card, Production
	// and Reported is set.
	Production *studyProductionCardView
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
	// ProductionChoiceUndo is the Undo offer of the "Don't practise producing"
	// choice the learner has just made, shown above the next card.
	ProductionChoiceUndo *studyProductionChoiceUndoView
	// WaitingForSentence names the words a correction left with valid
	// occurrences but no usable sentence yet, so their replacement material
	// could not be prepared. They stay out of Today, and return when the
	// evidence changes.
	WaitingForSentence []string
	// OfferDeclined is true when the New-word batch on offer is one the
	// learner already declined. It stays takeable, but Today offers no further
	// decline.
	OfferDeclined bool
	// TodayDone is domain.TodayDone: the finish line is reached and no offered
	// batch awaits an answer. Today's finished view reads it to offer Keep going.
	TodayDone bool
	// Batch is where the card shown stands in the current New-word batch, nil
	// when the card is not a word of it.
	Batch *studyBatchProgressView
	// Summary is the end of the batch an answer has just completed, shown once
	// in place of the next card.
	Summary *studyBatchSummaryView
	// KeepGoing is true on the Keep going page and on the forms it renders, so
	// every action returns there instead of Today. It is never part of a run.
	KeepGoing bool
	// Checklist is the one Checklist entry Today's details show: each offered
	// source's figures, nil when no source is offered or every offered source's
	// figures could not be read (ADR 0191 §7).
	Checklist *studyChecklistEntry
}

// cardFace is what a graded card and a reported card present alike: the
// sentence with the target word marked, and the answer. ShowAnswer says whether
// the answer starts revealed; a card that reveals in place carries it hidden
// until then.
type cardFace struct {
	// Before, Target and After are the sentence split around the marked word.
	Before, Target, After string
	Marked                bool
	// Segments are the sentence with every marked word marked: an Idiom's
	// matched words, or a separable verb's verb and particles. Empty, a word's
	// single target is marked through Before, Target and After.
	// Idiom marks an Idiom's card: its sentence marks every matched word and
	// its answer uses the Idiom layout.
	Idiom    bool
	Segments []sentenceSegment
	// TranslationHTML is Translation with its validated English target
	// alignment emphasised in the In-study tint (owned, escaped markup). Only a
	// hand-built face without one (the Reported card) or an empty translation
	// leaves it empty, and the template renders Translation instead.
	TranslationHTML string
	ShowAnswer      bool
	Headword        string
	Gloss           string
	Translation     string
	// PartOfSpeech names a word's part of speech under its headword; it is
	// empty for an Idiom.
	PartOfSpeech string
	// Forms is the word's key forms from the dictionary index, shown after
	// the part of speech ("der Krieg, die Kriege"). It is empty when the index
	// has none for the word, and for every language and part of speech
	// without a forms rule.
	Forms string
	// EncounterLine is the answer-side "Met N× in your reading · last <age>"
	// line, hidden until the answer is revealed, and empty when the word was
	// never met or the card is an Idiom.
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
// learned meaning. targets is the translation's stored English target
// alignment, which is emphasised when it validates.
func newCardFace(language string, progress domain.StudyProgress, sentence, targetWord, translation string, targets []string, showAnswer bool) cardFace {
	face := cardFace{
		ShowAnswer:      showAnswer,
		Headword:        lemmadisplay.Format(language, progress.CanonicalLemma, progress.UPOS),
		Gloss:           progress.LearnedMeaning,
		Translation:     translation,
		TranslationHTML: studycard.HighlightEnglishTargets(translation, targets, ""),
	}
	if !progress.IsIdiom() && progress.UPOS != "" {
		face.PartOfSpeech = capitalized(concordancePartOfSpeechName(progress.UPOS))
	}
	face.Before, face.Target, face.After, face.Marked = markTarget(sentence, targetWord)
	return face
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
	// ProductionChoice is the recognition card's Production choice control, or
	// nil where the item is an Idiom or already practises production.
	ProductionChoice *productionChoiceActionView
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
	// Reason is why the card was offered: the New-word reason shown on an
	// introduction for a reading tier (spec #3261), or an Early review's reason
	// in Keep going (ADR 0164); nil where it has none.
	Reason *studyCardReason
	// ContextKind and ContextID say which sentence the card showed: the
	// introducing material, or a prepared Review context.
	ContextKind string
	ContextID   string
	// PlanItemID and PlanKind mark a card served from the day's daily plan, so
	// its answer completes that plan entry (ADR 0193 §5). They are empty for a
	// card outside the plan (a batch card or Keep going).
	PlanItemID string
	PlanKind   string
}

// studyCardReason is why Study offered a card before the answer: a new word is
// coming up repeatedly in a Book's upcoming text, was looked up repeatedly in
// the language, or both in the Current reading; an Early review in Keep going
// says the same, or how many days until it is due, or names the Distinct form it
// would show (ADR 0165 decision 4).
type studyCardReason struct {
	// Count is the upcoming count that placed the word in tier 1, tier 2 or
	// tier 3, or the Distinct form's upcoming count; LookupCount is the resolved
	// Lookup count that placed it in tier 1 or tier 4. At least one is set, and a
	// tier-1 reason sets both. An Early review sets at most one of them, in the
	// order Keep going decides.
	Count       int
	LookupCount int
	BookTitle   string
	// Language is the Book's language, for pronunciation of the title.
	Language string
	// DueInDays is how many Study days until an Early review is due, set only
	// when no reading evidence explains why Keep going offered it.
	DueInDays int
	// Form is the Distinct form an Early review would show, set only when that
	// reason replaces the word's reading reason.
	Form string
}

// study serves /{language}/study. Opening it asks for Study material to be
// prepared ahead of the new words Today will offer. It then shows the card
// that is due, or the day's New-word batch, and reports how many words are
// ready and being prepared. It never calls a provider.
func (h *Handler) study(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	view := studyPageView{Language: language, LanguageLabel: label, Available: h.services.StudyAvailable(language)}
	if view.Available {
		if err := h.prepareStudyView(r, h.services.Store.Study, owner, &view); err != nil {
			fail(w, err)
			return
		}
		view.SourceNotices = h.pageSourceNotices(r.Context(), h.services.Store.Study, owner, view)
	}
	render(w, r, StudyPage(user(r), h.csrf(w, r), view))
}

// pageSourceNotices are the notices of a source-evidence language's Study page,
// each with its pin and licence (ADR 0138 §3), and the Wiktionary notice when
// the language shows Wiktionary-derived data. The dictionary's pin is the
// loaded index's own, and the translation pins are those of the passages the
// learner's Study material carries and the card shows, so an idle page credits
// what a card would, with no card to read them from.
func (h *Handler) pageSourceNotices(ctx context.Context, store studyCurrentMaterialStore, owner string, view studyPageView) []string {
	policy := cardpolicy.For(view.Language)
	pin := study.DictionaryPin(h.services.Dictionary, policy)
	var passagePins []string
	if view.Card != nil {
		if pin == "" {
			pin = view.Card.Source.dictionaryPin
		}
		passagePins = append(passagePins, view.Card.Source.passagePin)
	}
	// A Primer card shows no source-evidence outline or passage; only a word
	// card does.
	if material, err := store.ListCurrentStudyMaterial(ctx, owner, view.Language); err == nil {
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
// item, whose card still shows its Wiktionary headword. That part follows the
// language, never the current card, so a page credits Wiktionary even when the
// card is a word. A card whose forms line comes from the dictionary index shows
// Wiktionary-derived data too.
func (h *Handler) studyShowsWiktionary(view studyPageView) bool {
	if view.Card != nil && view.Card.Forms != "" {
		return true
	}
	if view.PrimerCard != nil && view.PrimerCard.Forms != "" {
		return true
	}
	if view.Production != nil && view.Production.Forms != "" {
		return true
	}
	return view.IdiomsInStudy || (h.services.Study != nil && h.services.Study.IdiomsActive(view.Language))
}

// prepareStudyView reconciles the learner's Study reports and corrections,
// asks for material and Review contexts to be prepared ahead, and loads what
// the page shows.
func (h *Handler) prepareStudyView(r *http.Request, store studySessionBatchStore, owner string, view *studyPageView) error {
	language := view.Language
	// Corrections are applied first, so a word whose sentence no longer
	// belongs to it is prepared again in the same request.
	if err := study.ReconcileReports(r.Context(), store, owner, language, h.now()); err != nil {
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
		// Review contexts are prepared one ahead for mature reviews, in every
		// Study status, by a durable job too (ADR 0157 §7).
		if err := h.services.Study.EnqueueReviewContextPreparation(r.Context(), owner, language); err != nil {
			log.Printf("mouseion: enqueue review context preparation: %v", err)
		}
	}
	// The Undo offer of a report the learner has acted past is over: the report
	// ends as retired (ADR 0135 §3).
	if err := store.RetireClosedStudyReports(r.Context(), owner, language, h.now()); err != nil {
		return err
	}
	// The corrections are made, so the page's counts and batch offer can share
	// one read of each word's Corpus forms for the frequency floor, and its
	// cards can share one read of the language's Production choices.
	r = r.WithContext(withStudyFormsRead(r.Context(), owner, language))
	r = r.WithContext(withStudyProductionChoicesRead(r.Context(), owner, language))
	// The reported card is read first: while its Undo offer is shown, the page
	// offers no new batch behind it.
	if err := h.loadReportedCard(r, owner, view); err != nil {
		return err
	}
	if err := h.loadDiscardedOffer(r, owner, view); err != nil {
		return err
	}
	if err := h.loadStudyView(r, store, owner, view); err != nil {
		return err
	}
	if err := h.loadStudyProductionChoiceUndo(r, owner, view); err != nil {
		return err
	}
	// The Checklist entry reads Read text and the Primer span, and a card page
	// promises none while a batch offer promises exactly one (spec #3452,
	// #3453). It is Today's details page, which shows the link, that pays for it.
	if !studyFocused(*view) {
		h.loadStudyChecklistLink(r.Context(), owner, view)
	}
	return nil
}

// noteCorrections records the words a correction left waiting for new
// material, waiting for a usable sentence, or withdrawn. A word the study job
// could not prepare new material for is withdrawn from Today either way; it is
// reported as withdrawn only when no valid occurrence of it is left.
func (h *Handler) noteCorrections(ctx context.Context, store studyCorrectedOccurrenceStore, owner string, view *studyPageView, progress []domain.StudyProgress, now time.Time) error {
	for _, item := range progress {
		switch {
		case item.Withdrawn && item.WithdrawnReason == domain.StudyWithdrawnNoSuitableContext:
			view.NoSuitableContext = append(view.NoSuitableContext, lemmadisplay.Format(view.Language, item.CanonicalLemma, item.UPOS))
		case item.Withdrawn:
			occurrences, err := store.FindStudyOccurrences(ctx, owner, item.StudyItem, domain.StudyOccurrenceRef{})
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
func (h *Handler) studyHeldCount(ctx context.Context, store studyOpenReportsStore, owner, language string) (int, error) {
	reports, err := store.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return 0, err
	}
	held := map[domain.StudyItem]struct{}{}
	for _, identity := range domain.StudyHeldIdentities(reports) {
		held[identity] = struct{}{}
	}
	return len(held), nil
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

// loadStudyCounts reads the learner's Study progress, the material counts the
// page shows, Idioms included, and the language's Study status.
func (h *Handler) loadStudyCounts(r *http.Request, store studySessionBatchStore, owner string, view *studyPageView) ([]domain.StudyProgress, domain.StudyMaterialCounts, error) {
	ctx := r.Context()
	progress, err := store.ListStudyProgress(ctx, owner, view.Language)
	if err != nil {
		return nil, domain.StudyMaterialCounts{}, err
	}
	view.IdiomsInStudy = studyHoldsIdioms(progress)
	counts, idiomCounts, err := h.newWordMaterialCounts(r, store, owner, view.Language, progress)
	if err != nil {
		return nil, counts, err
	}
	view.IdiomCounts = idiomCounts
	view.Counts = counts
	if err := h.loadStudyStatus(r, store, owner, view); err != nil {
		return nil, counts, err
	}
	return progress, counts, nil
}

// ensureStudyDayPlan makes or reads the language's daily plan for the Study
// day containing now. A handler built without a Study service has no plan to
// make; its empty plan is finished and serves the legacy batch behaviour.
func (h *Handler) ensureStudyDayPlan(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	if h.services.Study != nil {
		return h.services.Study.EnsureStudyDayPlan(ctx, owner, language, now)
	}
	if store, ok := h.services.Store.Study.(studyDayPlanEnsurer); ok && store != nil {
		return store.EnsureStudyDayPlan(ctx, owner, language, now)
	}
	return domain.StudyDayPlan{
		Language: language, StudyDay: domain.StudyDay(now), CreatedAt: now.UTC(),
	}, nil
}

func (h *Handler) loadStudyView(r *http.Request, store studySessionBatchStore, owner string, view *studyPageView) error {
	ctx, now := r.Context(), h.now()
	plan, err := h.ensureStudyDayPlan(ctx, owner, view.Language, now)
	if err != nil {
		return err
	}
	progress, counts, err := h.loadStudyCounts(r, store, owner, view)
	if err != nil {
		return err
	}
	// A taken-but-not-introduced word below the floor is dropped from Today
	// before it can be introduced as a card, lead a batch or hold one back
	// (ADR 0160 decision 2). It keeps its progress and material.
	progress, err = h.unintroducedAboveStudyFrequencyFloor(ctx, store, owner, view.Language, progress)
	if err != nil {
		return err
	}
	// Today's "N left", the finish line and the due chip all count the plan's
	// incomplete entries (ADR 0193 §5).
	view.Remaining, view.Finished = plan.Remaining(), plan.Finished()
	if shell := shellViewFromContext(ctx); shell != nil {
		shell.setStudyDue(view.Language, view.Remaining)
	}
	if err := h.markStudyDayPlanStarted(ctx, store, owner, plan, now); err != nil {
		return err
	}
	return h.loadStudyTodayBody(r, store, owner, &plan, progress, counts, now, view)
}

func (h *Handler) loadStudyTodayBody(r *http.Request, store studySessionBatchStore, owner string, plan *domain.StudyDayPlan, progress []domain.StudyProgress, counts domain.StudyMaterialCounts, now time.Time, view *studyPageView) error {
	ctx := r.Context()
	held, err := h.studyHeldCount(ctx, store, owner, view.Language)
	if err != nil {
		return err
	}
	view.Held = held
	if err := h.noteCorrections(ctx, store, owner, view, progress, now); err != nil {
		return err
	}
	if view.Reported != nil {
		// The reported card is shown with Undo; it is not a new card or offer.
		return nil
	}
	if err := h.loadStudyBatchSummary(r, store, owner, progress, now, view); err != nil {
		return err
	}
	served, err := h.loadStudyPlanCards(r, store, owner, plan, progress, now, view)
	if err != nil || served {
		return err
	}
	view.Remaining, view.Finished = plan.Remaining(), plan.Finished()
	if err := h.markStudyDayPlanStarted(ctx, store, owner, *plan, now); err != nil {
		return err
	}
	if !plan.Finished() {
		return nil
	}
	return h.loadStudyTransitionalBatch(r, store, owner, *plan, progress, counts, now, view)
}

func (h *Handler) loadStudyPlanCards(r *http.Request, store studySessionBatchStore, owner string, plan *domain.StudyDayPlan, progress []domain.StudyProgress, now time.Time, view *studyPageView) (bool, error) {
	for {
		item, ok := domain.NextStudyDayPlanItem(*plan, progress, now)
		if !ok {
			return false, nil
		}
		if isProductionPlanItem(item.Kind) {
			served, err := h.loadStudyPlanProductionCard(r, store, owner, plan, item, progress, now, view)
			if err != nil || served {
				return served, err
			}
			removePlanItemInMemory(plan, item.ID, now, domain.StudyDayPlanRemovedIneligible)
			view.Remaining, view.Finished = plan.Remaining(), plan.Finished()
			continue
		}
		return true, h.loadStudyPlanCard(r, store, owner, *plan, item, progress, now, view)
	}
}

func isProductionPlanItem(kind domain.StudyDayPlanItemKind) bool {
	return kind == domain.StudyDayPlanProductionReview || kind == domain.StudyDayPlanFirstProduction
}

func (h *Handler) loadStudyTransitionalBatch(r *http.Request, store studySessionBatchStore, owner string, plan domain.StudyDayPlan, progress []domain.StudyProgress, counts domain.StudyMaterialCounts, now time.Time, view *studyPageView) error {
	ctx := r.Context()
	// Once the plan holds no active entry, the transitional batch cards still
	// serve the batch's own introductions and repeats, never an off-plan review.
	card, err := store.NextStudyCardAmong(ctx, owner, view.Language, studyBatchCardProgress(progress), now)
	switch {
	case err == nil:
		return h.loadStudyCard(r, store, owner, card, progress, now, view)
	case !errors.Is(err, domain.ErrNotFound):
		return err
	}
	return h.loadStudyNewWordOffer(r, store, owner, view, progress, counts, plan, now)
}

// loadStudyPlanProductionCard loads the Production card for a daily plan
// entry. A Production entry with no usable candidate before it was first shown
// leaves the plan with reason ineligible; a reveal request resolves the same
// still-valid sentence and moves no mark.
func (h *Handler) loadStudyPlanProductionCard(r *http.Request, store studySessionBatchStore, owner string, plan *domain.StudyDayPlan, item domain.StudyDayPlanItem, progress []domain.StudyProgress, now time.Time, view *studyPageView) (bool, error) {
	ctx := r.Context()
	selected, ok := studyProgressForPlanItem(progress, item)
	if !ok {
		return false, h.removeIneligiblePlanItemBeforeShown(ctx, store, owner, item, now)
	}
	candidate, found, err := h.studyPlanProductionCandidate(ctx, store, owner, view.Language, selected)
	if err != nil {
		return false, err
	}
	if !found {
		return false, h.removeIneligiblePlanItemBeforeShown(ctx, store, owner, item, now)
	}
	showAnswer := r.URL.Query().Get("answer") == "1"
	sentence, found, err := h.studyPlanProductionSentence(r, store, owner, selected.ID, candidate)
	if err != nil {
		return false, err
	}
	if !found {
		return false, h.removeIneligiblePlanItemBeforeShown(ctx, store, owner, item, now)
	}
	if err := h.presentNeutralStudyProductionCard(r, store, owner, view, candidate, sentence, showAnswer); err != nil {
		return false, err
	}
	view.Production.PlanItemID = item.ID
	view.Production.PlanKind = string(item.Kind)
	view.Card = nil
	if !showAnswer {
		return true, h.markStudyDayPlanServed(ctx, store, owner, *plan, item, now)
	}
	return true, nil
}

func (h *Handler) studyPlanProductionCandidate(ctx context.Context, store studySessionBatchStore, owner, language string, selected domain.StudyProgress) (domain.StudyProductionCandidate, bool, error) {
	contexts, err := store.ListStudyReviewContexts(ctx, owner, language, selected.ID)
	if err != nil {
		return domain.StudyProductionCandidate{}, false, err
	}
	readText, err := store.StudyReadText(ctx, owner, language)
	if err != nil {
		return domain.StudyProductionCandidate{}, false, err
	}
	candidates, _, err := h.studyProductionCandidates(ctx, store, owner, language, []domain.StudyProgress{selected}, contexts, readText)
	if err != nil {
		return domain.StudyProductionCandidate{}, false, err
	}
	for i := range candidates {
		if candidates[i].Progress.ID == selected.ID {
			return candidates[i], true, nil
		}
	}
	return domain.StudyProductionCandidate{}, false, nil
}

func (h *Handler) studyPlanProductionSentence(r *http.Request, store studySessionBatchStore, owner, selectedID string, candidate domain.StudyProductionCandidate) (domain.StudyProductionSentence, bool, error) {
	if studyProductionReveals(r) {
		kind, kindOK := domain.ParseReviewContextKind(strings.TrimSpace(r.URL.Query().Get("context_kind")))
		if !kindOK {
			kind = domain.ReviewContextIntroducing
		}
		if sentence, found := productionSentenceNamed(candidate.Sentences, kind, strings.TrimSpace(r.URL.Query().Get("context_id"))); found {
			return sentence, true, nil
		}
	}
	logs, err := store.ListStudyReviewLog(r.Context(), owner, selectedID)
	if err != nil {
		return domain.StudyProductionSentence{}, false, err
	}
	var latest *domain.StudyReviewLog
	if len(logs) > 0 {
		latest = &logs[len(logs)-1]
	}
	sentence, found := domain.StudyProductionSentenceChoice(candidate.Sentences, candidate.Uses, latest)
	return sentence, found, nil
}

// removeIneligiblePlanItemBeforeShown tombstones a Production plan entry that
// can no longer be served when it has never been shown. An entry already shown
// stays as it is.
func (h *Handler) removeIneligiblePlanItemBeforeShown(ctx context.Context, store studyDayPlanStore, owner string, item domain.StudyDayPlanItem, now time.Time) error {
	if !item.ShownAt.IsZero() || item.ID == "" {
		return nil
	}
	return store.RemoveStudyDayPlanItem(ctx, owner, item.PlanID, item.ID, domain.StudyDayPlanRemovedIneligible, now)
}

func removePlanItemInMemory(plan *domain.StudyDayPlan, itemID string, now time.Time, reason domain.StudyDayPlanRemovalReason) {
	for i := range plan.Items {
		if plan.Items[i].ID == itemID && plan.Items[i].RemovedAt.IsZero() && plan.Items[i].CompletedAt.IsZero() {
			plan.Items[i].RemovedAt = now.UTC()
			plan.Items[i].RemovedReason = reason
		}
	}
}

// markStudyDayPlanStarted records the day's session first presented: a plan
// card is served or the plan's finished state is shown.
func (h *Handler) markStudyDayPlanStarted(ctx context.Context, store studyDayPlanStore, owner string, plan domain.StudyDayPlan, now time.Time) error {
	if plan.ID == "" || !plan.StartedAt.IsZero() || !plan.Finished() {
		return nil
	}
	return store.StartStudyDayPlan(ctx, owner, plan.ID, now)
}

// loadStudyPlanCard loads the plan entry's card and marks the plan started and
// the entry shown, idempotently, once the card is presented.
func (h *Handler) loadStudyPlanCard(r *http.Request, store studySessionBatchStore, owner string, plan domain.StudyDayPlan, item domain.StudyDayPlanItem, progress []domain.StudyProgress, now time.Time, view *studyPageView) error {
	ctx := r.Context()
	selected, ok := studyProgressForPlanItem(progress, item)
	if !ok {
		return nil
	}
	card, err := store.NextStudyCardAmong(ctx, owner, view.Language, []domain.StudyProgress{selected}, now)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := h.loadStudyCard(r, store, owner, card, progress, now, view); err != nil {
		return err
	}
	if err := h.markStudyDayPlanServed(ctx, store, owner, plan, item, now); err != nil {
		return err
	}
	view.Card.PlanItemID = item.ID
	view.Card.PlanKind = string(item.Kind)
	return nil
}

// studyProgressForPlanItem finds the progress matching a plan entry's item
// identity.
func studyProgressForPlanItem(progress []domain.StudyProgress, item domain.StudyDayPlanItem) (domain.StudyProgress, bool) {
	for _, word := range progress {
		if word.ItemKind == item.Item.ItemKind && word.CanonicalLemma == item.Item.CanonicalLemma &&
			word.UPOS == item.Item.UPOS && word.LexicalDiscriminator == item.Item.LexicalDiscriminator {
			return word, true
		}
	}
	return domain.StudyProgress{}, false
}

// markStudyDayPlanServed marks the plan started and the entry shown, each only
// once, when the entry's card is presented.
func (h *Handler) markStudyDayPlanServed(ctx context.Context, store studyDayPlanStore, owner string, plan domain.StudyDayPlan, item domain.StudyDayPlanItem, now time.Time) error {
	if plan.ID == "" {
		return nil
	}
	if plan.StartedAt.IsZero() {
		if err := store.StartStudyDayPlan(ctx, owner, plan.ID, now); err != nil {
			return err
		}
	}
	if item.ShownAt.IsZero() {
		return store.ShowStudyDayPlanItem(ctx, owner, plan.ID, item.ID, now)
	}
	return nil
}

// studyBatchCardProgress keeps only the batch's own introductions and repeats
// for the transitional card path once the plan has no active reviews.
func studyBatchCardProgress(progress []domain.StudyProgress) []domain.StudyProgress {
	cards := make([]domain.StudyProgress, 0, len(progress))
	for _, word := range progress {
		if word.Memory.State == domain.StudyStateNew || word.Memory.State == domain.StudyStateLearning {
			cards = append(cards, word)
		}
	}
	return cards
}

// loadStudyNewWordOffer fills Today's New-word batch offer and the day's Done
// state once the reviews hold nothing more.
func (h *Handler) loadStudyNewWordOffer(r *http.Request, store studyBatchStore, owner string, view *studyPageView, progress []domain.StudyProgress, counts domain.StudyMaterialCounts, plan domain.StudyDayPlan, now time.Time) error {
	ctx := r.Context()
	offer, err := h.studyBatchOffer(r, store, owner, view.Language, view.Status, progress, now, plan)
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
	view.OfferDeclined = view.Offer > 0 && offer.Ledger.Declined > 0
	view.TodayDone = domain.TodayDone(domain.StudyToday{Remaining: plan.Remaining(), Finished: plan.Finished()}, offer.Ledger, view.Offer > 0)
	return nil
}

// loadStudyCard shows the card that is due, with where it stands in the
// current batch.
func (h *Handler) loadStudyCard(r *http.Request, store studyCardStore, owner string, card domain.StudyCard, progress []domain.StudyProgress, now time.Time, view *studyPageView) error {
	ctx := r.Context()
	view.Card = newStudyCardView(view.Language, card, r.URL.Query().Get("answer") == "1")
	view.Batch = studyBatchProgressOf(progress, card.Progress.ID, now)
	view.Card.NoReport = card.Progress.IsIdiom() && (h.services.Study == nil || !h.services.Study.IdiomsActive(view.Language))
	if err := h.loadStudyProductionChoice(r, store, owner, view.Language, card.Progress, view.Card); err != nil {
		return err
	}
	h.loadCardEncounters(ctx, owner, view.Language, card.Progress, &view.Card.cardFace)
	h.loadCardForms(ctx, view.Language, card.Progress, &view.Card.cardFace)
	// A Review context's sentence comes from its own Book; every other card's
	// comes from the material's source occurrence. The line is hidden until the
	// answer is revealed, but it is rendered with every card.
	bookID := card.Material.BookID
	if card.Context != nil {
		bookID = card.Context.BookID
	}
	h.loadCardSource(ctx, owner, view.Language, bookID, &view.Card.cardFace)
	attachSourceEvidence(ctx, h.services.Dictionary, view.Language, card, view.Card)
	if view.Card.Introduction {
		if err := h.loadNewWordReason(ctx, store, owner, view.Language, card.Progress, view.Card); err != nil {
			return err
		}
	}
	return h.markCardSentence(ctx, store, owner, card, view.Card)
}

// loadCardSource names the Book a card's sentence comes from, so the answer can
// say "From Title" in the Book's language. The line is hidden until the answer
// is revealed, so it is read with every card. A card with no source Book, one that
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
func (h *Handler) loadNewWordReason(ctx context.Context, store studyReasonStore, owner, language string, progress domain.StudyProgress, card *studyCardView) error {
	reason, ok, err := h.studyWordReason(ctx, store, owner, language, progress.StudyItem)
	if err != nil {
		return err
	}
	if ok {
		card.Reason = &reason
	}
	return nil
}

// studyReasonStore is the placement read behind a word's New-word reason.
type studyReasonStore interface {
	StudyPlacement(ctx context.Context, owner string, item domain.StudyItem) (domain.StudyPlacement, error)
}

// studyWordReason is why Study offered a word before the answer, from current
// evidence and stored nowhere: a reading tier's count and the Book that
// placed it, or a Lookup count. ok is false when no reading explains the word.
// A Primer card reads it too, so its front says why the word is coming up
// (ADR 0178 §5).
func (h *Handler) studyWordReason(ctx context.Context, store studyReasonStore, owner, language string, item domain.StudyItem) (studyCardReason, bool, error) {
	if item.IsIdiom() {
		return studyCardReason{}, false, nil
	}
	placement, err := store.StudyPlacement(ctx, owner, item)
	if err != nil {
		return studyCardReason{}, false, err
	}
	switch placement.Tier {
	case domain.StudyTierUpcomingLookedUp, domain.StudyTierUpcomingCurrent, domain.StudyTierUpcomingOther, domain.StudyTierLookedUp:
	case domain.StudyTierFrequency:
		return studyCardReason{}, false, nil
	default:
		return studyCardReason{}, false, nil
	}
	if placement.Tier == domain.StudyTierLookedUp {
		return studyCardReason{LookupCount: placement.LookupCount}, true, nil
	}
	detail, err := h.services.Store.MyBooks.GetBookDetail(ctx, owner, placement.BookID)
	if errors.Is(err, domain.ErrNotFound) {
		// The Book has left the library, so its title cannot be named; the
		// card still shows, without a reason.
		return studyCardReason{}, false, nil
	}
	if err != nil {
		return studyCardReason{}, false, err
	}
	bookLanguage := detail.Book.LanguageTag
	if bookLanguage == "" {
		bookLanguage = language
	}
	return studyCardReason{
		Count:       placement.UpcomingCount,
		LookupCount: placement.LookupCount,
		BookTitle:   myBookDisplayTitle(detail),
		Language:    bookLanguage,
	}, true, nil
}

// markCardSentence marks a card's sentence from the positions its material
// stored: an Idiom's matched words, or the written form of the Multiword token
// holding a word's target. A Review-context card marks its own sentence instead.
func (h *Handler) markCardSentence(ctx context.Context, store studySentencesStore, owner string, card domain.StudyCard, view *studyCardView) error {
	if card.Context != nil && !card.Progress.IsIdiom() {
		if err := h.markMultiwordCard(ctx, store, owner, card.Progress, card.Context.CorpusID, card.Context.SentenceOrdinal, card.Context.TokenOrdinal, &view.cardFace); err != nil {
			return err
		}
		return h.markSeparableCard(ctx, store, owner, card.Progress, card.Context.CorpusID, card.Context.SentenceOrdinal, card.Context.MatchedTokenOrdinals, &view.cardFace)
	}
	if err := h.markIdiomCard(ctx, store, owner, card, view); err != nil {
		return err
	}
	if err := h.markMultiwordCard(ctx, store, owner, card.Progress, card.Material.CorpusID, card.Material.SentenceOrdinal, card.Material.TokenOrdinal, &view.cardFace); err != nil {
		return err
	}
	return h.markSeparableCard(ctx, store, owner, card.Progress, card.Material.CorpusID, card.Material.SentenceOrdinal, card.Material.MatchedTokenOrdinals, &view.cardFace)
}

// markSeparableCard marks a separable verb's verb and each of its particles
// from the positions preparation stored (ADR 0067 decision 3): the verb is
// aufstehen's stehe and its auf, however far apart they stand. Only the stored
// token surfaces are read, never the dependency parse. A word with no stored
// positions, material prepared before they were stored, and a sentence that can
// no longer be read keep the single-span marking taken from the target word.
func (h *Handler) markSeparableCard(ctx context.Context, store studySentencesStore, owner string, progress domain.StudyProgress, corpusID string, sentenceOrdinal int64, marks []int, face *cardFace) error {
	if progress.IsIdiom() || len(marks) == 0 {
		return nil
	}
	sentences, err := store.ListCorpusSentences(ctx, owner, corpusID, []int64{sentenceOrdinal})
	if err != nil {
		return err
	}
	face.markSeparable(sentences[sentenceOrdinal].Tokens, marks)
	return nil
}

// markSeparable marks the tokens at marks, a separable verb's verb and
// particles, in the card's sentence. Fewer than two readable tokens leave the
// single-span marking as it was.
func (f *cardFace) markSeparable(tokens []analyzer.Token, marks []int) {
	sentence := f.Before + f.Target + f.After
	var spans []markedSpan
	for _, ordinal := range marks {
		if span, ok := tokenSpan(sentence, tokens, ordinal); ok {
			spans = append(spans, span)
		}
	}
	if len(spans) < 2 {
		return
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	if segments, ok := segmentSpans(sentence, spans); ok {
		f.Segments = segments
	}
}

// markedSpan is a byte range of a card's sentence.
type markedSpan struct{ start, end int }

// tokenSpan finds the token at ordinal in the sentence. The stored ordinal
// names one token, so it is that occurrence of its surface that is found, not
// the first: a particle auf is not taken for a preposition auf before it.
func tokenSpan(sentence string, tokens []analyzer.Token, ordinal int) (markedSpan, bool) {
	if ordinal < 0 || ordinal >= len(tokens) {
		return markedSpan{}, false
	}
	surface := tokens[ordinal].Surface
	skip := 0
	for _, earlier := range tokens[:ordinal] {
		if earlier.Surface == surface {
			skip++
		}
	}
	cursor := 0
	for {
		_, marked, after, found := markTarget(sentence[cursor:], surface)
		if !found {
			return markedSpan{}, false
		}
		start := len(sentence) - len(after) - len(marked)
		if skip == 0 {
			return markedSpan{start, start + len(marked)}, true
		}
		skip--
		cursor = start + len(marked)
	}
}

// segmentSpans splits the sentence around the ordered spans; it reports false
// when they overlap.
func segmentSpans(sentence string, spans []markedSpan) ([]sentenceSegment, bool) {
	var segments []sentenceSegment
	cursor := 0
	for _, span := range spans {
		if span.start < cursor {
			return nil, false
		}
		if span.start > cursor {
			segments = append(segments, sentenceSegment{Text: sentence[cursor:span.start]})
		}
		segments = append(segments, sentenceSegment{Text: sentence[span.start:span.end], Marked: true})
		cursor = span.end
	}
	if cursor < len(sentence) {
		segments = append(segments, sentenceSegment{Text: sentence[cursor:]})
	}
	return segments, true
}

// markIdiomCard marks an Idiom card's matched words from the positions its
// material stored: the surface of each matched token of the sentence. An Idiom
// whose sentence can no longer be read keeps the marking taken from its target
// word.
func (h *Handler) markIdiomCard(ctx context.Context, store studySentencesStore, owner string, card domain.StudyCard, view *studyCardView) error {
	if !card.Progress.IsIdiom() || len(card.Material.MatchedTokenOrdinals) == 0 {
		return nil
	}
	material := card.Material
	sentences, err := store.ListCorpusSentences(ctx, owner, material.CorpusID, []int64{material.SentenceOrdinal})
	if err != nil {
		return err
	}
	forms := matchedSurfaces(sentences[material.SentenceOrdinal].Tokens, material.MatchedTokenOrdinals)
	if len(forms) > 0 {
		view.markIdiom(material.Sentence, forms)
	}
	return nil
}

// markMultiwordCard marks the written form of the Multiword token that holds a
// card's target word: the card's target stays the word (dire), and the sentence
// shows dirglielo in bold. A card whose sentence has no such token, or can no
// longer be read, keeps the marking taken from its target word.
func (h *Handler) markMultiwordCard(ctx context.Context, store studySentencesStore, owner string, progress domain.StudyProgress, corpusID string, sentenceOrdinal, tokenOrdinal int64, face *cardFace) error {
	if progress.IsIdiom() {
		return nil
	}
	sentences, err := store.ListCorpusSentences(ctx, owner, corpusID, []int64{sentenceOrdinal})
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

// studyTakeRefused is the query value a refused take-batch POST returns with,
// so Today can say why no batch was taken.
const studyTakeRefused = "refused"

// loadStudyStatus reads the language's Study status into the view, with whether
// the page follows a refused take.
func (h *Handler) loadStudyStatus(r *http.Request, store studyStatusReadStore, owner string, view *studyPageView) error {
	status, err := h.studyStatus(r.Context(), store, owner, view.Language)
	view.Status = status
	view.TakeRefused = r.URL.Query().Get("take") == studyTakeRefused
	return err
}

// studyStatus is the language's Study status: Acquiring when none was chosen.
// It is read once per request and passed to the batch rules, which never read
// it themselves. Every family that needs it passes the read seam, so none of
// them takes the status and priority family's writes.
func (h *Handler) studyStatus(ctx context.Context, store studyStatusReadStore, owner, language string) (domain.StudyStatus, error) {
	statuses, err := store.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return domain.StudyStatusAcquiring, err
	}
	return domain.StudyStatusOf(statuses, language), nil
}

// studyBatchOffer is what Today offers now: the batch, and the day's ledger
// and batch limit it was decided under. The batch is empty when none is on
// offer: the due reviews are not all answered, words taken earlier are not yet
// introduced, the day's batch cap or new-word allowance is reached, the backlog
// brake is on, or no word is ready. Declining does not empty it: Today stops
// offering, but the batch stays takeable. Open tells the first four apart from
// the last.
type studyBatchOffer struct {
	// Open is true when a batch may be offered, whether or not a word is ready.
	Open   bool
	Batch  []domain.StudyBatchItem
	Ledger domain.StudyBatchLedger
	Limit  int
}

func (h *Handler) studyBatchOffer(r *http.Request, store studyBatchOfferStore, owner, language string, status domain.StudyStatus, progress []domain.StudyProgress, now time.Time, plan domain.StudyDayPlan) (studyBatchOffer, error) {
	ledger, err := store.StudyBatchLedger(r.Context(), owner, language, domain.StudyDay(now))
	if err != nil {
		return studyBatchOffer{}, err
	}
	forecast := domain.StudyForecast(progress, now)
	offer := studyBatchOffer{Ledger: ledger, Limit: domain.StudyBatchesAllowed(status, forecast)}
	// New words come only after the day's plan holds no active review, and the
	// words already taken lead them. A full batch must also fit within the
	// day's new-word allowance, which Keep going's new words count against too
	// (ADR 0164 decision 3).
	allowance := domain.StudyNewWordAllowance(status, forecast)
	batchesLeft := domain.StudyNewWordBatchesLeft(domain.StudyNewWordCount(progress, now), allowance)
	if !plan.Finished() || len(domain.StudyUnintroduced(progress, now)) > 0 || !domain.StudyBatchOfferable(ledger, status, forecast) || batchesLeft == 0 {
		return offer, nil
	}
	offer.Open = true
	offer.Batch, err = h.nextStudyBatch(r, store, owner, language, progress, now)
	return offer, err
}

// liveStudyMaterial drops current ready material whose introducing sentence now
// lies outside Read text. Material prepared while its Book was To Read can be in
// text the learner has not reached since: it must not be offered, and planning
// is asked to replace it from Read text (spec #3261, #3349). It is one set-based
// read, never one per word.
func (h *Handler) liveStudyMaterial(ctx context.Context, store studyLiveMaterialStore, owner, language string, material []domain.StudyMaterial) ([]domain.StudyMaterial, error) {
	if len(material) == 0 {
		return material, nil
	}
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
func (h *Handler) nextStudyBatch(r *http.Request, store studyBatchNextStore, owner, language string, progress []domain.StudyProgress, now time.Time) ([]domain.StudyBatchItem, error) {
	material, err := store.ListCurrentStudyMaterial(r.Context(), owner, language)
	if err != nil {
		return nil, err
	}
	material, err = h.liveStudyMaterial(r.Context(), store, owner, language, material)
	if err != nil {
		return nil, err
	}
	// A word held by a report that left it no Study progress is passed over too,
	// as is a discarded one; both are few, and their identities are all that is
	// read. A Pre-screened word is never introduced as new, so it is passed
	// over as well (ADR 0190 §5).
	held, err := h.studyUnoffered(r.Context(), store, owner, language)
	if err != nil {
		return nil, err
	}
	preScreened, err := h.studyPreScreenedIdentities(r.Context(), store, owner, language)
	if err != nil {
		return nil, err
	}
	held = append(held, preScreened...)
	// Only a word whose material is ready can be offered, so only those words
	// need their place in the stream: the rest of the library's candidates are
	// never read.
	lookup := domain.StudyBatchLookup(material, progress, held)
	lookup, err = h.aboveStudyFrequencyFloorItems(r.Context(), store, owner, language, lookup)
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

// studyUnoffered names the items a batch and the new-word counts pass over: held
// by an open Wrong-word report, or discarded. Both are few, and only their
// identities are read.
func (h *Handler) studyUnoffered(ctx context.Context, store studyHoldsStore, owner, language string) ([]domain.StudyItem, error) {
	held, discarded, err := h.studyHolds(ctx, store, owner, language)
	if err != nil {
		return nil, err
	}
	return append(held, discarded...), nil
}

// studyPreScreenedIdentities names the language's active Pre-screened words: the
// raw Already-known Primer answers with no Study progress and no resolved
// Lookup, through domain.StudyPreScreened (ADR 0190 §5). A New-word batch never
// introduces one, and the new-word counts leave it out.
func (h *Handler) studyPreScreenedIdentities(ctx context.Context, store studyPreScreenedStore, owner, language string) ([]domain.StudyItem, error) {
	words, err := store.ListStudyPreScreenedWords(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	identities := make([]domain.StudyItem, 0, len(words))
	for _, word := range words {
		if domain.StudyPreScreened(domain.StudyPreScreenedFacts{
			AlreadyKnownAnswer: true,
			InStudy:            word.InStudy,
			HasResolvedLookup:  word.HasResolvedLookup,
		}) {
			identities = append(identities, word.StudyItem)
		}
	}
	return identities, nil
}

// studyHoldsStore names the items a New-word batch passes over without a Study
// progress: the words an open Wrong-word report holds and the items the learner
// discarded.
type studyHoldsStore interface {
	ListOpenStudyReports(ctx context.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error)
	ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error)
}

// studyHolds names the items a New-word batch passes over without a Study
// progress to say so: the words an open Wrong-word report holds and the items
// the learner discarded. Primer selection keeps the two rules apart (ADR 0178
// §3), so they are returned separately.
func (h *Handler) studyHolds(ctx context.Context, store studyHoldsStore, owner, language string) (held, discarded []domain.StudyItem, err error) {
	reports, err := store.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, nil, err
	}
	discards, err := store.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	return domain.StudyHeldIdentities(reports), domain.StudyDiscardedIdentities(discards), nil
}

// aboveStudyFrequencyFloorItems drops the identities too rare to study
// (ADR 0160), reading only their Corpus forms. A language without frequency
// data keeps every identity, and an Idiom has no floor.
func (h *Handler) aboveStudyFrequencyFloorItems(ctx context.Context, store studyFrequencyStore, owner, language string, identities []domain.StudyItem) ([]domain.StudyItem, error) {
	table := h.studyFrequencyTable(store, language)
	if table == nil || len(identities) == 0 {
		return identities, nil
	}
	forms, err := h.studyFrequencyForms(ctx, store, owner, language, identities)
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
func (h *Handler) studyFrequencyTable(store studyFrequencyStore, language string) domain.StudyFrequencyTable {
	if store == nil {
		return nil
	}
	return store.StudyFrequencyTable(language)
}

// unintroducedAboveStudyFrequencyFloor drops every taken-but-not-introduced word
// below the Study frequency floor, whichever Study day's batch it came from, so
// Today neither leads with, fills from, introduces nor counts it (ADR 0160
// decision 2). The dropped word keeps its progress and prepared material: it
// returns to Today if current evidence ever lifts it over the floor. It reads
// only those words' forms, and a language without frequency data keeps them all.
func (h *Handler) unintroducedAboveStudyFrequencyFloor(ctx context.Context, store studyFrequencyStore, owner, language string, progress []domain.StudyProgress) ([]domain.StudyProgress, error) {
	table := h.studyFrequencyTable(store, language)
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
	forms, err := h.studyFrequencyForms(ctx, store, owner, language, identities)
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

// newWordMaterialCounts counts the new-word candidates by material state, and
// the Idioms among them separately so the page can name each kind. A candidate
// is an item a batch could still introduce (domain.StudyNewWordCandidates): not
// in study, not held by a Wrong-word report, not discarded, not Pre-screened, at
// or above the Study frequency floor, and an Idiom only while the language's
// idiom switch is on. It reads the current material once, as the page always
// has. It does not
// test ready material against Read text: that read is the costliest on the page
// and only a batch offer needs it, so material the offer would drop for lying
// outside Read text is counted until planning replaces it.
func (h *Handler) newWordMaterialCounts(r *http.Request, store studyNewWordCountsStore, owner, language string, progress []domain.StudyProgress) (domain.StudyMaterialCounts, domain.StudyMaterialCounts, error) {
	ctx := r.Context()
	material, err := store.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return domain.StudyMaterialCounts{}, domain.StudyMaterialCounts{}, err
	}
	held, err := h.studyUnoffered(ctx, store, owner, language)
	if err != nil {
		return domain.StudyMaterialCounts{}, domain.StudyMaterialCounts{}, err
	}
	preScreened, err := h.studyPreScreenedIdentities(ctx, store, owner, language)
	if err != nil {
		return domain.StudyMaterialCounts{}, domain.StudyMaterialCounts{}, err
	}
	held = append(held, preScreened...)
	active := h.services.Study != nil && h.services.Study.IdiomsActive(language)
	candidates := domain.StudyNewWordCandidates(material, progress, held, active)
	identities := make([]domain.StudyItem, len(candidates))
	for i, item := range candidates {
		identities[i] = item.StudyItem
	}
	above, err := h.aboveStudyFrequencyFloorItems(ctx, store, owner, language, identities)
	if err != nil {
		return domain.StudyMaterialCounts{}, domain.StudyMaterialCounts{}, err
	}
	kept := make(map[domain.StudyItem]bool, len(above))
	for _, identity := range above {
		kept[identity] = true
	}
	counted := candidates[:0:0]
	for _, item := range candidates {
		if kept[item.StudyItem] {
			counted = append(counted, item)
		}
	}
	counts, idioms := domain.CountStudyNewWords(counted)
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
	face := newCardFace(language, card.Progress, sentence, target, translation, card.Material.SentenceTranslationTargets, showAnswer)
	contextKind, contextID := domain.ReviewContextIntroducing, ""
	if card.Context != nil {
		reviewContext := card.Context
		face = newCardFace(language, card.Progress, reviewContext.Sentence, reviewContext.TargetWord, reviewContext.SentenceTranslation, reviewContext.SentenceTranslationTargets, showAnswer)
		face.Gloss = reviewContext.Gloss
		contextKind, contextID = domain.ReviewContextReview, reviewContext.ID
	}
	if card.Progress.IsIdiom() {
		face.markIdiom(card.Material.Sentence, idiomForms(card.Material.TargetWord))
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
// word. Only an edge that is itself a word character needs a boundary: an
// elided form (com’, l’) already ends its word at the apostrophe, so the next
// word may follow it directly (com’era).
func wordBoundary(sentence string, start, end int) bool {
	if first, _ := utf8.DecodeRuneInString(sentence[start:end]); wordRune(first) {
		if previous, _ := utf8.DecodeLastRuneInString(sentence[:start]); wordRune(previous) {
			return false
		}
	}
	if last, _ := utf8.DecodeLastRuneInString(sentence[start:end]); wordRune(last) {
		if next, _ := utf8.DecodeRuneInString(sentence[end:]); wordRune(next) {
			return false
		}
	}
	return true
}

// wordRune reports whether r is part of a word: a letter or a digit.
func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// studyForm reads the language of a Study action and answers the request when
// it is missing or the language has no Study. It returns the language and the
// page to return to: Keep going when the form carried its marker, else Today,
// with the run, if the form carries one.
func (h *Handler) studyForm(w http.ResponseWriter, r *http.Request) (language, back string, ok bool) {
	if !h.checkCSRF(w, r) {
		return "", "", false
	}
	language = canonicalization.NormalizeLanguage(r.FormValue("language"))
	if language == "" || !h.services.StudyAvailable(language) {
		http.NotFound(w, r)
		return "", "", false
	}
	return language, studyVisitOf(r.Form).back(language), true
}

// studyBackWith adds a query to the page a Study form returns to.
func studyBackWith(back, query string) string {
	if query == "" {
		return back
	}
	if strings.Contains(back, "?") {
		return back + "&" + query
	}
	return back + "?" + query
}

// studyVisit is where a Study action returns to: the Keep going marker the
// request carried.
type studyVisit struct {
	KeepGoing bool
}

// studyVisitOf reads the visit marker a Study form carries.
func studyVisitOf(values url.Values) studyVisit {
	return studyVisit{KeepGoing: studyKeepGoingOf(values)}
}

// back is the page the action returns to: Keep going when the form carried its
// marker, else Today.
func (v studyVisit) back(language string) string {
	if v.KeepGoing {
		return studyLanguagePath(pageKindStudyKeepGoing, language)
	}
	return studyLanguagePath(pageKindStudy, language)
}

// studyActionBack is where an answer to the word returns to: Keep going when the
// form carried its marker, else Today, with the batch summary when the answer
// completed the current batch. A Keep going answer never carries the summary:
// Keep going has no batch.
func studyActionBack(values url.Values, back string, progress []domain.StudyProgress, progressID string, now time.Time) string {
	if studyKeepGoingOf(values) {
		return back
	}
	return studyAnswerBack(back, progress, progressID, now)
}

// studyKeepGoingReadyContexts is the readiness read a Keep going form needs to
// answer a Mature word. It reads nothing outside Keep going, where no Mature
// word can be answered without its Review context.
func (h *Handler) studyKeepGoingReadyContexts(r *http.Request, store keepGoingReviewStore, owner, language string, progress []domain.StudyProgress, keepGoing bool) (map[string]domain.ReviewContext, error) {
	if !keepGoing {
		return map[string]domain.ReviewContext{}, nil
	}
	selection, err := h.studyKeepGoingReviewData(r.Context(), store, owner, language, progress)
	if err != nil {
		return nil, err
	}
	return domain.StudyKeepGoingReadyContexts(progress, selection.Contexts, selection.ReadText, selection.Shown), nil
}

// takeStudyBatch introduces the words of today's New-word batch.
func (h *Handler) takeStudyBatch(store studyBatchTakeStore, w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	owner, now := user(r).ID, h.now()
	plan, err := h.ensureStudyDayPlan(r.Context(), owner, language, now)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), store, owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	status, err := h.studyStatus(r.Context(), store, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	if status != domain.StudyStatusAcquiring {
		// Under Maintaining or Paused no batch is taken; say so rather than
		// redirecting silently.
		redirect(w, r, studyBackWith(back, "take="+studyTakeRefused))
		return
	}
	offer, err := h.studyBatchOffer(r, store, owner, language, status, progress, now, plan)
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
func (h *Handler) declineStudyBatch(store studyBatchDeclineStore, w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	owner, now := user(r).ID, h.now()
	plan, err := h.ensureStudyDayPlan(r.Context(), owner, language, now)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), store, owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	status, err := h.studyStatus(r.Context(), store, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	offer, err := h.studyBatchOffer(r, store, owner, language, status, progress, now, plan)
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
	err = store.DeclineStudyBatch(r.Context(), owner, language, domain.StudyDay(now), offer.Limit)
	if err != nil && !errors.Is(err, domain.ErrStudyBatchLimit) {
		fail(w, err)
		return
	}
	redirect(w, r, back)
}

// studyGradeRequest is the grade and card context a grade form submitted.
type studyGradeRequest struct {
	grade       domain.StudyGrade
	reps        int64
	progressID  string
	contextKind domain.ReviewContextKind
	contextID   string
}

// parseStudyGradeRequest reads a grade form, returning the invalid message to
// send as a bad request when it is malformed.
func parseStudyGradeRequest(r *http.Request) (studyGradeRequest, string) {
	grade, ok := domain.ParseStudyGrade(r.FormValue("grade"))
	reps, repsErr := strconv.ParseInt(r.FormValue("reps"), 10, 64)
	progressID := strings.TrimSpace(r.FormValue("progress"))
	if !ok || repsErr != nil || reps < 0 || progressID == "" {
		return studyGradeRequest{}, "invalid grade"
	}
	// A page that predates Review contexts sends no kind; it showed the
	// introducing sentence.
	contextKind, kindOK := domain.ParseReviewContextKind(strings.TrimSpace(r.FormValue("context_kind")))
	if !kindOK {
		contextKind = domain.ReviewContextIntroducing
	}
	contextID := strings.TrimSpace(r.FormValue("context_id"))
	if (contextKind == domain.ReviewContextReview) != (contextID != "") {
		return studyGradeRequest{}, "invalid context"
	}
	return studyGradeRequest{grade: grade, reps: reps, progressID: progressID, contextKind: contextKind, contextID: contextID}, ""
}

// gradeStudyCard records the learner's grade for the card they were shown.
func (h *Handler) gradeStudyCard(store studyCardGradeStore, w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	form, invalid := parseStudyGradeRequest(r)
	if invalid != "" {
		http.Error(w, invalid, http.StatusBadRequest)
		return
	}
	if h.services.StudyScheduler == nil {
		fail(w, errors.New("study scheduler is not configured"))
		return
	}
	owner, now := user(r).ID, h.now()
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), store, owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	current := findStudyProgress(progress, form.progressID)
	if current == nil {
		http.NotFound(w, r)
		return
	}
	// The answer belongs to the Study day of the server clock that captures it.
	// Ensure that day's plan so a session crossing 05:00 continues from the new
	// day's plan and an old form never updates yesterday's plan entry or count.
	target, ok, err := h.studyGradePlanTarget(r.Context(), owner, language, *current, r.Form, now)
	if err != nil {
		fail(w, err)
		return
	}
	if !ok {
		redirect(w, r, back)
		return
	}
	keepGoing := studyKeepGoingOf(r.Form)
	readyContexts, err := h.studyKeepGoingReadyContexts(r, store, owner, language, progress, keepGoing)
	if err != nil {
		fail(w, err)
		return
	}
	if current.Memory.Reps != form.reps || !domain.StudyCardAnswerable(*current, keepGoing, readyContexts, now) {
		redirect(w, r, back)
		return
	}
	after, err := h.services.StudyScheduler.Schedule(current.Memory, form.grade, now)
	if err != nil {
		fail(w, err)
		return
	}
	record := domain.StudyGradeRecord{
		ProgressID: form.progressID, ExpectedReps: form.reps, Grade: form.grade, ReviewedAt: now, StudyDay: domain.StudyDay(now), After: after,
		ContextKind: form.contextKind, ReviewContextID: form.contextID,
	}
	if target.planAnswer {
		record.PlanID = target.plan.ID
		record.PlanItemID = target.entry.ID
		record.PlanItemKind = target.entry.Kind
	}
	err = store.RecordStudyGrade(r.Context(), owner, record)
	switch {
	case err == nil:
		h.prepareAfterReviewContext(r, owner, language, current, form.contextKind)
		redirect(w, r, studyActionBack(r.Form, back, progress, form.progressID, now))
	case errors.Is(err, domain.ErrStudyStale):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// studyGradePlanTarget is the daily plan entry a grade answers, if any. A card
// marked from a plan is graded only against an active entry of the current plan
// day with the same identity and kind; a non-plan card carries no plan fields.
type studyGradePlanTarget struct {
	plan       domain.StudyDayPlan
	entry      domain.StudyDayPlanItem
	planAnswer bool
}

func (h *Handler) studyGradePlanTarget(ctx context.Context, owner, language string, current domain.StudyProgress, form url.Values, now time.Time) (studyGradePlanTarget, bool, error) {
	plan, err := h.ensureStudyDayPlan(ctx, owner, language, now)
	if err != nil {
		return studyGradePlanTarget{}, false, err
	}
	entry, found := activeStudyDayPlanReview(plan, current)
	planItem := strings.TrimSpace(form.Get("plan_item"))
	planKind := strings.TrimSpace(form.Get("plan_kind"))
	if planItem != "" || planKind != "" {
		if planKind != string(domain.StudyDayPlanReview) || !found {
			return studyGradePlanTarget{plan: plan}, false, nil
		}
		return studyGradePlanTarget{plan: plan, entry: entry, planAnswer: true}, true, nil
	}
	if found {
		return studyGradePlanTarget{plan: plan, entry: entry, planAnswer: true}, true, nil
	}
	return studyGradePlanTarget{plan: plan}, true, nil
}

// activeStudyDayPlanReview finds the plan's active incomplete review entry for
// the progress word, matching its identity. An old form's plan entry ID is not
// compared: after 05:00 the answer is recorded on the new day's entry instead.
func activeStudyDayPlanReview(plan domain.StudyDayPlan, current domain.StudyProgress) (domain.StudyDayPlanItem, bool) {
	for _, item := range plan.Items {
		if item.Kind != domain.StudyDayPlanReview || !item.CompletedAt.IsZero() || !item.RemovedAt.IsZero() {
			continue
		}
		if item.Item.ItemKind == current.ItemKind && item.Item.CanonicalLemma == current.CanonicalLemma &&
			item.Item.UPOS == current.UPOS && item.Item.LexicalDiscriminator == current.LexicalDiscriminator {
			return item, true
		}
	}
	return domain.StudyDayPlanItem{}, false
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
func (h *Handler) alreadyKnownStudyCard(store studyAlreadyKnownStore, w http.ResponseWriter, r *http.Request) {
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
	owner, now := user(r).ID, h.now()
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), store, owner, language, progress)
	if err != nil {
		fail(w, err)
		return
	}
	current := findStudyProgress(progress, progressID)
	if current == nil {
		http.NotFound(w, r)
		return
	}
	if current.Memory.Reps != reps || !domain.StudyCardAnswerable(*current, studyKeepGoingOf(r.Form), nil, now) || !domain.StudyAlreadyKnownOffered(*current) {
		redirect(w, r, back)
		return
	}
	err = store.RecordStudyAlreadyKnown(r.Context(), owner, domain.StudyAlreadyKnownRecord{
		ProgressID: progressID, ExpectedReps: reps, AnsweredAt: now, StudyDay: domain.StudyDay(now),
		After: domain.StudyAlreadyKnownMemory(current.Memory, now),
	})
	switch {
	case err == nil:
		redirect(w, r, studyActionBack(r.Form, back, progress, progressID, now))
	case errors.Is(err, domain.ErrStudyStale):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}
