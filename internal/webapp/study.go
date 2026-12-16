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
}

// studyDayPlanReadStore reads the committed daily plan for a Study day, so an
// answer checks the plan it completed rather than the next GET's clock
// (ADR 0193 §5).
type studyDayPlanReadStore interface {
	GetStudyDayPlan(ctx context.Context, owner, language, studyDay string) (domain.StudyDayPlan, error)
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

// studySessionBatchStore is the aggregate the Today handler group holds: the
// card's seam, the New-word batch's, the Primer surface's, and the report
// reconciliation the page runs before it loads. Today reads one store value
// through it (ADR 0088), and the Study store embeds it so wiring still passes
// one value to every family.
type studySessionBatchStore interface {
	studySessionStore
	studyNewWordCountsStore
	studyNewWordsPerDayStore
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

// studyCurrentMaterialStore is the language's current Study material, which an
// idle page counts and a batch offer chooses from.
type studyCurrentMaterialStore interface {
	ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error)
}

// studyNewWordsPerDayStore reads and records a language's New words a day
// setting, its No new words today choice and tomorrow's forecast (ADR 0193 §3,
// §6, §9).
type studyNewWordsPerDayStore interface {
	StudyNewWordsPerDay(ctx context.Context, owner, language string) (domain.StudyNewWordsPerDay, error)
	SetStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error
	SetNoNewWordsToday(ctx context.Context, owner, language string, disabled bool, now time.Time) error
	StudyReviewForecast(ctx context.Context, owner, language string, now time.Time) (int, error)
}

// studyDayPlanPresenter serves a planned new-word entry as Today's card and
// marks it shown, for a handler built with the store alone.
type studyDayPlanPresenter interface {
	PresentStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyCard, error)
}

// studyDayPlanTopUpper tops today's plan up to New words a day, for a handler
// built with the store alone.
type studyDayPlanTopUpper interface {
	TopUpStudyDayPlanNewWords(ctx context.Context, owner, planID string, now time.Time) (domain.StudyDayPlan, error)
}

// studyDayPlanSwapper swaps a stale planned new-word entry at its turn, for a
// handler built with the store alone.
type studyDayPlanSwapper interface {
	SwapStaleStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyDayPlanItem, bool, error)
}

// studyPreScreenedStore reads the language's Pre-screened words, which a
// New-word batch never introduces and the new-word counts leave out (ADR 0190
// §5).
type studyPreScreenedStore interface {
	ListStudyPreScreenedWords(ctx context.Context, owner, language string) ([]domain.StudyPreScreenedWord, error)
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

// studyCardGradeStore is what grading a card takes: the learner's progress
// above the floor and the grade write.
type studyCardGradeStore interface {
	studyProgressStore
	studyFrequencyStore
	studyDayPlanReadStore
	RecordStudyGrade(ctx context.Context, owner string, record domain.StudyGradeRecord) error
}

// studyAlreadyKnownStore is what the Already-known answer takes: the learner's
// progress above the floor and the answer write.
type studyAlreadyKnownStore interface {
	studyProgressStore
	studyFrequencyStore
	studyDayPlanReadStore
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
	PrimerBatch     *studyProgressView
	PrimerSessionID string
	// PrimerSessionSpan is the session's span in word tokens and
	// PrimerSessionTotal its cards after discards, zero when none was ready.
	// PrimerSessionPreparing is how many more qualifying words in that span are
	// still being prepared (ADR 0190 §3, story 12).
	PrimerSessionSpan      int
	PrimerSessionTotal     int
	PrimerSessionPreparing int
	// Production is the Production card to show now, if one is chosen: a
	// planned Production entry for a Mature word (ADR 0166, ADR 0193 §3). At
	// most one of Card, Production and Reported is set.
	Production *studyProductionCardView
	// New words a day lives on the language's Study details page.
	// NoNewWordsToday is today's plan's No new words today choice, shown by the
	// session header's set/undo control (ADR 0193 §6, §9).
	NoNewWordsToday bool
	// Forecast is tomorrow's forecast line count: recognition and Production
	// reviews due on the next Study day (ADR 0193 §9).
	Forecast int
	// Status is the language's Study status (ADR 0145). Under Maintaining or
	// Paused Today's plan holds no new words.
	Status domain.StudyStatus
	// Remaining is how many of Today's plan entries are still incomplete,
	// same-day repeats included; zero once the plan is finished for the day.
	Remaining int
	// FinishedReceiptOnly is true when a finished Today is shown only for an
	// Undo receipt—a discard or Production-choice Undo, or the No new words
	// today Undo the setting just reached—so the ordinary page links on to
	// the overview with today's completion message (ADR 0194 §1).
	FinishedReceiptOnly bool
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
	// introduction for a reading tier (spec #3261); nil where it has none.
	Reason *studyCardReason
	// ContextKind and ContextID say which sentence the card showed: the
	// introducing material, or a prepared Review context.
	ContextKind string
	ContextID   string
	// PlanKind marks a card served from the day's daily plan, so its answer
	// completes that plan entry (ADR 0193 §5). It is empty for a card outside
	// the plan (a Primer card).
	PlanKind string
}

// studyCardReason is why Study offered a card before the answer: a new word is
// coming up repeatedly in a Book's upcoming text, was looked up repeatedly in
// the language, or both in the Current reading.
type studyCardReason struct {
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
	if view.Available {
		if err := h.prepareStudyView(r, h.services.Store.Study, owner, &view); err != nil {
			fail(w, err)
			return
		}
		view.FinishedReceiptOnly = studyFinishedReceiptOnly(r, view)
		if view.Remaining == 0 && !studyFinishedViewKept(r, view) {
			redirect(w, r, "/study")
			return
		}
		view.SourceNotices = h.pageSourceNotices(r.Context(), h.services.Store.Study, owner, view)
	}
	render(w, r, StudyPage(user(r), h.csrf(w, r), view))
}

// studyFinishedViewKept reports whether a finished Today still has something
// actionable to show before the overview redirect: a card or offer, a
// validated receipt for a just-reported card, a discard or Production-choice
// Undo, a card waiting for its first material or re-introduction, or the No
// new words today Undo the setting just reached (ADR 0194 §1). A held word is
// not actionable here: with nothing left to serve, opening Study redirects to
// the overview and its held notice is shown on Today while work remains.
// Naked or stale receipt parameters keep nothing.
func studyFinishedViewKept(r *http.Request, view studyPageView) bool {
	if view.Card != nil || view.Production != nil || view.PrimerCard != nil ||
		view.Reported != nil || view.Discarded != nil || view.ProductionChoiceUndo != nil ||
		view.FirstMaterial > 0 || view.Reintroducing > 0 {
		return true
	}
	return studyNoNewWordsTodayUndoShown(r, view)
}

// studyNoNewWordsTodayUndoShown reports whether Today shows the Undo offer the
// No new words today setting just returned to (ADR 0193 §6, ADR 0194 §1).
func studyNoNewWordsTodayUndoShown(r *http.Request, view studyPageView) bool {
	return view.NoNewWordsToday && r.URL.Query().Get(studyNoNewWordsTodayParam) == "1"
}

// studyFinishedReceiptOnly reports whether a finished Today shows only an Undo
// receipt—a discard or Production-choice Undo, or the No new words today Undo
// just reached—so its ordinary page offers the way on to the overview's
// completion message (ADR 0194 §1).
func studyFinishedReceiptOnly(r *http.Request, view studyPageView) bool {
	return view.Remaining == 0 && (view.Discarded != nil || view.ProductionChoiceUndo != nil ||
		studyNoNewWordsTodayUndoShown(r, view))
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
	// The corrections are made, so the page's counts can share one read of
	// each word's Corpus forms for the frequency floor, and its cards can
	// share one read of the language's Production choices.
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
	return h.loadStudyProductionChoiceUndo(r, owner, view)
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

// loadStudyCounts reads the learner's Study progress, the material counts the
// page shows, Idioms included, and the language's Study status.
func (h *Handler) loadStudyCounts(r *http.Request, store studySessionBatchStore, owner string, view *studyPageView) ([]domain.StudyProgress, error) {
	ctx := r.Context()
	progress, err := store.ListStudyProgress(ctx, owner, view.Language)
	if err != nil {
		return nil, err
	}
	view.IdiomsInStudy = studyHoldsIdioms(progress)
	counts, idiomCounts, err := h.newWordMaterialCounts(r, store, owner, view.Language, progress)
	if err != nil {
		return nil, err
	}
	view.IdiomCounts = idiomCounts
	view.Counts = counts
	if err := h.loadStudyStatus(r, store, owner, view); err != nil {
		return nil, err
	}
	return progress, nil
}

// studyReviewForecast reads tomorrow's forecast through the Study service when
// there is one, else through the store.
func (h *Handler) studyReviewForecast(ctx context.Context, store studyNewWordsPerDayStore, owner, language string, now time.Time) (int, error) {
	if h.services.Study != nil {
		return h.services.Study.StudyReviewForecast(ctx, owner, language, now)
	}
	return store.StudyReviewForecast(ctx, owner, language, now)
}

// setStudyNewWordsPerDayValue saves the setting and amends today's plan through
// the Study service when there is one, else through the store.
func (h *Handler) setStudyNewWordsPerDayValue(ctx context.Context, store studyNewWordsPerDayStore, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	if h.services.Study != nil {
		return h.services.Study.SetStudyNewWordsPerDay(ctx, owner, language, value, now)
	}
	return store.SetStudyNewWordsPerDay(ctx, owner, language, value, now)
}

// setStudyNoNewWordsTodayValue sets or undoes No new words today through the
// Study service when there is one, else through the store.
func (h *Handler) setStudyNoNewWordsTodayValue(ctx context.Context, store studyNewWordsPerDayStore, owner, language string, disabled bool, now time.Time) error {
	if h.services.Study != nil {
		return h.services.Study.SetNoNewWordsToday(ctx, owner, language, disabled, now)
	}
	return store.SetNoNewWordsToday(ctx, owner, language, disabled, now)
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
	plan, err = h.topUpStudyDayPlanNewWords(ctx, owner, plan, now)
	if err != nil {
		return err
	}
	view.NoNewWordsToday = plan.NoNewWordsToday
	view.Forecast, err = h.studyReviewForecast(ctx, store, owner, view.Language, now)
	if err != nil {
		return err
	}
	progress, err := h.loadStudyCounts(r, store, owner, view)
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
	// Today's "N left" and the due chip both count the plan's incomplete
	// entries (ADR 0193 §5).
	view.Remaining = plan.Remaining()
	if shell := shellViewFromContext(ctx); shell != nil {
		shell.setStudyDue(view.Language, view.Remaining)
	}
	if err := h.markStudyDayPlanStarted(ctx, store, owner, plan, now); err != nil {
		return err
	}
	return h.loadStudyTodayBody(r, store, owner, &plan, progress, now, view)
}

func (h *Handler) loadStudyTodayBody(r *http.Request, store studySessionBatchStore, owner string, plan *domain.StudyDayPlan, progress []domain.StudyProgress, now time.Time, view *studyPageView) error {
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
		// The reported card is shown with Undo; it is not a new card.
		return nil
	}
	served, err := h.loadStudyPlanCards(r, store, owner, plan, progress, now, view)
	if err != nil || served {
		return err
	}
	view.Remaining = plan.Remaining()
	return h.markStudyDayPlanStarted(ctx, store, owner, *plan, now)
}

//
//nolint:gocognit // one loop handles production tombstones, new-word swaps and reviews.
func (h *Handler) loadStudyPlanCards(r *http.Request, store studySessionBatchStore, owner string, plan *domain.StudyDayPlan, progress []domain.StudyProgress, now time.Time, view *studyPageView) (bool, error) {
	skipped := map[string]bool{}
	for {
		item, ok := domain.NextStudyDayPlanItem(planWithoutSkippedItems(*plan, skipped), progress, now)
		if !ok {
			return false, nil
		}
		if isProductionPlanItem(item.Kind) {
			served, err := h.loadStudyPlanProductionCard(r, store, owner, plan, item, progress, now, view)
			if err != nil || served {
				return served, err
			}
			removePlanItemInMemory(plan, item.ID, now, domain.StudyDayPlanRemovedIneligible)
			view.Remaining = plan.Remaining()
			continue
		}
		if item.Kind == domain.StudyDayPlanNewWord {
			served, err := h.loadStudyPlanNewWordCard(r, store, owner, plan, item, now, view)
			if err != nil {
				return false, err
			}
			if !served {
				// A stale entry without a ready candidate stays unshown and
				// serving moves to the next plan entry; a later turn retries.
				skipped[item.ID] = true
				continue
			}
			return true, nil
		}
		return true, h.loadStudyPlanCard(r, store, owner, *plan, item, progress, now, view)
	}
}

// planWithoutSkippedItems returns the plan without the entries this request
// already failed to serve, so selection moves to the next entry without
// changing the stored plan.
func planWithoutSkippedItems(plan domain.StudyDayPlan, skipped map[string]bool) domain.StudyDayPlan {
	if len(skipped) == 0 {
		return plan
	}
	filtered := plan
	filtered.Items = make([]domain.StudyDayPlanItem, 0, len(plan.Items))
	for _, item := range plan.Items {
		if !skipped[item.ID] {
			filtered.Items = append(filtered.Items, item)
		}
	}
	return filtered
}

// loadStudyPlanNewWordCard swaps a stale unshown new-word entry at its turn,
// presents the entry, and loads its card. It reports false when the entry
// cannot be served now (stale with no ready candidate), leaving it unshown for
// a later turn to retry.
func (h *Handler) loadStudyPlanNewWordCard(r *http.Request, store studySessionBatchStore, owner string, plan *domain.StudyDayPlan, item domain.StudyDayPlanItem, now time.Time, view *studyPageView) (bool, error) {
	ctx := r.Context()
	card, err := h.presentStudyDayPlanNewWord(ctx, owner, *plan, item, now)
	if errors.Is(err, domain.ErrNotFound) && item.ShownAt.IsZero() {
		item, card, err = h.swapAndPresentStudyDayPlanNewWord(ctx, owner, plan, item, now)
	}
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := h.loadStudyCard(r, store, owner, card, now, view); err != nil {
		return false, err
	}
	view.Card.PlanKind = string(item.Kind)
	return true, nil
}

// swapAndPresentStudyDayPlanNewWord swaps a stale unshown entry at its turn
// and presents the replacement in the same entry row. A stale entry with no
// ready candidate returns domain.ErrNotFound, leaving it unshown.
func (h *Handler) swapAndPresentStudyDayPlanNewWord(ctx context.Context, owner string, plan *domain.StudyDayPlan, item domain.StudyDayPlanItem, now time.Time) (domain.StudyDayPlanItem, domain.StudyCard, error) {
	updated, swapped, err := h.swapStaleStudyDayPlanNewWord(ctx, owner, plan.ID, item, now)
	if err != nil {
		return item, domain.StudyCard{}, err
	}
	if !swapped {
		return item, domain.StudyCard{}, domain.ErrNotFound
	}
	item = updated
	for i := range plan.Items {
		if plan.Items[i].ID == item.ID {
			plan.Items[i].Item = item.Item
			break
		}
	}
	card, err := h.presentStudyDayPlanNewWord(ctx, owner, *plan, item, now)
	return item, card, err
}

func isProductionPlanItem(kind domain.StudyDayPlanItemKind) bool {
	return kind == domain.StudyDayPlanProductionReview || kind == domain.StudyDayPlanFirstProduction
}

// loadStudyPlanProductionCard loads the Production card for a daily plan
// entry. A Production entry with no usable candidate or sentence leaves the
// plan with reason ineligible; a reveal request resolves the same still-valid
// sentence and moves no mark.
func (h *Handler) loadStudyPlanProductionCard(r *http.Request, store studySessionBatchStore, owner string, plan *domain.StudyDayPlan, item domain.StudyDayPlanItem, progress []domain.StudyProgress, now time.Time, view *studyPageView) (bool, error) {
	ctx := r.Context()
	selected, ok := studyProgressForPlanItem(progress, item)
	if !ok {
		return false, h.removeIneligiblePlanItem(ctx, store, owner, item, now)
	}
	candidate, found, err := h.studyPlanProductionCandidate(ctx, store, owner, view.Language, selected)
	if err != nil {
		return false, err
	}
	if !found {
		return false, h.removeIneligiblePlanItem(ctx, store, owner, item, now)
	}
	showAnswer := r.URL.Query().Get("answer") == "1"
	sentence, found, err := h.studyPlanProductionSentence(r, store, owner, selected.ID, candidate)
	if err != nil {
		return false, err
	}
	if !found {
		return false, h.removeIneligiblePlanItem(ctx, store, owner, item, now)
	}
	if err := h.presentStudyProductionCard(r, store, owner, view, candidate, sentence, showAnswer); err != nil {
		return false, err
	}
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

// removeIneligiblePlanItem tombstones a Production plan entry that can no
// longer be served. A shown entry whose last usable cue disappeared before its
// answer leaves too, so N left is never stranded; a grade posted from the
// displayed card before reopening still binds to the sentence and material it
// showed.
func (h *Handler) removeIneligiblePlanItem(ctx context.Context, store studyDayPlanStore, owner string, item domain.StudyDayPlanItem, now time.Time) error {
	if item.ID == "" {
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
// card is served or the day's state with nothing left to serve is shown.
func (h *Handler) markStudyDayPlanStarted(ctx context.Context, store studyDayPlanStore, owner string, plan domain.StudyDayPlan, now time.Time) error {
	if plan.ID == "" || !plan.StartedAt.IsZero() || !plan.Finished() {
		return nil
	}
	return store.StartStudyDayPlan(ctx, owner, plan.ID, now)
}

// loadStudyPlanCard loads the served plan entry's card and marks the plan
// started and the entry shown, idempotently, once the card is presented. A new
// word is presented through the store or service so its progress row and
// material are bound in the same transaction as its marks; a review is loaded
// from the plan member's progress.
func (h *Handler) loadStudyPlanCard(r *http.Request, store studySessionBatchStore, owner string, plan domain.StudyDayPlan, item domain.StudyDayPlanItem, progress []domain.StudyProgress, now time.Time, view *studyPageView) error {
	ctx := r.Context()
	if item.Kind != domain.StudyDayPlanReview {
		return nil
	}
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
	if err := h.loadStudyCard(r, store, owner, card, now, view); err != nil {
		return err
	}
	if err := h.markStudyDayPlanServed(ctx, store, owner, plan, item, now); err != nil {
		return err
	}
	view.Card.PlanKind = string(item.Kind)
	return nil
}

// topUpStudyDayPlanNewWords tops today's plan up to New words a day through the
// Study service when there is one, else through the store. A started plan tops
// up nothing.
func (h *Handler) topUpStudyDayPlanNewWords(ctx context.Context, owner string, plan domain.StudyDayPlan, now time.Time) (domain.StudyDayPlan, error) {
	if plan.ID == "" || !plan.StartedAt.IsZero() {
		return plan, nil
	}
	if h.services.Study != nil {
		return h.services.Study.TopUpStudyDayPlanNewWords(ctx, owner, plan.ID, now)
	}
	if store, ok := h.services.Store.Study.(studyDayPlanTopUpper); ok && store != nil {
		return store.TopUpStudyDayPlanNewWords(ctx, owner, plan.ID, now)
	}
	return plan, nil
}

// swapStaleStudyDayPlanNewWord swaps a stale unshown new-word entry at its turn
// through the Study service when there is one, else through the store. A shown
// entry is never swapped.
func (h *Handler) swapStaleStudyDayPlanNewWord(ctx context.Context, owner, planID string, item domain.StudyDayPlanItem, now time.Time) (domain.StudyDayPlanItem, bool, error) {
	if planID == "" || item.ID == "" || item.Kind != domain.StudyDayPlanNewWord || !item.ShownAt.IsZero() {
		return item, false, nil
	}
	if h.services.Study != nil {
		return h.services.Study.SwapStaleStudyDayPlanNewWord(ctx, owner, planID, item.ID, now)
	}
	if store, ok := h.services.Store.Study.(studyDayPlanSwapper); ok && store != nil {
		return store.SwapStaleStudyDayPlanNewWord(ctx, owner, planID, item.ID, now)
	}
	return item, false, nil
}

// presentStudyDayPlanNewWord serves a planned new-word entry through the Study
// service when there is one, else through the store.
func (h *Handler) presentStudyDayPlanNewWord(ctx context.Context, owner string, plan domain.StudyDayPlan, item domain.StudyDayPlanItem, now time.Time) (domain.StudyCard, error) {
	if h.services.Study != nil {
		return h.services.Study.PresentStudyDayPlanNewWord(ctx, owner, plan.ID, item.ID, now)
	}
	if store, ok := h.services.Store.Study.(studyDayPlanPresenter); ok && store != nil {
		return store.PresentStudyDayPlanNewWord(ctx, owner, plan.ID, item.ID, now)
	}
	return domain.StudyCard{}, domain.ErrNotFound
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

// loadStudyCard shows the card that is due, with where it stands in the
// current batch.
func (h *Handler) loadStudyCard(r *http.Request, store studyCardStore, owner string, card domain.StudyCard, _ time.Time, view *studyPageView) error {
	ctx := r.Context()
	view.Card = newStudyCardView(view.Language, card, r.URL.Query().Get("answer") == "1")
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

// loadStudyStatus reads the language's Study status into the view, with whether
// the page follows a refused take.
func (h *Handler) loadStudyStatus(r *http.Request, store studyStatusReadStore, owner string, view *studyPageView) error {
	status, err := h.studyStatus(r.Context(), store, owner, view.Language)
	view.Status = status
	return err
}

// studyStatus is the language's Study status: Acquiring when none was chosen.
// It is read once per request and passed to the batch rules, which never read
// it themselves. Every family that needs it passes the read seam, so none of
// them takes the status family's writes.
func (h *Handler) studyStatus(ctx context.Context, store studyStatusReadStore, owner, language string) (domain.StudyStatus, error) {
	statuses, err := store.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return domain.StudyStatusAcquiring, err
	}
	return domain.StudyStatusOf(statuses, language), nil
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
// it is missing or the language has no Study. An old post-Done stream form
// carrying its retired marker records nothing and returns to the language's
// Today session. It returns the language and Today's address for the action's
// redirect.
func (h *Handler) studyForm(w http.ResponseWriter, r *http.Request) (language, back string, ok bool) {
	if !h.checkCSRF(w, r) {
		return "", "", false
	}
	language = canonicalization.NormalizeLanguage(r.FormValue("language"))
	if language == "" || !h.services.StudyAvailable(language) {
		http.NotFound(w, r)
		return "", "", false
	}
	back = studyLanguagePath(pageKindStudy, language)
	if retiredStudyStreamFormMarker(r.Form) {
		redirect(w, r, back)
		return "", "", false
	}
	return language, back, true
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

// studyGradeRequest is the grade and card context a grade form submitted.
type studyGradeRequest struct {
	grade       domain.StudyGrade
	reps        int64
	progressID  string
	materialID  string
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
	return studyGradeRequest{
		grade: grade, reps: reps, progressID: progressID, materialID: strings.TrimSpace(r.FormValue("material")),
		contextKind: contextKind, contextID: contextID,
	}, ""
}

// studyFinishedOverview is the Study overview address with today's completion
// message when the committed plan for the answer's captured Study day has
// nothing left, or empty while work remains or the plan cannot be read
// (ADR 0193 §5, ADR 0194 §1). The read follows a successful Study write, so a
// failed read—including ErrNotFound for a new Study day's not-yet-made plan
// after the 05:00 rollover—is logged and treated as not finished, leaving the
// caller's normal return path to answer rather than failing the request.
func (h *Handler) studyFinishedOverview(ctx context.Context, store studyDayPlanReadStore, owner, language, studyDay string) string {
	plan, err := store.GetStudyDayPlan(ctx, owner, language, studyDay)
	if err != nil {
		log.Printf("mouseion: read the committed Study day plan after a Study action: %v", err)
		return ""
	}
	if !plan.Finished() {
		return ""
	}
	return studyCompletionURL(studyCompletionToday, language)
}

// redirectToStudyBackOrCompletion sends a successful Study action to the
// overview with today's completion message when it finished the committed
// plan, or to back otherwise. A failed plan read degrades to back so the
// action's success is never turned into a server error (ADR 0194 §1).
func (h *Handler) redirectToStudyBackOrCompletion(w http.ResponseWriter, r *http.Request, store studyDayPlanReadStore, owner, language, studyDay, back string) {
	if overview := h.studyFinishedOverview(r.Context(), store, owner, language, studyDay); overview != "" {
		redirect(w, r, overview)
		return
	}
	redirect(w, r, back)
}

// redirectAfterPlanAnswer sends a recorded answer directly to the Study
// overview with today's completion message when it finished the captured
// plan, or back to its return path otherwise (ADR 0194 §1).
func (h *Handler) redirectAfterPlanAnswer(w http.ResponseWriter, r *http.Request, store studyDayPlanReadStore, owner, language, studyDay, back string, planBound bool) {
	if !planBound {
		redirect(w, r, back)
		return
	}
	h.redirectToStudyBackOrCompletion(w, r, store, owner, language, studyDay, back)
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
	if form.materialID != "" && current.MaterialID != form.materialID {
		redirect(w, r, back)
		return
	}
	// The answer belongs to the Study day of the server clock that captures it.
	// Ensure that day's plan so a session crossing 05:00 continues from the new
	// day's plan and an old form never updates yesterday's plan entry or count.
	target, ok, err := h.studyPlanAnswerTarget(r.Context(), owner, language, *current, r.Form, now)
	if err != nil {
		fail(w, err)
		return
	}
	if !ok {
		redirect(w, r, back)
		return
	}
	if current.Memory.Reps != form.reps || !domain.StudyCardAnswerable(*current, now) {
		redirect(w, r, back)
		return
	}
	after, err := h.services.StudyScheduler.Schedule(current.Memory, form.grade, now)
	if err != nil {
		fail(w, err)
		return
	}
	record := domain.StudyGradeRecord{
		ProgressID: form.progressID, ExpectedReps: form.reps, MaterialID: form.materialID,
		Grade: form.grade, ReviewedAt: now, StudyDay: domain.StudyDay(now), After: after,
		ContextKind: form.contextKind, ReviewContextID: form.contextID,
	}
	if target.isPlan {
		record.PlanID = target.plan.ID
		record.PlanItemID = target.entry.ID
		record.PlanItemKind = target.entry.Kind
	}
	err = store.RecordStudyGrade(r.Context(), owner, record)
	switch {
	case err == nil:
		h.prepareAfterReviewContext(r, owner, language, current, form.contextKind)
		h.redirectAfterPlanAnswer(w, r, store, owner, language, target.plan.StudyDay, back, target.isPlan)
	case errors.Is(err, domain.ErrStudyStale):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// studyPlanAnswerTarget is the daily plan entry a shared-route answer (grade,
// Already known, report or discard) answers, if any. A form marked from a plan
// names the entry's kind; the entry is matched by identity and kind in the
// current day's plan, so a session crossing 05:00 binds the new day's entry
// instead of yesterday's. An unbound old batch-introduction submission is
// refused with ok false.
type studyPlanAnswerTarget struct {
	plan   domain.StudyDayPlan
	entry  domain.StudyDayPlanItem
	isPlan bool
}

func (h *Handler) studyPlanAnswerTarget(ctx context.Context, owner, language string, current domain.StudyProgress, form url.Values, now time.Time) (studyPlanAnswerTarget, bool, error) {
	plan, err := h.ensureStudyDayPlan(ctx, owner, language, now)
	if err != nil {
		return studyPlanAnswerTarget{}, false, err
	}
	planKind := strings.TrimSpace(form.Get("plan_kind"))
	if planKind != "" {
		kind := domain.StudyDayPlanItemKind(planKind)
		if kind != domain.StudyDayPlanReview && kind != domain.StudyDayPlanNewWord {
			return studyPlanAnswerTarget{plan: plan}, false, nil
		}
		entry, found := activeStudyDayPlanEntry(plan, current, kind)
		if !found {
			return studyPlanAnswerTarget{plan: plan}, false, nil
		}
		return studyPlanAnswerTarget{plan: plan, entry: entry, isPlan: true}, true, nil
	}
	// An old batch introduction's card or repeat carries no plan fields and is
	// refused, not recorded as a non-plan answer.
	if current.Memory.State == domain.StudyStateNew || current.Memory.State == domain.StudyStateLearning {
		return studyPlanAnswerTarget{plan: plan}, false, nil
	}
	if entry, found := activeStudyDayPlanEntry(plan, current, domain.StudyDayPlanReview); found {
		return studyPlanAnswerTarget{plan: plan, entry: entry, isPlan: true}, true, nil
	}
	return studyPlanAnswerTarget{plan: plan}, true, nil
}

// activeStudyDayPlanEntry finds the plan's active incomplete entry of kind for
// the progress word, matching its identity. An old form's plan entry ID is not
// compared: after 05:00 the answer is recorded on the new day's entry instead.
func activeStudyDayPlanEntry(plan domain.StudyDayPlan, current domain.StudyProgress, kind domain.StudyDayPlanItemKind) (domain.StudyDayPlanItem, bool) {
	for _, item := range plan.Items {
		if item.Kind != kind || !item.CompletedAt.IsZero() || !item.RemovedAt.IsZero() {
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
	materialID := strings.TrimSpace(r.FormValue("material"))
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
	if materialID != "" && current.MaterialID != materialID {
		redirect(w, r, back)
		return
	}
	if current.Memory.Reps != reps || !domain.StudyCardAnswerable(*current, now) || !domain.StudyAlreadyKnownOffered(*current) {
		redirect(w, r, back)
		return
	}
	target, ok, err := h.studyPlanAnswerTarget(r.Context(), owner, language, *current, r.Form, now)
	if err != nil {
		fail(w, err)
		return
	}
	if !ok {
		redirect(w, r, back)
		return
	}
	record := domain.StudyAlreadyKnownRecord{
		ProgressID: progressID, ExpectedReps: reps, MaterialID: materialID, AnsweredAt: now, StudyDay: domain.StudyDay(now),
		After: domain.StudyAlreadyKnownMemory(current.Memory, now),
	}
	if target.isPlan {
		record.PlanID = target.plan.ID
		record.PlanItemID = target.entry.ID
		record.PlanItemKind = target.entry.Kind
	}
	err = store.RecordStudyAlreadyKnown(r.Context(), owner, record)
	switch {
	case err == nil:
		h.redirectAfterPlanAnswer(w, r, store, owner, language, target.plan.StudyDay, back, target.isPlan)
	case errors.Is(err, domain.ErrStudyStale):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}
